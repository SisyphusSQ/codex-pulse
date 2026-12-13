package agyprovider

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// 冷启动时没有源文件缓存。摘要仍可读，坏掉的会话库不能让较短的副本
// 或空摘要覆盖已入库的用量。修复以后应按原事件身份继续增量采集。
func TestOrcaColdRefreshRetainsHistoryOnTrajectoryFailure(t *testing.T) {
	t.Parallel()
	const cid = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	for _, copies := range []int{0, 1, 3} {
		t.Run(fmt.Sprintf("copies=%d", copies), func(t *testing.T) {
			ctx := t.Context()
			home := t.TempDir()
			repo := openPulseRepo(t)
			cfg := Config{BaseRoot: filepath.Join(home, ".gemini"), OrcaUserHome: home}
			orca := filepath.Join(home, "Library", "Application Support", "orca", "agy-sessions")
			root := func(i int) string { return filepath.Join(orca, fmt.Sprintf("%032x", i)) }
			exec := func(db *sql.DB, query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			summary := openTestDB(t, filepath.Join(root(0), "conversation_summaries.db"))
			defer summary.Close()
			exec(summary, "CREATE TABLE conversation_summaries (conversation_id TEXT, step_count INTEGER)")
			exec(summary, "INSERT INTO conversation_summaries VALUES (?, 2)", cid)

			appendStep := func(db *sql.DB, idx int) {
				at := time.Date(2026, 12, 8, 12, idx, 0, 0, time.UTC)
				meta := pbStepMeta(at, at.Add(time.Second), time.Time{}, pbModelUsage(1429, 10, 1, 5, 0), uint64(idx), cid)
				exec(db, "INSERT INTO steps VALUES (?,?)", idx, meta)
			}
			create := func(i int) *sql.DB {
				db := openTestDB(t, filepath.Join(root(i), "conversations", cid+".db"))
				t.Cleanup(func() { _ = db.Close() })
				exec(db, "CREATE TABLE steps (idx INTEGER PRIMARY KEY, metadata BLOB)")
				appendStep(db, 1)
				return db
			}
			active := create(0)
			appendStep(active, 2)
			refresh := func(n int, complete bool) {
				t.Helper()
				collector, err := NewCollector(repo, cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err := collector.Refresh(ctx); err != nil {
					t.Fatal(err)
				}
				page, err := repo.ReportingPage(ctx, "agy", store.ReportingSource{HomeID: "home-agy", Partition: "local"}, "")
				if err != nil || len(page.Sessions) != 1 {
					t.Fatalf("got %d sessions, err=%v", len(page.Sessions), err)
				}
				s := page.Sessions[0]
				if len(s.Contributions) != n || s.Complete != complete || page.Authority != complete {
					t.Fatalf("got events=%d complete=%t authority=%t, want %d %t %t", len(s.Contributions), s.Complete, page.Authority, n, complete, complete)
				}
			}
			refresh(2, true)
			exec(active, "ALTER TABLE steps RENAME TO broken")
			for i := 1; i <= copies; i++ {
				create(i)
			}
			refresh(2, false)
			exec(active, "ALTER TABLE broken RENAME TO steps")
			appendStep(active, 3)
			// 仍有较短的副本时应报告血缘冲突，不能将其累加。
			refresh(3, copies == 0)
		})
	}
}
