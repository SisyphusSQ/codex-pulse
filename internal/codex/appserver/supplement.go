package appserver

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

// thread/list can omit Exec, agent-created threads without a user message and
// normal forks. Read only structured metadata in the spawn-index transaction.
// Never infer consumption from tokens_used or copy a title from user content.
func supplementThreads(ctx context.Context, tx *sql.Tx, home string, out *ThreadList, indexes map[string]int) error {
	if !platformfs.HasColumns(ctx, tx, "threads", "source", "tokens_used") {
		return nil
	}
	agent := "0"
	if platformfs.HasColumns(ctx, tx, "threads", "thread_source") {
		agent = "COALESCE(thread_source='agent_created_thread',0)"
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,rollout_path,COALESCE(cwd,''),created_at,updated_at,source,`+agent+`
 FROM threads WHERE source IN ('exec','cli','vscode','unknown','{"subagent":{"other":"guardian"}}','{"subagent":"review"}') AND (tokens_used>0 OR source='exec' OR `+agent+`) ORDER BY id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var t threadRecord
		var source string
		var created bool
		if err := rows.Scan(&t.ID, &t.Path, &t.CWD, &t.CreatedAt, &t.UpdatedAt, &source, &created); err != nil {
			return err
		}
		origin := ""
		if source == "exec" {
			origin = "exec"
		} else if strings.HasPrefix(source, "{") {
			origin = "subagent"
		} else if created {
			origin = "agent"
		}
		index, seen := indexes[t.ID]
		if seen {
			if out.Threads[index].ParentID == "" {
				out.Threads[index].Origin = origin
			}
			continue
		}
		if t.Path == nil {
			continue
		}
		item, diagnostics, ok := normalizeThread(t, home, len(out.Threads))
		out.Diagnostics = append(out.Diagnostics, diagnostics...)
		if !ok || item.RolloutPath == nil {
			continue
		}
		rel, err := filepath.Rel(home, *item.RolloutPath)
		if err != nil || (!strings.HasPrefix(filepath.ToSlash(rel), "sessions/") && !strings.HasPrefix(filepath.ToSlash(rel), "archived_sessions/")) {
			out.Diagnostics = append(out.Diagnostics, MetadataDiagnostic{Code: "supplement_path_invalid", ThreadOrdinal: len(out.Threads)})
			continue
		}
		if origin == "" {
			origin = "supplement"
		}
		item.Origin = origin
		item.RecencyAtMS = new(item.UpdatedAtMS)
		indexes[item.SessionID] = len(out.Threads)
		out.Threads = append(out.Threads, item)
	}
	return rows.Err()
}
