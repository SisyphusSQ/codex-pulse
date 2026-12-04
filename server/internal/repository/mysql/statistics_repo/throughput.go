package statistics_repo

import (
	"context"

	"gorm.io/gorm"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
)

func (r *Statistics) StreamCanonicalSessions(ctx context.Context, ids []string, visit func(reporting_do.CanonicalSnapshot) error) error {
	if len(ids) == 0 {
		return nil
	}
	base := r.engine.DB(ctx).Where("session_key IN ?", ids)
	after := ""
	for {
		var page []reporting_do.CanonicalSnapshot
		if err := base.Session(&gorm.Session{}).Where("session_key > ?", after).Order("session_key").Limit(8).Find(&page).Error; err != nil {
			return err
		}
		payloads := make([]string, len(page))
		for i, row := range page {
			payloads[i] = row.Payload
		}
		resolved, err := reporting_repo.ResolvePayloads(ctx, r.engine.DB(ctx), payloads)
		if err != nil {
			return err
		}
		for i, row := range page {
			row.Payload = resolved[i]
			if err := visit(row); err != nil {
				return err
			}
			after = row.SessionKey
		}
		if len(page) < 8 {
			return nil
		}
	}
}

func (r *Statistics) StreamSessionSources(ctx context.Context, ids []string, client string, visit func(reporting_do.SessionSource) error) error {
	if len(ids) == 0 {
		return nil
	}
	base := r.engine.DB(ctx).Where("session_key IN ?", ids)
	if client != "" {
		base = base.Where("client_id = ?", client)
	}
	after := ""
	for {
		var page []reporting_do.SessionSource
		if err := base.Session(&gorm.Session{}).Where("id > ?", after).Order("id").Limit(8).Find(&page).Error; err != nil {
			return err
		}
		payloads := make([]string, len(page))
		for i, row := range page {
			payloads[i] = row.Payload
		}
		resolved, err := reporting_repo.ResolvePayloads(ctx, r.engine.DB(ctx), payloads)
		if err != nil {
			return err
		}
		for i, row := range page {
			row.Payload = resolved[i]
			if err := visit(row); err != nil {
				return err
			}
			after = row.ID
		}
		if len(page) < 8 {
			return nil
		}
	}
}
