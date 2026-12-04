package reporting_repo

import (
	"context"

	"gorm.io/gorm/clause"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
)

func (r *Reporting) PaidCreditsByIDs(ctx context.Context, ids []string) (out map[string]reporting_do.PaidCredit, err error) {
	out = make(map[string]reporting_do.PaidCredit, len(ids))
	for start := 0; start < len(ids); start += 500 {
		var rows []reporting_do.PaidCredit
		if err = r.engine.DB(ctx).Where("id IN ?", ids[start:min(start+500, len(ids))]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.ID] = row
		}
	}
	return out, nil
}

func (r *Reporting) SavePaidCredits(ctx context.Context, rows []reporting_do.PaidCredit) error {
	if len(rows) == 0 {
		return nil
	}
	return r.engine.DB(ctx).Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(rows, 250).Error
}
