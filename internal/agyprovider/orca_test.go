package agyprovider

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestOrcaHistoryReplicasAndWAL(t *testing.T) {
	t.Parallel()
	const (
		standardID = "11111111-1111-4111-8111-111111111111"
		orcaID     = "22222222-2222-4222-8222-222222222222"
	)
	ctx := t.Context()
	repo := openPulseRepo(t)
	home := t.TempDir()
	cfg := Config{
		BaseRoot:     filepath.Join(home, ".gemini"),
		OrcaUserHome: home,
		Now:          func() time.Time { return time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC) },
	}
	orcaRoot := func(n int) string {
		return filepath.Join(home, "Library", "Application Support", "orca", "agy-sessions", fmt.Sprintf("deadbeef%024x", n))
	}
	// Carbon 在 12 月 1 日切换价目，补采应按事件时间计价。
	history := []struct {
		start time.Time
		cost  int64
	}{
		{time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), 3050},
		{time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), 6100},
	}
	appendStep := func(db *sql.DB, cid string, step int) {
		t.Helper()
		at := history[step-1].start
		meta := pbStepMeta(at, at.Add(time.Second), time.Time{}, pbModelUsage(1429, 1000, 100, 500, 25), uint64(step), cid)
		if _, err := db.Exec("INSERT INTO steps VALUES (?, ?)", step, meta); err != nil {
			t.Fatal(err)
		}
	}
	var lineages int
	create := func(root, cid string) *sql.DB {
		t.Helper()
		db := openTestDB(t, filepath.Join(root, "conversations", cid+".db"))
		t.Cleanup(func() { _ = db.Close() })
		if _, err := db.Exec("CREATE TABLE steps (idx INTEGER PRIMARY KEY, metadata BLOB)"); err != nil {
			t.Fatal(err)
		}
		appendStep(db, cid, 1)
		lineages++
		return db
	}

	collector, err := NewCollector(repo, cfg)
	if err != nil {
		t.Fatal(err)
	}
	// 即使两条会话的计数和时间完全相同，也只能按内层会话 ID 去重。
	want := map[string]int{standardID: 1}
	firstIDs := make(map[string]string)
	check := func() {
		t.Helper()
		if err := collector.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		local, err := repo.AGYSnapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(local.Lineage) != lineages || len(local.UsageEvents) != 1+want[orcaID] {
			t.Fatalf("got %d lineage rows and %d events, want %d and %d", len(local.Lineage), len(local.UsageEvents), lineages, 1+want[orcaID])
		}
		page, err := repo.ReportingPage(ctx, "agy", store.ReportingSource{Partition: "local", HomeID: "home-agy"}, "")
		if err != nil || len(page.Sessions) != len(want) {
			t.Fatalf("got %d sessions, want %d, err=%v", len(page.Sessions), len(want), err)
		}
		for _, session := range page.Sessions {
			cid := session.SessionID
			if want[cid] == 0 || len(session.Contributions) != want[cid] {
				t.Fatalf("session %q has %d contributions, want %d", cid, len(session.Contributions), want[cid])
			}
			session.Revision = 1
			if err := reportingv1.ValidateSnapshot(session); err != nil {
				t.Fatalf("invalid export for %s: %v", cid, err)
			}
			if old := firstIDs[cid]; old != "" && old != session.Contributions[0].ID {
				t.Fatalf("historical contribution ID changed for %s", cid)
			}
			firstIDs[cid] = session.Contributions[0].ID
			for i, c := range session.Contributions {
				if c.ObservedAtMS == nil || *c.ObservedAtMS != history[i].start.Add(time.Second).UnixMilli() ||
					c.InputTokens == nil || *c.InputTokens != 1500 || c.CachedTokens == nil || *c.CachedTokens != 500 ||
					c.OutputTokens == nil || *c.OutputTokens != 100 || c.TotalTokens == nil || *c.TotalTokens != 1600 ||
					c.CostMicroUSD == nil || *c.CostMicroUSD != history[i].cost {
					t.Fatalf("incorrect historical usage for %s step %d: %+v", cid, i+1, c)
				}
			}
		}
		raw, err := json.Marshal([]any{local, page})
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{home, "agy-sessions", "deadbeef00000000", "SECRET_TOOL_SUMMARY"} {
			if strings.Contains(string(raw), private) {
				t.Fatalf("private source metadata leaked: %q", private)
			}
		}
	}

	create(filepath.Join(cfg.BaseRoot, "antigravity"), standardID)
	check()
	active := create(orcaRoot(9), orcaID)
	want[orcaID] = 1
	check()
	// 在任意数量的 Orca 根下放入相同副本，只增加来源，不改变用量。
	for copies := 1; copies <= 3; copies++ {
		root := orcaRoot(copies)
		create(root, standardID)
		create(root, orcaID)
		check()
	}
	// 只有排序在最后的副本新增了一条尚未合入主库的 WAL 记录。
	appendStep(active, orcaID, 2)
	want[orcaID] = 2
	check()
	if performed, err := collector.RefreshIfDue(ctx); err != nil || performed {
		t.Fatalf("unchanged scan performed=%v err=%v", performed, err)
	}
	collector, err = NewCollector(repo, cfg)
	if err != nil {
		t.Fatal(err)
	}
	check()
	// 完整副本不可访问或被移走时，不能以其余可读的短副本缩减历史。
	checkDegraded := func() {
		t.Helper()
		if err := collector.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		page, err := repo.ReportingPage(ctx, "agy", store.ReportingSource{Partition: "local", HomeID: "home-agy"}, "")
		if err != nil || page.Authority || len(page.Sessions) != 2 {
			t.Fatalf("unreadable directory: authority=%t sessions=%d err=%v", page.Authority, len(page.Sessions), err)
		}
		for _, s := range page.Sessions {
			if len(s.Contributions) != want[s.SessionID] || (s.SessionID == orcaID && s.Complete) {
				t.Fatalf("unexpected degraded session %s: complete=%t, events=%d", s.SessionID, s.Complete, len(s.Contributions))
			}
		}
	}
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		dir := filepath.Join(orcaRoot(9), "conversations")
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		checkDegraded()
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		check()
	}
	if err := active.Close(); err != nil {
		t.Fatal(err)
	}
	moved := filepath.Join(home, "offline")
	if err := os.Rename(orcaRoot(9), moved); err != nil {
		t.Fatal(err)
	}
	checkDegraded()
	if err := os.Rename(moved, orcaRoot(9)); err != nil {
		t.Fatal(err)
	}
	check()
	// 原来的所有来源都在且内容一致时，允许可信的历史修正。
	db := openTestDB(t, filepath.Join(orcaRoot(9), "conversations", orcaID+".db"))
	defer db.Close()
	if _, err := db.Exec("DELETE FROM steps WHERE idx = 2"); err != nil {
		t.Fatal(err)
	}
	want[orcaID] = 1
	check()
}

func TestOrcaTranscriptReplicasStayInsideSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Orca discovery is disabled on Windows")
	}
	t.Parallel()
	home := t.TempDir()
	parent := filepath.Join(home, "Library", "Application Support", "orca", "agy-sessions")
	brain := func(name string) string {
		return filepath.Join(parent, name, "brain", "11111111-1111-4111-8111-111111111111")
	}
	write := func(dir string, n int) {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(strings.Repeat("{\"input_tokens\":10}\n", n)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(brain("a"), ".system_generated", "logs"), 1)
	write(filepath.Join(brain("b"), ".system_generated", "logs"), 2)
	for _, sub := range []string{".system_generated", "logs"} {
		outside := t.TempDir()
		link := filepath.Join(brain(sub), ".system_generated")
		if sub == "logs" {
			link = filepath.Join(link, "logs")
			write(outside, 3)
		} else {
			write(filepath.Join(outside, "logs"), 3)
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}
	w := &countingAGYWriter{}
	c, err := NewCollector(w, Config{BaseRoot: filepath.Join(home, ".gemini"), OrcaUserHome: home})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(w.last.UsageEvents) != 2 || len(w.last.Lineage) != 2 {
		t.Fatalf("want only the longer safe transcript, got %d events from %d roots", len(w.last.UsageEvents), len(w.last.Lineage))
	}
}

func TestOrcaMixedAGYModelHistory(t *testing.T) {
	const id = "22222222-2222-4222-8222-222222222222"
	ctx := t.Context()
	repo := openPulseRepo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_PULSE_AGY_HOME", "")
	t.Setenv("ANTIGRAVITY_GEMINI_DIR", filepath.Join(home, ".gemini"))
	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Library", "Application Support", "orca", "agy-sessions", strings.Repeat("a", 32))
	if runtime.GOOS != "darwin" {
		root = filepath.Join(cfg.BaseRoot, "antigravity-cli")
	}
	db := openTestDB(t, filepath.Join(root, "conversations", id+".db"))
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE steps (idx INTEGER PRIMARY KEY,metadata BLOB); CREATE TABLE gen_metadata(idx INTEGER PRIMARY KEY,data BLOB)"); err != nil {
		t.Fatal(err)
	}
	var firstID string
	for i, enum := range []uint64{1525, 1556, 1559, 1532, 1556} {
		at := time.Date(2026, 12, 20, 0, i, 0, 0, time.UTC)
		meta := pbStepMeta(at, at.Add(time.Second), time.Time{}, pbModelUsage(enum, 1000, 100, 500, 25), uint64(i+1), id)
		if _, err := db.Exec("INSERT INTO steps VALUES (?,?)", i+1, meta); err != nil {
			t.Fatal(err)
		}
		if i == 1 || i == 2 {
			data := append(pbBytesField(1, pbStringField(19, "gemini-4-helium")), pbVarintField(2, uint64(i+1))...)
			if _, err := db.Exec("INSERT INTO gen_metadata VALUES (?,?)", i+1, data); err != nil {
				t.Fatal(err)
			}
		}
		collector, err := NewCollector(repo, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err = collector.Refresh(ctx); err != nil {
			t.Fatal(err)
		}
		page, err := repo.ReportingPage(ctx, "agy", store.ReportingSource{Partition: "local", HomeID: "home-agy"}, "")
		if err != nil || len(page.Sessions) != 1 {
			t.Fatal(err, len(page.Sessions))
		}
		events := page.Sessions[0].Contributions
		if len(events) != i+1 {
			t.Fatal(len(events))
		}
		if i == 0 {
			firstID = events[0].ID
		}
		if events[0].ID != firstID {
			t.Fatal("history changed after model switch")
		}
		for j, event := range events {
			want := []string{"gemini-4-hydrogen-high", "gemini-helium-high", "gemini-helium-xhigh", "gemini-4-neon-high", "gemini-helium-high"}[j]
			if event.Model == nil || *event.Model != want || event.TotalTokens == nil || *event.TotalTokens != 1600 || event.CostMicroUSD == nil || *event.CostMicroUSD != []int64{2288, 2288, 2288, 4575, 2288}[j] {
				t.Fatalf("step %d: %+v", j, event)
			}
		}
	}
}
