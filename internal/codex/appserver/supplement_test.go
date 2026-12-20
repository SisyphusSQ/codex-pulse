package appserver

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"testing/quick"
)

func TestSupplementExecAndAgentThreadsExactlyOnce(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "archived_sessions")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE threads(id TEXT,rollout_path TEXT,cwd TEXT,created_at INTEGER,updated_at INTEGER,source TEXT,thread_source TEXT,tokens_used INTEGER);
 CREATE TABLE thread_spawn_edges(parent_thread_id TEXT,child_thread_id TEXT,status TEXT)`); err != nil {
		t.Fatal(err)
	}
	path := func(i int) string { return filepath.Join(dir, fmt.Sprintf("run-%d.jsonl", i)) }
	for i := range 10 {
		src, kind := "exec", "user"
		if i == 8 {
			src, kind = "vscode", "agent_created_thread"
		}
		if i == 9 {
			src = "vscode"
		}
		if _, err = db.Exec("INSERT INTO threads VALUES(?,?,'',1,2,?,?,10)", fmt.Sprint(i), path(i), src, kind); err != nil {
			t.Fatal(err)
		}
		if i != 9 {
			if err = os.WriteFile(path(i)+".zst", nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	property := func(mask uint8) bool {
		var list threadListResult
		for i := range 8 {
			if mask&(1<<i) != 0 {
				list.Data = append(list.Data, threadRecord{ID: fmt.Sprint(i), Path: new(path(i)), CreatedAt: 1, UpdatedAt: 2})
			}
		}
		rpc := &fakeThreadRPC{responses: []threadListResult{list, list}}
		got, e := NewThreadLister(rpc, ThreadListerOptions{DiscoverSpawned: true}).List(t.Context(), home)
		if e != nil || len(got.Threads) != 9 {
			return false
		}
		seen := map[string]bool{}
		for _, r := range got.Threads {
			want := "exec"
			if r.SessionID == "8" {
				want = "agent"
			}
			if r.SessionID == "8" && (r.RecencyAtMS == nil || *r.RecencyAtMS != 2000) {
				return false
			}
			if seen[r.SessionID] || r.Origin != want || r.RolloutPath == nil || filepath.Ext(*r.RolloutPath) != ".zst" {
				return false
			}
			seen[r.SessionID] = true
		}
		return true
	}
	if _, err = db.Exec("INSERT INTO threads VALUES('outside',?,'',1,2,'exec','user',11)", filepath.Join(home, "other.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err = quick.Check(property, &quick.Config{MaxCount: 12}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DROP TABLE thread_spawn_edges"); err != nil {
		t.Fatal(err)
	}
	if !property(0) {
		t.Fatal("legacy state DB without spawn edges")
	}
}
