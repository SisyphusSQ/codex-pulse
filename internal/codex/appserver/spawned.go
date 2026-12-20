package appserver

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
)

// The state database provides all direct edges in one read transaction, including
// children without a user message (which ordinary thread/list filters out).
func listSpawned(ctx context.Context, home string, result *ThreadList, indexes map[string]int) (bool, error) {
	path := filepath.Join(home, "state_5.sqlite")
	db, tx, err := platformfs.OpenReadOnlySQLite(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("open Codex spawn index: %w", err)
	}
	defer db.Close()
	defer tx.Rollback()
	if !platformfs.HasColumns(ctx, tx, "threads", "id", "rollout_path", "cwd", "created_at", "updated_at") {
		return false, nil
	}
	if !platformfs.HasColumns(ctx, tx, "thread_spawn_edges", "child_thread_id", "parent_thread_id") {
		return false, supplementThreads(ctx, tx, home, result, indexes)
	}
	born := "t.created_at * 1000"
	if platformfs.HasColumns(ctx, tx, "threads", "created_at_ms") {
		born = "COALESCE(t.created_at_ms, t.created_at * 1000)"
	}
	rows, err := tx.QueryContext(ctx, `SELECT e.parent_thread_id, COALESCE(t.id, ''), t.rollout_path, COALESCE(t.cwd, ''), COALESCE(t.created_at, 0), COALESCE(t.updated_at, 0), COALESCE(`+born+`, 0)
		FROM thread_spawn_edges e LEFT JOIN threads t ON t.id = e.child_thread_id ORDER BY t.id`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var t threadRecord
		var parent string
		var createdMS int64
		if err := rows.Scan(&parent, &t.ID, &t.Path, &t.CWD, &t.CreatedAt, &t.UpdatedAt, &createdMS); err != nil {
			return false, err
		}
		if t.ID == "" {
			result.Diagnostics = append(result.Diagnostics, MetadataDiagnostic{Code: "spawn_child_missing", ThreadOrdinal: -1})
			continue
		}
		if parent == "" || parent == t.ID {
			return false, errors.New("invalid Codex spawn edge")
		}
		if index, ok := indexes[t.ID]; ok {
			result.Threads[index].CreatedAtMS = createdMS
			result.Threads[index].ParentID = parent
			continue
		}
		t.ParentID = parent
		addThread(home, t, result, indexes)
		if index, ok := indexes[t.ID]; ok {
			result.Threads[index].CreatedAtMS = createdMS
		}
	}
	if err := rows.Err(); err != nil {
		return false, err
	}
	return true, supplementThreads(ctx, tx, home, result, indexes)
}
