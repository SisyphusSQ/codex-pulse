package reporting_repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
)

const payloadPartBytes = 256 << 10

// ResolvePayload 只解引用内部清单；旧内联 JSON 保持原样。调用方须先关闭流式 rows。
func ResolvePayload(ctx context.Context, db *gorm.DB, payload string) (string, error) {
	if !strings.HasPrefix(payload, `{"payload_ref":`) {
		return payload, nil
	}
	ref, err := parsePayloadReference(payload)
	if err != nil {
		return "", err
	}
	var parts []reporting_do.PayloadPart
	if err := db.WithContext(ctx).Where("payload_key = ?", ref.PayloadKey).Order("part_index").Limit(257).Find(&parts).Error; err != nil {
		return "", err
	}
	return assemblePayload(ref, parts)
}

// ResolvePayloads 批量解引用多条内联或分段快照正文，消除逐行查询 pulse_payload_parts 的 N+1。
func ResolvePayloads(ctx context.Context, db *gorm.DB, payloads []string) ([]string, error) {
	out := make([]string, len(payloads))
	refs := make([]*reporting_dto.PayloadReference, len(payloads))
	keySet := make(map[string]struct{})
	keys := make([]string, 0)
	for i, payload := range payloads {
		if !strings.HasPrefix(payload, `{"payload_ref":`) {
			out[i] = payload
			continue
		}
		ref, err := parsePayloadReference(payload)
		if err != nil {
			return nil, err
		}
		refs[i] = &ref
		if _, exists := keySet[ref.PayloadKey]; !exists {
			keySet[ref.PayloadKey] = struct{}{}
			keys = append(keys, ref.PayloadKey)
		}
	}
	if len(keys) == 0 {
		return out, nil
	}
	partsByKey := make(map[string][]reporting_do.PayloadPart, len(keys))
	for start := 0; start < len(keys); start += 64 {
		chunk := keys[start:min(start+64, len(keys))]
		var rows []reporting_do.PayloadPart
		if err := db.WithContext(ctx).Session(&gorm.Session{}).
			Where("payload_key IN ?", chunk).
			Order("payload_key, part_index").
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, part := range rows {
			partsByKey[part.PayloadKey] = append(partsByKey[part.PayloadKey], part)
		}
	}
	for i, ref := range refs {
		if ref == nil {
			continue
		}
		resolved, err := assemblePayload(*ref, partsByKey[ref.PayloadKey])
		if err != nil {
			return nil, err
		}
		out[i] = resolved
	}
	return out, nil
}

// ResolvePayloadParts 校验有序流已经读出的分片，不在流式 rows 上再查询数据库。
func ResolvePayloadParts(payload string, parts []reporting_do.PayloadPart) (string, error) {
	if !strings.HasPrefix(payload, `{"payload_ref":`) {
		return payload, nil
	}
	ref, err := parsePayloadReference(payload)
	if err != nil {
		return "", err
	}
	return assemblePayload(ref, parts)
}

func parsePayloadReference(payload string) (reporting_dto.PayloadReference, error) {
	var ref reporting_dto.PayloadReference
	if err := json.Unmarshal([]byte(payload), &ref, json.RejectUnknownMembers(true)); err != nil {
		return ref, err
	}
	if len(ref.PayloadKey) != 64 || ref.Bytes < 0 || ref.Bytes > reportingv1.MaxSnapshotBytes || ref.Parts != (ref.Bytes+payloadPartBytes-1)/payloadPartBytes {
		return ref, errors.New("invalid stored snapshot manifest")
	}
	return ref, nil
}

func assemblePayload(ref reporting_dto.PayloadReference, parts []reporting_do.PayloadPart) (string, error) {
	var out strings.Builder
	out.Grow(ref.Bytes)
	if len(parts) != ref.Parts {
		return "", errors.New("missing stored snapshot parts")
	}
	for i, part := range parts {
		if part.PartIndex != i || len(part.Body) != min(payloadPartBytes, ref.Bytes-i*payloadPartBytes) {
			return "", errors.New("invalid stored snapshot part")
		}
		out.Write(part.Body)
	}
	value := out.String()
	sum := sha256.Sum256([]byte(value))
	if hex.EncodeToString(sum[:]) != ref.PayloadKey {
		return "", errors.New("stored snapshot digest mismatch")
	}
	return value, nil
}

// StagePayload 每片单独提交；未发布清单不能进入业务查询。
func (r *Reporting) StagePayload(ctx context.Context, value string, complete, deleted bool) (string, error) {
	if len(value) > reportingv1.MaxSnapshotBytes {
		return "", errors.New("stored snapshot exceeds budget")
	}
	sum := sha256.Sum256([]byte(value))
	key := hex.EncodeToString(sum[:])
	count := (len(value) + payloadPartBytes - 1) / payloadPartBytes
	for i := range count {
		part := reporting_do.PayloadPart{PayloadKey: key, PartIndex: i, Body: []byte(value[i*payloadPartBytes : min((i+1)*payloadPartBytes, len(value))]), CreatedAtMS: time.Now().UnixMilli()}
		c, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := r.engine.DB(c).Clauses(clause.OnConflict{DoNothing: true}).Create(&part).Error
		cancel()
		if err != nil {
			return "", err
		}
	}
	b, err := json.Marshal(reporting_dto.PayloadReference{PayloadKey: key, Parts: count, Bytes: len(value), Complete: complete, Deleted: deleted})
	return string(b), err
}

// PublishedUsage 只查询各会话当前发布的用量代。
func PublishedUsage(db *gorm.DB) *gorm.DB {
	return db.Table("pulse_usage_versions AS u").
		Joins("JOIN pulse_session_publications AS p ON p.session_key = u.session_key AND p.generation = u.generation")
}

func (r *Reporting) retireVersion(ctx context.Context, kind, targetKey, sessionKey string) error {
	if targetKey == "" {
		return nil
	}
	row := reporting_do.RetiredVersion{
		Kind:        kind,
		TargetKey:   targetKey,
		SessionKey:  sessionKey,
		RetiredAtMS: time.Now().UnixMilli(),
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

func (r *Reporting) setPayloadOwner(ctx context.Context, id, payload string) error {
	db := r.engine.DB(ctx)
	var previous reporting_do.PayloadOwner
	prevErr := db.Where("id = ?", id).Take(&previous).Error
	if prevErr != nil && !errors.Is(prevErr, gorm.ErrRecordNotFound) {
		return prevErr
	}
	newKey := ""
	if strings.HasPrefix(payload, `{"payload_ref":`) {
		var ref reporting_dto.PayloadReference
		if err := json.Unmarshal([]byte(payload), &ref); err != nil {
			return err
		}
		newKey = ref.PayloadKey
		if err := db.Save(&reporting_do.PayloadOwner{ID: id, PayloadKey: ref.PayloadKey}).Error; err != nil {
			return err
		}
	} else {
		if err := db.Where("id = ?", id).Delete(&reporting_do.PayloadOwner{}).Error; err != nil {
			return err
		}
	}
	if previous.PayloadKey != "" && previous.PayloadKey != newKey {
		return r.retireVersion(ctx, reporting_do.RetiredVersionKindPayloadKey, previous.PayloadKey, "")
	}
	return nil
}

// CollectRetiredVersions 按 pulse_retired_versions 精准按键回收旧用量代与分段快照，
// 稳态下避免全表扫描 pulse_usage_versions 与 pulse_payload_parts。
func (r *Reporting) CollectRetiredVersions(ctx context.Context) error {
	db := r.engine.DB(ctx)
	for _, kind := range []string{reporting_do.RetiredVersionKindUsageGeneration, reporting_do.RetiredVersionKindPayloadKey} {
		for {
			var retired []reporting_do.RetiredVersion
			if err := db.Where("kind = ?", kind).Order("retired_at_ms,target_key,session_key").Limit(32).Find(&retired).Error; err != nil {
				return err
			}
			if len(retired) == 0 {
				break
			}
			for _, entry := range retired {
				var reclaimed bool
				var err error
				switch kind {
				case reporting_do.RetiredVersionKindUsageGeneration:
					rows := db.Model(&reporting_do.UsageVersion{}).Where("generation = ?", entry.TargetKey)
					owners := db.Model(&reporting_do.SessionPublication{}).Where("generation = ?", entry.TargetKey)
					if entry.SessionKey != "" {
						rows = rows.Where("session_key = ?", entry.SessionKey)
						owners = owners.Where("session_key = ?", entry.SessionKey)
					}
					reclaimed, err = reclaimRetiredRows[reporting_do.UsageVersion](db, entry, rows, owners, "generation,session_key,contribution_id", 250)
				case reporting_do.RetiredVersionKindPayloadKey:
					rows := db.Model(&reporting_do.PayloadPart{}).Where("payload_key = ?", entry.TargetKey)
					owners := db.Model(&reporting_do.PayloadOwner{}).Where("payload_key = ?", entry.TargetKey)
					reclaimed, err = reclaimRetiredRows[reporting_do.PayloadPart](db, entry, rows, owners, "payload_key,part_index", 16)
				}
				if err != nil || !reclaimed {
					// 发布者持有全局租约时，保留待办，由下一轮继续。
					return err
				}
			}
		}
	}
	return nil
}

// reclaimRetiredRows 只读取候选主键，每次删除都重新核对活跃租约与所有者。
func reclaimRetiredRows[T any](db *gorm.DB, entry reporting_do.RetiredVersion, target, owners *gorm.DB, keys string, limit int) (bool, error) {
	owners = owners.Select("1").Session(&gorm.Session{})
	target = target.Session(&gorm.Session{})
	for {
		lease := db.Model(&reporting_do.PublicationJob{}).Select("1").Where("lease_until_ms > ?", time.Now().UnixMilli())
		var rows []T
		if err := target.Select(keys).Where("NOT EXISTS (?) AND NOT EXISTS (?)", lease, owners).Limit(limit).Find(&rows).Error; err != nil {
			return false, err
		}
		if len(rows) == 0 {
			// 若查询期间出现租约，仍有数据的退役项不得被误清。
			result := db.Where("retired_at_ms = ? AND (EXISTS (?) OR NOT EXISTS (?))", entry.RetiredAtMS, owners, target.Select("1")).Delete(&entry)
			return result.RowsAffected > 0, result.Error
		}
		lease = db.Model(&reporting_do.PublicationJob{}).Select("1").Where("lease_until_ms > ?", time.Now().UnixMilli())
		result := db.Where("NOT EXISTS (?) AND NOT EXISTS (?)", lease, owners).Delete(&rows)
		if result.Error != nil || result.RowsAffected == 0 {
			return false, result.Error
		}
	}
}

// CollectVersions 先按键精准回收已登记旧代，再执行低频无遗漏兜底清理（兼容旧数据与崩溃残留）。
func (r *Reporting) CollectVersions(ctx context.Context) error {
	if err := r.CollectRetiredVersions(ctx); err != nil {
		return err
	}
	db := r.engine.DB(ctx)
	unleased := func(db *gorm.DB) *gorm.DB {
		active := r.engine.DB(ctx).Model(&reporting_do.PublicationJob{}).Select("id").Where("lease_until_ms > ?", time.Now().UnixMilli())
		return db.Where("NOT EXISTS (?)", active)
	}
	unpublished := func(db *gorm.DB) *gorm.DB {
		return unleased(db).Where("generation NOT IN (SELECT generation FROM pulse_session_publications)")
	}
	// 保留跨代际批次；满批后沿末行的主键前缀继续，避免反复扫描历史。
	for {
		var rows []reporting_do.UsageVersion
		if err := db.Scopes(unpublished).Select("generation,session_key,contribution_id").Limit(250).Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		result := db.Scopes(unpublished).Delete(&rows)
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		if len(rows) < 250 {
			break
		}
		last := rows[len(rows)-1]
		for {
			var ids []string
			batch := db.Model(&reporting_do.UsageVersion{}).Where("generation = ? AND session_key = ?", last.Generation, last.SessionKey)
			if err := batch.Scopes(unpublished).Limit(250).Pluck("contribution_id", &ids).Error; err != nil {
				return err
			}
			if len(ids) == 0 {
				break
			}
			result := db.Where("generation = ? AND session_key = ? AND contribution_id IN ?", last.Generation, last.SessionKey, ids).Scopes(unpublished).Delete(&reporting_do.UsageVersion{})
			if result.Error != nil || result.RowsAffected == 0 {
				return result.Error
			}
			if len(ids) < 250 {
				break
			}
		}
	}
	var parts []reporting_do.PayloadPart
	unowned := func(db *gorm.DB) *gorm.DB {
		return unleased(db).Where("payload_key NOT IN (SELECT payload_key FROM pulse_payload_owners)")
	}
	for {
		if err := db.Scopes(unowned).Select("payload_key,part_index").Where("created_at_ms < ?", time.Now().Add(-time.Hour).UnixMilli()).Limit(16).Find(&parts).Error; err != nil {
			return err
		}
		if len(parts) == 0 {
			return nil
		}
		result := db.Scopes(unowned).Delete(&parts)
		if result.Error != nil || result.RowsAffected == 0 || len(parts) < 16 {
			return result.Error
		}
	}
}
