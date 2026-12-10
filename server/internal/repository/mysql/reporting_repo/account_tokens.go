package reporting_repo

import (
	"context"
	"slices"
	"strings"

	"gorm.io/gorm/clause"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

// LockAccountTokenFacts 按调用方的全局 ID 顺序分块插入并锁定读回，保留既有事实供业务层核对。
func (r *Reporting) LockAccountTokenFacts(ctx context.Context, rows []reporting_do.AccountTokenFact) (current []reporting_do.AccountTokenFact, err error) {
	db := r.engine.DB(ctx)
	for start := 0; start < len(rows); start += 1000 {
		chunk := rows[start:min(start+1000, len(rows))]
		if err = db.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error; err != nil {
			return nil, err
		}
		ids := make([]string, len(chunk))
		for i, row := range chunk {
			ids[i] = row.ID
		}
		var stored []reporting_do.AccountTokenFact
		if err = db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&stored).Error; err != nil {
			return nil, err
		}
		current = append(current, stored...)
	}
	return
}

func (r *Reporting) SaveAccountTokenSources(ctx context.Context, rows []reporting_do.AccountTokenSource) error {
	for start := 0; start < len(rows); start += 1000 {
		chunk := rows[start:min(start+1000, len(rows))]
		if err := r.engine.DB(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *Reporting) SaveAccountTokenPeriod(ctx context.Context, row reporting_do.AccountTokenPeriod) error {
	// Period 的身份和起止不变，只推进真实采集时间；晚到批次不倒退。
	return r.engine.DB(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.Assignments(map[string]any{"collected_at_ms": clause.Expr{SQL: "CASE WHEN collected_at_ms < ? THEN ? ELSE collected_at_ms END", Vars: []any{row.CollectedAtMS, row.CollectedAtMS}}})}).Create(&row).Error
}

// ApplyCodexCorrections records each evidence-backed change and updates existing account rows in the publishing transaction.
// Stable fact IDs retain every collector reference. The ledger also covers later arrivals.
func (r *Reporting) ApplyCodexCorrections(ctx context.Context, rows []reporting_do.CodexUsageCorrection) error {
	slices.SortFunc(rows, func(a, b reporting_do.CodexUsageCorrection) int { return strings.Compare(a.ID, b.ID) })
	db := r.engine.DB(ctx)
	for start := 0; start < len(rows); start += 500 {
		chunk := rows[start:min(start+500, len(rows))]
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error; err != nil {
			return err
		}
		ids := make([]string, len(chunk))
		for i, row := range chunk {
			ids[i] = row.ID
		}
		var stored []reporting_do.CodexUsageCorrection
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&stored).Error; err != nil {
			return err
		}
		if len(stored) != len(chunk) {
			return utils.ErrConflict
		}
		var augment []reporting_do.CodexUsageCorrection
		for i, next := range chunk {
			prev := stored[i]
			oldOwned, newOwned := prev.OwnedTotal, next.OwnedTotal
			prev.OwnedBasis = ""
			next.OwnedBasis = ""
			prev.OwnedTotal = nil
			next.OwnedTotal = nil
			if prev != next || oldOwned != nil && newOwned != nil && *oldOwned != *newOwned {
				return utils.ErrConflict
			}
			if oldOwned == nil && newOwned != nil {
				stored[i].OwnedBasis = chunk[i].OwnedBasis
				stored[i].OwnedTotal = newOwned
				augment = append(augment, stored[i])
			}
		}
		if len(augment) > 0 {
			if err := db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns([]string{"owned_total", "owned_basis"})}).Create(&augment).Error; err != nil {
				return err
			}
		}
		var accounts []reporting_do.AccountTokenFact
		if err := db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids).Order("id").Find(&accounts).Error; err != nil {
			return err
		}
		correction := map[string]reporting_do.CodexUsageCorrection{}
		for _, row := range stored {
			correction[row.ID] = row
		}
		var repair []string
		for _, account := range accounts {
			c := correction[account.ID]
			if account.Provider != "codex" || account.ObservedAtMS != c.ObservedAtMS || !c.Accepts(account.TotalTokens) {
				return utils.ErrConflict
			}
			if account.TotalTokens != c.Effective() {
				repair = append(repair, account.ID)
			}
		}
		if err := r.CorrectAccountTotals(ctx, repair); err != nil {
			return err
		}
	}
	return nil
}

// LockCodexCorrections orders account ingestion and canonical publication on the same fact identities.
func (r *Reporting) LockCodexCorrections(ctx context.Context, ids []string) (map[string]reporting_do.CodexUsageCorrection, error) {
	out := map[string]reporting_do.CodexUsageCorrection{}
	for start := 0; start < len(ids); start += 500 {
		var rows []reporting_do.CodexUsageCorrection
		if err := r.engine.DB(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ?", ids[start:min(start+500, len(ids))]).Order("id").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}

func (r *Reporting) CorrectAccountTotals(ctx context.Context, ids []string) error {
	for start := 0; start < len(ids); start += 500 {
		err := r.engine.DB(ctx).Exec(`UPDATE pulse_account_token_facts SET total_tokens=(SELECT COALESCE(c.owned_total,c.new_total) FROM pulse_codex_usage_corrections c WHERE c.id=pulse_account_token_facts.id) WHERE id IN ?`, ids[start:min(start+500, len(ids))]).Error
		if err != nil {
			return err
		}
	}
	return nil
}
