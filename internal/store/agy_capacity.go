package store

import (
	"context"
	"encoding/json"
	"sort"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"
	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

var agyCapacityObjects = []storeschema.Object{{ObjectType: "table", Name: "agy_capacity_catalogs", Statement: `CREATE TABLE agy_capacity_catalogs (account_scope TEXT NOT NULL, observed_at_ms INTEGER NOT NULL, plan TEXT NOT NULL, models_json TEXT NOT NULL, PRIMARY KEY(account_scope,observed_at_ms)) STRICT`}}

type AGYCapacityCatalog struct {
	AccountScope string `gorm:"primaryKey"`
	ObservedAtMS int64  `gorm:"primaryKey"`
	Plan         string
	ModelsJSON   string
}

func (AGYCapacityCatalog) TableName() string { return "agy_capacity_catalogs" }

func (r *Repository) RecordAGYCapacityCatalog(ctx context.Context, scope, plan string, at int64, models []reportingv1.CapacityModel) error {
	// 与网络入口共享脱敏字段边界，保证本地只保存模型与额度数字。
	proof := reportingv1.CapacityEvidence{Provider: "agy", AccountID: scope, LocalScope: scope, PoolID: "agy.account", Rule: "catalog", SourceEpoch: "catalog", HomeID: "catalog", FromMS: at, ThroughMS: at, CollectedAtMS: at, FactsDigest: reportingv1.CapacityFactsDigest(nil), Models: models}
	if !validHexDigest(scope) || !proof.Valid() {
		return ErrInvalidRecord
	}
	body, err := json.Marshal(models)
	if err != nil {
		return err
	}
	return r.database.Write(ctx, func(ctx context.Context, db *gorm.DB) error {
		row := AGYCapacityCatalog{AccountScope: scope, ObservedAtMS: at, Plan: plan, ModelsJSON: string(body)}
		if err := db.Save(&row).Error; err != nil {
			return err
		}
		return db.Exec(`DELETE FROM agy_capacity_catalogs WHERE account_scope=? AND observed_at_ms NOT IN (SELECT observed_at_ms FROM agy_capacity_catalogs WHERE account_scope=? ORDER BY observed_at_ms DESC LIMIT 256)`, scope, scope).Error
	})
}
func (r *Repository) AGYCapacityCatalogs(ctx context.Context, start, at int64) (rows []AGYCapacityCatalog, err error) {
	err = r.database.ViewSnapshot(ctx, func(ctx context.Context, db *gorm.DB) error {
		return db.Where("observed_at_ms BETWEEN ? AND ?", start, at).Order("account_scope,observed_at_ms").Find(&rows).Error
	})
	return
}

// AGYCapacityFacts 一次读取所有会话，按 ReportingAGYAccountRanges 返回的有序、不相交区间分配。
// 任一会话证据缺失都不能宣称完整，空区间也不能掩盖缺失。
func (r *Repository) AGYCapacityFacts(ctx context.Context, source ReportingSource, ranges []ReportingAccountRange) (map[ReportingAccountRange][]string, bool, error) {
	ids := make(map[ReportingAccountRange][]string)
	complete := true
	err := r.database.ViewSnapshot(ctx, func(_ context.Context, db *gorm.DB) error {
		after := ""
		for {
			var page ReportingPage
			if err := exportReportingAgent(db, "agy", source, after, &page); err != nil {
				return err
			}
			complete = complete && page.Authority
			for _, session := range page.Sessions {
				complete = complete && session.Complete
				for _, f := range session.Contributions {
					if f.ObservedAtMS == nil {
						complete = false
						continue
					}
					at := *f.ObservedAtMS
					i := sort.Search(len(ranges), func(i int) bool { return ranges[i].ThroughMS >= at })
					if i == len(ranges) || at <= ranges[i].FromMS {
						continue
					}
					key := ranges[i]
					if len(ids[key]) >= quotaevidence.MaxFacts {
						return ErrReportingBudget
					}
					ids[key] = append(ids[key], f.ID)
				}
			}
			if page.Next == "" || page.Next == after {
				return nil
			}
			after = page.Next
		}
	})
	if err != nil {
		return nil, false, err
	}
	return ids, complete, nil
}
