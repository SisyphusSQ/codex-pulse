package lightindex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/quick"
	"time"

	"github.com/klauspost/compress/zstd"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/appserver"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func pageTestHeader(t *testing.T, prefix string) string {
	t.Helper()
	meta := pageMeta{ID: "page-session", Session: "page-session"}
	if prefix != "" {
		meta.Base = &historyBase{Thread: meta.ID, Ordinal: int64(strings.Count(prefix, "\n")), Bytes: int64(len(prefix))}
	}
	b, err := json.Marshal(map[string]any{"type": "session_meta", "payload": meta})
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}
func TestRolloutPageSwitchRecoveryAndReporting(t *testing.T) {
	h, err := logsource.NewHomeProbe().ProbeIdentity(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := storelight.LightHomeIdentity{Path: h.Path, DeviceID: h.DeviceID, Inode: h.Inode}
	dir := filepath.Join(h.Path, "sessions")
	archive := filepath.Join(h.Path, "archived_sessions")
	for _, d := range []string{dir, archive} {
		if err := os.MkdirAll(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := filepath.Join(dir, "old-page-session.jsonl")
	leaf := filepath.Join(dir, "new-page-session.jsonl")
	path := old
	_, repo, index := openLightRuntimeRepository(t)
	config := RuntimeConfig{Repository: index, Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{SessionID: "page-session", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200}}}, nil
	})}
	run := func() {
		t.Helper()
		r, err := NewRuntime(config)
		if err != nil {
			t.Fatal(err)
		}
		job, err := r.Start(t.Context(), home)
		if err != nil {
			t.Fatal(err)
		}
		if err := job.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	facts := func() reportingv1.SessionSnapshot {
		t.Helper()
		p, err := repo.ReportingPage(t.Context(), "codex", store.ReportingSource{Path: h.Path, DeviceID: h.DeviceID, Inode: h.Inode, HomeID: "test"}, "")
		if err != nil || len(p.Sessions) != 1 {
			t.Fatalf("export %+v: %v", p, err)
		}
		s := p.Sessions[0]
		s.Revision = 1
		if err := reportingv1.ValidateSnapshot(s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	const first = "2026-12-09T23:59:00Z"
	const second = "2026-12-10T05:56:47Z"
	const later = "2026-12-10T05:57:00Z"
	oldPrefix := pageTestHeader(t, "") + `{"type":"turn_context","payload":{"model":"gpt-5"}}` + "\n" + tokenLine(first, 1749292348, 0, 0, 0) + "\n"
	extra := tokenLine(first, 1749300000, 0, 0, 0) + "\n"
	write(old, oldPrefix+extra)
	run()
	before := facts()
	page := pageTestHeader(t, oldPrefix) + tokenLine(second, 1749571359, 0, 0, 0) + "\n"
	path = leaf
	write(leaf, page)
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	run()
	missing := facts()
	if missing.Complete || !reflect.DeepEqual(before.Contributions, missing.Contributions) {
		t.Fatal("unproven prefix replaced the last known facts")
	}
	// The missing predecessor can return as a compressed archive.
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	packed := filepath.Join(archive, "restored-archive.jsonl.zst")
	if err := os.WriteFile(packed, enc.EncodeAll([]byte(oldPrefix+extra), nil), 0600); err != nil {
		t.Fatal(err)
	}
	enc.Close()
	run()
	s := facts()
	if !s.Complete || len(s.Contributions) != 2 {
		t.Fatalf("unexpected published facts %+v", s)
	}
	c := s.Contributions[1]
	if *c.TotalTokens != 279011 || c.CodexOwnership == nil || c.CodexOwnership.Basis != reportingv1.RolloutPageBasis || c.CodexOwnership.Total() != 1749571359 || c.Model == nil || *c.Model != "gpt-5" || !reflect.DeepEqual(before.Contributions[0], s.Contributions[0]) {
		t.Fatalf("bad boundary fact %+v", c)
	}
	run()
	if !reflect.DeepEqual(s.Contributions, facts().Contributions) {
		t.Fatal("restart changed facts")
	}
	write(leaf, page+tokenLine(later, 1749700000, 0, 0, 0)+"\n")
	run()
	if got := facts().Contributions; len(got) != 3 || *got[2].TotalTokens != 128641 || !reflect.DeepEqual(got[:2], s.Contributions) {
		t.Fatal("append changed the existing timeline")
	}
	// The third page selects a prefix of the second; only that page's suffix is discarded.
	third := filepath.Join(dir, "third-page-session.jsonl")
	write(third, pageTestHeader(t, page)+tokenLine(later, 1749800000, 0, 0, 0)+"\n")
	path = third
	run()
	multi := facts()
	if !multi.Complete || len(multi.Contributions) != 3 || *multi.Contributions[2].TotalTokens != 228641 {
		t.Fatalf("wrong third page: %+v", multi)
	}
	audit, err := PreviewRolloutPages(t.Context(), h.Path, third, "page-session", time.Unix(0, 0), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil || !reflect.DeepEqual(audit.TokensByPage, []int64{1749292348, 279011, 228641}) {
		t.Fatal(audit, err)
	}
}
func TestPageBoundaryPreservesPartitionedDeltas(t *testing.T) {
	// Across any split of a monotone counter stream, timestamps and charges
	// agree with an uninterrupted scan. Only the legacy identity of the first
	// paginated observation is annotated, even when that delta is zero.
	check := func(base uint32, increments []uint8, cut uint8) bool {
		if len(increments) == 0 {
			return true
		}
		split := int(cut) % len(increments)
		stamp := "2026-12-10T05:00:00Z"
		total := int64(base) + 1
		source := tokenLine(stamp, total, 0, 0, 0) + "\n"
		var boundary, oldCharge int64
		for i, v := range increments {
			total += int64(v)
			source += tokenLine(stamp, total, 0, 0, 0) + "\n"
			if i == split {
				boundary = int64(len(source))
				oldCharge = total
			}
		}
		scanner := NewTokenScanner(TokenScannerOptions{})
		scanner.pageFirst = pageCounters{boundary: {Input: oldCharge, Basis: reportingv1.RolloutPageBasis}}
		result, err := scanner.Scan(context.Background(), strings.NewReader(source), ScanState{})
		if err != nil || result.pageGap || result.State.Aggregates.Input != total {
			return false
		}
		pos := 0
		for _, d := range result.TokenDeltas {
			if d.SourceOffset == boundary {
				pos++
				if d.Prior == nil || d.Tokens.Input != int64(increments[split]) || d.Prior.Basis != reportingv1.RolloutPageBasis {
					return false
				}
			} else if d.Prior != nil {
				return false
			}
		}
		return pos == 1
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(fmt.Errorf("split counter stream: %w", err))
	}
}

func TestPageGapUpgradeAndInterruptedRecovery(t *testing.T) {
	ctx := t.Context()
	h, err := logsource.NewHomeProbe().ProbeIdentity(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := storelight.LightHomeIdentity{Path: h.Path, DeviceID: h.DeviceID, Inode: h.Inode}
	dir := filepath.Join(h.Path, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "base-page-session.jsonl")
	path := filepath.Join(dir, "continued-page-session.jsonl")
	const at = "2026-12-10T05:56:47Z"
	prefix := pageTestHeader(t, "") + tokenLine(at, 500, 0, 0, 0) + "\n"
	content := pageTestHeader(t, prefix) + tokenLine(at, 600, 0, 0, 0) + "\n" + tokenLine(at, 625, 0, 0, 0) + "\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	_, repo, idx := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{SessionID: "page-session", RolloutPath: &path, CreatedAtMS: 1, UpdatedAtMS: 2}}}, nil
	})
	config := RuntimeConfig{Repository: idx, Metadata: provider}
	runtime, err := NewRuntime(config)
	if err != nil {
		t.Fatal(err)
	}
	// Materialize the pre-upgrade active generation with the existing single-file
	// scanner and the current parser version. The source is unchanged on upgrade.
	listed, _ := provider.List(ctx, h.Path)
	if _, err := runtime.reconcileMetadata(ctx, home, listed); err != nil {
		t.Fatal(err)
	}
	ins, err := logsource.NewConfirmedDiscoverer(h.Path, h.DeviceID, h.Inode)
	if err != nil {
		t.Fatal(err)
	}
	source, err := ins.Inspect(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := logsource.NewConfirmedSnapshotReader(h.Path, h.DeviceID, h.Inode, DefaultTokenScanChunkBytes)
	if err != nil {
		t.Fatal(err)
	}
	scans, err := idx.ListLightSessionScans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.scanSessionData(ctx, home, scans[0].Session, source, reader, &scans[0], nil); err != nil {
		t.Fatal(err)
	}
	load := func() reportingv1.SessionSnapshot {
		t.Helper()
		page, err := repo.ReportingPage(ctx, "codex", store.ReportingSource{HomeID: "test", Path: h.Path, DeviceID: h.DeviceID, Inode: h.Inode}, "")
		if err != nil {
			t.Fatal(err)
		}
		return page.Sessions[0]
	}
	legacy := load()
	if len(legacy.Contributions) != 2 || *legacy.Contributions[0].TotalTokens != 600 {
		t.Fatal("legacy fixture did not reproduce carry")
	}
	refresh := func() {
		t.Helper()
		r, err := NewRuntime(config)
		if err != nil {
			t.Fatal(err)
		}
		run, err := r.Start(ctx, home)
		if err != nil {
			t.Fatal(err)
		}
		if err := run.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Wrong ordinal at a valid byte position: this must still be partial.
	if err := os.WriteFile(old, []byte(pageTestHeader(t, "")+strings.Repeat(" ", len(prefix)-len(pageTestHeader(t, ""))-2)+"\n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	refresh()
	partial := load()
	if partial.Complete || len(partial.Contributions) != 1 || *partial.Contributions[0].TotalTokens != 25 || partial.CacheUsage.InputTokens != nil {
		t.Fatalf("bad partial result %+v", partial)
	}
	refresh()
	if !reflect.DeepEqual(partial.Contributions, load().Contributions) {
		t.Fatal("partial replay duplicated the suffix")
	}
	// Two indistinguishable predecessor files cannot authorize a correction.
	if err := os.WriteFile(old, []byte(prefix), 0600); err != nil {
		t.Fatal(err)
	}
	duplicate := filepath.Join(dir, "duplicate-page-session.jsonl")
	if err := os.WriteFile(duplicate, []byte(prefix), 0600); err != nil {
		t.Fatal(err)
	}
	refresh()
	if load().Complete {
		t.Fatal("ambiguous prefix was published")
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	stopCtx, stop := context.WithCancel(ctx)
	defer stop()
	config.BatchCommitted = func(s storelight.LightTokenScan) {
		if !s.Checkpoint.Complete {
			stop()
		}
	}
	r, err := NewRuntime(config)
	if err != nil {
		t.Fatal(err)
	}
	job, err := r.Start(stopCtx, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := job.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("interruption: %v", err)
	}
	if !reflect.DeepEqual(partial.Contributions, load().Contributions) {
		t.Fatal("interrupted rebuild replaced the active prefix")
	}
	config.BatchCommitted = nil
	refresh()
	fixed := load()
	if !fixed.Complete || len(fixed.Contributions) != 3 || fixed.Contributions[1].ID != legacy.Contributions[0].ID || *fixed.Contributions[1].TotalTokens != 100 || fixed.Contributions[2].ID != legacy.Contributions[1].ID {
		t.Fatalf("lost old identity after recovery %+v", fixed)
	}
}

func TestPageRestoresIdentityWhenCachedInputAppearsLater(t *testing.T) {
	ctx := t.Context()
	h, err := logsource.NewHomeProbe().ProbeIdentity(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(h.Path, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const at = "2026-12-10T05:56:47Z"
	root := tokenLine(at, 100, 5, 0, 0) + "\n"
	first := strings.Replace(tokenLine(at, 110, 0, 0, 0), `"cached_input_tokens":0,`, "", 1) + "\n"
	second := tokenLine(at, 120, 7, 0, 0) + "\n"
	path := filepath.Join(dir, "page.jsonl")
	if err := os.WriteFile(path, []byte(first+second), 0600); err != nil {
		t.Fatal(err)
	}
	ins, err := logsource.NewDiscoverer(h.Path)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := ins.Inspect(ctx, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	view, err := logsource.NewSnapshotReader(h.Path, DefaultTokenScanChunkBytes)
	if err != nil {
		t.Fatal(err)
	}
	old, err := initialPageCounters(ctx, view, snap)
	if err != nil {
		t.Fatal(err)
	}
	scanner := NewTokenScanner(TokenScannerOptions{})
	scanner.pageFirst = pageCounters{}
	for end, c := range old {
		scanner.pageFirst[int64(len(root))+end] = c
	}
	result, err := scanner.Scan(ctx, strings.NewReader(root+first+second), ScanState{})
	if err != nil || result.pageGap || len(result.TokenDeltas) != 3 {
		t.Fatal(result.TokenDeltas, err)
	}
	d := result.TokenDeltas[2]
	if d.Tokens.Input != 10 || d.Tokens.CachedInput != 2 || d.Prior == nil || d.Prior.Input != 10 || d.Prior.Cached != 7 {
		t.Fatal("lost the late component's original identity", d)
	}
	c := reportingv1.Contribution{ObservedAtMS: &d.ObservedAtMS, InputTokens: &d.Tokens.Input, CachedTokens: &d.Tokens.CachedInput, OutputTokens: &d.Tokens.Output, ReasoningTokens: &d.Tokens.Reasoning, TotalTokens: new(int64(10)), CodexOwnership: d.Prior}
	c.ID = reportingv1.ContributionID("codex", "session", c, 0)
	if !reportingv1.ValidCodexOwnership("codex", "session", c) {
		t.Fatal("same-total cache correction rejected")
	}
}

// Canonical continuation pages keep the root ID in both header fields, but
// reference the preceding page's file suffix and the cumulative line ordinal.
func TestRolloutThreadSuffixUsesCumulativeOrdinals(t *testing.T) {
	const session = "00000000-0000-4000-8000-000000000001"
	const middle = "00000000-0000-4000-8000-000000000002"
	const last = "00000000-0000-4000-8000-000000000003"
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "rollout-2026-12-12T01-02-03-"+session)
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	page := func(base *historyBase, n int64) string {
		header, err := json.Marshal(map[string]any{"type": "session_meta", "payload": pageMeta{ID: session, Session: session, Base: base}})
		if err != nil {
			t.Fatal(err)
		}
		return string(header) + "\n" + `{"type":"turn_context","payload":{"model":"gpt-6.3-astra","effort":"persistent"}}` + "\n" + tokenLine("2026-12-12T01:03:00Z", n, 0, 0, 0) + "\n"
	}
	first := strings.Replace(page(nil, 100), "gpt-6.3-astra", "gpt-6.2-astra", 1)
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	write(prefix+".jsonl.zst", enc.EncodeAll([]byte(first), nil))
	enc.Close()
	base := historyBase{Thread: session, Ordinal: int64(strings.Count(first, "\n")), Bytes: int64(len(first))}
	second := page(&base, 150)
	path := prefix + "_" + middle + ".jsonl"
	write(path, []byte(second+tokenLine("2026-12-12T01:05:00Z", 600, 0, 0, 0)+"\n"))
	leaf := prefix + "_" + last + ".jsonl"
	next := historyBase{Thread: middle, Ordinal: base.Ordinal + int64(strings.Count(second, "\n")), Bytes: int64(len(second))}
	preview := func(b historyBase) (PagePreview, error) {
		write(leaf, []byte(page(&b, 170)))
		return PreviewRolloutPages(t.Context(), home, leaf, session, time.Unix(0, 0), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	if got, err := preview(next); err != nil || !reflect.DeepEqual(got.TokensByPage, []int64{100, 50, 20}) {
		t.Fatalf("multi-page prefix lost or charged twice: %+v %v", got, err)
	}
	for _, bad := range []historyBase{
		{Thread: middle, Ordinal: next.Ordinal - base.Ordinal, Bytes: next.Bytes},
		{Thread: middle, Ordinal: next.Ordinal + 1, Bytes: next.Bytes},
		{Thread: middle, Ordinal: next.Ordinal, Bytes: next.Bytes - 1},
		{Thread: last, Ordinal: next.Ordinal, Bytes: next.Bytes},
	} {
		if _, err := preview(bad); !errors.Is(err, errPageHistory) {
			t.Fatal("accepted unproven boundary", bad, err)
		}
	}
	duplicate := strings.Replace(path, "T01-02-03-", "T01-02-04-", 1)
	write(duplicate, []byte(second))
	if _, err := preview(next); !errors.Is(err, errPageHistory) {
		t.Fatal("accepted ambiguous predecessor", err)
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, filepath.Join(dir, "renamed_"+middle+".jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := preview(next); !errors.Is(err, errPageHistory) {
		t.Fatal("trusted suffix on noncanonical filename", err)
	}
}

func TestSuffixPageBoundaryRequiresBothIdentitiesAndPhysicalOrdinal(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000001"
	const thread = "00000000-0000-4000-8000-000000000002"
	const sibling = "00000000-0000-4000-8000-000000000003"
	const prefix = "rollout-2026-12-12T01-02-03-"
	check := func(previous, lines, offset uint32, compressed bool) bool {
		path := prefix + id + "_" + thread + ".jsonl"
		if compressed {
			path += ".zst"
		}
		start := int64(previous) + 1
		meta := pageMeta{ID: id, Session: id, Base: &historyBase{Ordinal: start}}
		b := historyBase{Thread: thread, Bytes: int64(offset) + 1, Ordinal: start + int64(lines) + 1}
		got, ok := parentBoundary(path, id, meta, b)
		if !ok || got.Ordinal != int64(lines)+1 || got.Bytes != b.Bytes {
			return false
		}
		for _, other := range []string{strings.Replace(path, id, sibling, 1), strings.Replace(path, thread, sibling, 1)} {
			if _, ok := parentBoundary(other, id, meta, b); ok {
				return false
			}
		}
		if _, ok := parentBoundary(path, sibling, meta, b); ok {
			return false
		}
		b.Thread = id
		_, ok = parentBoundary(path, id, meta, b)
		return !ok
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}
