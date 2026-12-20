package store

import (
	"fmt"
	"strings"

	"gorm.io/gorm"

	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

var originObjects = []storeschema.Object{{ObjectType: "trigger", Name: "codex_export_origin_update", Statement: `CREATE TRIGGER codex_export_origin_update AFTER UPDATE OF origin ON light_sessions
 WHEN OLD.origin IS NOT NEW.origin BEGIN
 INSERT INTO codex_export_changes(session_id) VALUES(NEW.session_id)
 ON CONFLICT(session_id) DO UPDATE SET revision=excluded.revision;
 END`}}

// 每个会话只保留最后一次变动。序号与事实同事务提交，回滚不会留下标记。
// 空键表示全局定价变化。Codex 不从会话缺失推断删除，不需要保存删除历史。
var incrementalExportObjects = func() []storeschema.Object {
	objects := []storeschema.Object{
		{ObjectType: "index", Name: "idx_quota_observations_capacity", Statement: `CREATE INDEX idx_quota_observations_capacity ON quota_observations(account_scope, first_observed_at_ms, observation_id) WHERE source='app_server'`},
		{ObjectType: "index", Name: "idx_agy_usage_session_time", Statement: `CREATE INDEX idx_agy_usage_session_time ON agy_usage_events(external_session_id, occurred_at_ms, event_id)`},
		{ObjectType: "table", Name: "codex_export_changes", Statement: `CREATE TABLE codex_export_changes (
   revision INTEGER PRIMARY KEY AUTOINCREMENT, session_id TEXT NOT NULL UNIQUE
  ) STRICT`},
		{ObjectType: "index", Name: "idx_quota_observations_request", Statement: `CREATE INDEX idx_quota_observations_request ON quota_observations(request_id, source_offset DESC, observation_id DESC) WHERE request_id IS NOT NULL`},
	}
	for _, table := range []string{"light_sessions", "light_token_scans", "light_token_timed", "light_turn_events", "pricing_versions", "model_prices"} {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			name := "codex_export_" + table + "_" + strings.ToLower(op)
			when := ""
			key := "NEW.session_id"
			if op == "DELETE" {
				key = "OLD.session_id"
			}
			global := table == "model_prices" || table == "pricing_versions"
			if global {
				key = "''"
			}
			// 重建中的新代和级联清理的旧代不参与导出，切换活动代时由会话本身标记。
			if !global && table != "light_sessions" {
				active := func(ref string) string {
					return fmt.Sprintf("EXISTS (SELECT 1 FROM light_sessions WHERE session_id=%s.session_id AND active_token_generation=%s.generation)", ref, ref)
				}
				when = " WHEN " + active("NEW")
				if op == "DELETE" {
					when = " WHEN " + active("OLD")
				}
				if op == "UPDATE" {
					when += " OR " + active("OLD")
				}
			}
			if op == "UPDATE" && table == "light_sessions" {
				when = ` WHEN OLD.session_id IS NOT NEW.session_id OR OLD.parent_session_id IS NOT NEW.parent_session_id
     OR OLD.thread_name IS NOT NEW.thread_name OR OLD.cwd IS NOT NEW.cwd OR OLD.created_at_ms IS NOT NEW.created_at_ms
     OR OLD.active_token_generation IS NOT NEW.active_token_generation OR OLD.scan_state IS NOT NEW.scan_state
     OR OLD.recency_at_ms IS NOT NEW.recency_at_ms`
			}
			sql := `INSERT INTO codex_export_changes(session_id) VALUES(` + key + `)
    ON CONFLICT(session_id) DO UPDATE SET revision=excluded.revision;`
			if op == "UPDATE" && !global {
				sql += ` INSERT INTO codex_export_changes(session_id) SELECT OLD.session_id WHERE OLD.session_id IS NOT NEW.session_id
      ON CONFLICT(session_id) DO UPDATE SET revision=excluded.revision;`
			}
			if op == "DELETE" && table == "light_sessions" {
				sql = `DELETE FROM codex_export_changes WHERE session_id=OLD.session_id;`
			}
			objects = append(objects, storeschema.Object{ObjectType: "trigger", Name: name, Statement: fmt.Sprintf(
				"CREATE TRIGGER %s AFTER %s ON %s%s BEGIN %s END", name, op, table, when, sql)})
		}
	}
	return objects
}()

// 水位和第一页在同一个读快照内取得。分页期间落在游标之前的变动留给下一轮。
func codexExportQuery(db, query *gorm.DB, since int64, page *ReportingPage) (*gorm.DB, error) {
	var prices int64
	err := db.Raw(`SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='codex_export_changes'),0)+1,
 COALESCE((SELECT revision FROM codex_export_changes WHERE session_id=''),0)`).Row().Scan(&page.CodexNextRevision, &prices)
	if err != nil {
		return nil, err
	}
	if since > prices && since <= page.CodexNextRevision {
		query = query.Where("session_id IN (SELECT session_id FROM codex_export_changes WHERE revision >= ?)", since)
	}
	return query, nil
}
