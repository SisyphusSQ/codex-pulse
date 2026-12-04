package dshprovider

import (
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func usageEventsInRange(events []store.DSHUsageEvent, rangeValue basequery.UTCTimeRange) []store.DSHUsageEvent {
	return providerquery.FilterSlice(events, func(event store.DSHUsageEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
}

func dshUsageFact(event store.DSHUsageEvent) providerquery.UsageFact {
	modelKey := ""
	if event.ModelKey != nil {
		modelKey = *event.ModelKey
	}
	inputTotal := event.InputTokens + event.CachedReadTokens + event.CacheCreationTokens
	totalTokens := event.TotalTokens
	if !event.TotalKnown {
		totalTokens = inputTotal + event.OutputTokens
	}
	activityTokens := event.TotalTokens
	if activityTokens == 0 {
		activityTokens = inputTotal + event.OutputTokens
	}
	cost, rate, ok := priceEvent(event)
	var pricingSource, pricingVersion string
	if ok {
		pricingSource = rate.SourceURL
		pricingVersion = rate.PricingVersion()
	}
	return providerquery.UsageFact{
		OccurredAtMS:        event.OccurredAtMS,
		ExternalSessionID:   event.ExternalSessionID,
		ModelKey:            modelKey,
		InputTokens:         inputTotal,
		CachedInputTokens:   event.CachedReadTokens,
		OutputTokens:        event.OutputTokens,
		ReasoningTokens:     event.ReasoningTokens,
		TotalTokens:         totalTokens,
		ActivityTokens:      activityTokens,
		ActivityIncomplete:  !event.TotalKnown,
		CacheKnown:          event.CacheReadKnown && event.CacheWriteKnown,
		TotalKnown:          event.TotalKnown,
		ReasoningKnown:      event.ReasoningKnown,
		InputOutputKnown:    true,
		ReportedCostMicros:  event.ReportedCostMicros,
		EstimatedCostMicros: cost,
		EstimatedOK:         ok,
		PricingSource:       pricingSource,
		PricingVersion:      pricingVersion,
	}
}

func sessionItem(session store.DSHSession, events []store.DSHUsageEvent) usagecost.SessionItem {
	var totals usagecost.UsageTotals
	if len(events) > 0 {
		totals, _ = providerquery.TotalsForEvents(events, dshUsageFact)
	}
	return sessionItemWithTotals(session, len(events), totals)
}

func sessionItemWithTotals(session store.DSHSession, eventCount int, totals usagecost.UsageTotals) usagecost.SessionItem {
	if eventCount == 0 {
		totals = providerquery.UnavailableSessionUsageTotals(session.LastActivityAtMS)
	}
	if session.RequestCount > int64(eventCount) {
		totals.InputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		totals.OutputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		totals.TotalTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		totals.CachedInputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		totals.EstimatedUSDMicros = providerquery.Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
	}
	markMissingUsage(&totals, []store.DSHSession{session})
	totals.TurnCount = providerquery.Known(session.RequestCount, basequery.NumericCount)
	cache := providerquery.CacheRate(totals)
	tp := providerquery.SessionThroughput(session.Throughput)

	title, source, confidence, reason := sessionTitlePresentation(session)
	return usagecost.SessionItem{
		CacheHitRate: &cache, Throughput: tp, SessionID: session.ExternalSessionID, DisplayTitle: title, TitleConfidence: confidence,
		TitleSource: source, TitleReason: reason,
		Project: usagecost.AttributionValue{
			ID: &session.ProjectKey, DisplayName: &session.ProjectDisplayName,
			Confidence: "high", Source: "dsh_summary", Reason: "path_redacted",
		},
		Model: modelAttribution(session.ModelKey), Activity: "idle",
		LastActivityAt: providerquery.Known(session.LastActivityAtMS, basequery.NumericMilliseconds), Totals: totals,
	}
}

func sessionTitlePresentation(session store.DSHSession) (string, string, string, string) {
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
	return usagecost.AttributionValue{ID: &value, DisplayName: &value, Confidence: "high", Source: "dsh_summary", Reason: "provider_metadata"}
}

func dshSessionFilterMeta(session store.DSHSession) providerquery.SessionFilterMeta {
	return providerquery.SessionFilterMeta{
		SessionID:          session.ExternalSessionID,
		ProjectKey:         session.ProjectKey,
		ProjectDisplayName: session.ProjectDisplayName,
		ModelKey:           session.ModelKey,
		LastActivityAtMS:   session.LastActivityAtMS,
		Confidence:         "high",
	}
}

func filterSessions(sessions []store.DSHSession, rangeValue *basequery.UTCTimeRange) []store.DSHSession {
	return providerquery.FilterSlice(sessions, func(session store.DSHSession) bool {
		return rangeValue == nil || (session.LastActivityAtMS >= rangeValue.StartAtMS && session.LastActivityAtMS < rangeValue.EndAtMS)
	})
}

type dshProjectGroup = providerquery.ProjectGroup[store.DSHSession, store.DSHUsageEvent]

func projectGroups(sessions []store.DSHSession, events []store.DSHUsageEvent) []dshProjectGroup {
	return providerquery.GroupProjects(sessions, groupUsageBySession(events), dshSessionFilterMeta)
}

func projectItemWithTotals(group dshProjectGroup, totals usagecost.UsageTotals) usagecost.ProjectItem {
	markMissingUsage(&totals, group.Sessions)
	return usagecost.ProjectItem{
		DimensionKey: group.Key,
		Project: usagecost.AttributionValue{
			ID: &group.Key, DisplayName: &group.Name, Confidence: "high", Source: "dsh_local", Reason: "path_redacted",
		},
		SessionCount: providerquery.Known(int64(len(group.Sessions)), basequery.NumericCount),
		Trend:        []usagecost.ProjectDailyPoint{}, Totals: totals,
	}
}

func groupUsageBySession(events []store.DSHUsageEvent) map[string][]store.DSHUsageEvent {
	result := make(map[string][]store.DSHUsageEvent)
	for _, event := range events {
		result[event.ExternalSessionID] = append(result[event.ExternalSessionID], event)
	}
	return result
}

func sessionRange(session store.DSHSession, timezone string) basequery.UTCTimeRange {
	return basequery.UTCTimeRange{StartAtMS: session.CreatedAtMS, EndAtMS: session.LastActivityAtMS + 1, TimeZone: timezone}
}

func sessionRequestCount(sessions []store.DSHSession) int64 {
	var count int64
	for _, session := range sessions {
		count += session.RequestCount
	}
	return count
}

func tokenTotal(events []store.DSHUsageEvent) int64 {
	var total int64
	for _, event := range events {
		if event.TotalKnown {
			total += event.TotalTokens
		} else {
			total += event.InputTokens + event.CachedReadTokens + event.CacheCreationTokens + event.OutputTokens
		}
	}
	return total
}

func estimatedTotal(events []store.DSHUsageEvent) int64 {
	totals, ok := providerquery.TotalsForEvents(events, dshUsageFact)
	if !ok || totals.EstimatedUSDMicros.Value == nil {
		return 0
	}
	return *totals.EstimatedUSDMicros.Value
}

func snapshotMeta(snapshot store.DSHSnapshot, page *basequery.PageInfo) basequery.ResponseMeta {
	for _, source := range snapshot.Sources {
		if source.State != "available" || source.CoverageState != "exact" {
			return providerquery.PartialMeta(page)
		}
	}
	for _, session := range snapshot.Sessions {
		if session.CoverageState != "exact" {
			return providerquery.PartialMeta(page)
		}
	}
	return providerquery.CompleteMeta(page)
}

func markMissingUsage(totals *usagecost.UsageTotals, sessions []store.DSHSession) {
	for _, session := range sessions {
		if session.CoverageState != "exact" {
			totals.InputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
			totals.OutputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
			totals.CachedInputTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
			totals.ReasoningTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
			totals.TotalTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
			totals.EstimatedUSDMicros = providerquery.Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
			return
		}
	}
}

func hasReportedCost(events []store.DSHUsageEvent) bool {
	for _, event := range events {
		if event.ReportedCostMicros != nil {
			return true
		}
	}
	return false
}

func hasEstimatedCost(events []store.DSHUsageEvent) bool {
	for _, event := range events {
		if _, _, ok := priceEvent(event); ok {
			return true
		}
	}
	return false
}

func priceEvent(event store.DSHUsageEvent) (int64, pricing.DSHRate, bool) {
	if event.ModelKey == nil || event.StartedAtMS == nil || !event.CacheReadKnown || !event.CacheWriteKnown {
		return 0, pricing.DSHRate{}, false
	}
	at := *event.StartedAtMS
	rate, ok := pricing.DSHRateAt(event.ModelProvider, *event.ModelKey, at)
	if !ok {
		return 0, pricing.DSHRate{}, false
	}
	cost, ok := pricing.EstimateDSHCost(rate, event.InputTokens, event.CachedReadTokens, event.CacheCreationTokens, event.OutputTokens)
	return cost, rate, ok
}

func estimateEvent(event store.DSHUsageEvent) (int64, bool) {
	cost, _, ok := priceEvent(event)
	return cost, ok
}

func totalsForUsageEvents(events []store.DSHUsageEvent) (usagecost.UsageTotals, bool) {
	return providerquery.TotalsForEvents(events, dshUsageFact)
}

func activityDistribution(events []store.DSHUsageEvent, rangeValue basequery.UTCTimeRange) usagecost.ActivityDistribution {
	agg := providerquery.AggregateUsage(
		events,
		rangeValue,
		usagecost.TrendDay,
		providerquery.AggregateOptions{IncludeActivity: true},
		dshUsageFact,
	)
	if agg.ActivityDistribution == nil {
		return usagecost.ActivityDistribution{}
	}
	return *agg.ActivityDistribution
}
