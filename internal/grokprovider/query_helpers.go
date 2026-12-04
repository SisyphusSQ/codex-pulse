package grokprovider

import (
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func usageEventsInRange(events []store.GrokUsageEvent, rangeValue basequery.UTCTimeRange) []store.GrokUsageEvent {
	return providerquery.FilterSlice(events, func(event store.GrokUsageEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
}

func grokUsageFact(event store.GrokUsageEvent) providerquery.UsageFact {
	modelKey := ""
	if event.ModelKey != nil {
		modelKey = *event.ModelKey
	}
	totalTokens := event.TotalTokens
	if totalTokens <= 0 {
		totalTokens = event.InputTokens + event.OutputTokens
	}
	cost, ok := pricing.EstimateGrokUsageCostAt(
		modelKey,
		event.OccurredAtMS,
		event.InputTokens,
		event.CachedReadTokens,
		event.CacheCreationTokens,
		event.OutputTokens,
	)
	var pricingSource, pricingVersion string
	if ok {
		pricingSource = pricing.GrokPricingSourceURL
		pricingVersion = pricing.GrokPricingVersion
	}
	return providerquery.UsageFact{
		OccurredAtMS:        event.OccurredAtMS,
		ExternalSessionID:   event.ExternalSessionID,
		ModelKey:            modelKey,
		InputTokens:         event.InputTokens,
		CachedInputTokens:   event.CachedReadTokens,
		OutputTokens:        event.OutputTokens,
		ReasoningTokens:     event.ReasoningTokens,
		TotalTokens:         totalTokens,
		ActivityTokens:      totalTokens,
		CacheKnown:          true,
		TotalKnown:          true,
		ReasoningKnown:      true,
		InputOutputKnown:    true,
		ReportedCostMicros:  event.ReportedCostMicros,
		EstimatedCostMicros: cost,
		EstimatedOK:         ok,
		PricingSource:       pricingSource,
		PricingVersion:      pricingVersion,
	}
}

func activityDistribution(events []store.GrokUsageEvent, rangeValue basequery.UTCTimeRange) *usagecost.ActivityDistribution {
	agg := providerquery.AggregateUsage(
		events,
		rangeValue,
		usagecost.TrendDay,
		providerquery.AggregateOptions{IncludeActivity: true},
		grokUsageFact,
	)
	return agg.ActivityDistribution
}

func sessionItem(session store.GrokSession, events []store.GrokUsageEvent) usagecost.SessionItem {
	var totals usagecost.UsageTotals
	if len(events) > 0 {
		totals, _ = providerquery.TotalsForEvents(events, grokUsageFact)
	}
	return sessionItemWithTotals(session, len(events), totals)
}

func sessionItemWithTotals(session store.GrokSession, eventCount int, totals usagecost.UsageTotals) usagecost.SessionItem {
	if eventCount == 0 {
		totals = providerquery.UnavailableSessionUsageTotals(session.LastActivityAtMS)
	}
	totals.TurnCount = providerquery.Known(session.RequestCount, basequery.NumericCount)
	cache := providerquery.CacheRate(totals)
	title, source, confidence, reason := sessionTitlePresentation(session)
	return usagecost.SessionItem{
		CacheHitRate: &cache,
		SessionID:    session.ExternalSessionID, DisplayTitle: title, TitleConfidence: confidence,
		TitleSource: source, TitleReason: reason,
		Project: usagecost.AttributionValue{
			ID: &session.ProjectKey, DisplayName: &session.ProjectDisplayName,
			Confidence: "high", Source: "grok_summary", Reason: "path_redacted",
		},
		Model: modelAttribution(session.ModelKey), Activity: "idle",
		LastActivityAt: providerquery.Known(session.LastActivityAtMS, basequery.NumericMilliseconds), Totals: totals,
	}
}

func sessionTitlePresentation(session store.GrokSession) (string, string, string, string) {
	if session.DisplayTitle == "" || session.TitleSource == "fallback" {
		title := session.DisplayTitle
		if title == "" {
			title = providerquery.FallbackSessionTitle(session.LastActivityAtMS)
		}
		return title, "fallback", "low", "data_source_not_provided"
	}
	return session.DisplayTitle, session.TitleSource, "high", "provider_metadata"
}

func modelAttribution(model *string) usagecost.AttributionValue {
	if model == nil || *model == "" {
		return usagecost.AttributionValue{Confidence: "unknown", Source: "missing", Reason: "data_source_not_provided"}
	}
	value := *model
	return usagecost.AttributionValue{ID: &value, DisplayName: &value, Confidence: "high", Source: "grok_summary", Reason: "provider_metadata"}
}

func grokSessionFilterMeta(session store.GrokSession) providerquery.SessionFilterMeta {
	return providerquery.SessionFilterMeta{
		SessionID:          session.ExternalSessionID,
		ProjectKey:         session.ProjectKey,
		ProjectDisplayName: session.ProjectDisplayName,
		ModelKey:           session.ModelKey,
		LastActivityAtMS:   session.LastActivityAtMS,
		Confidence:         "high",
	}
}

func filterSessions(sessions []store.GrokSession, rangeValue *basequery.UTCTimeRange) []store.GrokSession {
	return providerquery.FilterSlice(sessions, func(session store.GrokSession) bool {
		return rangeValue == nil || (session.LastActivityAtMS >= rangeValue.StartAtMS && session.LastActivityAtMS < rangeValue.EndAtMS)
	})
}

type grokProjectGroup = providerquery.ProjectGroup[store.GrokSession, store.GrokUsageEvent]

func projectGroups(sessions []store.GrokSession, events []store.GrokUsageEvent) []grokProjectGroup {
	return providerquery.GroupProjects(sessions, groupUsageBySession(events), grokSessionFilterMeta)
}

func projectItemWithTotals(group grokProjectGroup, totals usagecost.UsageTotals) usagecost.ProjectItem {
	totals.TurnCount = providerquery.Known(sessionRequestCount(group.Sessions), basequery.NumericCount)
	return usagecost.ProjectItem{
		DimensionKey: group.Key,
		Project: usagecost.AttributionValue{
			ID: &group.Key, DisplayName: &group.Name, Confidence: "high", Source: "grok_local", Reason: "path_redacted",
		},
		SessionCount: providerquery.Known(int64(len(group.Sessions)), basequery.NumericCount),
		Trend:        []usagecost.ProjectDailyPoint{}, Totals: totals,
	}
}

func groupUsageBySession(events []store.GrokUsageEvent) map[string][]store.GrokUsageEvent {
	result := make(map[string][]store.GrokUsageEvent)
	for _, event := range events {
		result[event.ExternalSessionID] = append(result[event.ExternalSessionID], event)
	}
	return result
}

func sessionRange(session store.GrokSession, timezone string) basequery.UTCTimeRange {
	return basequery.UTCTimeRange{StartAtMS: session.CreatedAtMS, EndAtMS: session.LastActivityAtMS + 1, TimeZone: timezone}
}

func sessionRequestCount(sessions []store.GrokSession) int64 {
	var count int64
	for _, session := range sessions {
		count += session.RequestCount
	}
	return count
}

func tokenTotal(events []store.GrokUsageEvent) int64 {
	var total int64
	for _, event := range events {
		if event.TotalTokens > 0 {
			total += event.TotalTokens
		} else {
			total += event.InputTokens + event.OutputTokens
		}
	}
	return total
}

func estimatedTotal(events []store.GrokUsageEvent) int64 {
	totals, ok := providerquery.TotalsForEvents(events, grokUsageFact)
	if !ok || totals.EstimatedUSDMicros.Value == nil {
		return 0
	}
	return *totals.EstimatedUSDMicros.Value
}

func snapshotMeta(snapshot store.GrokSnapshot, page *basequery.PageInfo) basequery.ResponseMeta {
	for _, source := range snapshot.Sources {
		if (source.SourceKey == SourceSummary || source.SourceKey == SourceUpdates) && (source.State != "available" || source.CoverageState != "exact") {
			return providerquery.PartialMeta(page)
		}
	}
	return providerquery.CompleteMeta(page)
}

func hasReportedCost(events []store.GrokUsageEvent) bool {
	for _, event := range events {
		if event.ReportedCostMicros != nil {
			return true
		}
	}
	return false
}

func hasEstimatedCost(events []store.GrokUsageEvent) bool {
	for _, event := range events {
		model := ""
		if event.ModelKey != nil {
			model = *event.ModelKey
		}
		if _, ok := pricing.EstimateGrokUsageCostAt(model, event.OccurredAtMS, event.InputTokens, event.CachedReadTokens, event.CacheCreationTokens, event.OutputTokens); ok {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	return providerquery.ContainsString(values, want)
}
