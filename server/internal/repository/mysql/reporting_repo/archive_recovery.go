package reporting_repo

import (
	"context"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
)

// PublishedSessionFacts 只读取现有发布代的对账字段。
func (r *Reporting) PublishedSessionFacts(ctx context.Context, sessionKey string) (rows []reporting_do.Usage, err error) {
	err = PublishedUsage(r.engine.DB(ctx)).Where("u.session_key = ?", sessionKey).
		Select("u.contribution_id,u.observed_at_ms,u.total_tokens").Find(&rows).Error
	return
}
