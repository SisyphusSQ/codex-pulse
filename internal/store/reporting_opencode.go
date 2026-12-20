package store

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

func exportReportingOpenCode(db *gorm.DB, source ReportingSource, after string, page *ReportingPage) error {
	sources, err := reportingOpenCodeSources(db, source.OpenCodeSourceIDs)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		return ErrReportingSource
	}
	page.Authority = !source.OpenCodeIncomplete && len(sources) == len(source.OpenCodeSourceIDs) &&
		!slices.ContainsFunc(sources, func(s OpenCodeSource) bool { return s.State != "complete" })
	var collected int64
	var generationParts []string
	for _, entry := range sources {
		collected = max(collected, entry.LastSuccessAtMS)
		generationParts = append(generationParts, entry.ID, entry.Signature, entry.State, strconv.FormatInt(entry.LastSuccessAtMS, 10))
	}
	generation := reportingv1.Key(generationParts...)
	if before, id, ok := strings.Cut(after, ":"); ok {
		page.Authority = page.Authority && before == generation
		after = id
	}
	var sessions []string
	if err := db.Model(&OpenCodeUsage{}).
		Where("source_id IN ? AND session_id > ?", source.OpenCodeSourceIDs, after).
		Distinct("session_id").Order("session_id").Limit(16).Pluck("session_id", &sessions).Error; err != nil {
		return err
	}
	for _, id := range sessions {
		var rows []OpenCodeUsage
		observations := db.Model(&OpenCodeUsage{}).
			Select("*, ROW_NUMBER() OVER (PARTITION BY id ORDER BY updated_at_ms DESC, known DESC, source_id) AS pick").
			Where("session_id = ? AND source_id IN ?", id, source.OpenCodeSourceIDs)
		if err := db.Table("(?) AS observations", observations).Where("pick = 1").
			Order("occurred_at_ms, id").Limit(reportingv1.MaxSnapshotFacts + 1).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) > reportingv1.MaxSnapshotFacts {
			return ErrReportingBudget
		}
		snapshot := reportingv1.SessionSnapshot{
			Provider: reportingv1.OpenCodeProvider, SourceKind: reportingv1.OpenCodeSource,
			SessionKind: "session", SessionID: id, HomeID: source.HomeID,
			ProjectID: "unknown", CollectedAtMS: collected, Complete: page.Authority,
			Contributions: []reportingv1.Contribution{},
		}
		for _, fact := range rows {
			c := reportingv1.Contribution{CostStatus: "unpriced"}
			if fact.OccurredAtMS > 0 {
				c.ObservedAtMS = new(fact.OccurredAtMS)
			}
			if model := fact.ReportingModel(); model != "" {
				c.Model = &model
			}
			if fact.Known {
				c.InputTokens, c.OutputTokens = new(fact.InputTokens()), new(fact.OutputTokens())
				c.CachedTokens, c.CacheWriteTokens = new(fact.CacheRead), new(fact.CacheWrite)
				c.TotalTokens, c.ReasoningTokens = new(fact.TotalTokens()), new(fact.Reasoning)
			}
			snapshot.Contributions = append(snapshot.Contributions, c)
		}
		assignReportingIDs(&snapshot)
		snapshot.Contributions = slices.DeleteFunc(snapshot.Contributions, func(c reportingv1.Contribution) bool {
			return c.ObservedAtMS != nil && *c.ObservedAtMS < source.StartAtMS
		})
		page.Sessions = append(page.Sessions, snapshot)
		page.Next = generation + ":" + id
	}
	return nil
}

func reportingOpenCodeSources(db *gorm.DB, ids []string) ([]OpenCodeSource, error) {
	var sources []OpenCodeSource
	err := db.Where("id IN ? AND last_success_at_ms > 0", ids).Order("id").Find(&sources).Error
	return sources, err
}

func (r *Repository) reportingOpenCodeStatus(ctx context.Context, source ReportingSource) (reportingv1.DeviceStatus, error) {
	status := reportingv1.DeviceStatus{Provider: reportingv1.OpenCodeProvider, Status: "source_unavailable"}
	err := r.database.ViewSnapshot(ctx, func(_ context.Context, db *gorm.DB) error {
		sources, err := reportingOpenCodeSources(db, source.OpenCodeSourceIDs)
		if err != nil || len(sources) == 0 {
			return err
		}
		status.Status = "ready"
		if source.OpenCodeIncomplete || len(sources) != len(source.OpenCodeSourceIDs) {
			status.Status = "partial"
		}
		for _, entry := range sources {
			if status.CollectedAtMS == nil || entry.LastSuccessAtMS > *status.CollectedAtMS {
				status.CollectedAtMS = new(entry.LastSuccessAtMS)
			}
			if entry.State != "complete" || entry.UnassignedTokens > 0 {
				status.Status = "partial"
			}
		}
		if source.SkipCoverage {
			if status.Status == "ready" {
				var missing bool
				if err := db.Raw("SELECT EXISTS(SELECT 1 FROM opencode_usage WHERE source_id IN ? AND (occurred_at_ms >= ? OR occurred_at_ms = 0) AND known=0)", source.OpenCodeSourceIDs, source.StartAtMS).Row().Scan(&missing); err != nil {
					return err
				}
				if missing {
					status.Status = "partial"
				}
			}
			return nil
		}
		var coverage struct {
			Start, End *int64
			Missing    int64
		}
		if err := db.Model(&OpenCodeUsage{}).Where("source_id IN ? AND (occurred_at_ms >= ? OR occurred_at_ms = 0)", source.OpenCodeSourceIDs, source.StartAtMS).
			Select("MIN(NULLIF(occurred_at_ms,0)) AS start, MAX(NULLIF(occurred_at_ms,0)) AS end, COALESCE(SUM(1-known),0) AS missing").Scan(&coverage).Error; err != nil {
			return err
		}
		status.CoverageStartMS, status.CoverageEndMS = coverage.Start, coverage.End
		if coverage.Missing > 0 {
			status.Status = "partial"
		}
		return nil
	})
	return status, err
}
