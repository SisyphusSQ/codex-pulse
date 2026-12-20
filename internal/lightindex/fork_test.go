package lightindex

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func forkUsage(n int64) *rawUsage {
	return &rawUsage{Total: new(n), Input: new(n), CachedInput: new(n / 2), Output: new(int64), Reasoning: new(int64)}
}
func forkToken(total, last int64) string {
	info, _ := json.Marshal(map[string]any{"total_token_usage": forkUsage(total), "last_token_usage": forkUsage(last)})
	return fmt.Sprintf("{\"timestamp\":\"2026-12-01T00:00:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":%s}}\n", info)
}
func forkHeader(m pageMeta) string {
	m.Session = m.ID
	raw, _ := json.Marshal(m)
	return fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":%s}\n", raw)
}

func TestForkBalanceConservesEveryOwnedRequest(t *testing.T) {
	property := func(a, b uint32) bool {
		inherited, own := 2*int64(a)+2, 2*int64(b)+2
		base, _ := forkUsage(inherited).key()
		current, last := forkUsage(inherited+own), forkUsage(own)
		before, ok := forkBaseline(base, current, last)
		if !ok {
			return false
		}
		after, _ := tokenCounterSnapshotFromPointers(current.Input, current.CachedInput, current.Output, current.Reasoning)
		delta := applySessionCounterDelta(&ScanState{LastRaw: before}, after)
		*last.CachedInput++
		_, bad := forkBaseline(base, current, last)
		return delta.Input == own && delta.CachedInput == own/2 && !bad
	}
	if err := quick.Check(property, nil); err != nil {
		t.Fatal(err)
	}
}

func TestForkAcrossPhysicalThreadAndChildPage(t *testing.T) {
	const root = "10000000-0000-0000-0000-000000000001"
	const suffix = "20000000-0000-0000-0000-000000000002"
	const child = "30000000-0000-0000-0000-000000000003"
	home, err := logsource.NewHomeProbe().ProbeIdentity(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home.Path, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(name, data string) string {
		t.Helper()
		p := filepath.Join(dir, "rollout-2026-11-30T05-00-00-"+name+".jsonl")
		raw := []byte(data)
		if name == root+"_"+suffix {
			z, e := zstd.NewWriter(nil)
			if e != nil {
				t.Fatal(e)
			}
			raw = z.EncodeAll(raw, nil)
			z.Close()
			p += ".zst"
		}
		if e := os.WriteFile(p, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return p
	}
	parent := forkHeader(pageMeta{ID: root, Base: &historyBase{Thread: root, Ordinal: 10, Bytes: 512}}) + forkToken(200, 20)
	put(root+"_"+suffix, parent+forkToken(900, 700))
	first := pageMeta{ID: child, Fork: root, ForkOrdinal: 12, Base: &historyBase{Thread: suffix, Ordinal: 12, Bytes: int64(len(parent))}}
	prefix := forkHeader(first) + forkToken(220, 20)
	put(child, prefix+forkToken(800, 580))
	head := first
	head.Base = &historyBase{Thread: child, Ordinal: 14, Bytes: int64(len(prefix))}
	path := put(child+"_40000000-0000-0000-0000-000000000004", forkHeader(head)+forkToken(250, 30)+forkToken(260, 10))
	preview := func() (PagePreview, error) {
		return PreviewRolloutPages(t.Context(), home.Path, path, child, time.Unix(0, 0), time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	}
	if err := os.WriteFile(filepath.Join(dir, "unrelated.jsonl.zst"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	p, e := preview()
	if e != nil || p.Known != 60 || p.LegacyLeaf != 260 || fmt.Sprint(p.TokensByPage) != "[20 40]" {
		t.Fatalf("preview %+v %v", p, e)
	}
	_, repo, index := openLightRuntimeRepository(t)
	cfg := RuntimeConfig{Repository: index, Metadata: metadataProviderFunc(func(_ context.Context, _ string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{SessionID: child, Origin: "supplement", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200}}}, nil
	})}
	var ids []string
	var generation int64
	for pass := 0; pass < 2; pass++ {
		if pass == 1 {
			put(root+"_"+suffix, parent+forkToken(920, 720)+forkToken(990, 70))
		}
		rt, e := NewRuntime(cfg)
		if e != nil {
			t.Fatal(e)
		}
		job, e := rt.Start(t.Context(), storelight.LightHomeIdentity{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode})
		if e != nil {
			t.Fatal(e)
		}
		if e := job.Wait(t.Context()); e != nil {
			t.Fatal(e)
		}
		page, e := repo.ReportingPage(t.Context(), "codex", store.ReportingSource{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode, HomeID: "test"}, "")
		if e != nil || len(page.Sessions) != 1 {
			t.Fatal(e)
		}
		rows, err := index.ListLightSessions(t.Context())
		if err != nil || len(rows) != 1 {
			t.Fatal(err)
		}
		if pass == 1 && rows[0].ActiveGeneration != generation {
			t.Fatal("parent append rebuilt fork")
		}
		generation = rows[0].ActiveGeneration
		s := page.Sessions[0]
		s.Revision = 1
		if e := reportingv1.ValidateSnapshot(s); e != nil || !s.Complete || s.SessionRole != "fork" || len(s.Contributions) != 3 {
			t.Fatalf("export %v %+v", e, s)
		}
		for j, c := range s.Contributions {
			if pass == 0 {
				ids = append(ids, c.ID)
			}
			if c.ID != ids[j] || *c.TotalTokens != []int64{20, 30, 10}[j] || (j < 2 && c.CodexOwnership == nil) {
				t.Fatalf("unstable charge %+v", c)
			}
		}
	}
	put(root+"_"+suffix, strings.Replace(parent, "200", "202", 1))
	if _, e := preview(); !errors.Is(e, errPageHistory) {
		t.Fatalf("inconsistent parent accepted %v", e)
	}
	prev := forkHeader(pageMeta{ID: root}) + forkToken(200, 20)
	put(root, prev)
	noTokens := forkHeader(pageMeta{ID: root, Base: &historyBase{Thread: root, Ordinal: 2, Bytes: int64(len(prev))}})
	put(root+"_"+suffix, noTokens+forkToken(900, 700))
	first.ForkOrdinal = 3
	first.Base = &historyBase{Thread: suffix, Ordinal: 3, Bytes: int64(len(noTokens))}
	path = put(child, forkHeader(first)+forkToken(220, 20))
	if p, e := preview(); e != nil || p.Known != 20 {
		t.Fatalf("missing earlier counter %+v %v", p, e)
	}
	put(root, strings.Replace(prev, "200", "202", 1))
	if _, e := preview(); !errors.Is(e, errPageHistory) {
		t.Fatalf("inconsistent parent accepted %v", e)
	}
}

func TestArchivedForkRequiresTerminalEvidence(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(home, "sessions"), 0700)
	db, e := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec("CREATE TABLE threads(id TEXT,tokens_used INTEGER,archived INTEGER,created_at INTEGER,updated_at INTEGER);INSERT INTO threads VALUES('parent',200,1,1,2),('child',220,0,3,4)"); e != nil {
		t.Fatal(e)
	}
	head := pageMeta{ID: "child", Fork: "parent", ForkOrdinal: 2, Base: &historyBase{Thread: "parent", Ordinal: 2, Bytes: 200}}
	path := filepath.Join(home, "sessions", "child.jsonl")
	if e = os.WriteFile(path, []byte(forkHeader(head)+forkToken(220, 20)), 0600); e != nil {
		t.Fatal(e)
	}
	preview := func() (PagePreview, error) {
		return PreviewRolloutPages(t.Context(), home, path, "child", time.Unix(0, 0), time.Unix(2000000000, 0))
	}
	if p, e := preview(); e != nil || p.Known != 20 {
		t.Fatalf("missing first request %+v %v", p, e)
	}
	if _, e = db.Exec("UPDATE threads SET tokens_used=210 WHERE id='parent'"); e != nil {
		t.Fatal(e)
	}
	if _, e := preview(); !errors.Is(e, errPageHistory) {
		t.Fatalf("unverified cut accepted %v", e)
	}
}

func TestForkRequestEvidenceAndAuxiliaryIsolation(t *testing.T) {
	home, e := logsource.NewHomeProbe().ProbeIdentity(t.Context(), t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(home.Path, "sessions")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var list appserver.ThreadList
	put := func(id, data, origin string) {
		p := filepath.Join(dir, id+".jsonl")
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			list.Threads = append(list.Threads, appserver.ThreadMetadata{SessionID: id, RolloutPath: &p, CreatedAtMS: 100, UpdatedAtMS: 200, Origin: origin})
		}
	}
	event := func(a, b int64) string {
		usage := func(m int64) *rawUsage {
			return &rawUsage{Total: new(m * 13), Input: new(m * 10), CachedInput: new(m * 7), Output: new(m * 3), Reasoning: new(m * 2)}
		}
		info, _ := json.Marshal(map[string]any{"total_token_usage": usage(a), "last_token_usage": usage(b)})
		return fmt.Sprintf("{\"timestamp\":\"%s\",\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":%s}}\n", time.Unix(100+a, 0).UTC().Format(time.RFC3339), info)
	}
	parent := forkHeader(pageMeta{ID: "parent"}) + event(10, 1)
	put("parent", parent, "")
	expected := map[string]int64{}
	for id, first := range map[string]int64{"copied": 10, "reset": 1, "increment": 11} {
		header := forkHeader(pageMeta{ID: id, Fork: "parent", ForkOrdinal: 2, Base: &historyBase{Thread: "parent", Ordinal: 2, Bytes: int64(len(parent))}})
		put(id, header+event(first, 1)+event(first+2, 2), "supplement")
		expected[id] = 39
	}
	expected["copied"] = 26
	for id, source := range map[string]string{"guard": `{"subagent":{"other":"guardian"}}`, "review": `{"subagent":"review"}`, "wrong": `{"subagent":"other"}`, "inherited": `{"subagent":"review"}`} {
		first := int64(1)
		if id == "inherited" {
			first = 11
		}
		put(id, forkHeader(pageMeta{ID: id, Source: json.RawMessage(source)})+event(first, 1), "subagent")
		if id == "guard" || id == "review" {
			expected[id] = 13
		}
	}
	_, repo, index := openLightRuntimeRepository(t)
	rt, e := NewRuntime(RuntimeConfig{Repository: index, Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) { return list, nil })})
	if e != nil {
		t.Fatal(e)
	}
	job, e := rt.Start(t.Context(), storelight.LightHomeIdentity{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode})
	if e != nil {
		t.Fatal(e)
	}
	if e = job.Wait(t.Context()); e != nil {
		t.Fatal(e)
	}
	page, e := repo.ReportingPage(t.Context(), "codex", store.ReportingSource{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode, HomeID: "test"}, "")
	if e != nil || len(page.Sessions) != len(list.Threads) {
		t.Fatal(e, len(page.Sessions))
	}
	for _, s := range page.Sessions {
		s.Revision = 1
		n, ok := expected[s.SessionID]
		var total int64
		for _, c := range s.Contributions {
			total += *c.TotalTokens
		}
		if err := reportingv1.ValidateSnapshot(s); err != nil || total != n || s.Complete != ok {
			t.Errorf("%s: valid=%v complete=%t wanted=%t total=%d want=%d", s.SessionID, err, s.Complete, ok, total, n)
		}
		if s.SessionID == "copied" || s.SessionID == "increment" {
			if len(s.Contributions) != 2 || s.Contributions[0].CodexOwnership == nil || !s.Contributions[0].CodexOwnership.Inclusive {
				t.Error("missing inclusive proof", s.SessionID)
			}
		}
	}

	// The parent is a regular file. Appending a later request cannot
	// invalidate the proof of any child or require directory discovery.
	f, e := os.OpenFile(filepath.Join(dir, "parent.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.WriteString(event(20, 10)); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	job, e = rt.Start(t.Context(), storelight.LightHomeIdentity{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode})
	if e != nil {
		t.Fatal(e)
	}
	if e = job.Wait(t.Context()); e != nil {
		t.Fatal(e)
	}
	if rt.pagePaths.byRoot != nil {
		t.Fatal("verified parent append enumerated rollout directories")
	}
}

func TestLegacyPhysicalThreadChangesAcrossHistory(t *testing.T) {
	const root = "10000000-0000-0000-0000-000000000001"
	const early = "20000000-0000-0000-0000-000000000002"
	const middle = "30000000-0000-0000-0000-000000000003"
	const leaf = "40000000-0000-0000-0000-000000000004"
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "sessions")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(id string, base *historyBase, usage string) string {
		path := filepath.Join(dir, "rollout-2026-12-12T01-02-03-"+id+".jsonl")
		raw, _ := json.Marshal(pageMeta{ID: id, Session: root, Base: base})
		body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":%s}\n", raw) + usage
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return body
	}
	first := put(early, nil, forkToken(120, 120))
	second := put(middle, &historyBase{Thread: early, Ordinal: 2, Bytes: int64(len(first))}, "")
	for _, fork := range []bool{false, true} {
		id := root
		h := pageMeta{ID: root, Base: &historyBase{Thread: middle, Ordinal: 1, Bytes: int64(len(second))}}
		want := int64(140)
		if fork {
			id = leaf
			h.ID = leaf
			h.Fork = root
			h.ForkOrdinal = 1
			want = 20
		}
		path := filepath.Join(dir, "rollout-2026-12-12T01-02-03-"+id+".jsonl")
		if err = os.WriteFile(path, []byte(forkHeader(h)+forkToken(140, 20)), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := PreviewRolloutPages(t.Context(), home, path, id, time.Unix(0, 0), time.Unix(2000000000, 0))
		if err != nil || got.Known != want {
			t.Errorf("fork=%v total=%d want=%d err=%v", fork, got.Known, want, err)
		}
	}
}
