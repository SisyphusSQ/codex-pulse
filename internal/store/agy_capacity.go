package store

import (
	"context"
	"encoding/json"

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

// AGYCapacityFacts 复用正式上报投影的贡献 ID，不产生第二套事实身份。
func (r *Repository) AGYCapacityFacts(ctx context.Context, source ReportingSource, from, through int64) (ids []string, complete bool, err error) {
	complete = true
	after := ""
	for {
		page, e := r.ReportingPage(ctx, "agy", source, after)
		if e != nil {
			return nil, false, e
		}
		complete = complete && page.Authority
		for _, session := range page.Sessions {
			complete = complete && session.Complete
			for _, f := range session.Contributions {
				if f.ObservedAtMS == nil {
					complete = false
					continue
				}
				if *f.ObservedAtMS > from && *f.ObservedAtMS <= through {
					ids = append(ids, f.ID)
				}
			}
		}
		if len(ids) > quotaevidence.MaxFacts {
			return nil, false, ErrReportingBudget
		}
		if page.Next == "" || page.Next == after {
			break
		}
		after = page.Next
	}
	return
}
