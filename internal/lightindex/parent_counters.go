package lightindex

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"strings"
	"sync"
	"time"

	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

// Counter evidence contains numeric source fields only. Archived rollouts can rewrite
// every envelope time to the time of the copy, including their inherited prefix.
type rawUsage struct {
	Total       *int64 `json:"total_tokens"`
	Input       *int64 `json:"input_tokens"`
	CachedInput *int64 `json:"cached_input_tokens"`
	Output      *int64 `json:"output_tokens"`
	Reasoning   *int64 `json:"reasoning_output_tokens"`
}
type counterKey [5]int64

func (u *rawUsage) key() (k counterKey, ok bool) {
	if u == nil {
		return k, false
	}
	for i, v := range []*int64{u.Total, u.Input, u.CachedInput, u.Output, u.Reasoning} {
		if v == nil || *v < 0 {
			return k, false
		}
		k[i] = *v
	}
	return k, true
}

type parentObservation struct{ total, last counterKey }
type ParentCounters map[parentObservation]int64

func (m ParentCounters) copied(total, last *rawUsage, born int64) bool {
	if len(m) == 0 {
		return false
	}
	a, ok := total.key()
	b, valid := last.key()
	when, found := m[parentObservation{a, b}]
	return ok && valid && found && when <= born
}

type ParentCounterCache struct {
	mu           sync.Mutex
	entries      map[string]parentCacheEntry
	observations int
}
type parentCacheEntry struct {
	path, fingerprint string
	data              ParentCounters
}

// Load reuses the same confirmed source readers as indexing, including for compressed parents.
func (c *ParentCounterCache) Load(ctx context.Context, id, path string, discovery *logsource.Discoverer, reader *logsource.SnapshotReader) (ParentCounters, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	snapshot, err := discovery.Inspect(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	fingerprint := snapshot.Fingerprint.Digest
	if e, ok := c.entries[id]; ok && e.path == path && e.fingerprint == fingerprint {
		return e.data, nil
	}
	if strings.HasSuffix(path, ".zst") {
		reader, snapshot, err = reader.OpenZstdSnapshot(ctx, snapshot)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
	}
	evidence := make(ParentCounters)
	scanner := NewTokenScanner(TokenScannerOptions{})
	scanner.parentCollector = evidence
	session := scanner.newSession(ScanState{})
	_, err = reader.Read(ctx, snapshot, 0, func(chunk []byte, eof bool) error { return session.feed(ctx, chunk) })
	if err != nil {
		return nil, err
	}
	if scanner.parentID != id {
		return nil, logsource.ErrChangedDuringScan
	}
	// A long-lived Helper keeps a bounded cache of verified parent snapshots.
	if c.observations+len(evidence) > 250000 {
		c.entries = nil
		c.observations = 0
	}
	if c.entries == nil {
		c.entries = make(map[string]parentCacheEntry)
	}
	c.observations += len(evidence) - len(c.entries[id].data)
	c.entries[id] = parentCacheEntry{path, fingerprint, evidence}
	return evidence, nil
}
func (scanner *TokenScanner) collectParent(line []byte, start int64) {
	if start != 0 && !bytes.Contains(line, tokenCountNeedle) {
		return
	}
	var o struct {
		Type      string `json:"type"`
		Timestamp string `json:"timestamp"`
		Payload   struct {
			ID   string `json:"id"`
			Type string `json:"type"`
			Info *struct {
				Total *rawUsage `json:"total_token_usage"`
				Last  *rawUsage `json:"last_token_usage"`
			} `json:"info"`
		} `json:"payload"`
	}
	if json.Unmarshal(line, &o) != nil {
		return
	}
	if start == 0 && o.Type == "session_meta" {
		scanner.parentID = o.Payload.ID
		return
	}
	if o.Type != "event_msg" || o.Payload.Type != "token_count" || o.Payload.Info == nil {
		return
	}
	a, ok := o.Payload.Info.Total.key()
	b, valid := o.Payload.Info.Last.key()
	stamp, err := time.Parse(time.RFC3339Nano, o.Timestamp)
	if !ok || !valid || err != nil {
		return
	}
	k := parentObservation{a, b}
	ms := stamp.UnixMilli()
	for _, key := range []parentObservation{k, {total: a, last: counterKey{-1}}} {
		if prev, found := scanner.parentCollector[key]; !found || ms < prev {
			scanner.parentCollector[key] = ms
		}
	}
}
func (runtime *Runtime) indexParentPaths(scans []storelight.LightSessionScanSnapshot) {
	runtime.pagePaths = rolloutIndex{}
	paths := make(map[string]string, len(scans))
	for _, s := range scans {
		if p := s.Session.RolloutPath; p != nil {
			paths[s.Session.SessionID] = *p
		}
	}
	maps.DeleteFunc(runtime.forkRetry, func(id string, miss forkRetry) bool { return paths[id] != miss.path })
	maps.DeleteFunc(runtime.singleFiles, func(id, _ string) bool { return paths[id] == "" })
	maps.DeleteFunc(runtime.pageHistory, func(id string, h *pageHistory) bool { return paths[id] != h.head })
	maps.DeleteFunc(runtime.compressedScans, func(id string, h compressedScanIdentity) bool { return paths[id] != h.path })
	runtime.pathsMu.Lock()
	runtime.parentPaths = paths
	runtime.pathsMu.Unlock()
}
