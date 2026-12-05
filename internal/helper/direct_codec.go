package helper

import (
	"fmt"
	"math"

	corev1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/core/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	quotaquery "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/dashboardsummary"
	"github.com/SisyphusSQ/codex-pulse/internal/query/runtimeinfo"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func encodeDirectUsageCostResponse(source usagecost.UsageCostResponse) (*corev1.UsageCostResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	totals, err := directUsageTotals(source.Totals)
	if err != nil {
		return nil, err
	}
	trend, err := directTrendPoints(source.Trend)
	if err != nil {
		return nil, err
	}
	unpricedReasons, err := directReasonCounts(source.UnpricedReasons)
	if err != nil {
		return nil, err
	}
	models, err := directUsageModelItems(source.Models)
	if err != nil {
		return nil, err
	}
	activityDist, err := directActivityDistribution(source.ActivityDistribution)
	if err != nil {
		return nil, err
	}
	reportedUSD, err := directOptionalNumericValue(source.ReportedUSDMicros)
	if err != nil {
		return nil, err
	}
	dataAsOf, err := directOptionalNumericValue(source.DataAsOfMS)
	if err != nil {
		return nil, err
	}
	cursorFee, err := directOptionalNumericValue(source.CursorTokenFeeUSDMicros)
	if err != nil {
		return nil, err
	}
	cursorBilling, err := directCursorBillingSummary(source.CursorBilling)
	if err != nil {
		return nil, err
	}
	cursorPools, err := directCursorUsagePools(source.CursorUsagePools)
	if err != nil {
		return nil, err
	}
	cacheHitRate, err := directOptionalFloat64(source.CacheHitRate)
	if err != nil {
		return nil, err
	}
	return &corev1.UsageCostResponse{
		Meta:                    meta,
		Range:                   directUTCTimeRange(source.Range),
		ReportingTimeZone:       source.ReportingTimeZone,
		PricingSource:           directOptionalNamedString(source.PricingSource),
		Currency:                directOptionalNamedString(source.Currency),
		PricingVersions:         directCloneStrings(source.PricingVersions),
		Totals:                  totals,
		Trend:                   trend,
		UnpricedReasons:         unpricedReasons,
		DegradedReason:          directOptionalNamedString(source.DegradedReason),
		Models:                  models,
		ActivityDistribution:    activityDist,
		ProviderContext:         directProviderContext(source.ProviderContext),
		ReportedUsdMicros:       reportedUSD,
		DataAsOfMs:              dataAsOf,
		ReportedCostSource:      directOptionalNamedString(source.ReportedCostSource),
		CursorTokenFeeUsdMicros: cursorFee,
		CursorBilling:           cursorBilling,
		CursorUsagePools:        cursorPools,
		ActivitySummary:         directActivitySummary(source.ActivitySummary),
		CacheHitRate:            cacheHitRate,
	}, nil
}

func encodeDirectDashboardSummaryResponse(source dashboardsummary.Response) (*corev1.DashboardSummaryResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	totalTokens, err := directNumericValue(source.Totals.TotalTokens)
	if err != nil {
		return nil, err
	}
	estimatedUSD, err := directNumericValue(source.Totals.EstimatedUSDMicros)
	if err != nil {
		return nil, err
	}
	activeProviders, err := directNumericValue(source.Totals.ActiveProviderCount)
	if err != nil {
		return nil, err
	}
	providers, err := directDashboardProviderSlices(source.Providers)
	if err != nil {
		return nil, err
	}
	trend, err := directDashboardTrendPoints(source.Trend)
	if err != nil {
		return nil, err
	}
	distribution, err := directDashboardProviderShares(source.Distribution)
	if err != nil {
		return nil, err
	}
	models, err := directDashboardModelItems(source.Models)
	if err != nil {
		return nil, err
	}
	quotas, err := directDashboardQuotaCards(source.Quotas)
	if err != nil {
		return nil, err
	}
	activity, err := directDashboardTrendPoints(source.Activity)
	if err != nil {
		return nil, err
	}
	var activityCoverage []*corev1.DashboardSummaryActivityProviderCoverage
	if len(source.ActivityProviderCoverage) > 0 {
		activityCoverage = make([]*corev1.DashboardSummaryActivityProviderCoverage, len(source.ActivityProviderCoverage))
		for i, item := range source.ActivityProviderCoverage {
			activityCoverage[i] = &corev1.DashboardSummaryActivityProviderCoverage{
				Provider:      item.Provider,
				CoverageState: string(item.CoverageState),
			}
		}
	}
	return &corev1.DashboardSummaryResponse{
		Meta:              meta,
		Range:             directUTCTimeRange(source.Range),
		ReportingTimeZone: source.ReportingTimeZone,
		Coverage: &corev1.DashboardSummaryCoverage{
			KnownProviderCount:     source.Coverage.KnownProviderCount,
			TotalProviderCount:     source.Coverage.TotalProviderCount,
			TokenState:             string(source.Coverage.TokenState),
			CostState:              string(source.Coverage.CostState),
			OverallState:           string(source.Coverage.OverallState),
			KnownCostProviderCount: source.Coverage.KnownCostProviderCount,
		},
		Totals: &corev1.DashboardSummaryTotals{
			TotalTokens:         totalTokens,
			EstimatedUsdMicros:  estimatedUSD,
			ActiveProviderCount: activeProviders,
		},
		Providers:                providers,
		Trend:                    trend,
		Distribution:             distribution,
		Models:                   models,
		Quotas:                   quotas,
		UsageGeneration:          source.UsageGeneration,
		QuotaGeneration:          source.QuotaGeneration,
		ActivityRange:            directUTCTimeRange(source.ActivityRange),
		ActivityCoverageState:    string(source.ActivityCoverageState),
		Activity:                 activity,
		ActivityProviderCoverage: activityCoverage,
		ActivitySummary:          directActivitySummary(source.ActivitySummary),
	}, nil
}

func encodeDirectQuotaCurrentResponse(source runtimeinfo.QuotaCurrentResponse) (*corev1.QuotaCurrentResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	current, err := directCurrentQuota(source.Current)
	if err != nil {
		return nil, err
	}
	return &corev1.QuotaCurrentResponse{
		Meta:              meta,
		Current:           current,
		ProviderContext:   directProviderContext(source.ProviderContext),
		DisplayPools:      directQuotaDisplayPools(source.DisplayPools),
		TightestWindowKey: directOptionalNamedString(source.TightestWindowKey),
	}, nil
}

func encodeDirectQuotaPaceResponse(source runtimeinfo.QuotaPaceResponse) (*corev1.QuotaPaceResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	pace, err := directCurrentQuotaPace(source.Pace)
	if err != nil {
		return nil, err
	}
	return &corev1.QuotaPaceResponse{
		Meta:            meta,
		Pace:            pace,
		ProviderContext: directProviderContext(source.ProviderContext),
	}, nil
}

func encodeDirectSessionListResponse(source usagecost.SessionListResponse) (*corev1.SessionListResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	var items []*corev1.SessionItem
	if len(source.Items) > 0 {
		items = make([]*corev1.SessionItem, len(source.Items))
		for i, item := range source.Items {
			mapped, err := directSessionItem(item)
			if err != nil {
				return nil, err
			}
			items[i] = mapped
		}
	}
	matchedCount, err := directNumericValue(source.MatchedCount)
	if err != nil {
		return nil, err
	}
	matchedTotals, err := directUsageTotals(source.MatchedTotals)
	if err != nil {
		return nil, err
	}
	pageTotals, err := directUsageTotals(source.PageTotals)
	if err != nil {
		return nil, err
	}
	return &corev1.SessionListResponse{
		Meta:            meta,
		PricingSource:   directOptionalNamedString(source.PricingSource),
		Currency:        directOptionalNamedString(source.Currency),
		Items:           items,
		MatchedCount:    matchedCount,
		MatchedTotals:   matchedTotals,
		PageTotals:      pageTotals,
		DegradedReason:  directOptionalNamedString(source.DegradedReason),
		ProviderContext: directProviderContext(source.ProviderContext),
	}, nil
}

func encodeDirectProjectListResponse(source usagecost.ProjectListResponse) (*corev1.ProjectListResponse, error) {
	meta, err := directResponseMeta(source.Meta)
	if err != nil {
		return nil, err
	}
	var items []*corev1.ProjectItem
	if len(source.Items) > 0 {
		items = make([]*corev1.ProjectItem, len(source.Items))
		for i, item := range source.Items {
			mapped, err := directProjectItem(item)
			if err != nil {
				return nil, err
			}
			items[i] = mapped
		}
	}
	matchedCount, err := directNumericValue(source.MatchedCount)
	if err != nil {
		return nil, err
	}
	globalTotals, err := directUsageTotals(source.GlobalTotals)
	if err != nil {
		return nil, err
	}
	matchedTotals, err := directUsageTotals(source.MatchedTotals)
	if err != nil {
		return nil, err
	}
	pageTotals, err := directUsageTotals(source.PageTotals)
	if err != nil {
		return nil, err
	}
	return &corev1.ProjectListResponse{
		Meta:              meta,
		Range:             directUTCTimeRange(source.Range),
		ReportingTimeZone: source.ReportingTimeZone,
		PricingSource:     directOptionalNamedString(source.PricingSource),
		Currency:          directOptionalNamedString(source.Currency),
		PricingVersions:   directCloneStrings(source.PricingVersions),
		Items:             items,
		MatchedCount:      matchedCount,
		GlobalTotals:      globalTotals,
		MatchedTotals:     matchedTotals,
		PageTotals:        pageTotals,
		ProviderContext:   directProviderContext(source.ProviderContext),
	}, nil
}

func directNumericValue(v basequery.NumericValue) (*corev1.NumericValue, error) {
	if err := v.Validate(); err != nil {
		return nil, fmt.Errorf("%w: validate numeric presence: %w", core.ErrProtoMapping, err)
	}
	out := &corev1.NumericValue{Unit: string(v.Unit)}
	if v.Value != nil {
		val := *v.Value
		out.Value = &val
	}
	if v.UnknownReason != nil {
		reason := string(*v.UnknownReason)
		out.UnknownReason = &reason
	}
	return out, nil
}

func directOptionalNumericValue(v *basequery.NumericValue) (*corev1.NumericValue, error) {
	if v == nil {
		return nil, nil
	}
	return directNumericValue(*v)
}

func directFloat64(v float64) (float64, error) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("%w: non-finite float64", core.ErrProtoMapping)
	}
	return v, nil
}

func directOptionalFloat64(v *float64) (*float64, error) {
	if v == nil {
		return nil, nil
	}
	val, err := directFloat64(*v)
	if err != nil {
		return nil, err
	}
	return &val, nil
}

func directInt32(v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, fmt.Errorf("%w: int32 overflow", core.ErrProtoMapping)
	}
	return int32(v), nil
}

func directOptionalNamedString[T ~string](v *T) *string {
	if v == nil {
		return nil
	}
	s := string(*v)
	return &s
}

func directOptionalNonEmptyString[T ~string](v T) *string {
	if v == "" {
		return nil
	}
	s := string(v)
	return &s
}

func directOptionalInt64(v *int64) *int64 {
	if v == nil {
		return nil
	}
	val := *v
	return &val
}

func directOptionalBool(v *bool) *bool {
	if v == nil {
		return nil
	}
	val := *v
	return &val
}

func directCloneStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func directPageInfo(page *basequery.PageInfo) (*corev1.PageInfo, error) {
	if page == nil {
		return nil, nil
	}
	limit, err := directInt32(page.Limit)
	if err != nil {
		return nil, err
	}
	return &corev1.PageInfo{
		Limit:      limit,
		HasMore:    page.HasMore,
		NextCursor: directOptionalNamedString(page.NextCursor),
	}, nil
}

func directResponseMeta(meta basequery.ResponseMeta) (*corev1.ResponseMeta, error) {
	page, err := directPageInfo(meta.Page)
	if err != nil {
		return nil, err
	}
	var issues []*corev1.Issue
	if len(meta.Issues) > 0 {
		issues = make([]*corev1.Issue, len(meta.Issues))
		for i, issue := range meta.Issues {
			issues[i] = &corev1.Issue{
				Code:       string(issue.Code),
				MessageKey: issue.MessageKey,
				Retryable:  issue.Retryable,
			}
		}
	}
	return &corev1.ResponseMeta{
		Version: meta.Version,
		Status:  string(meta.Status),
		Page:    page,
		Issues:  issues,
	}, nil
}

func directUTCTimeRange(r basequery.UTCTimeRange) *corev1.UTCTimeRange {
	return &corev1.UTCTimeRange{
		StartAtMs: r.StartAtMS,
		EndAtMs:   r.EndAtMS,
		TimeZone:  r.TimeZone,
	}
}

func directProviderContext(ctx agentprovider.Context) *corev1.ProviderContext {
	var coverage []*corev1.ProviderCoverage
	if len(ctx.Coverage) > 0 {
		coverage = make([]*corev1.ProviderCoverage, len(ctx.Coverage))
		for i, item := range ctx.Coverage {
			coverage[i] = &corev1.ProviderCoverage{
				Capability: item.Capability,
				State:      item.State,
				Source:     item.Source,
				Reason:     item.Reason,
				ItemCount:  directOptionalInt64(item.ItemCount),
			}
		}
	}
	return &corev1.ProviderContext{
		EffectiveProvider: ctx.EffectiveProvider,
		Sources:           directCloneStrings(ctx.Sources),
		Capabilities:      directCloneStrings(ctx.Capabilities),
		Coverage:          coverage,
	}
}

func directAttributionValue(v usagecost.AttributionValue) *corev1.AttributionValue {
	return &corev1.AttributionValue{
		Id:          directOptionalNamedString(v.ID),
		DisplayName: directOptionalNamedString(v.DisplayName),
		Confidence:  v.Confidence,
		Source:      v.Source,
		Reason:      v.Reason,
	}
}

func directUsageTotals(t usagecost.UsageTotals) (*corev1.UsageTotals, error) {
	turnCount, err := directNumericValue(t.TurnCount)
	if err != nil {
		return nil, err
	}
	inputTokens, err := directNumericValue(t.InputTokens)
	if err != nil {
		return nil, err
	}
	cachedInputTokens, err := directNumericValue(t.CachedInputTokens)
	if err != nil {
		return nil, err
	}
	outputTokens, err := directNumericValue(t.OutputTokens)
	if err != nil {
		return nil, err
	}
	reasoningTokens, err := directNumericValue(t.ReasoningTokens)
	if err != nil {
		return nil, err
	}
	totalTokens, err := directNumericValue(t.TotalTokens)
	if err != nil {
		return nil, err
	}
	estimatedUSD, err := directNumericValue(t.EstimatedUSDMicros)
	if err != nil {
		return nil, err
	}
	pricedTurns, err := directNumericValue(t.PricedTurnCount)
	if err != nil {
		return nil, err
	}
	unpricedTurns, err := directNumericValue(t.UnpricedTurnCount)
	if err != nil {
		return nil, err
	}
	firstActivity, err := directNumericValue(t.FirstActivityAtMS)
	if err != nil {
		return nil, err
	}
	lastActivity, err := directNumericValue(t.LastActivityAtMS)
	if err != nil {
		return nil, err
	}
	return &corev1.UsageTotals{
		MissingUsageRequestCount: t.MissingUsageRequestCount,
		TurnCount:                turnCount,
		InputTokens:              inputTokens,
		CachedInputTokens:        cachedInputTokens,
		OutputTokens:             outputTokens,
		ReasoningTokens:          reasoningTokens,
		TotalTokens:              totalTokens,
		EstimatedUsdMicros:       estimatedUSD,
		PricedTurnCount:          pricedTurns,
		UnpricedTurnCount:        unpricedTurns,
		FirstActivityAtMs:        firstActivity,
		LastActivityAtMs:         lastActivity,
	}, nil
}

func directTrendPoints(points []usagecost.TrendPoint) ([]*corev1.TrendPoint, error) {
	if len(points) == 0 {
		return nil, nil
	}
	out := make([]*corev1.TrendPoint, len(points))
	for i, point := range points {
		startAt, err := directNumericValue(point.StartAtMS)
		if err != nil {
			return nil, err
		}
		endAt, err := directNumericValue(point.EndAtMS)
		if err != nil {
			return nil, err
		}
		totals, err := directUsageTotals(point.Totals)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.TrendPoint{
			Key:       point.Key,
			StartAtMs: startAt,
			EndAtMs:   endAt,
			Totals:    totals,
		}
		if breakdown := point.ModelBreakdown; breakdown != nil {
			segments := make([]*corev1.ModelTrendSegment, len(breakdown.Segments))
			for j, s := range breakdown.Segments {
				segments[j] = &corev1.ModelTrendSegment{ModelKey: s.ModelKey, DisplayName: s.DisplayName, Tokens: s.Tokens}
			}
			out[i].ModelBreakdown = &corev1.ModelTrendBreakdown{Available: breakdown.Available, Segments: segments}
		}
	}
	return out, nil
}

func directReasonCounts(reasons []usagecost.ReasonCount) ([]*corev1.ReasonCount, error) {
	if len(reasons) == 0 {
		return nil, nil
	}
	out := make([]*corev1.ReasonCount, len(reasons))
	for i, item := range reasons {
		count, err := directNumericValue(item.Count)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.ReasonCount{
			Reason: string(item.Reason),
			Count:  count,
		}
	}
	return out, nil
}

func directUsageModelItems(items []usagecost.UsageModelItem) ([]*corev1.UsageModelItem, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]*corev1.UsageModelItem, len(items))
	for i, item := range items {
		totals, err := directUsageTotals(item.Totals)
		if err != nil {
			return nil, err
		}
		trend, err := directTrendPoints(item.Trend)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.UsageModelItem{
			DimensionKey: item.DimensionKey,
			Model:        directAttributionValue(item.Model),
			Totals:       totals,
			Trend:        trend,
		}
	}
	return out, nil
}

func directActivityMetrics(m usagecost.ActivityMetrics) (*corev1.ActivityMetrics, error) {
	tokens, err := directNumericValue(m.TotalTokens)
	if err != nil {
		return nil, err
	}
	sessions, err := directNumericValue(m.SessionCount)
	if err != nil {
		return nil, err
	}
	return &corev1.ActivityMetrics{
		TotalTokens:  tokens,
		SessionCount: sessions,
	}, nil
}

func directActivityDistribution(d *usagecost.ActivityDistribution) (*corev1.ActivityDistribution, error) {
	if d == nil {
		return nil, nil
	}
	var timeline []*corev1.ActivityTimelinePoint
	if len(d.Timeline) > 0 {
		timeline = make([]*corev1.ActivityTimelinePoint, len(d.Timeline))
		for i, pt := range d.Timeline {
			startAt, err := directNumericValue(pt.StartAtMS)
			if err != nil {
				return nil, err
			}
			endAt, err := directNumericValue(pt.EndAtMS)
			if err != nil {
				return nil, err
			}
			metrics, err := directActivityMetrics(pt.Metrics)
			if err != nil {
				return nil, err
			}
			timeline[i] = &corev1.ActivityTimelinePoint{
				StartAtMs: startAt,
				EndAtMs:   endAt,
				Metrics:   metrics,
			}
		}
	}
	var weekdayHours []*corev1.ActivityWeekdayHourPoint
	if len(d.WeekdayHours) > 0 {
		weekdayHours = make([]*corev1.ActivityWeekdayHourPoint, len(d.WeekdayHours))
		for i, pt := range d.WeekdayHours {
			weekday, err := directInt32(pt.Weekday)
			if err != nil {
				return nil, err
			}
			hour, err := directInt32(pt.Hour)
			if err != nil {
				return nil, err
			}
			metrics, err := directActivityMetrics(pt.Metrics)
			if err != nil {
				return nil, err
			}
			weekdayHours[i] = &corev1.ActivityWeekdayHourPoint{
				Weekday: weekday,
				Hour:    hour,
				Metrics: metrics,
			}
		}
	}
	return &corev1.ActivityDistribution{
		TimelineGranularity:   string(d.TimelineGranularity),
		Timeline:              timeline,
		WeekdayHours:          weekdayHours,
		TimelineBucketMinutes: d.TimelineBucketMinutes,
	}, nil
}

func directActivitySummary(s *usagecost.ActivitySummary) *corev1.ActivitySummary {
	if s == nil {
		return nil
	}
	return &corev1.ActivitySummary{
		ActiveDays:             s.ActiveDays,
		CurrentStreakDays:      s.CurrentStreakDays,
		LongestStreakDays:      s.LongestStreakDays,
		TotalDays:              s.TotalDays,
		TotalTokens:            directOptionalInt64(s.TotalTokens),
		AverageActiveDayTokens: directOptionalInt64(s.AverageActiveDayTokens),
		PeakDayDate:            directOptionalNamedString(s.PeakDayDate),
		PeakDayTokens:          directOptionalInt64(s.PeakDayTokens),
	}
}

func directCursorBillingSummary(b *usagecost.CursorBillingSummary) (*corev1.CursorBillingSummary, error) {
	if b == nil {
		return nil, nil
	}
	cycleStart, err := directNumericValue(b.BillingCycleStartAtMS)
	if err != nil {
		return nil, err
	}
	cycleEnd, err := directNumericValue(b.BillingCycleEndAtMS)
	if err != nil {
		return nil, err
	}
	totalSpend, err := directNumericValue(b.TotalSpendUSDMicros)
	if err != nil {
		return nil, err
	}
	included, err := directNumericValue(b.IncludedUSDMicros)
	if err != nil {
		return nil, err
	}
	bonus, err := directNumericValue(b.BonusUSDMicros)
	if err != nil {
		return nil, err
	}
	remaining, err := directNumericValue(b.RemainingUSDMicros)
	if err != nil {
		return nil, err
	}
	limit, err := directNumericValue(b.LimitUSDMicros)
	if err != nil {
		return nil, err
	}
	return &corev1.CursorBillingSummary{
		BillingCycleStartAtMs: cycleStart,
		BillingCycleEndAtMs:   cycleEnd,
		TotalSpendUsdMicros:   totalSpend,
		IncludedUsdMicros:     included,
		BonusUsdMicros:        bonus,
		RemainingUsdMicros:    remaining,
		LimitUsdMicros:        limit,
	}, nil
}

func directCursorUsagePools(pools []usagecost.CursorUsagePoolSummary) ([]*corev1.CursorUsagePoolSummary, error) {
	if len(pools) == 0 {
		return nil, nil
	}
	out := make([]*corev1.CursorUsagePoolSummary, len(pools))
	for i, pool := range pools {
		totals, err := directUsageTotals(pool.Totals)
		if err != nil {
			return nil, err
		}
		reported, err := directNumericValue(pool.ReportedUSDMicros)
		if err != nil {
			return nil, err
		}
		tokenFee, err := directNumericValue(pool.CursorTokenFeeUSDMicros)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.CursorUsagePoolSummary{
			PoolId:                  pool.PoolID,
			Totals:                  totals,
			ReportedUsdMicros:       reported,
			CursorTokenFeeUsdMicros: tokenFee,
		}
	}
	return out, nil
}

func directDashboardProviderSlices(slices []dashboardsummary.ProviderSlice) ([]*corev1.DashboardSummaryProviderSlice, error) {
	if len(slices) == 0 {
		return nil, nil
	}
	out := make([]*corev1.DashboardSummaryProviderSlice, len(slices))
	for i, s := range slices {
		totals, err := directUsageTotals(s.Totals)
		if err != nil {
			return nil, err
		}
		trend, err := directTrendPoints(s.Trend)
		if err != nil {
			return nil, err
		}
		models, err := directUsageModelItems(s.Models)
		if err != nil {
			return nil, err
		}
		reportedUSD, err := directOptionalNumericValue(s.ReportedUSDMicros)
		if err != nil {
			return nil, err
		}
		dataAsOf, err := directOptionalNumericValue(s.DataAsOfMS)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.DashboardSummaryProviderSlice{
			Provider:           s.Provider,
			ProviderContext:    directProviderContext(s.ProviderContext),
			CoverageState:      string(s.CoverageState),
			Totals:             totals,
			Trend:              trend,
			Models:             models,
			ReportedUsdMicros:  reportedUSD,
			ReportedCostSource: directOptionalNamedString(s.ReportedCostSource),
			DataAsOfMs:         dataAsOf,
			DegradedReason:     directOptionalNamedString(s.DegradedReason),
			CostState:          string(s.CostState),
			ModelCount:         s.ModelCount,
		}
	}
	return out, nil
}

func directDashboardProviderShares(shares []dashboardsummary.ProviderShare) ([]*corev1.DashboardSummaryProviderShare, error) {
	if len(shares) == 0 {
		return nil, nil
	}
	out := make([]*corev1.DashboardSummaryProviderShare, len(shares))
	for i, s := range shares {
		tokens, err := directNumericValue(s.TotalTokens)
		if err != nil {
			return nil, err
		}
		cost, err := directNumericValue(s.EstimatedUSDMicros)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.DashboardSummaryProviderShare{
			Provider:           s.Provider,
			TotalTokens:        tokens,
			EstimatedUsdMicros: cost,
		}
	}
	return out, nil
}

func directDashboardTrendPoints(points []dashboardsummary.TrendPoint) ([]*corev1.DashboardSummaryTrendPoint, error) {
	if len(points) == 0 {
		return nil, nil
	}
	out := make([]*corev1.DashboardSummaryTrendPoint, len(points))
	for i, p := range points {
		startAt, err := directNumericValue(p.StartAtMS)
		if err != nil {
			return nil, err
		}
		endAt, err := directNumericValue(p.EndAtMS)
		if err != nil {
			return nil, err
		}
		tokens, err := directNumericValue(p.TotalTokens)
		if err != nil {
			return nil, err
		}
		cost, err := directNumericValue(p.EstimatedUSDMicros)
		if err != nil {
			return nil, err
		}
		shares, err := directDashboardProviderShares(p.Shares)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.DashboardSummaryTrendPoint{
			Key:                p.Key,
			StartAtMs:          startAt,
			EndAtMs:            endAt,
			TotalTokens:        tokens,
			EstimatedUsdMicros: cost,
			Shares:             shares,
		}
	}
	return out, nil
}

func directDashboardModelItems(items []dashboardsummary.ModelItem) ([]*corev1.DashboardSummaryModelItem, error) {
	if len(items) == 0 {
		return nil, nil
	}
	out := make([]*corev1.DashboardSummaryModelItem, len(items))
	for i, item := range items {
		totals, err := directUsageTotals(item.Totals)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.DashboardSummaryModelItem{
			Provider:     item.Provider,
			DimensionKey: item.DimensionKey,
			Model:        directAttributionValue(item.Model),
			Totals:       totals,
		}
	}
	return out, nil
}

func directDashboardQuotaCards(cards []dashboardsummary.QuotaCard) ([]*corev1.DashboardSummaryQuotaCard, error) {
	if len(cards) == 0 {
		return nil, nil
	}
	out := make([]*corev1.DashboardSummaryQuotaCard, len(cards))
	for i, card := range cards {
		meta, err := directResponseMeta(card.Meta)
		if err != nil {
			return nil, err
		}
		current, err := directCurrentQuota(card.Current)
		if err != nil {
			return nil, err
		}
		out[i] = &corev1.DashboardSummaryQuotaCard{
			Provider:        card.Provider,
			ProviderContext: directProviderContext(card.ProviderContext),
			CoverageState:   string(card.CoverageState),
			Meta:            meta,
			Current:         current,
		}
	}
	return out, nil
}

func directAccountBinding(b *store.CodexAccountBinding) (*corev1.CodexAccountBinding, error) {
	if b == nil {
		return nil, nil
	}
	if b.BindingGeneration < 0 {
		return nil, fmt.Errorf("%w: negative binding generation", core.ErrProtoMapping)
	}
	return &corev1.CodexAccountBinding{
		State:             string(b.State),
		AccountScope:      directOptionalNamedString(b.AccountScope),
		BindingGeneration: uint64(b.BindingGeneration),
		ObservedAtMs:      b.ObservedAtMS,
		Reason:            directOptionalNonEmptyString(b.Reason),
	}, nil
}

func directPaidCredits(items []creditbalance.View) []*corev1.PaidCredits {
	if len(items) == 0 {
		return nil
	}
	out := make([]*corev1.PaidCredits, len(items))
	for i, item := range items {
		var history []*corev1.PaidCreditPoint
		if len(item.History) > 0 {
			history = make([]*corev1.PaidCreditPoint, len(item.History))
			for j, pt := range item.History {
				history[j] = &corev1.PaidCreditPoint{
					ObservedAtMs: pt.ObservedAtMS,
					Balance:      directOptionalNamedString(pt.Balance),
					Unlimited:    pt.Unlimited,
				}
			}
		}
		out[i] = &corev1.PaidCredits{
			LimitId:          item.LimitID,
			State:            item.State,
			Balance:          directOptionalNamedString(item.Balance),
			HasCredits:       directOptionalBool(item.HasCredits),
			Unlimited:        directOptionalBool(item.Unlimited),
			ObservedAtMs:     item.ObservedAtMS,
			Freshness:        item.Freshness,
			CheckedAtMs:      item.CheckedAtMS,
			ConsumptionState: item.ConsumptionState,
			History:          history,
		}
	}
	return out
}

func directCurrentExplanation(e quotaquery.CurrentExplanation) (*corev1.CurrentExplanation, error) {
	used, err := directOptionalFloat64(e.UsedPercent)
	if err != nil {
		return nil, err
	}
	remaining, err := directOptionalFloat64(e.RemainingPercent)
	if err != nil {
		return nil, err
	}
	return &corev1.CurrentExplanation{
		ObservationId:    e.ObservationID,
		Source:           string(e.Source),
		UsedPercent:      used,
		RemainingPercent: remaining,
		WindowMinutes:    directOptionalInt64(e.WindowMinutes),
		ResetsAtMs:       directOptionalInt64(e.ResetsAtMS),
		WindowGeneration: directOptionalInt64(e.WindowGeneration),
		ObservedAtMs:     e.ObservedAtMS,
		Validity:         string(e.Validity),
		Disposition:      string(e.Disposition),
		Reason:           directOptionalNamedString(e.Reason),
		ExplanationCode:  string(e.ExplanationCode),
	}, nil
}

func directCurrentWindow(w quotaquery.CurrentWindow) (*corev1.CurrentWindow, error) {
	used, err := directOptionalFloat64(w.UsedPercent)
	if err != nil {
		return nil, err
	}
	remaining, err := directOptionalFloat64(w.RemainingPercent)
	if err != nil {
		return nil, err
	}
	displayRemaining, err := directOptionalFloat64(w.DisplayRemainingPercent)
	if err != nil {
		return nil, err
	}
	var explanations []*corev1.CurrentExplanation
	if len(w.Explanations) > 0 {
		explanations = make([]*corev1.CurrentExplanation, len(w.Explanations))
		for i, e := range w.Explanations {
			mapped, err := directCurrentExplanation(e)
			if err != nil {
				return nil, err
			}
			explanations[i] = mapped
		}
	}
	return &corev1.CurrentWindow{
		WindowKind:              string(w.WindowKind),
		LimitId:                 w.LimitID,
		UsedPercent:             used,
		RemainingPercent:        remaining,
		WindowMinutes:           directOptionalInt64(w.WindowMinutes),
		ResetsAtMs:              directOptionalInt64(w.ResetsAtMS),
		ResetRemainingMs:        directOptionalInt64(w.ResetRemainingMS),
		WindowGeneration:        directOptionalInt64(w.WindowGeneration),
		SelectedSource:          directOptionalNamedString(w.SelectedSource),
		Freshness:               string(w.Freshness),
		Conflict:                string(w.Conflict),
		ExplanationCode:         string(w.ExplanationCode),
		UnknownReason:           directOptionalNamedString(w.UnknownReason),
		LastSuccessAtMs:         directOptionalInt64(w.LastSuccessAtMS),
		LastAttemptAtMs:         directOptionalInt64(w.LastAttemptAtMS),
		Explanations:            explanations,
		LimitName:               directOptionalNamedString(w.LimitName),
		DisplayRemainingPercent: displayRemaining,
		IsExpired:               w.IsExpired,
	}, nil
}

func directCurrentRefreshStatus(s quotaquery.CurrentRefreshStatus) *corev1.CurrentRefreshStatus {
	return &corev1.CurrentRefreshStatus{
		State:            string(s.State),
		NextDueAtMs:      directOptionalInt64(s.NextDueAtMS),
		Reason:           directOptionalNamedString(s.Reason),
		LastManualAtMs:   directOptionalInt64(s.LastManualAtMS),
		ActiveTrigger:    directOptionalNamedString(s.ActiveTrigger),
		ClaimStartedAtMs: directOptionalInt64(s.ClaimStartedAtMS),
		ClaimExpiresAtMs: directOptionalInt64(s.ClaimExpiresAtMS),
		UnknownReason:    directOptionalNamedString(s.UnknownReason),
	}
}

func directCurrentQuota(c quotaquery.CurrentResponse) (*corev1.CurrentQuota, error) {
	var windows []*corev1.CurrentWindow
	if len(c.Windows) > 0 {
		windows = make([]*corev1.CurrentWindow, len(c.Windows))
		for i, w := range c.Windows {
			mapped, err := directCurrentWindow(w)
			if err != nil {
				return nil, err
			}
			windows[i] = mapped
		}
	}
	var sources []*corev1.CurrentSource
	if len(c.Sources) > 0 {
		sources = make([]*corev1.CurrentSource, len(c.Sources))
		for i, s := range c.Sources {
			sources[i] = &corev1.CurrentSource{
				Source:              string(s.Source),
				LastObservedAtMs:    directOptionalInt64(s.LastObservedAtMS),
				LastSuccessAtMs:     directOptionalInt64(s.LastSuccessAtMS),
				LastAttemptAtMs:     directOptionalInt64(s.LastAttemptAtMS),
				Freshness:           string(s.Freshness),
				FailureCode:         directOptionalNamedString(s.FailureCode),
				SelectedWindowCount: s.SelectedWindowCount,
				ConflictWindowCount: s.ConflictWindowCount,
				UnknownReason:       directOptionalNamedString(s.UnknownReason),
			}
		}
	}
	var resetItems []*corev1.CurrentResetCreditItem
	if len(c.ResetCredits.Items) > 0 {
		resetItems = make([]*corev1.CurrentResetCreditItem, len(c.ResetCredits.Items))
		for i, item := range c.ResetCredits.Items {
			resetItems[i] = &corev1.CurrentResetCreditItem{
				Status:       string(item.Status),
				Type:         string(item.Type),
				GrantedAtMs:  item.GrantedAtMS,
				ExpiresAtMs:  directOptionalInt64(item.ExpiresAtMS),
				RedeemedAtMs: directOptionalInt64(item.RedeemedAtMS),
				RemainingMs:  directOptionalInt64(item.RemainingMS),
			}
		}
	}
	var runtimeStatus *corev1.CurrentRefreshRuntime
	if c.Refresh.Runtime != nil {
		runtimeStatus = &corev1.CurrentRefreshRuntime{
			State:              c.Refresh.Runtime.State,
			FailureStage:       directOptionalNonEmptyString(c.Refresh.Runtime.FailureStage),
			FailureReason:      directOptionalNonEmptyString(c.Refresh.Runtime.FailureReason),
			LastFailureAtMs:    directOptionalInt64(c.Refresh.Runtime.LastFailureAtMS),
			DiagnosticsDropped: c.Refresh.Runtime.DiagnosticsDropped,
		}
	}
	binding, err := directAccountBinding(c.Binding)
	if err != nil {
		return nil, err
	}
	return &corev1.CurrentQuota{
		Version:       c.Version,
		AccountScope:  c.AccountScope,
		EvaluatedAtMs: c.EvaluatedAtMS,
		Windows:       windows,
		Sources:       sources,
		NextReset: &corev1.CurrentNextReset{
			AtMs:               directOptionalInt64(c.NextReset.AtMS),
			RemainingMs:        directOptionalInt64(c.NextReset.RemainingMS),
			TrustedWindowCount: c.NextReset.TrustedWindowCount,
			UnknownReason:      directOptionalNamedString(c.NextReset.UnknownReason),
		},
		ResetCredits: &corev1.CurrentResetCredits{
			AvailableCount:        directOptionalInt64(c.ResetCredits.AvailableCount),
			CumulativeRemainingMs: directOptionalInt64(c.ResetCredits.CumulativeRemainingMS),
			NextExpiresAtMs:       directOptionalInt64(c.ResetCredits.NextExpiresAtMS),
			LastSuccessAtMs:       directOptionalInt64(c.ResetCredits.LastSuccessAtMS),
			LastAttemptAtMs:       directOptionalInt64(c.ResetCredits.LastAttemptAtMS),
			Freshness:             string(c.ResetCredits.Freshness),
			FailureCode:           directOptionalNamedString(c.ResetCredits.FailureCode),
			UnknownReason:         directOptionalNamedString(c.ResetCredits.UnknownReason),
			Items:                 resetItems,
			DetailsState:          directOptionalNonEmptyString(c.ResetCredits.DetailsState),
		},
		Refresh: &corev1.CurrentRefresh{
			Quota:        directCurrentRefreshStatus(c.Refresh.Quota),
			ResetCredits: directCurrentRefreshStatus(c.Refresh.ResetCredits),
			Runtime:      runtimeStatus,
		},
		Binding:     binding,
		PaidCredits: directPaidCredits(c.PaidCredits),
	}, nil
}

func directQuotaDisplayPools(pools []runtimeinfo.QuotaDisplayPool) []*corev1.QuotaDisplayPool {
	if len(pools) == 0 {
		return nil
	}
	out := make([]*corev1.QuotaDisplayPool, len(pools))
	for i, pool := range pools {
		out[i] = &corev1.QuotaDisplayPool{
			PoolKey:           pool.PoolKey,
			Label:             pool.Label,
			WindowKeys:        directCloneStrings(pool.WindowKeys),
			TightestWindowKey: directOptionalNamedString(pool.TightestWindowKey),
		}
	}
	return out
}

func directQuotaPacePoint(pt quotaquery.PacePoint) (*corev1.QuotaPacePoint, error) {
	elapsed, err := directFloat64(pt.ElapsedPercent)
	if err != nil {
		return nil, err
	}
	used, err := directFloat64(pt.UsedPercent)
	if err != nil {
		return nil, err
	}
	remaining, err := directFloat64(pt.RemainingPercent)
	if err != nil {
		return nil, err
	}
	return &corev1.QuotaPacePoint{
		ObservedAtMs:     pt.ObservedAtMS,
		ElapsedPercent:   elapsed,
		UsedPercent:      used,
		RemainingPercent: remaining,
		LinkedHistory:    pt.LinkedHistory,
	}, nil
}

func directQuotaPaceCycle(cycle *quotaquery.PaceCycle) (*corev1.QuotaPaceCycle, error) {
	if cycle == nil {
		return nil, nil
	}
	var points []*corev1.QuotaPacePoint
	if len(cycle.Points) > 0 {
		points = make([]*corev1.QuotaPacePoint, len(cycle.Points))
		for i, pt := range cycle.Points {
			mapped, err := directQuotaPacePoint(pt)
			if err != nil {
				return nil, err
			}
			points[i] = mapped
		}
	}
	return &corev1.QuotaPaceCycle{
		WindowGeneration: cycle.WindowGeneration,
		WindowStartAtMs:  cycle.WindowStartAtMS,
		ResetsAtMs:       cycle.ResetsAtMS,
		Complete:         cycle.Complete,
		Points:           points,
	}, nil
}

func directCurrentQuotaPace(p quotaquery.PaceResponse) (*corev1.CurrentQuotaPace, error) {
	var windows []*corev1.QuotaPaceWindow
	if len(p.Windows) > 0 {
		windows = make([]*corev1.QuotaPaceWindow, len(p.Windows))
		for i, w := range p.Windows {
			used, err := directOptionalFloat64(w.UsedPercent)
			if err != nil {
				return nil, err
			}
			remaining, err := directOptionalFloat64(w.RemainingPercent)
			if err != nil {
				return nil, err
			}
			elapsed, err := directOptionalFloat64(w.ElapsedPercent)
			if err != nil {
				return nil, err
			}
			paceDelta, err := directOptionalFloat64(w.PaceDeltaPP)
			if err != nil {
				return nil, err
			}
			prevRem, err := directOptionalFloat64(w.PreviousRemainingAtElapsed)
			if err != nil {
				return nil, err
			}
			histMed, err := directOptionalFloat64(w.HistoryMedianRemainingAtElapsed)
			if err != nil {
				return nil, err
			}
			var currentPoints []*corev1.QuotaPacePoint
			if len(w.CurrentPoints) > 0 {
				currentPoints = make([]*corev1.QuotaPacePoint, len(w.CurrentPoints))
				for j, pt := range w.CurrentPoints {
					mapped, err := directQuotaPacePoint(pt)
					if err != nil {
						return nil, err
					}
					currentPoints[j] = mapped
				}
			}
			prevCycle, err := directQuotaPaceCycle(w.PreviousCycle)
			if err != nil {
				return nil, err
			}
			var histCycles []*corev1.QuotaPaceCycle
			if len(w.HistoricalCycles) > 0 {
				histCycles = make([]*corev1.QuotaPaceCycle, len(w.HistoricalCycles))
				for j := range w.HistoricalCycles {
					mapped, err := directQuotaPaceCycle(&w.HistoricalCycles[j])
					if err != nil {
						return nil, err
					}
					histCycles[j] = mapped
				}
			}
			var histBand []*corev1.QuotaPaceHistoryBandPoint
			if len(w.HistoryBand) > 0 {
				histBand = make([]*corev1.QuotaPaceHistoryBandPoint, len(w.HistoryBand))
				for j, pt := range w.HistoryBand {
					el, err := directFloat64(pt.ElapsedPercent)
					if err != nil {
						return nil, err
					}
					med, err := directFloat64(pt.MedianRemaining)
					if err != nil {
						return nil, err
					}
					minVal, err := directFloat64(pt.MinimumRemaining)
					if err != nil {
						return nil, err
					}
					maxVal, err := directFloat64(pt.MaximumRemaining)
					if err != nil {
						return nil, err
					}
					histBand[j] = &corev1.QuotaPaceHistoryBandPoint{
						ElapsedPercent:   el,
						MedianRemaining:  med,
						MinimumRemaining: minVal,
						MaximumRemaining: maxVal,
						CycleCount:       pt.CycleCount,
					}
				}
			}
			windows[i] = &corev1.QuotaPaceWindow{
				WindowKind:       string(w.WindowKind),
				LimitId:          w.LimitID,
				WindowStartAtMs:  directOptionalInt64(w.WindowStartAtMS),
				ResetsAtMs:       directOptionalInt64(w.ResetsAtMS),
				WindowMinutes:    directOptionalInt64(w.WindowMinutes),
				WindowGeneration: directOptionalInt64(w.WindowGeneration),
				UsedPercent:      used,
				RemainingPercent: remaining,
				ElapsedPercent:   elapsed,
				PaceDeltaPp:      paceDelta,
				Forecast: &corev1.QuotaPaceForecast{
					State:             string(w.Forecast.State),
					Method:            string(w.Forecast.Method),
					ExhaustAtMs:       directOptionalInt64(w.Forecast.ExhaustAtMS),
					LeadBeforeResetMs: directOptionalInt64(w.Forecast.LeadBeforeResetMS),
					EvidenceCount:     w.Forecast.EvidenceCount,
					EvidenceSpanMs:    w.Forecast.EvidenceSpanMS,
					UnknownReason:     directOptionalNamedString(w.Forecast.UnknownReason),
				},
				CurrentPoints:                   currentPoints,
				PreviousCycle:                   prevCycle,
				HistoricalCycles:                histCycles,
				HistoryBand:                     histBand,
				HistoryCycleCount:               w.HistoryCycleCount,
				PreviousRemainingAtElapsed:      prevRem,
				HistoryMedianRemainingAtElapsed: histMed,
				UnknownReason:                   directOptionalNamedString(w.UnknownReason),
			}
		}
	}
	binding, err := directAccountBinding(p.Binding)
	if err != nil {
		return nil, err
	}
	return &corev1.CurrentQuotaPace{
		Version:       p.Version,
		AccountScope:  p.AccountScope,
		EvaluatedAtMs: p.EvaluatedAtMS,
		Windows:       windows,
		Binding:       binding,
		UnknownReason: directOptionalNamedString(p.UnknownReason),
	}, nil
}

func directThroughputStats(t *usagecost.ThroughputStats) (*corev1.ThroughputStats, error) {
	if t == nil {
		return nil, nil
	}
	avg, err := directNumericValue(t.AverageOutputMilliTPS)
	if err != nil {
		return nil, err
	}
	output, err := directNumericValue(t.OutputTokens)
	if err != nil {
		return nil, err
	}
	duration, err := directNumericValue(t.ActiveDurationMS)
	if err != nil {
		return nil, err
	}
	included, err := directNumericValue(t.IncludedTurns)
	if err != nil {
		return nil, err
	}
	excluded, err := directNumericValue(t.ExcludedTurns)
	if err != nil {
		return nil, err
	}
	open, err := directNumericValue(t.OpenTurns)
	if err != nil {
		return nil, err
	}
	unattributed, err := directNumericValue(t.UnattributedEvents)
	if err != nil {
		return nil, err
	}
	return &corev1.ThroughputStats{
		AverageOutputMilliTps: avg,
		OutputTokens:          output,
		ActiveDurationMs:      duration,
		IncludedTurns:         included,
		ExcludedTurns:         excluded,
		OpenTurns:             open,
		UnattributedEvents:    unattributed,
		Status:                t.Status,
		Reason:                t.Reason,
		DurationSource:        t.DurationSource,
		Basis:                 t.Basis,
	}, nil
}

func directSessionItem(item usagecost.SessionItem) (*corev1.SessionItem, error) {
	lastActivity, err := directNumericValue(item.LastActivityAt)
	if err != nil {
		return nil, err
	}
	totals, err := directUsageTotals(item.Totals)
	if err != nil {
		return nil, err
	}
	throughput, err := directThroughputStats(item.Throughput)
	if err != nil {
		return nil, err
	}
	cacheHitRate, err := directOptionalNumericValue(item.CacheHitRate)
	if err != nil {
		return nil, err
	}
	return &corev1.SessionItem{
		SessionId:        item.SessionID,
		DisplayTitle:     item.DisplayTitle,
		TitleConfidence:  item.TitleConfidence,
		TitleSource:      item.TitleSource,
		TitleReason:      item.TitleReason,
		Project:          directAttributionValue(item.Project),
		Model:            directAttributionValue(item.Model),
		Activity:         item.Activity,
		LastActivityAtMs: lastActivity,
		Totals:           totals,
		Throughput:       throughput,
		CacheHitRate:     cacheHitRate,
	}, nil
}

func directProjectItem(item usagecost.ProjectItem) (*corev1.ProjectItem, error) {
	sessionCount, err := directNumericValue(item.SessionCount)
	if err != nil {
		return nil, err
	}
	var trend []*corev1.ProjectDailyPoint
	if len(item.Trend) > 0 {
		trend = make([]*corev1.ProjectDailyPoint, len(item.Trend))
		for i, pt := range item.Trend {
			bucketStart, err := directNumericValue(pt.BucketStartAt)
			if err != nil {
				return nil, err
			}
			ptTotals, err := directUsageTotals(pt.Totals)
			if err != nil {
				return nil, err
			}
			trend[i] = &corev1.ProjectDailyPoint{
				BucketStartAtMs: bucketStart,
				Confidence:      pt.Confidence,
				Source:          pt.Source,
				Reason:          pt.Reason,
				Totals:          ptTotals,
			}
		}
	}
	totals, err := directUsageTotals(item.Totals)
	if err != nil {
		return nil, err
	}
	return &corev1.ProjectItem{
		DimensionKey: item.DimensionKey,
		Project:      directAttributionValue(item.Project),
		SessionCount: sessionCount,
		Trend:        trend,
		Totals:       totals,
	}, nil
}
