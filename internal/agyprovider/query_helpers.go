package agyprovider

import (
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func usageEventsInRange(events []store.AGYUsageEvent, rangeValue basequery.UTCTimeRange) []store.AGYUsageEvent {
	return providerquery.FilterSlice(events, func(event store.AGYUsageEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
}

// agyUsageFact 将单条 AGY 用量事件归一化为 providerquery.UsageFact（仅定价一次）：
// input_tokens = uncached_input + cache_read，cached_input_tokens = cache_read，
// output_tokens = outputTokens，reasoning_tokens = thinkingOutputTokens（output 子集），
// total_tokens = uncached_input + cache_read + outputTokens。
func agyUsageFact(event store.AGYUsageEvent) providerquery.UsageFact {
	modelKey := ""
	if event.ModelKey != nil {
		modelKey = *event.ModelKey
	}
	totalTokens := event.TotalTokens
	if !event.TotalKnown {
		totalTokens = event.UncachedInputTokens + event.CacheReadTokens + event.OutputTokens
	}
	cost, rate, ok := priceEvent(event)
	var pricingSource, pricingVersion string
	if ok {
		pricingSource = pricing.AGYPriceSource
		pricingVersion = rate.PricingVersion()
	}
	return providerquery.UsageFact{
		OccurredAtMS:        event.OccurredAtMS,
		ExternalSessionID:   event.ExternalSessionID,
		ModelKey:            modelKey,
		InputTokens:         event.UncachedInputTokens + event.CacheReadTokens,
		CachedInputTokens:   event.CacheReadTokens,
		OutputTokens:        event.OutputTokens,
		ReasoningTokens:     event.ReasoningTokens,
		TotalTokens:         totalTokens,
		ActivityTokens:      totalTokens,
		ActivityIncomplete:  !event.TotalKnown,
		CacheKnown:          event.CacheReadKnown,
		TotalKnown:          event.TotalKnown,
		ReasoningKnown:      event.ReasoningKnown,
		InputOutputKnown:    true,
		EstimatedCostMicros: cost,
		EstimatedOK:         ok,
		PricingSource:       pricingSource,
		PricingVersion:      pricingVersion,
	}
}

func sessionItem(session store.AGYSession, events []store.AGYUsageEvent) usagecost.SessionItem {
	var totals usagecost.UsageTotals
	if len(events) > 0 {
		totals, _ = providerquery.TotalsForEvents(events, agyUsageFact)
	}
	return sessionItemWithTotals(session, len(events), totals)
}

func sessionItemWithTotals(session store.AGYSession, eventCount int, totals usagecost.UsageTotals) usagecost.SessionItem {
	if eventCount == 0 {
		totals = providerquery.UnavailableSessionUsageTotals(session.LastActivityAtMS)
	}
	totals.TurnCount = providerquery.Known(session.RequestCount, basequery.NumericCount)
	cache := providerquery.CacheRate(totals)
	tp := providerquery.SessionThroughput(session.Throughput)

	title, source, confidence, reason := sessionTitlePresentation(session)
	projConfidence, projReason := projectAttributionMeta(session.ProjectSource)
	return usagecost.SessionItem{
		CacheHitRate:    &cache,
		Throughput:      tp,
		SessionID:       session.ExternalSessionID,
		DisplayTitle:    title,
		TitleConfidence: confidence,
		TitleSource:     source,
		TitleReason:     reason,
		Project: usagecost.AttributionValue{
			ID:          &session.ProjectKey,
			DisplayName: &session.ProjectDisplayName,
			Confidence:  projConfidence,
			Source:      session.ProjectSource,
			Reason:      projReason,
		},
		Model:          modelAttribution(session.ModelKey),
		Activity:       "idle",
		LastActivityAt: providerquery.Known(session.LastActivityAtMS, basequery.NumericMilliseconds),
		Totals:         totals,
	}
}

func projectAttributionMeta(projectSource string) (confidence, reason string) {
	switch projectSource {
	case "workspace":
		return "high", "path_redacted"
	case "inherited_parent":
		return "medium", "inherited_parent"
	default:
		return "low", "data_source_not_provided"
	}
}

func sessionTitlePresentation(session store.AGYSession) (string, string, string, string) {
	if session.DisplayTitle == "" || session.TitleSource == "fallback" {
		title := session.DisplayTitle
		if title == "" {
			title = providerquery.FallbackSessionTitle(session.LastActivityAtMS)
		}
		return title, "fallback", "low", sessionRoleReason(session.SessionRole, "data_source_not_provided")
	}
	return session.DisplayTitle, session.TitleSource, "high", sessionRoleReason(session.SessionRole, "provider_metadata")
}

func sessionRoleReason(role, fallback string) string {
	switch role {
	case "subagent", "swarm_worker", "side_question":
		return "role:" + role
	default:
		return fallback
	}
}

func modelAttribution(model *string) usagecost.AttributionValue {
	if model == nil || *model == "" {
		return usagecost.AttributionValue{Confidence: "unknown", Source: "missing", Reason: "data_source_not_provided"}
	}
	value := *model
	_, display := pricing.ResolveAGYModelID(value, "")
	if display == "" {
		display = value
	}
	return usagecost.AttributionValue{
		ID:          &value,
		DisplayName: &display,
		Confidence:  "high",
		Source:      "agy_step_metadata",
		Reason:      "provider_metadata",
	}
}

func agySessionFilterMeta(session store.AGYSession) providerquery.SessionFilterMeta {
	conf, _ := projectAttributionMeta(session.ProjectSource)
	return providerquery.SessionFilterMeta{
		SessionID:          session.ExternalSessionID,
		ProjectKey:         session.ProjectKey,
		ProjectDisplayName: session.ProjectDisplayName,
		ModelKey:           session.ModelKey,
		LastActivityAtMS:   session.LastActivityAtMS,
		Confidence:         conf,
	}
}

func filterSessions(sessions []store.AGYSession, rangeValue *basequery.UTCTimeRange) []store.AGYSession {
	return providerquery.FilterSlice(sessions, func(session store.AGYSession) bool {
		return rangeValue == nil || (session.LastActivityAtMS >= rangeValue.StartAtMS && session.LastActivityAtMS < rangeValue.EndAtMS)
	})
}

type agyProjectGroup = providerquery.ProjectGroup[store.AGYSession, store.AGYUsageEvent]

func projectGroups(sessions []store.AGYSession, events []store.AGYUsageEvent) []agyProjectGroup {
	return providerquery.GroupProjects(sessions, groupUsageBySession(events), agySessionFilterMeta)
}

func projectItemWithTotals(group agyProjectGroup, totals usagecost.UsageTotals) usagecost.ProjectItem {
	source := group.Sessions[0].ProjectSource
	for _, session := range group.Sessions {
		if session.ProjectSource == "workspace" {
			source = session.ProjectSource
			break
		}
	}
	conf, reason := projectAttributionMeta(source)
	return usagecost.ProjectItem{
		DimensionKey: group.Key,
		Project: usagecost.AttributionValue{
			ID:          &group.Key,
			DisplayName: &group.Name,
			Confidence:  conf,
			Source:      "agy_local",
			Reason:      reason,
		},
		SessionCount: providerquery.Known(int64(len(group.Sessions)), basequery.NumericCount),
		Trend:        []usagecost.ProjectDailyPoint{},
		Totals:       totals,
	}
}

func groupUsageBySession(events []store.AGYUsageEvent) map[string][]store.AGYUsageEvent {
	result := make(map[string][]store.AGYUsageEvent)
	for _, event := range events {
		result[event.ExternalSessionID] = append(result[event.ExternalSessionID], event)
	}
	return result
}

func sessionRange(session store.AGYSession, timezone string) basequery.UTCTimeRange {
	return basequery.UTCTimeRange{StartAtMS: session.CreatedAtMS, EndAtMS: session.LastActivityAtMS + 1, TimeZone: timezone}
}

func sessionRequestCount(sessions []store.AGYSession) int64 {
	var count int64
	for _, session := range sessions {
		count += session.RequestCount
	}
	return count
}

func tokenTotal(events []store.AGYUsageEvent) int64 {
	var total int64
	for _, event := range events {
		if event.TotalKnown {
			total += event.TotalTokens
		} else {
			total += event.UncachedInputTokens + event.CacheReadTokens + event.OutputTokens
		}
	}
	return total
}

func estimatedTotal(events []store.AGYUsageEvent) int64 {
	totals, ok := providerquery.TotalsForEvents(events, agyUsageFact)
	if !ok || totals.EstimatedUSDMicros.Value == nil {
		return 0
	}
	return *totals.EstimatedUSDMicros.Value
}

func snapshotMeta(snapshot store.AGYSnapshot, page *basequery.PageInfo) basequery.ResponseMeta {
	for _, source := range snapshot.Sources {
		if source.State == "not_configured" {
			continue
		}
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

func hasEstimatedCost(events []store.AGYUsageEvent) bool {
	for _, event := range events {
		if _, _, ok := priceEvent(event); ok {
			return true
		}
	}
	return false
}

func priceEvent(event store.AGYUsageEvent) (int64, pricing.AGYRate, bool) {
	if event.ModelKey == nil || !event.CacheReadKnown {
		return 0, pricing.AGYRate{}, false
	}
	at := event.OccurredAtMS
	if event.StartedAtMS != nil && *event.StartedAtMS > 0 {
		at = *event.StartedAtMS
	}
	rate, ok := pricing.AGYRateAt(*event.ModelKey, at)
	if !ok {
		return 0, pricing.AGYRate{}, false
	}
	cost, ok := pricing.EstimateAGYCost(rate, event.UncachedInputTokens, event.CacheReadTokens, event.OutputTokens)
	return cost, rate, ok
}
