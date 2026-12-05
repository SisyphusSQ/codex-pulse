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
		OccurredAtMS:         event.OccurredAtMS,
		ExternalSessionID:    event.ExternalSessionID,
		ModelKey:             modelKey,
		InputTokens:          inputTotal,
		CachedInputTokens:    event.CachedReadTokens,
		OutputTokens:         event.OutputTokens,
		ReasoningTokens:      event.ReasoningTokens,
		TotalTokens:          totalTokens,
		ActivityTokens:       activityTokens,
		ActivityIncomplete:   !event.TotalKnown,
		CacheKnown:           event.CacheReadKnown && event.CacheWriteKnown,
		TotalKnown:           event.TotalKnown,
		OmitUnconfirmedTotal: true,
		ReasoningKnown:       event.ReasoningKnown,
		InputOutputKnown:     true,
		ReportedCostMicros:   event.ReportedCostMicros,
		EstimatedCostMicros:  cost,
		EstimatedOK:          ok,
		PricingSource:        pricingSource,
		PricingVersion:       pricingVersion,
	}
}

func sessionItemWithTotals(session store.DSHSession, eventCount int, totals usagecost.UsageTotals) usagecost.SessionItem {
	return sessionItemWithGaps(session, eventCount, totals, requestGaps{count: session.RequestCount - int64(eventCount)})
}

func sessionItemWithGaps(session store.DSHSession, eventCount int, totals usagecost.UsageTotals, gaps requestGaps) usagecost.SessionItem {
	if eventCount == 0 {
		totals = providerquery.UnavailableSessionUsageTotals(session.LastActivityAtMS)
	}
	applyRequestGaps(&totals, gaps, int64(eventCount))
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

// A session can have requests in the selected range and continue the next day.
func projectSessionsInRange(sessions []store.DSHSession, events []store.DSHUsageEvent, gaps map[string]requestGaps, r basequery.UTCTimeRange) []store.DSHSession {
	active := make(map[string]bool)
	for _, event := range events {
		active[event.ExternalSessionID] = true
	}
	return providerquery.FilterSlice(sessions, func(session store.DSHSession) bool {
		return active[session.ExternalSessionID] || gaps[session.ExternalSessionID].count > 0 || (session.LastActivityAtMS >= r.StartAtMS && session.LastActivityAtMS < r.EndAtMS)
	})
}

type dshProjectGroup = providerquery.ProjectGroup[store.DSHSession, store.DSHUsageEvent]

func projectGroups(sessions []store.DSHSession, events []store.DSHUsageEvent) []dshProjectGroup {
	return providerquery.GroupProjects(sessions, groupUsageBySession(events), dshSessionFilterMeta)
}

func projectItemWithTotals(group dshProjectGroup, totals usagecost.UsageTotals) usagecost.ProjectItem {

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

// A pre-v42 snapshot can prove a lifetime gap before its source file is
// rescanned. A narrower range cannot date that gap without the new timestamps.
type requestGaps struct {
	count   int64
	undated bool
}

func gapsInRange(snapshot store.DSHSnapshot, r basequery.UTCTimeRange) map[string]requestGaps {
	result := make(map[string]requestGaps)
	legacy := make(map[string]int64)
	for _, s := range snapshot.Sessions {
		if len(s.MissingUsageAtMS) == 0 {
			if s.LastActivityAtMS < r.StartAtMS || s.CreatedAtMS >= r.EndAtMS {
				continue
			}
			if s.CoverageState != "exact" && s.RequestCount > 0 {
				legacy[s.ExternalSessionID] = s.RequestCount
			}
			continue
		}
		var n int64
		for _, at := range s.MissingUsageAtMS {
			if at >= r.StartAtMS && at < r.EndAtMS {
				n++
			}
		}
		if n > 0 {
			result[s.ExternalSessionID] = requestGaps{count: n}
		}
	}
	if len(legacy) == 0 {
		return result
	}
	for _, event := range snapshot.UsageEvents {
		if _, ok := legacy[event.ExternalSessionID]; ok {
			legacy[event.ExternalSessionID]--
		}
	}
	for _, s := range snapshot.Sessions {
		if missing := legacy[s.ExternalSessionID]; missing > 0 {
			if s.CreatedAtMS >= r.StartAtMS && s.LastActivityAtMS < r.EndAtMS {
				result[s.ExternalSessionID] = requestGaps{count: missing}
			} else {
				result[s.ExternalSessionID] = requestGaps{undated: true}
			}
		}
	}
	return result
}

func summedGaps(sessions []store.DSHSession, byID map[string]requestGaps) requestGaps {
	var sum requestGaps
	for _, s := range sessions {
		g := byID[s.ExternalSessionID]
		sum.count += g.count
		sum.undated = sum.undated || g.undated
	}
	return sum
}

func applyRequestGaps(t *usagecost.UsageTotals, gaps requestGaps, recorded int64) {
	if gaps.undated {
		t.MissingUsageRequestCount = nil
		t.TurnCount = providerquery.Unknown(basequery.NumericCount, basequery.UnknownUnavailable)
		t.UnpricedTurnCount = providerquery.Unknown(basequery.NumericCount, basequery.UnknownUnavailable)
	} else {
		missing := gaps.count
		if t.MissingUsageRequestCount != nil {
			missing += *t.MissingUsageRequestCount
		}
		t.MissingUsageRequestCount = new(missing)
		t.TurnCount = providerquery.Known(recorded+gaps.count, basequery.NumericCount)
		if gaps.count > 0 && t.UnpricedTurnCount.Value != nil {
			t.UnpricedTurnCount = providerquery.Known(*t.UnpricedTurnCount.Value+gaps.count, basequery.NumericCount)
		}
	}
	if recorded == 0 && (gaps.count > 0 || gaps.undated) {
		unknown := providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		t.InputTokens, t.OutputTokens, t.CachedInputTokens, t.ReasoningTokens, t.TotalTokens = unknown, unknown, unknown, unknown, unknown
		t.EstimatedUSDMicros = providerquery.Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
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
