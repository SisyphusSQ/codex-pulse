package lightindex

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

// The fork points to a physical page of another session. Only the balance
// at that exact cut belongs in our scanner. Never concatenate parent events.
func (h *pageHistory) resolveFork(ctx context.Context, home storelight.LightHomeIdentity, child string, b historyBase, r *logsource.SnapshotReader, ins rolloutInspector, index *rolloutIndex) error {
	cut := b
	used := map[string]bool{h.head: true}
	for {
		paths, err := index.candidates(ctx, home.Path, h.forkID, b.Thread)
		if err != nil {
			return err
		}

		var selected logsource.Snapshot
		var prev *historyBase
		present := false
		for _, path := range paths {
			if used[path] {
				continue
			}
			name := filepath.Base(path)
			named := strings.Contains(name, h.forkID) || strings.Contains(name, b.Thread)
			present = present || named
			if n := canonicalRolloutName.FindStringSubmatch(name); n != nil && n[2] != "" && n[2] != b.Thread {
				continue
			}
			physical, err := ins.Inspect(ctx, path, nil)
			if err != nil {
				if !named && ctx.Err() == nil {
					continue
				}
				return err
			}
			balance, next, matched, err := forkPrefix(ctx, r, physical, h.forkID, b)
			if err != nil {
				if !named && !matched && ctx.Err() == nil {
					continue
				}
				return err
			}
			if !matched {
				continue
			}
			if selected.Path != "" {
				return errPageHistory
			}
			selected, prev, h.balance = physical, next, balance
		}
		if selected.Path == "" {
			if present || b.Thread != h.forkID || b != h.base {
				return errPageHistory
			}
			return h.archivedFork(ctx, home, child, r, ins)
		}
		used[selected.Path] = true
		h.forkSources = append(h.forkSources, selected)
		if prev == nil {
			h.fork = &cut
			return nil
		}
		if prev.Ordinal <= 0 || prev.Bytes <= 0 || prev.Thread == "" {
			return errPageHistory
		}
		b = *prev
	}
}

func forkPrefix(ctx context.Context, r *logsource.SnapshotReader, physical logsource.Snapshot, id string, b historyBase) (counterKey, *historyBase, bool, error) {
	var balance counterKey
	view, s, err := openPage(ctx, r, physical)
	if err != nil {
		return balance, nil, false, err
	}
	if view != r {
		defer view.Close()
	}
	if s.Fingerprint.SizeBytes < b.Bytes {
		return balance, nil, false, nil
	}
	meta, err := pageHeader(ctx, view, s)
	if err != nil {
		return balance, nil, false, err
	}
	cut, ok := parentBoundary(s.Path, id, meta, b)
	// parentBoundary verifies either the root plus canonical suffix or
	// an old physical ID plus the exact session_id.
	if !ok {
		return balance, nil, false, nil
	}
	var lines int64
	var found, matched bool
	err = visitPageLines(ctx, view, s, func(line []byte, end int64) (bool, error) {
		lines++
		if end > cut.Bytes || lines > cut.Ordinal {
			return true, nil
		}
		if bytes.Contains(line, tokenCountNeedle) {
			var row usageRow
			if json.Unmarshal(line, &row) != nil {
				return true, errPageHistory
			}
			if row.Type == "event_msg" && row.Payload.Type == "token_count" && row.Payload.Info != nil && row.Payload.Info.Total != nil {
				balance, found = row.Payload.Info.Total.key()
				if !found {
					return true, errPageHistory
				}
			}
		}
		matched = end == cut.Bytes && lines == cut.Ordinal
		return end == cut.Bytes, nil
	})
	if err != nil {
		return balance, nil, true, err
	}
	if !matched {
		return balance, nil, false, nil
	}
	if found {
		return balance, nil, true, nil
	}
	// A cut can precede the first token on a continuation page. Only
	// follow a validated predecessor of the same session. Legacy physical
	// IDs have page-local ordinals, so reject cycles by physical path instead.
	if meta.Base == nil || meta.Fork != "" && meta.Base.Ordinal <= meta.ForkOrdinal {
		return balance, nil, true, errPageHistory
	}
	return balance, meta.Base, true, nil
}

func (scanner *TokenScanner) usePages(p *pageReader) {
	scanner.pageFirst = p.firstCounters
	scanner.missingHistory = pageCoverageMissing(p)
	scanner.forkFirst = p.forkFirst
	scanner.forkBalance = p.history.balance
}

// A fresh counter, a repeated parent balance, and an owned first request
// are distinct cases. Require component-level evidence before subtraction.
func forkBaseline(parent counterKey, total, last *rawUsage) (TokenCounterSnapshot, bool) {
	now, ok := total.key()
	request, valid := last.key()
	if !ok {
		return TokenCounterSnapshot{}, false
	}
	if now != parent {
		if !valid {
			return TokenCounterSnapshot{}, false
		}
		if now == request {
			return TokenCounterSnapshot{}, true
		}
		for i, v := range now {
			if v-parent[i] != request[i] {
				return TokenCounterSnapshot{}, false
			}
		}
	}
	return tokenCounterSnapshotFromPointers(&parent[1], &parent[2], &parent[3], &parent[4])
}

// Some archived parents have been pruned. Only a direct fork can use an
// archived terminal total to corroborate the child's own first request.
// The state DB never supplies billable tokens or timestamps.
func (h *pageHistory) archivedFork(ctx context.Context, home storelight.LightHomeIdentity, child string, r *logsource.SnapshotReader, ins rolloutInspector) error {
	db, tx, err := platformfs.OpenReadOnlySQLite(ctx, filepath.Join(home.Path, "state_5.sqlite"))
	if errors.Is(err, os.ErrNotExist) {
		return errPageHistory
	}
	if err != nil {
		return err
	}
	defer db.Close()
	defer tx.Rollback()
	if !platformfs.HasColumns(ctx, tx, "threads", "id", "archived", "tokens_used", "created_at", "updated_at") {
		return errPageHistory
	}
	var parent, born int64
	err = tx.QueryRowContext(ctx, `SELECT p.tokens_used,c.created_at FROM threads p JOIN threads c ON c.id=?
 WHERE p.id=? AND p.archived=1 AND p.updated_at<=c.created_at AND p.tokens_used>=0`, child, h.forkID).Scan(&parent, &born)
	if errors.Is(err, sql.ErrNoRows) {
		return errPageHistory
	}
	if err != nil {
		return err
	}
	physical, err := ins.Inspect(ctx, h.head, nil)
	if err != nil {
		return err
	}
	view, s, err := openPage(ctx, r, physical)
	if err != nil {
		return err
	}
	if view != r {
		defer view.Close()
	}
	now, last, at, err := firstRequest(ctx, view, s)
	if err != nil {
		return err
	}
	if at.Unix() < born {
		return errPageHistory
	}
	if now != last {
		if h.forkOrdinal == 0 || now[0]-last[0] != parent {
			return errPageHistory
		}
		for i, v := range now {
			if v < last[i] {
				return errPageHistory
			}
			h.balance[i] = v - last[i]
		}
	}
	h.fork = &h.base
	return nil
}

type usageRow struct {
	Type      string
	Timestamp string
	Payload   struct {
		Type string
		Info *struct {
			Total *rawUsage `json:"total_token_usage"`
			Last  *rawUsage `json:"last_token_usage"`
		}
	}
}

func firstRequest(ctx context.Context, view *logsource.SnapshotReader, s logsource.Snapshot) (now, last counterKey, at time.Time, err error) {
	found := false
	err = visitPageLines(ctx, view, s, func(line []byte, _ int64) (bool, error) {
		if !bytes.Contains(line, tokenCountNeedle) {
			return false, nil
		}
		var row usageRow
		if json.Unmarshal(line, &row) != nil {
			return true, errPageHistory
		}
		if row.Type != "event_msg" || row.Payload.Type != "token_count" || row.Payload.Info == nil || row.Payload.Info.Total == nil {
			return false, nil
		}
		var e error
		var ok, valid bool
		at, e = time.Parse(time.RFC3339Nano, row.Timestamp)
		now, ok = row.Payload.Info.Total.key()
		last, valid = row.Payload.Info.Last.key()
		found = e == nil && ok && valid && last[0] > 0 && last[0]-last[1] == last[3] && last[2] <= last[1] && last[4] <= last[3]
		return true, nil
	})
	if err == nil && !found {
		err = errPageHistory
	}
	return
}

func forkAppended(previous, current logsource.Snapshot) bool {
	identity := func(s logsource.Snapshot) RolloutFileIdentity {
		return fileIdentity(identityFromSnapshot(storelight.LightHomeIdentity{}, s))
	}
	old, now := identity(previous), identity(current)
	return old.Path == now.Path && old.DeviceID == now.DeviceID && old.Inode == now.Inode && now.MTimeNS >= old.MTimeNS && now.SizeBytes > old.SizeBytes && samePrefix(old, now)
}

type forkRetry struct {
	path, digest string
	after        time.Time
}

// Unresolved forks should not enumerate all rollout directories on every
// background tick. A changed head is always eligible for immediate recovery.
func (runtime *Runtime) rolloutHistory(ctx context.Context, home storelight.LightHomeIdentity, id string, head logsource.Snapshot, meta pageMeta, root *logsource.SnapshotReader, ins rolloutInspector) (*pageHistory, error) {
	if miss, ok := runtime.forkRetry[id]; ok && miss.path == head.Path && miss.digest == head.Fingerprint.Digest && runtime.clock().Before(miss.after) {
		return nil, errPageHistory
	}
	h, err := resolvePages(ctx, home, id, head, meta, root, ins, runtime.pageHistory[id], &runtime.pagePaths)
	if meta.Fork != "" && errors.Is(err, errPageHistory) {
		if runtime.forkRetry == nil {
			runtime.forkRetry = map[string]forkRetry{}
		}
		runtime.forkRetry[id] = forkRetry{head.Path, head.Fingerprint.Digest, runtime.clock().Add(2 * time.Minute)}
	} else {
		delete(runtime.forkRetry, id)
	}
	return h, err
}
