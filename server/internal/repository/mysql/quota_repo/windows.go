package quota_repo

import (
	"context"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	access_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/access_do"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (r *Quota) Windows(ctx context.Context, q quota_dto.Query) (out []quota_dto.WindowScope, err error) {
	db := r.quotaWindowsQuery(ctx, q).Model(&reporting_do.QuotaObservation{})
	// 已绑定窗口跨设备合并；未绑定窗口用长度保留作用域的尾空格。
	err = db.Select(`provider,account_key,CASE WHEN account_key IS NULL THEN client_id ELSE '' END AS client_id,
CASE WHEN account_key IS NULL THEN local_scope ELSE '' END AS local_scope,
CASE WHEN account_key IS NULL THEN LENGTH(local_scope) ELSE 0 END AS scope_length,limit_id,window_kind,window_minutes`).Distinct().Limit(4097).Scan(&out).Error
	if len(out) > 4096 {
		return nil, utils.ErrRequestBudget
	}
	return
}

func (r *Quota) windowQuery(ctx context.Context, q quota_dto.Query, w quota_dto.WindowScope) *gorm.DB {
	db := r.quotaWindowsQuery(ctx, q).Model(&reporting_do.QuotaObservation{}).Where("provider = ? AND limit_id = ? AND window_kind = ?", w.Provider, w.LimitID, w.WindowKind)
	if w.AccountKey != nil {
		db = db.Where("account_key = ?", *w.AccountKey)
	} else {
		db = reporting_repo.WithLocalScope(db.Where("account_key IS NULL AND client_id = ?", w.ClientID), w.LocalScope)
	}
	if w.WindowMinutes != nil {
		db = db.Where("window_minutes = ?", *w.WindowMinutes)
	} else {
		db = db.Where("window_minutes IS NULL")
	}
	return db
}

// Headers 读取每种 reset/source 的实际首末与非零证据，供共享仲裁规则选择周期。
func (r *Quota) Headers(ctx context.Context, q quota_dto.Query, w quota_dto.WindowScope, nowMS, clockSkewMS int64) (out []reporting_do.QuotaObservation, err error) {
	return r.headersFrom(ctx, r.windowQuery(ctx, q, w), "", nowMS, clockSkewMS)
}

// BatchHeaders 单条查询读取当前筛选范围下全部窗口的首末与非零证据，消除按窗口循环的 N+1 分析 SQL。
func (r *Quota) BatchHeaders(ctx context.Context, q quota_dto.Query, nowMS, clockSkewMS int64) (out []reporting_do.QuotaObservation, err error) {
	base := r.quotaWindowsQuery(ctx, q).Model(&reporting_do.QuotaObservation{})
	return r.headersFrom(ctx, base, "provider,account_key,limit_id,window_kind,window_minutes,", nowMS, clockSkewMS)
}

func (r *Quota) headersFrom(ctx context.Context, scopeQuery *gorm.DB, windowPrefix string, nowMS, clockSkewMS int64) (out []reporting_do.QuotaObservation, err error) {
	// 不让未来时间或无效 reset 排挤最后有效值；零值与正用量的首末保留锚点转变。
	partition := windowPrefix + "client_id,local_scope,LENGTH(local_scope),source,history_origin,validity,resets_at_ms,CASE WHEN used_percent > 0 THEN 1 ELSE 0 END,CASE WHEN observed_at_ms <= ? AND resets_at_ms > observed_at_ms AND resets_at_ms-observed_at_ms <= window_minutes*60000+? THEN 1 ELSE 0 END"
	window := fmt.Sprintf("PARTITION BY %s ORDER BY observed_at_ms,id ROWS BETWEEN UNBOUNDED PRECEDING AND UNBOUNDED FOLLOWING", partition)
	// AGY 周窗需要取得原周期的首条和末两条正用量，单设备摘要也能确认跳变恢复。
	selectSQL := fmt.Sprintf("id,source,window_minutes,used_percent,ROW_NUMBER() OVER (%s) AS first_rank,COUNT(*) OVER (%s) AS group_count", window, window)
	base := scopeQuery.Select(selectSQL, nowMS+clockSkewMS, clockSkewMS, nowMS+clockSkewMS, clockSkewMS)
	endpoints := r.engine.DB(ctx).Table("(?) AS headers", base).Select("id").Where("first_rank=1 OR first_rank=group_count OR (source='agy_ls_rpc' AND window_minutes=10080 AND used_percent>0 AND first_rank=group_count-1)").Limit(100001)
	// SeekDB 高估端点数量会选择全扫，用端点驱动主键回读；SQLite 忽略优化器提示。
	err = r.engine.DB(ctx).Table("(?) AS endpoints", endpoints).
		Select("/*+ LEADING(endpoints observation) USE_NL(observation) */ observation.*").
		Joins("JOIN pulse_quota_observations AS observation ON observation.id=endpoints.id").
		Order("observation.observed_at_ms,observation.id").Limit(100001).Find(&out).Error
	if len(out) > 100000 {
		return nil, utils.ErrRequestBudget
	}
	return
}

func (r *Quota) WindowObservations(ctx context.Context, q quota_dto.Query, w quota_dto.WindowScope, resets []int64) (out []reporting_do.QuotaObservation, err error) {
	db := r.windowQuery(ctx, q, w)
	if len(resets) > 0 {
		recent := r.windowQuery(ctx, q, w).Select("id").Order("observed_at_ms DESC,id DESC").Limit(100)
		recent = r.engine.DB(ctx).Table("(?) AS recent", recent).Select("id")
		db = db.Where("resets_at_ms IN ? OR id IN (?)", resets, recent)
		db = db.Limit(quota_dto.MaximumObservations + 1)
	} else {
		db = db.Order("observed_at_ms DESC,id DESC").Limit(100)
	}
	err = db.Order("observed_at_ms,id").Find(&out).Error
	if len(out) > quota_dto.MaximumObservations {
		return nil, utils.ErrRequestBudget
	}
	return
}

func (r *Quota) AllWindowObservations(ctx context.Context, w quota_dto.WindowScope) (out []reporting_do.QuotaObservation, err error) {
	err = r.windowQuery(ctx, quota_dto.Query{RawHistory: true}, w).Order("observed_at_ms,id").Find(&out).Error
	return
}

func (r *Quota) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return r.engine.Transaction(ctx, fn)
}

func (r *Quota) Retire(ctx context.Context, rows []reporting_do.RetiredObservation) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	var clients []string
	if err := r.engine.DB(ctx).Model(&reporting_do.QuotaObservation{}).Where("id IN ?", ids).Distinct().Pluck("client_id", &clients).Error; err != nil {
		return err
	}
	var locked []access_do.Client
	if err := r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", clients).Order("id").Find(&locked).Error; err != nil {
		return err
	}
	if err := r.engine.DB(ctx).CreateInBatches(rows, 250).Error; err != nil {
		return err
	}
	return r.engine.DB(ctx).Where("id IN ?", ids).Delete(&reporting_do.QuotaObservation{}).Error
}
