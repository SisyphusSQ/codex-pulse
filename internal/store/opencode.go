package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
)

var openCodeSchemaObjects = []storeschema.Object{
	{ObjectType: "table", Name: "opencode_sources", Statement: `CREATE TABLE opencode_sources (
		id TEXT PRIMARY KEY NOT NULL, signature TEXT NOT NULL, state TEXT NOT NULL,
		last_success_at_ms INTEGER NOT NULL, unassigned_tokens INTEGER NOT NULL
	) STRICT`},
	{ObjectType: "table", Name: "opencode_usage", Statement: `CREATE TABLE opencode_usage (
		source_id TEXT NOT NULL REFERENCES opencode_sources(id) ON DELETE CASCADE,
		session_id TEXT NOT NULL, id TEXT NOT NULL, updated_at_ms INTEGER NOT NULL, occurred_at_ms INTEGER NOT NULL,
		model_provider TEXT NOT NULL, model_id TEXT NOT NULL, known INTEGER NOT NULL,
		input INTEGER NOT NULL, output INTEGER NOT NULL, reasoning INTEGER NOT NULL,
		cache_read INTEGER NOT NULL, cache_write INTEGER NOT NULL,
		PRIMARY KEY (source_id, session_id, id)
	) STRICT`},
}

type OpenCodeSource struct {
	ID               string `gorm:"primaryKey"`
	Signature        string
	State            string
	LastSuccessAtMS  int64
	UnassignedTokens int64
}

func (OpenCodeSource) TableName() string { return "opencode_sources" }

type OpenCodeUsage struct {
	SourceID      string `gorm:"primaryKey"`
	SessionID     string `gorm:"primaryKey"`
	ID            string `gorm:"primaryKey"`
	UpdatedAtMS   int64
	OccurredAtMS  int64
	ModelProvider string
	ModelID       string
	Known         bool
	Input         int64
	Output        int64
	Reasoning     int64
	CacheRead     int64
	CacheWrite    int64
}

func (OpenCodeUsage) TableName() string { return "opencode_usage" }

func (usage OpenCodeUsage) ReportingModel() string {
	if usage.ModelID == "" {
		return ""
	}
	name := usage.ModelProvider + " / " + usage.ModelID
	if reportingv1.OpenCodeModelContainsPath(name) {
		return ""
	}
	if len(name) > 128 {
		digest := sha256.Sum256([]byte(name))
		return name[:63] + "-" + hex.EncodeToString(digest[:])
	}
	return name
}

func (usage OpenCodeUsage) InputTokens() int64 {
	return usage.Input + usage.CacheRead + usage.CacheWrite
}
func (usage OpenCodeUsage) OutputTokens() int64 { return usage.Output + usage.Reasoning }
func (usage OpenCodeUsage) TotalTokens() int64  { return usage.InputTokens() + usage.OutputTokens() }

func (repository *Repository) OpenCodeSources(ctx context.Context) ([]OpenCodeSource, error) {
	var sources []OpenCodeSource
	err := repository.database.ViewSnapshot(ctx, func(ctx context.Context, reader *gorm.DB) error {
		return reader.WithContext(ctx).Order("id").Find(&sources).Error
	})
	return sources, err
}

func (repository *Repository) SaveOpenCodeSource(ctx context.Context, source OpenCodeSource, usage []OpenCodeUsage, authoritative bool) error {
	return repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		tx := transaction.WithContext(ctx)
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&source).Error; err != nil {
			return err
		}
		if authoritative {
			if err := tx.Delete(&OpenCodeUsage{}, "source_id = ?", source.ID).Error; err != nil {
				return err
			}
		}
		if len(usage) == 0 {
			return nil
		}
		return tx.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(usage, 100).Error
	})
}

// OpenCodeUsageBySource returns the retained projections for the currently configured
// sources from one read transaction. The consumer selects a canonical observation.
func (repository *Repository) OpenCodeUsageBySource(ctx context.Context, ids []string) ([]OpenCodeSource, []OpenCodeUsage, error) {
	var sources []OpenCodeSource
	var usage []OpenCodeUsage
	err := repository.database.ViewSnapshot(ctx, func(ctx context.Context, reader *gorm.DB) error {
		tx := reader.WithContext(ctx)
		if err := tx.Where("id IN ?", ids).Order("id").Find(&sources).Error; err != nil {
			return err
		}
		return tx.Where("source_id IN ?", ids).Order("session_id, id, updated_at_ms DESC, known DESC, source_id").Find(&usage).Error
	})
	return sources, usage, err
}
