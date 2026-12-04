package app

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/agyprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

// agyQuotaStoreAdapter 组合 store.Repository 与只读单表快路径，
// 让 AGY 的 QuotaCurrent / QuotaPace 避免加载完整 AGY 轨迹快照和循环 N+1 查观测。
type agyQuotaStoreAdapter struct {
	*store.Repository
	database *storesqlite.Store
}

var (
	_ agyprovider.QuotaStore                  = (*agyQuotaStoreAdapter)(nil)
	_ agyprovider.QuotaSourceStatusReader     = (*agyQuotaStoreAdapter)(nil)
	_ agyprovider.QuotaObservationBatchReader = (*agyQuotaStoreAdapter)(nil)
)

func newAGYQuotaStoreAdapter(repository *store.Repository, database *storesqlite.Store) *agyQuotaStoreAdapter {
	return &agyQuotaStoreAdapter{Repository: repository, database: database}
}

type agyProviderSourceRow struct {
	Provider        string  `gorm:"column:provider"`
	SourceKey       string  `gorm:"column:source_key"`
	SourceType      string  `gorm:"column:source_type"`
	State           string  `gorm:"column:state"`
	CoverageState   string  `gorm:"column:coverage_state"`
	SchemaVersion   *int64  `gorm:"column:schema_version"`
	CheckpointKind  string  `gorm:"column:checkpoint_kind"`
	CheckpointValue *string `gorm:"column:checkpoint_value"`
	RowCount        int64   `gorm:"column:row_count"`
	LastAttemptAtMS int64   `gorm:"column:last_attempt_at_ms"`
	LastSuccessAtMS *int64  `gorm:"column:last_success_at_ms"`
	FailureCode     *string `gorm:"column:failure_code"`
	UpdatedAtMS     int64   `gorm:"column:updated_at_ms"`
}

func (agyProviderSourceRow) TableName() string { return "agent_provider_sources" }

func (a *agyQuotaStoreAdapter) AGYSourceStatus(
	ctx context.Context,
	sourceKey string,
) (store.CursorSourceStatus, bool, error) {
	if a == nil || a.database == nil || ctx == nil {
		return store.CursorSourceStatus{}, false, nil
	}
	var row agyProviderSourceRow
	found := false
	err := a.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		queryErr := connection.WithContext(ctx).
			Where("provider = ? AND source_key = ?", "agy", sourceKey).
			First(&row).Error
		if errors.Is(queryErr, gorm.ErrRecordNotFound) {
			return nil
		}
		if queryErr != nil {
			return queryErr
		}
		found = true
		return nil
	})
	if err != nil || !found {
		return store.CursorSourceStatus{}, false, err
	}
	return store.CursorSourceStatus{
		Provider:        row.Provider,
		SourceKey:       row.SourceKey,
		SourceType:      row.SourceType,
		State:           row.State,
		CoverageState:   row.CoverageState,
		SchemaVersion:   row.SchemaVersion,
		CheckpointKind:  row.CheckpointKind,
		CheckpointValue: row.CheckpointValue,
		RowCount:        row.RowCount,
		LastAttemptAtMS: row.LastAttemptAtMS,
		LastSuccessAtMS: row.LastSuccessAtMS,
		FailureCode:     row.FailureCode,
		UpdatedAtMS:     row.UpdatedAtMS,
	}, true, nil
}

type agyQuotaObservationRow struct {
	AccountScope string `gorm:"column:account_scope"`
	LimitID      string `gorm:"column:limit_id"`
	WindowKind   string `gorm:"column:window_kind"`
	ObservedAtMS int64  `gorm:"column:observed_at_ms"`
	UsedPercent  int64  `gorm:"column:used_percent"`
	ResetsAtMS   *int64 `gorm:"column:resets_at_ms"`
}

func (agyQuotaObservationRow) TableName() string { return "agy_quota_observations" }

func (a *agyQuotaStoreAdapter) AGYQuotaObservationsByScope(
	ctx context.Context,
	accountScope string,
) ([]store.AGYQuotaObservation, error) {
	if a == nil || a.database == nil || ctx == nil {
		return nil, nil
	}
	var rows []agyQuotaObservationRow
	if err := a.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).
			Where("account_scope = ?", accountScope).
			Order("observed_at_ms ASC").
			Find(&rows).Error
	}); err != nil {
		return nil, err
	}
	result := make([]store.AGYQuotaObservation, 0, len(rows))
	for _, row := range rows {
		result = append(result, store.AGYQuotaObservation{
			AccountScope: row.AccountScope,
			LimitID:      row.LimitID,
			WindowKind:   row.WindowKind,
			ObservedAtMS: row.ObservedAtMS,
			UsedPercent:  row.UsedPercent,
			ResetsAtMS:   row.ResetsAtMS,
		})
	}
	return result, nil
}
