package usagecost

import (
	"errors"

	"github.com/SisyphusSQ/codex-pulse/internal/store"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

const ContractVersion = "usage-cost-v2"

var ErrInvalidService = errors.New("usage cost query service is invalid")

type TrendGranularity string

const (
	TrendHour  TrendGranularity = "hour"
	TrendDay   TrendGranularity = "day"
	TrendWeek  TrendGranularity = "week"
	TrendMonth TrendGranularity = "month"
)

type DegradedReason string

const DegradedRollupMissing DegradedReason = "rollup_missing"

const DegradedRollupAmbiguous DegradedReason = "rollup_ambiguous"

type UsageCostRequest struct {
	Provider                    agentprovider.Scope      `json:"provider"`
	Range                       basequery.LocalDateRange `json:"range"`
	ExactRange                  *basequery.UTCTimeRange  `json:"exactRange"`
	Granularity                 TrendGranularity         `json:"granularity"`
	IncludeActivityDistribution bool                     `json:"includeActivityDistribution"`
	TokenTotalsOnly             bool                     `json:"tokenTotalsOnly"`
}

type UsageTotals struct {
	MissingUsageRequestCount *int64                 `json:"missingUsageRequestCount,omitempty"`
	TurnCount                basequery.NumericValue `json:"turnCount"`
	InputTokens              basequery.NumericValue `json:"inputTokens"`
	CachedInputTokens        basequery.NumericValue `json:"cachedInputTokens"`
	OutputTokens             basequery.NumericValue `json:"outputTokens"`
	ReasoningTokens          basequery.NumericValue `json:"reasoningTokens"`
	TotalTokens              basequery.NumericValue `json:"totalTokens"`
	EstimatedUSDMicros       basequery.NumericValue `json:"estimatedUsdMicros"`
	PricedTurnCount          basequery.NumericValue `json:"pricedTurnCount"`
	UnpricedTurnCount        basequery.NumericValue `json:"unpricedTurnCount"`
	FirstActivityAtMS        basequery.NumericValue `json:"firstActivityAtMs"`
	LastActivityAtMS         basequery.NumericValue `json:"lastActivityAtMs"`
}

type TrendPoint struct {
	Key            string                 `json:"key"`
	StartAtMS      basequery.NumericValue `json:"startAtMs"`
	EndAtMS        basequery.NumericValue `json:"endAtMs"`
	Totals         UsageTotals            `json:"totals"`
	ModelBreakdown *ModelTrendBreakdown   `json:"modelBreakdown,omitempty"`
}

type ModelTrendBreakdown struct {
	Available bool                `json:"available"`
	Segments  []ModelTrendSegment `json:"segments,omitempty"`
}

type ModelTrendSegment struct {
	ModelKey    string  `json:"modelKey"`
	DisplayName *string `json:"displayName,omitempty"`
	Tokens      int64   `json:"tokens"`
}

type ReasonCount struct {
	Reason pricing.CostReason     `json:"reason"`
	Count  basequery.NumericValue `json:"count"`
}

type UsageModelItem struct {
	DimensionKey string           `json:"dimensionKey"`
	Model        AttributionValue `json:"model"`
	Totals       UsageTotals      `json:"totals"`
	Trend        []TrendPoint     `json:"trend"`
}

type ActivityMetrics struct {
	TotalTokens  basequery.NumericValue `json:"totalTokens"`
	SessionCount basequery.NumericValue `json:"sessionCount"`
}

type ActivityTimelinePoint struct {
	StartAtMS basequery.NumericValue `json:"startAtMs"`
	EndAtMS   basequery.NumericValue `json:"endAtMs"`
	Metrics   ActivityMetrics        `json:"metrics"`
}

// ActivityWeekdayHourPoint 使用 ISO weekday：周一为 1，周日为 7。
type ActivityWeekdayHourPoint struct {
	Weekday int             `json:"weekday"`
	Hour    int             `json:"hour"`
	Metrics ActivityMetrics `json:"metrics"`
}

type ActivityDistribution struct {
	TimelineGranularity   TrendGranularity           `json:"timelineGranularity"`
	Timeline              []ActivityTimelinePoint    `json:"timeline"`
	WeekdayHours          []ActivityWeekdayHourPoint `json:"weekdayHours"`
	TimelineBucketMinutes int32                      `json:"timelineBucketMinutes"`
}

type CursorBillingSummary struct {
	BillingCycleStartAtMS basequery.NumericValue `json:"billingCycleStartAtMs"`
	BillingCycleEndAtMS   basequery.NumericValue `json:"billingCycleEndAtMs"`
	TotalSpendUSDMicros   basequery.NumericValue `json:"totalSpendUsdMicros"`
	IncludedUSDMicros     basequery.NumericValue `json:"includedUsdMicros"`
	BonusUSDMicros        basequery.NumericValue `json:"bonusUsdMicros"`
	RemainingUSDMicros    basequery.NumericValue `json:"remainingUsdMicros"`
	LimitUSDMicros        basequery.NumericValue `json:"limitUsdMicros"`
}

type CursorUsagePoolSummary struct {
	PoolID                  string                 `json:"poolId"`
	Totals                  UsageTotals            `json:"totals"`
	ReportedUSDMicros       basequery.NumericValue `json:"reportedUsdMicros"`
	CursorTokenFeeUSDMicros basequery.NumericValue `json:"cursorTokenFeeUsdMicros"`
}

type ActivitySummary struct {
	ActiveDays             int32   `json:"activeDays"`
	CurrentStreakDays      int32   `json:"currentStreakDays"`
	LongestStreakDays      int32   `json:"longestStreakDays"`
	TotalDays              int32   `json:"totalDays"`
	TotalTokens            *int64  `json:"totalTokens,omitempty"`
	AverageActiveDayTokens *int64  `json:"averageActiveDayTokens,omitempty"`
	PeakDayDate            *string `json:"peakDayDate,omitempty"`
	PeakDayTokens          *int64  `json:"peakDayTokens,omitempty"`
}

type UsageCostResponse struct {
	ProviderContext         agentprovider.Context    `json:"providerContext"`
	Meta                    basequery.ResponseMeta   `json:"meta"`
	Range                   basequery.UTCTimeRange   `json:"range"`
	ReportingTimeZone       string                   `json:"reportingTimeZone"`
	PricingSource           *string                  `json:"pricingSource"`
	Currency                *string                  `json:"currency"`
	PricingVersions         []string                 `json:"pricingVersions"`
	Totals                  UsageTotals              `json:"totals"`
	Trend                   []TrendPoint             `json:"trend"`
	UnpricedReasons         []ReasonCount            `json:"unpricedReasons"`
	DegradedReason          *DegradedReason          `json:"degradedReason"`
	Models                  []UsageModelItem         `json:"models"`
	ActivityDistribution    *ActivityDistribution    `json:"activityDistribution,omitempty"`
	ReportedUSDMicros       *basequery.NumericValue  `json:"reportedUsdMicros,omitempty"`
	ReportedCostSource      *string                  `json:"reportedCostSource,omitempty"`
	DataAsOfMS              *basequery.NumericValue  `json:"dataAsOfMs,omitempty"`
	CursorTokenFeeUSDMicros *basequery.NumericValue  `json:"cursorTokenFeeUsdMicros,omitempty"`
	CursorBilling           *CursorBillingSummary    `json:"cursorBilling,omitempty"`
	CursorUsagePools        []CursorUsagePoolSummary `json:"cursorUsagePools"`
	ActivitySummary         *ActivitySummary         `json:"activitySummary,omitempty"`
	CacheHitRate            *float64                 `json:"cacheHitRate,omitempty"`
}

type AttributionValue struct {
	ID          *string `json:"id"`
	DisplayName *string `json:"displayName"`
	Confidence  string  `json:"confidence"`
	Source      string  `json:"source"`
	Reason      string  `json:"reason"`
}

type SessionItem struct {
	CacheHitRate    *basequery.NumericValue `json:"cacheHitRate,omitempty"`
	Throughput      *ThroughputStats        `json:"throughput,omitempty"`
	SessionID       string                  `json:"sessionId"`
	DisplayTitle    string                  `json:"displayTitle"`
	TitleConfidence string                  `json:"titleConfidence"`
	TitleSource     string                  `json:"titleSource"`
	TitleReason     string                  `json:"titleReason"`
	Project         AttributionValue        `json:"project"`
	Model           AttributionValue        `json:"model"`
	Activity        string                  `json:"activity"`
	LastActivityAt  basequery.NumericValue  `json:"lastActivityAtMs"`
	Totals          UsageTotals             `json:"totals"`
}

type SessionListResponse struct {
	ProviderContext agentprovider.Context  `json:"providerContext"`
	Meta            basequery.ResponseMeta `json:"meta"`
	PricingSource   *string                `json:"pricingSource"`
	Currency        *string                `json:"currency"`
	Items           []SessionItem          `json:"items"`
	MatchedCount    basequery.NumericValue `json:"matchedCount"`
	MatchedTotals   UsageTotals            `json:"matchedTotals"`
	PageTotals      UsageTotals            `json:"pageTotals"`
	DegradedReason  *DegradedReason        `json:"degradedReason"`
}

type SessionDetailRequest struct {
	Provider          agentprovider.Scope   `json:"provider"`
	SessionID         string                `json:"sessionId"`
	ReportingTimezone *string               `json:"reportingTimezone"`
	TurnPage          basequery.PageRequest `json:"turnPage"`
}

// SessionTurnState 只表达安全的turn lifecycle，不推导业务状态机。
type SessionTurnState string

const (
	SessionTurnActive   SessionTurnState = "active"
	SessionTurnComplete SessionTurnState = "complete"
)

// SessionTurnPricingStatus 区分尚不可定价、已定价和明确未定价。
type SessionTurnPricingStatus string

const (
	SessionTurnPricingUnknown  SessionTurnPricingStatus = "unknown"
	SessionTurnPricingPriced   SessionTurnPricingStatus = "priced"
	SessionTurnPricingUnpriced SessionTurnPricingStatus = "unpriced"
)

// SessionTurnItem 是content-free turn usage/cost时间线条目。
type SessionTurnItem struct {
	Throughput     *ThroughputStats         `json:"throughput,omitempty"`
	TimelineKey    string                   `json:"timelineKey"`
	State          SessionTurnState         `json:"state"`
	Model          AttributionValue         `json:"model"`
	StartedAt      basequery.NumericValue   `json:"startedAtMs"`
	CompletedAt    basequery.NumericValue   `json:"completedAtMs"`
	ObservedAt     basequery.NumericValue   `json:"observedAtMs"`
	Totals         UsageTotals              `json:"totals"`
	PricingStatus  SessionTurnPricingStatus `json:"pricingStatus"`
	PricingVersion *string                  `json:"pricingVersion"`
	UnpricedReason *pricing.CostReason      `json:"unpricedReason"`
}

type SessionDetailResponse struct {
	TreeUsage         *store.SessionTreeUsage `json:"treeUsage,omitempty"`
	ThroughputTurns   []ThroughputTurn        `json:"throughputTurns,omitempty"`
	ProviderContext   agentprovider.Context   `json:"providerContext"`
	Meta              basequery.ResponseMeta  `json:"meta"`
	PricingSource     *string                 `json:"pricingSource"`
	Currency          *string                 `json:"currency"`
	PricingVersions   []string                `json:"pricingVersions"`
	UnpricedReasons   []ReasonCount           `json:"unpricedReasons"`
	Item              SessionItem             `json:"item"`
	TurnPage          basequery.PageInfo      `json:"turnPage"`
	Turns             []SessionTurnItem       `json:"turns"`
	DegradedReason    *DegradedReason         `json:"degradedReason"`
	ReportingTimeZone string                  `json:"reportingTimeZone"`
	TrendGranularity  TrendGranularity        `json:"trendGranularity"`
	Trend             []TrendPoint            `json:"trend"`
	Models            []UsageModelItem        `json:"models"`
}

type ProjectItem struct {
	DimensionKey string                 `json:"dimensionKey"`
	Project      AttributionValue       `json:"project"`
	SessionCount basequery.NumericValue `json:"sessionCount"`
	Trend        []ProjectDailyPoint    `json:"trend"`
	Totals       UsageTotals            `json:"totals"`
}

type ProjectDailyPoint struct {
	BucketStartAt basequery.NumericValue `json:"bucketStartAtMs"`
	Confidence    string                 `json:"confidence"`
	Source        string                 `json:"source"`
	Reason        string                 `json:"reason"`
	Totals        UsageTotals            `json:"totals"`
}

type ProjectListResponse struct {
	ProviderContext   agentprovider.Context  `json:"providerContext"`
	Meta              basequery.ResponseMeta `json:"meta"`
	Range             basequery.UTCTimeRange `json:"range"`
	ReportingTimeZone string                 `json:"reportingTimeZone"`
	PricingSource     *string                `json:"pricingSource"`
	Currency          *string                `json:"currency"`
	PricingVersions   []string               `json:"pricingVersions"`
	Items             []ProjectItem          `json:"items"`
	MatchedCount      basequery.NumericValue `json:"matchedCount"`
	GlobalTotals      UsageTotals            `json:"globalTotals"`
	MatchedTotals     UsageTotals            `json:"matchedTotals"`
	PageTotals        UsageTotals            `json:"pageTotals"`
}

type ProjectDetailRequest struct {
	Provider     agentprovider.Scope      `json:"provider"`
	DimensionKey string                   `json:"dimensionKey"`
	Range        basequery.LocalDateRange `json:"range"`
	ExactRange   *basequery.UTCTimeRange  `json:"exactRange"`
	SessionPage  basequery.PageRequest    `json:"sessionPage"`
	ModelPage    basequery.PageRequest    `json:"modelPage"`
}

type ProjectSessionItem struct {
	SessionID       string                 `json:"sessionId"`
	DisplayTitle    string                 `json:"displayTitle"`
	TitleConfidence string                 `json:"titleConfidence"`
	TitleSource     string                 `json:"titleSource"`
	TitleReason     string                 `json:"titleReason"`
	Model           AttributionValue       `json:"model"`
	Activity        string                 `json:"activity"`
	LastActivityAt  basequery.NumericValue `json:"lastActivityAtMs"`
	Totals          UsageTotals            `json:"totals"`
}

type ProjectModelItem struct {
	DimensionKey string           `json:"dimensionKey"`
	Model        AttributionValue `json:"model"`
	Totals       UsageTotals      `json:"totals"`
}

type ProjectDetailResponse struct {
	ProviderContext   agentprovider.Context  `json:"providerContext"`
	Meta              basequery.ResponseMeta `json:"meta"`
	Range             basequery.UTCTimeRange `json:"range"`
	ReportingTimeZone string                 `json:"reportingTimeZone"`
	PricingSource     *string                `json:"pricingSource"`
	Currency          *string                `json:"currency"`
	PricingVersions   []string               `json:"pricingVersions"`
	Item              ProjectItem            `json:"item"`
	Daily             []ProjectDailyPoint    `json:"daily"`
	SessionPage       basequery.PageInfo     `json:"sessionPage"`
	Sessions          []ProjectSessionItem   `json:"sessions"`
	ModelPage         basequery.PageInfo     `json:"modelPage"`
	Models            []ProjectModelItem     `json:"models"`
	GlobalTotals      UsageTotals            `json:"globalTotals"`
}
