package store

import (
	"fmt"
	"strings"

	"gorm.io/gorm"

	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

// 每个域的版本只随对应表的提交前进。覆盖合并、补录、删除和投影修复，
// 不依赖写入时钟，其他索引任务或上报进度也不会使额度历史失效。
var quotaRevisionObjects = func() []storeschema.Object {
	objects := []storeschema.Object{
		{ObjectType: "table", Name: "quota_revisions", Statement: `CREATE TABLE quota_revisions (
			domain TEXT PRIMARY KEY, revision INTEGER NOT NULL CHECK (revision > 0)
		) STRICT`},
		{ObjectType: "index", Name: "idx_quota_observations_reporting", Statement: `CREATE INDEX idx_quota_observations_reporting ON quota_observations(last_observed_at_ms, observation_id)`},
		{ObjectType: "index", Name: "idx_reset_credit_snapshots_reporting", Statement: `CREATE INDEX idx_reset_credit_snapshots_reporting ON reset_credit_snapshots(observed_at_ms, snapshot_id)`},
	}
	for _, source := range []struct{ domain, table string }{
		{"codex", "quota_observations"},
		{"paid", "codex_paid_credits"},
		{"codex", "codex_quota_history_associations"},
		{"projection", "quota_current"},
		{"projection", "quota_arbitration_evidence"},
		{"credits", "reset_credit_snapshots"},
		{"credits", "reset_credits"},
		{"credits", "source_attempts"},
		{"agy", "agy_quota_snapshots"},
		{"agy", "agy_quota_observations"},
		{"cursor", "cursor_dashboard_quota_observations"},
		{"grok", "grok_billing_quota_observations"},
		{"grok", "grok_billing_snapshots"},
	} {
		for _, op := range []string{"INSERT", "UPDATE", "DELETE"} {
			name := "quota_revision_" + source.table + "_" + strings.ToLower(op)
			when := ""
			if source.table == "source_attempts" {
				// 只有已关联的重置次数回执会影响导出。新快照自身会推进版本。
				if op == "INSERT" {
					continue
				}
				when = " WHEN EXISTS (SELECT 1 FROM reset_credit_snapshots WHERE request_id=OLD.request_id)"
			}
			objects = append(objects, storeschema.Object{ObjectType: "trigger", Name: name, Statement: fmt.Sprintf(
				`CREATE TRIGGER %s AFTER %s ON %s%s BEGIN
					INSERT INTO quota_revisions(domain,revision) VALUES('%s',1)
					ON CONFLICT(domain) DO UPDATE SET revision=revision+1;
				END`, name, op, source.table, when, source.domain)})
		}
	}
	return objects
}()

func quotaRevision(tx *gorm.DB, domain, extra string) (int64, error) {
	var version int64
	err := tx.Raw("SELECT COALESCE(SUM(revision),0) FROM quota_revisions WHERE domain IN (?,?)", domain, extra).Row().Scan(&version)
	return version, err
}

// 全部记录已知时，轻量状态检查只需探测空的部分索引。
var openCodeUnknownUsageObjects = []storeschema.Object{
	{ObjectType: "index", Name: "idx_opencode_unknown_usage", Statement: `CREATE INDEX idx_opencode_unknown_usage ON opencode_usage(source_id, occurred_at_ms) WHERE known=0`},
}
