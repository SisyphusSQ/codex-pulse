// Command codex-spawn-audit previews owned usage at a fixed event-time boundary.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/SisyphusSQ/codex-pulse/internal/codex/appserver"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/lightindex"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

type dayUsage struct {
	Owned           int64 `json:"owned"`
	MatchedPrefix   int64 `json:"matched_parent_prefix"`
	MatchedBalance  int64 `json:"matched_parent_balance"`
	UnresolvedCarry int64 `json:"unresolved_initial_balance"`
}
type summary struct {
	Days                 map[string]*dayUsage `json:"days,omitempty"`
	MissingChildMetadata int                  `json:"home_edges_without_child_metadata"`
	MissingIndexTokens   *int64               `json:"tokens_from_unindexed_sessions,omitempty"`
	ExistingDelta        *int64               `json:"delta_for_readable_indexed_sessions,omitempty"`
	SourceDiagnostics    int                  `json:"scan_diagnostics"`
	UnresolvedParents    int                  `json:"unresolved_parents"`
	Selected             int                  `json:"selected_sessions"`
	Scanned              int                  `json:"readable_sessions"`
	Incomplete           int                  `json:"missing_or_unreadable"`
	Compressed           int                  `json:"compressed_sessions"`
	Own                  int64                `json:"root_tokens"`
	Descendant           int64                `json:"descendant_tokens"`
	Total                int64                `json:"total_tokens"`
	Indexed              *int                 `json:"indexed_sessions,omitempty"`
	IndexedTokens        *int64               `json:"indexed_tokens,omitempty"`
}

func main() {
	home := flag.String("home", "", "confirmed Codex Home")
	index := flag.String("pulse-db", "", "optional read-only Pulse database for comparison")
	root := flag.String("root", "", "root session; omit to audit all spawned sessions")
	since := flag.String("from", "", "inclusive RFC3339 event time")
	until := flag.String("until", "", "exclusive RFC3339 event time (required)")
	daily := flag.Bool("daily", false, "include daily ownership evidence, using the offset of -until")
	flag.Parse()
	end, err := time.Parse(time.RFC3339, *until)
	if err != nil || !filepath.IsAbs(*home) {
		flag.Usage()
		os.Exit(2)
	}
	var start time.Time
	if *since != "" {
		start, err = time.Parse(time.RFC3339, *since)
		if err != nil || !start.Before(end) {
			flag.Usage()
			os.Exit(2)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	report, err := audit(ctx, *home, *index, *root, start, end, *daily)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err = json.NewEncoder(os.Stdout).Encode(report); err != nil || report.Incomplete > 0 {
		os.Exit(1)
	}
}
func audit(ctx context.Context, home, index, root string, start, end time.Time, daily bool) (summary, error) {
	var result summary
	if daily {
		result.Days = make(map[string]*dayUsage)
	}
	var err error
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return result, err
	}
	threads, err := appserver.ListLocalThreads(ctx, home, appserver.ProcessOptions{})
	if err != nil {
		return result, err
	}
	for _, diagnostic := range threads.Diagnostics {
		if diagnostic.Code == "spawn_child_missing" {
			result.MissingChildMetadata++
		}
	}
	fs, err := os.OpenRoot(home)
	if err != nil {
		return result, err
	}
	defer fs.Close()
	discovery, err := logsource.NewDiscoverer(home)
	if err != nil {
		return result, err
	}
	reader, err := logsource.NewSnapshotReader(home, lightindex.DefaultTokenScanChunkBytes)
	if err != nil {
		return result, err
	}
	paths := map[string]string{}
	var parentCache lightindex.ParentCounterCache
	parents := make(map[string]string, len(threads.Threads))
	for _, t := range threads.Threads {
		parents[t.SessionID] = t.ParentID
		if t.RolloutPath != nil {
			paths[t.SessionID] = *t.RolloutPath
		}
	}
	if _, ok := parents[root]; root != "" && !ok {
		return result, errors.New("root session unavailable")
	}
	var selected []string
	readable := map[string]int64{}
	for _, t := range threads.Threads {
		if t.CreatedAtMS >= end.UnixMilli() {
			continue
		}
		if root == "" && t.ParentID == "" {
			continue
		}
		if root != "" {
			id := t.SessionID
			seen := map[string]bool{}
			for id != "" && id != root {
				if seen[id] {
					return result, errors.New("cyclic spawn relation")
				}
				seen[id] = true
				id = parents[id]
			}
			if id != root {
				continue
			}
		}
		if _, ok := parents[t.ParentID]; t.ParentID != "" && !ok {
			result.UnresolvedParents++
		}
		result.Selected++
		selected = append(selected, t.SessionID)
		if t.RolloutPath == nil {
			result.Incomplete++
			continue
		}
		name, err := filepath.Rel(home, *t.RolloutPath)
		if err != nil {
			return result, err
		}
		var parentCounters lightindex.ParentCounters
		if p := paths[t.ParentID]; p != "" {
			parentCounters, err = parentCache.Load(ctx, t.ParentID, p, discovery, reader)
			if err != nil {
				result.Incomplete++
				continue
			}
		}
		n, diagnostics, err := readUsage(ctx, fs, name, t, start, end, parentCounters, result.Days)
		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}
			result.Incomplete++
			continue
		}
		readable[t.SessionID] = n
		result.SourceDiagnostics += diagnostics
		result.Scanned++
		if strings.HasSuffix(name, ".zst") {
			result.Compressed++
		}
		if t.SessionID == root {
			result.Own += n
		} else {
			result.Descendant += n
		}
	}
	result.Total = result.Own + result.Descendant
	if index != "" {
		db, tx, err := platformfs.OpenReadOnlySQLite(ctx, index)
		if err != nil {
			return result, err
		}
		defer db.Close()
		defer tx.Rollback()
		var sourceHome string
		if err = tx.QueryRowContext(ctx, "SELECT home_path FROM light_index_state WHERE state_id=1").Scan(&sourceHome); err != nil || sourceHome != home {
			return result, errors.New("Pulse index Home does not match")
		}
		result.Indexed = new(int)
		result.IndexedTokens = new(int64)
		result.MissingIndexTokens, result.ExistingDelta = new(int64), new(int64)
		for _, id := range selected {
			var exists int
			var tokens int64
			err = tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT s.session_id),COALESCE(SUM(t.input_tokens+t.output_tokens+t.reasoning_tokens),0) FROM light_sessions s LEFT JOIN light_token_timed t ON t.session_id=s.session_id AND t.generation=s.active_token_generation AND t.observed_at_ms>=? AND t.observed_at_ms<? WHERE s.session_id=?`, start.UnixMilli(), end.UnixMilli(), id).Scan(&exists, &tokens)
			if err != nil {
				return result, err
			}
			if n, ok := readable[id]; ok {
				if exists == 0 {
					*result.MissingIndexTokens += n
				} else {
					*result.ExistingDelta += n - tokens
				}
			}
			*result.Indexed += exists
			*result.IndexedTokens += tokens
		}
	}
	return result, nil
}
func readUsage(ctx context.Context, fs *os.Root, name string, t appserver.ThreadMetadata, start, end time.Time, parentCounters lightindex.ParentCounters, days map[string]*dayUsage) (int64, int, error) {
	f, err := fs.Open(name)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(name, ".zst") {
		d, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return 0, 0, err
		}
		defer d.Close()
		r = d
	}
	options := lightindex.TokenScannerOptions{ParentCounters: parentCounters}
	if t.ParentID != "" {
		options.SpawnedAtMS = t.CreatedAtMS
	}
	scan, err := lightindex.NewTokenScanner(options).Scan(ctx, r, lightindex.ScanState{})
	if err != nil {
		return 0, 0, err
	}
	var n int64
	for _, d := range scan.TokenDeltas {
		if d.ObservedAtMS >= start.UnixMilli() && d.ObservedAtMS < end.UnixMilli() {
			charge := d.Tokens.Input + d.Tokens.Output + d.Tokens.Reasoning
			n += charge
			if days != nil {
				key := time.UnixMilli(d.ObservedAtMS).In(end.Location()).Format(time.DateOnly)
				if days[key] == nil {
					days[key] = new(dayUsage)
				}
				day := days[key]
				day.Owned += charge
				if p := d.Prior; p != nil {
					cut := p.Total() - charge
					switch p.Basis {
					case "matched_parent_prefix":
						day.MatchedPrefix += cut
					case "matched_parent_balance":
						day.MatchedBalance += cut
					case "first_request_only":
						day.UnresolvedCarry += cut
					}
				}
			}
		}
	}
	return n, len(scan.Diagnostics), nil
}
