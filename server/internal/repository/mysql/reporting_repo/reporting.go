package reporting_repo

import (
	"context"
	"uuid"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	gormv2 "github.com/SisyphusSQ/codex-pulse/server/internal/lib/gorm"
	access_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/access_do"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
)

// Reporting 在同一个 Engine/事务内存储来源、幂等确认与中心投影。
type Reporting struct{ engine *gormv2.Engine }

func NewReporting(engine *gormv2.Engine) *Reporting { return &Reporting{engine: engine} }
func (r *Reporting) Transaction(ctx context.Context, fn func(context.Context) error) error {
	return r.engine.Transaction(ctx, fn)
}
func (r *Reporting) LockClient(ctx context.Context, id string) (client access_do.Client, err error) {
	err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&client).Error
	return
}
func (r *Reporting) Batch(ctx context.Context, clientID, batchID string) (batch reporting_do.Batch, err error) {
	err = r.engine.DB(ctx).Where("client_id = ? AND batch_id = ?", clientID, batchID).Take(&batch).Error
	return
}
func (r *Reporting) CommitBatch(ctx context.Context, batch reporting_do.Batch) error {
	if err := r.engine.DB(ctx).Create(&batch).Error; err != nil {
		return err
	}
	return r.engine.DB(ctx).Model(&access_do.Client{}).Where("id = ?", batch.ClientID).Update("last_received_at_ms", batch.ReceivedAtMS).Error
}
func (r *Reporting) Sync(ctx context.Context, clientID string) (client access_do.Client, batches int64, err error) {
	if err = r.engine.DB(ctx).Where("id = ?", clientID).Take(&client).Error; err != nil {
		return
	}
	err = r.engine.DB(ctx).Model(&reporting_do.Batch{}).Where("client_id = ?", clientID).Count(&batches).Error
	return
}

// LockSession 建立并锁定仲裁 owner。各批次按 session key 排序锁定，避免交叉设备
// 同时创建或更新多个会话时以不同顺序取得锁；来源写入只能在此后进行。
func (r *Reporting) LockSession(ctx context.Context, row reporting_do.Session) (current reporting_do.Session, err error) {
	if err = r.engine.DB(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return
	}
	err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", row.ID).Take(&current).Error
	return
}
func (r *Reporting) Source(ctx context.Context, id string) (source reporting_do.SessionSource, err error) {
	defer func() {
		if err == nil {
			source.Payload, err = ResolvePayload(ctx, r.engine.DB(ctx), source.Payload)
		}
	}()
	err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&source).Error
	return
}
func (r *Reporting) SaveSource(ctx context.Context, source reporting_do.SessionSource) error {
	if err := r.setPayloadOwner(ctx, "source:"+source.ID, source.Payload); err != nil {
		return err
	}
	return r.engine.DB(ctx).Save(&source).Error
}
func (r *Reporting) Sources(ctx context.Context, sessionKey string) (sources []reporting_do.SessionSource, err error) {
	// Locking reads also see the latest committed versions under MySQL repeatable-read.
	if err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("session_key = ?", sessionKey).Order("id").Limit(129).Find(&sources).Error; err != nil {
		return
	}
	payloads := make([]string, len(sources))
	for i := range sources {
		payloads[i] = sources[i].Payload
	}
	resolved, err := ResolvePayloads(ctx, r.engine.DB(ctx), payloads)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		sources[i].Payload = resolved[i]
	}
	return
}
func (r *Reporting) Canonical(ctx context.Context, key string) (row reporting_do.CanonicalSnapshot, err error) {
	defer func() {
		if err == nil {
			row.Payload, err = ResolvePayload(ctx, r.engine.DB(ctx), row.Payload)
		}
	}()
	err = r.engine.DB(ctx).Where("session_key = ?", key).Take(&row).Error
	return
}

// SaveCanonical 在持有 session 锁的事务中替换同步投影，旧的分片投影由后台回收。
func (r *Reporting) SaveCanonical(ctx context.Context, session reporting_do.Session, payload string, usage []reporting_do.Usage) error {
	generation := uuid.New().String()
	if err := r.StageUsage(ctx, generation, usage); err != nil {
		return err
	}
	db := r.engine.DB(ctx)
	previous := r.engine.DB(ctx).Model(&reporting_do.SessionPublication{}).Select("generation").
		Where("session_key = ?", session.ID).
		Where("NOT EXISTS (SELECT 1 FROM pulse_payload_owners owner WHERE owner.id = ?)", "canonical:"+session.ID)
	if err := db.Where("generation = (?) AND session_key = ?", previous, session.ID).Delete(&reporting_do.UsageVersion{}).Error; err != nil {
		return err
	}
	return r.Publish(ctx, session, generation, payload)
}
func (r *Reporting) SaveSessionFlags(ctx context.Context, row reporting_do.Session) error {
	return r.engine.DB(ctx).Save(&row).Error
}
func (r *Reporting) Project(ctx context.Context, id string) (row reporting_do.Project, err error) {
	err = r.engine.DB(ctx).Where("id = ?", id).Take(&row).Error
	return
}
func (r *Reporting) SaveProject(ctx context.Context, row reporting_do.Project) error {
	// 来源更新不能覆盖管理端显式 group_id；只更新本来源元数据。
	return r.engine.DB(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"name", "updated_at_ms"})}).Create(&row).Error
}
func (r *Reporting) EnsureAccounts(ctx context.Context, rows []reporting_do.Account) error {
	if len(rows) == 0 {
		return nil
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(rows, 250).Error
}
func (r *Reporting) LockAccounts(ctx context.Context, keys []string) (out map[string]reporting_do.Account, err error) {
	out = make(map[string]reporting_do.Account, len(keys))
	for start := 0; start < len(keys); start += 500 {
		var rows []reporting_do.Account
		if err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", keys[start:min(start+500, len(keys))]).Order("id").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}
func (r *Reporting) SaveAccounts(ctx context.Context, rows []reporting_do.Account) error {
	if len(rows) == 0 {
		return nil
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 250).Error
}
func (r *Reporting) BindingsByIDs(ctx context.Context, ids []string) (out map[string]reporting_do.AccountBinding, err error) {
	out = make(map[string]reporting_do.AccountBinding, len(ids))
	for start := 0; start < len(ids); start += 500 {
		var rows []reporting_do.AccountBinding
		if err = r.engine.DB(ctx).Where("id IN ?", ids[start:min(start+500, len(ids))]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}

// WithLocalScope 保留索引等值条件，长度区分 utf8mb4_bin 补齐比较时忽略的尾空格。
func WithLocalScope(db *gorm.DB, scope string) *gorm.DB {
	return db.Where("local_scope = ? AND LENGTH(local_scope) = LENGTH(?)", scope, scope)
}

func (r *Reporting) SaveBindings(ctx context.Context, rows []reporting_do.AccountBinding) error {
	if len(rows) == 0 {
		return nil
	}
	db := r.engine.DB(ctx)
	if err := db.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 250).Error; err != nil {
		return err
	}
	// HMAC-only records can be attached only through the same collector/scope proof.
	// Legacy unassigned history needs an explicit upstream linked-history export.
	for _, row := range rows {
		pending := WithLocalScope(db, row.LocalScope).Where("client_id = ? AND provider = ? AND account_key IS NULL", row.ClientID, row.Provider)
		if err := pending.Session(&gorm.Session{}).Model(&reporting_do.QuotaObservation{}).Where("history_origin IN ?", []string{"pending_association", "confirmed"}).Updates(map[string]any{"account_key": row.AccountKey, "history_origin": "confirmed"}).Error; err != nil {
			return err
		}
		if err := pending.Model(&reporting_do.ResetCredits{}).Update("account_key", row.AccountKey).Error; err != nil {
			return err
		}
	}
	return nil
}
func (r *Reporting) ObservationsByIDs(ctx context.Context, ids []string) (out map[string]reporting_do.QuotaObservation, err error) {
	out = make(map[string]reporting_do.QuotaObservation, len(ids))
	for start := 0; start < len(ids); start += 500 {
		var rows []reporting_do.QuotaObservation
		if err = r.engine.DB(ctx).Where("id IN ?", ids[start:min(start+500, len(ids))]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}
func (r *Reporting) SaveObservations(ctx context.Context, rows []reporting_do.QuotaObservation) error {
	if len(rows) == 0 {
		return nil
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 250).Error
}
func (r *Reporting) CreditsByIDs(ctx context.Context, ids []string) (out map[string]reporting_do.ResetCredits, err error) {
	out = make(map[string]reporting_do.ResetCredits, len(ids))
	for start := 0; start < len(ids); start += 500 {
		var rows []reporting_do.ResetCredits
		if err = r.engine.DB(ctx).Where("id IN ?", ids[start:min(start+500, len(ids))]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}
func (r *Reporting) SaveCreditsBatch(ctx context.Context, rows []reporting_do.ResetCredits) error {
	if len(rows) == 0 {
		return nil
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 250).Error
}
func (r *Reporting) DeviceStatus(ctx context.Context, client, provider string) (row reporting_do.DeviceStatus, err error) {
	err = r.engine.DB(ctx).Where("client_id = ? AND provider = ?", client, provider).Take(&row).Error
	return
}
func (r *Reporting) SaveStatus(ctx context.Context, row reporting_do.DeviceStatus) error {
	return r.engine.DB(ctx).Save(&row).Error
}

func (r *Reporting) LockProjects(ctx context.Context, ids []string) (rows []reporting_do.Project, err error) {
	err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&rows).Error
	return
}
func (r *Reporting) AssociateProject(ctx context.Context, id, groupID string) error {
	return r.engine.DB(ctx).Model(&reporting_do.Project{}).Where("id = ?", id).Update("group_id", groupID).Error
}

// CursorSessionKeys 按稳定主键分页，不依赖会变化的用量或更新时间。
func (r *Reporting) CursorSessionKeys(ctx context.Context, after string, limit int) (keys []string, err error) {
	err = r.engine.DB(ctx).Model(&reporting_do.Session{}).Where("provider = ? AND id > ?", "cursor", after).Order("id").Limit(limit).Pluck("id", &keys).Error
	return
}

func (r *Reporting) SessionForUpdate(ctx context.Context, key string) (row reporting_do.Session, err error) {
	err = r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", key).Take(&row).Error
	return
}
