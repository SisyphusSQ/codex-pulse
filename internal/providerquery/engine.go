package providerquery

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
)

// UsageFact 是各 Provider 单条用量事件归一化后的单遍聚合输入，避免在一次查询内重复定价。
type UsageFact struct {
	OccurredAtMS         int64
	ExternalSessionID    string
	ModelKey             string
	InputTokens          int64
	CachedInputTokens    int64
	OutputTokens         int64
	ReasoningTokens      int64
	TotalTokens          int64
	ActivityTokens       int64
	ActivityIncomplete   bool
	CacheKnown           bool
	TotalKnown           bool
	OmitUnconfirmedTotal bool // Report the observed subtotal and count the omitted request.
	ReasoningKnown       bool
	InputOutputKnown     bool
	ReportedCostMicros   *int64
	EstimatedCostMicros  int64
	EstimatedOK          bool
	PricingSource        string
	PricingVersion       string
}

// TotalsAccumulator 以零中间切片的方式增量聚合 UsageTotals。
type TotalsAccumulator struct {
	count             int64
	input             int64
	cached            int64
	output            int64
	reasoning         int64
	total             int64
	omittedTotals     int64
	first             int64
	last              int64
	priced            int64
	unpriced          int64
	estimated         int64
	estimatedAllKnown bool
	cacheKnown        bool
	totalKnown        bool
	reasoningKnown    bool
	ioKnown           bool
	initialized       bool
}

// Add 合并一条已归一化的 UsageFact。
func (a *TotalsAccumulator) Add(f UsageFact) {
	if !a.initialized {
		a.initialized = true
		a.estimatedAllKnown = true
		a.cacheKnown = true
		a.totalKnown = true
		a.reasoningKnown = true
		a.ioKnown = true
	}
	a.count++
	a.cacheKnown = a.cacheKnown && f.CacheKnown
	if !f.TotalKnown && f.OmitUnconfirmedTotal {
		a.omittedTotals++
	} else {
		a.totalKnown = a.totalKnown && f.TotalKnown
		a.total += f.TotalTokens
	}
	a.reasoningKnown = a.reasoningKnown && f.ReasoningKnown
	a.ioKnown = a.ioKnown && f.InputOutputKnown
	a.input += f.InputTokens
	a.cached += f.CachedInputTokens
	a.output += f.OutputTokens
	a.reasoning += f.ReasoningTokens
	a.first = MinPositive(a.first, f.OccurredAtMS)
	a.last = MaxInt64(a.last, f.OccurredAtMS)
	if f.EstimatedOK {
		a.estimated += f.EstimatedCostMicros
		a.priced++
	} else {
		a.estimatedAllKnown = false
		a.unpriced++
	}
}

// Build 输出聚合后的 UsageTotals 以及是否全部事件均已精确估价。
func (a *TotalsAccumulator) Build() (usagecost.UsageTotals, bool) {
	return a.build(false)
}

func (a *TotalsAccumulator) build(includePricedSubtotal bool) (usagecost.UsageTotals, bool) {
	if a.count == 0 {
		return EmptyUsageTotals(), false
	}
	estimatedOK := a.estimatedAllKnown && a.priced > 0
	estimatedValue := Unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
	if a.priced > 0 && (a.estimatedAllKnown || includePricedSubtotal) {
		estimatedValue = Known(a.estimated, basequery.NumericMicroUSD)
	}
	firstActivity, lastActivity := ActivityBoundaries(a.count, a.first, a.last)
	inputValue := Known(a.input, basequery.NumericTokens)
	outputValue := Known(a.output, basequery.NumericTokens)
	cacheValue := Known(a.cached, basequery.NumericTokens)
	totalValue := Known(a.total, basequery.NumericTokens)
	reasoningValue := Known(a.reasoning, basequery.NumericTokens)
	if !a.ioKnown {
		inputValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		outputValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	if !a.cacheKnown {
		inputValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
		cacheValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	if !a.totalKnown || a.omittedTotals == a.count {
		totalValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	if !a.reasoningKnown {
		reasoningValue = Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	var missing *int64
	if a.omittedTotals > 0 {
		missing = new(a.omittedTotals)
	}
	return usagecost.UsageTotals{
		MissingUsageRequestCount: missing,
		TurnCount:                Known(a.count, basequery.NumericCount),
		InputTokens:              inputValue,
		CachedInputTokens:        cacheValue,
		OutputTokens:             outputValue,
		ReasoningTokens:          reasoningValue,
		TotalTokens:              totalValue,
		EstimatedUSDMicros:       estimatedValue,
		PricedTurnCount:          Known(a.priced, basequery.NumericCount),
		UnpricedTurnCount:        Known(a.unpriced, basequery.NumericCount),
		FirstActivityAtMS:        firstActivity,
		LastActivityAtMS:         lastActivity,
	}, estimatedOK
}

// AggregateOptions 控制单遍 UsageCost 聚合需要同步产出的维度。
type AggregateOptions struct {
	IncludeTrend          bool
	IncludeModels         bool
	IncludeActivity       bool
	IncludePricedSubtotal bool // 与 PricedTurnCount / UnpricedTurnCount 搭配展示。
	ModelAttribution      func(model *string) usagecost.AttributionValue
}

// UsageAggregate 保存单遍事件扫描产出的全量 UsageCost 结果。
type UsageAggregate struct {
	Totals               usagecost.UsageTotals
	EstimatedAllKnown    bool
	Trend                []usagecost.TrendPoint
	Models               []usagecost.UsageModelItem
	ActivityDistribution *usagecost.ActivityDistribution
	PricingSource        *string
	PricingVersions      []string
	UnpricedCount        int64
	ReportedMicros       int64
	AllReported          bool
}

// AggregateUsage 单遍扫描事件并同时产出 totals、trend、models（含 per-model trend）、
// activityDistribution、pricingMetadata、unpricedCount 和 reportedTotal，每条事件仅执行一次定价计算。
func AggregateUsage[E any](
	events []E,
	rangeValue basequery.UTCTimeRange,
	granularity usagecost.TrendGranularity,
	opts AggregateOptions,
	extract func(E) UsageFact,
) UsageAggregate {
	result := UsageAggregate{
		Trend:           []usagecost.TrendPoint{},
		Models:          []usagecost.UsageModelItem{},
		PricingVersions: []string{},
	}
	if len(events) == 0 {
		result.Totals = EmptyUsageTotals()
		if opts.IncludeActivity {
			if _, err := time.LoadLocation(rangeValue.TimeZone); err == nil {
				result.ActivityDistribution = &usagecost.ActivityDistribution{
					TimelineGranularity:   usagecost.TrendHour,
					TimelineBucketMinutes: 60,
					Timeline:              []usagecost.ActivityTimelinePoint{},
					WeekdayHours:          []usagecost.ActivityWeekdayHourPoint{},
				}
			}
		}
		return result
	}

	var location *time.Location
	if opts.IncludeTrend || opts.IncludeModels || opts.IncludeActivity {
		if loc, err := time.LoadLocation(rangeValue.TimeZone); err == nil {
			location = loc
		}
	}

	type trendBucket struct {
		start, end time.Time
		acc        TotalsAccumulator
	}
	type modelAcc struct {
		acc     TotalsAccumulator
		buckets map[int64]*trendBucket
	}
	type activityBucket struct {
		start, end int64
		tokens     int64
		unknown    bool
		recorded   bool
		sessions   map[string]struct{}
	}

	var globalAcc TotalsAccumulator
	trendBuckets := make(map[int64]*trendBucket)
	modelGroups := make(map[string]*modelAcc)
	timeline := make(map[int64]*activityBucket)
	weekdayHours := make(map[int]*activityBucket)
	pricingVersions := make(map[string]struct{})
	pricingSources := make(map[string]struct{})
	allReported := true
	var reportedSum int64
	var unpricedCount int64

	for _, ev := range events {
		fact := extract(ev)
		globalAcc.Add(fact)

		if fact.ReportedCostMicros == nil {
			allReported = false
		} else {
			reportedSum += *fact.ReportedCostMicros
		}
		if fact.EstimatedOK {
			if fact.PricingVersion != "" {
				pricingVersions[fact.PricingVersion] = struct{}{}
			}
			if fact.PricingSource != "" {
				pricingSources[fact.PricingSource] = struct{}{}
			}
		} else {
			unpricedCount++
		}

		var bucketStart, bucketEnd time.Time
		var bucketKey int64
		if location != nil && (opts.IncludeTrend || opts.IncludeModels) {
			bucketStart, bucketEnd = BucketBounds(fact.OccurredAtMS, location, granularity)
			bucketKey = bucketStart.UnixMilli()
		}
		if location != nil && opts.IncludeTrend {
			b := trendBuckets[bucketKey]
			if b == nil {
				b = &trendBucket{start: bucketStart, end: bucketEnd}
				trendBuckets[bucketKey] = b
			}
			b.acc.Add(fact)
		}
		if opts.IncludeModels {
			mKey := fact.ModelKey
			if mKey == "" {
				mKey = "unknown"
			}
			mg := modelGroups[mKey]
			if mg == nil {
				mg = &modelAcc{buckets: make(map[int64]*trendBucket)}
				modelGroups[mKey] = mg
			}
			mg.acc.Add(fact)
			if location != nil {
				mb := mg.buckets[bucketKey]
				if mb == nil {
					mb = &trendBucket{start: bucketStart, end: bucketEnd}
					mg.buckets[bucketKey] = mb
				}
				mb.acc.Add(fact)
			}
		}
		if location != nil && opts.IncludeActivity {
			at := time.UnixMilli(fact.OccurredAtMS).In(location)
			hourStart, hourEnd := BucketBounds(fact.OccurredAtMS, location, usagecost.TrendHour)
			tlKey := MaxInt64(hourStart.UnixMilli(), rangeValue.StartAtMS)
			tlEnd := hourEnd.UnixMilli()
			if tlEnd > rangeValue.EndAtMS {
				tlEnd = rangeValue.EndAtMS
			}
			tl := timeline[tlKey]
			if tl == nil {
				tl = &activityBucket{start: tlKey, end: tlEnd, sessions: make(map[string]struct{})}
				timeline[tlKey] = tl
			}
			if !fact.OmitUnconfirmedTotal || fact.TotalKnown {
				tl.unknown = tl.unknown || fact.ActivityIncomplete
				tl.tokens += fact.ActivityTokens
				tl.recorded = true
			}
			tl.sessions[fact.ExternalSessionID] = struct{}{}

			weekday := int(at.Weekday())
			if weekday == 0 {
				weekday = 7
			}
			cellKey := weekday*24 + at.Hour()
			wh := weekdayHours[cellKey]
			if wh == nil {
				wh = &activityBucket{sessions: make(map[string]struct{})}
				weekdayHours[cellKey] = wh
			}
			if !fact.OmitUnconfirmedTotal || fact.TotalKnown {
				wh.unknown = wh.unknown || fact.ActivityIncomplete
				wh.tokens += fact.ActivityTokens
				wh.recorded = true
			}
			wh.sessions[fact.ExternalSessionID] = struct{}{}
		}
	}

	buildTrend := func(buckets map[int64]*trendBucket) []usagecost.TrendPoint {
		if len(buckets) == 0 {
			return []usagecost.TrendPoint{}
		}
		keys := make([]int64, 0, len(buckets))
		for k := range buckets {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		points := make([]usagecost.TrendPoint, 0, len(keys))
		for _, k := range keys {
			b := buckets[k]
			totals, _ := b.acc.build(opts.IncludePricedSubtotal)
			points = append(points, usagecost.TrendPoint{
				Key:       TrendKey(b.start, granularity),
				StartAtMS: Known(b.start.UnixMilli(), basequery.NumericMilliseconds),
				EndAtMS:   Known(b.end.UnixMilli(), basequery.NumericMilliseconds),
				Totals:    totals,
			})
		}
		return points
	}

	result.Totals, result.EstimatedAllKnown = globalAcc.build(opts.IncludePricedSubtotal)
	result.UnpricedCount = unpricedCount
	result.AllReported = allReported
	result.ReportedMicros = reportedSum

	if len(pricingVersions) > 0 {
		versions := make([]string, 0, len(pricingVersions))
		for v := range pricingVersions {
			versions = append(versions, v)
		}
		sort.Strings(versions)
		result.PricingVersions = versions
	}
	if len(pricingSources) == 1 {
		for s := range pricingSources {
			src := s
			result.PricingSource = &src
		}
	}

	if opts.IncludeTrend && location != nil {
		result.Trend = buildTrend(trendBuckets)
	}

	if opts.IncludeModels && len(modelGroups) > 0 {
		mKeys := make([]string, 0, len(modelGroups))
		for k := range modelGroups {
			mKeys = append(mKeys, k)
		}
		sort.Strings(mKeys)
		models := make([]usagecost.UsageModelItem, 0, len(mKeys))
		for _, k := range mKeys {
			mg := modelGroups[k]
			var modelPtr *string
			if k != "unknown" {
				val := k
				modelPtr = &val
			}
			var attr usagecost.AttributionValue
			if opts.ModelAttribution != nil {
				attr = opts.ModelAttribution(modelPtr)
			}
			totals, _ := mg.acc.build(opts.IncludePricedSubtotal)
			models = append(models, usagecost.UsageModelItem{
				DimensionKey: k,
				Model:        attr,
				Totals:       totals,
				Trend:        buildTrend(mg.buckets),
			})
		}
		result.Models = models
	}

	if opts.IncludeActivity && location != nil {
		dist := &usagecost.ActivityDistribution{
			TimelineGranularity:   usagecost.TrendHour,
			TimelineBucketMinutes: 60,
			Timeline:              []usagecost.ActivityTimelinePoint{},
			WeekdayHours:          []usagecost.ActivityWeekdayHourPoint{},
		}
		tlKeys := make([]int64, 0, len(timeline))
		for k := range timeline {
			tlKeys = append(tlKeys, k)
		}
		sort.Slice(tlKeys, func(i, j int) bool { return tlKeys[i] < tlKeys[j] })
		for _, k := range tlKeys {
			item := timeline[k]
			dist.Timeline = append(dist.Timeline, usagecost.ActivityTimelinePoint{
				StartAtMS: Known(item.start, basequery.NumericMilliseconds),
				EndAtMS:   Known(item.end, basequery.NumericMilliseconds),
				Metrics: usagecost.ActivityMetrics{
					TotalTokens:  ActivityTokens(item.tokens, item.unknown || !item.recorded),
					SessionCount: Known(int64(len(item.sessions)), basequery.NumericCount),
				},
			})
		}
		cellKeys := make([]int, 0, len(weekdayHours))
		for k := range weekdayHours {
			cellKeys = append(cellKeys, k)
		}
		sort.Ints(cellKeys)
		for _, k := range cellKeys {
			item := weekdayHours[k]
			dist.WeekdayHours = append(dist.WeekdayHours, usagecost.ActivityWeekdayHourPoint{
				Weekday: k / 24,
				Hour:    k % 24,
				Metrics: usagecost.ActivityMetrics{
					TotalTokens:  ActivityTokens(item.tokens, item.unknown || !item.recorded),
					SessionCount: Known(int64(len(item.sessions)), basequery.NumericCount),
				},
			})
		}
		result.ActivityDistribution = dist
	}

	return result
}

// TotalsForEvents 对事件切片做单遍 TotalsAccumulator 聚合。
func TotalsForEvents[E any](events []E, extract func(E) UsageFact) (usagecost.UsageTotals, bool) {
	var acc TotalsAccumulator
	for _, ev := range events {
		acc.Add(extract(ev))
	}
	return acc.Build()
}

// ProjectDaily 将按天趋势转换为 ProjectDailyPoint 切片。
func ProjectDaily(
	trend []usagecost.TrendPoint,
	confidence, source, reason string,
) []usagecost.ProjectDailyPoint {
	result := make([]usagecost.ProjectDailyPoint, 0, len(trend))
	for _, point := range trend {
		result = append(result, usagecost.ProjectDailyPoint{
			BucketStartAt: point.StartAtMS,
			Confidence:    confidence,
			Source:        source,
			Reason:        reason,
			Totals:        point.Totals,
		})
	}
	return result
}

// SortKey 封装 Schwartzian transform 预计算的排序键，避免排序比较器内重复遍历或定价事件。
type SortKey struct {
	IntVal int64
	StrVal string
	UseStr bool
	Tie    string
}

// SortWithKeys 使用 Schwartzian transform 在排序前一次性预计算键，再按方向与降序 TieBreaker 稳定排序。
func SortWithKeys[T any](items []T, direction basequery.SortDirection, keyFn func(T) SortKey) {
	if len(items) <= 1 {
		return
	}
	type pair struct {
		item T
		key  SortKey
	}
	pairs := make([]pair, len(items))
	for i, item := range items {
		pairs[i] = pair{item: item, key: keyFn(item)}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		left, right := pairs[i].key, pairs[j].key
		var cmp int
		if left.UseStr {
			cmp = strings.Compare(left.StrVal, right.StrVal)
		} else {
			cmp = CompareInt64(left.IntVal, right.IntVal)
		}
		if cmp == 0 {
			return left.Tie > right.Tie
		}
		if direction == basequery.SortAscending {
			return cmp < 0
		}
		return cmp > 0
	})
	for i := range pairs {
		items[i] = pairs[i].item
	}
}

// FilterSlice 通用切片过滤辅助函数。
func FilterSlice[T any](items []T, keep func(T) bool) []T {
	result := make([]T, 0, len(items))
	for _, item := range items {
		if keep(item) {
			result = append(result, item)
		}
	}
	return result
}

// SessionFilterMeta 描述会话用于列表筛选的统一字段视图。
type SessionFilterMeta struct {
	SessionID          string
	ProjectKey         string
	ProjectDisplayName string
	ModelKey           *string
	LastActivityAtMS   int64
	Confidence         string
}

// FilterSessions 按会话列表请求的时间范围与过滤器（projectId / modelKey / activity）筛选会话。
func FilterSessions[S any](
	sessions []S,
	request basequery.ValidatedRequest,
	metaFn func(S) SessionFilterMeta,
) ([]S, error) {
	result := FilterSlice(sessions, func(s S) bool {
		if request.TimeRange == nil {
			return true
		}
		m := metaFn(s)
		return m.LastActivityAtMS >= request.TimeRange.StartAtMS && m.LastActivityAtMS < request.TimeRange.EndAtMS
	})
	seen := make(map[string]struct{}, len(request.Filters))
	for _, filter := range request.Filters {
		if _, exists := seen[filter.Field]; exists || DuplicateStrings(filter.Values) {
			return nil, basequery.NewValidationFailure("filters", nil)
		}
		seen[filter.Field] = struct{}{}
		switch filter.Field {
		case "projectId":
			result = FilterSlice(result, func(s S) bool {
				m := metaFn(s)
				return ContainsString(filter.Values, m.ProjectKey) || ContainsString(filter.Values, m.ProjectDisplayName)
			})
		case "modelKey":
			result = FilterSlice(result, func(s S) bool {
				m := metaFn(s)
				return m.ModelKey != nil && ContainsString(filter.Values, *m.ModelKey)
			})
		case "activity":
			if len(filter.Values) != 1 || (filter.Values[0] != "active" && filter.Values[0] != "idle") {
				return nil, basequery.NewValidationFailure("filters.values", nil)
			}
			if filter.Values[0] == "active" {
				result = []S{}
			}
		default:
			return nil, basequery.NewValidationFailure("filters.field", nil)
		}
	}
	return result, nil
}

// FilterSessionsForProjects 按项目列表请求的时间范围与过滤器（projectId / confidence）筛选会话。
func FilterSessionsForProjects[S any](
	sessions []S,
	request basequery.ValidatedRequest,
	metaFn func(S) SessionFilterMeta,
) ([]S, error) {
	result := FilterSlice(sessions, func(s S) bool {
		if request.TimeRange == nil {
			return true
		}
		m := metaFn(s)
		return m.LastActivityAtMS >= request.TimeRange.StartAtMS && m.LastActivityAtMS < request.TimeRange.EndAtMS
	})
	seen := make(map[string]struct{}, len(request.Filters))
	for _, filter := range request.Filters {
		if _, exists := seen[filter.Field]; exists || DuplicateStrings(filter.Values) {
			return nil, basequery.NewValidationFailure("filters", nil)
		}
		seen[filter.Field] = struct{}{}
		switch filter.Field {
		case "projectId":
			result = FilterSlice(result, func(s S) bool {
				m := metaFn(s)
				return ContainsString(filter.Values, m.ProjectKey) || ContainsString(filter.Values, m.ProjectDisplayName)
			})
		case "confidence":
			for _, value := range filter.Values {
				if value != "high" && value != "medium" && value != "low" && value != "unknown" {
					return nil, basequery.NewValidationFailure("filters.values", nil)
				}
			}
			result = FilterSlice(result, func(s S) bool {
				return ContainsString(filter.Values, metaFn(s).Confidence)
			})
		default:
			return nil, basequery.NewValidationFailure("filters.field", nil)
		}
	}
	return result, nil
}

// ToolFact 是单条工具调用事件的归一化视图。
type ToolFact struct {
	ToolName          string
	ExternalSessionID string
	OccurredAtMS      int64
	Outcome           string
	Source            string
}

// InvocationOptions 配置工具调用响应中的附加字段（如 AI Edit 计数与默认来源）。
type InvocationOptions struct {
	ProviderContext agentprovider.Context
	Meta            basequery.ResponseMeta
	DefaultSource   string
	AIEditCount     basequery.NumericValue
}

// BuildInvocationResponse 统一构造工具调用聚合响应与时间趋势（供 DSH / Grok / Cursor 复用）。
func BuildInvocationResponse[T any](
	tools []T,
	rangeValue basequery.UTCTimeRange,
	request invocationusage.InvocationUsageRequest,
	opts InvocationOptions,
	extract func(T) ToolFact,
) invocationusage.InvocationUsageResponse {
	type toolStats struct {
		count, succeeded, failed, unknown, last int64
		sessions                                map[string]struct{}
		sources                                 map[string]struct{}
	}
	stats := make(map[string]*toolStats)
	sessions := make(map[string]struct{})
	var failures int64

	location, locErr := time.LoadLocation(rangeValue.TimeZone)
	counts := make(map[int64]int64)
	ends := make(map[int64]int64)

	for _, raw := range tools {
		ev := extract(raw)
		item := stats[ev.ToolName]
		if item == nil {
			item = &toolStats{
				sessions: make(map[string]struct{}),
				sources:  make(map[string]struct{}),
			}
			stats[ev.ToolName] = item
		}
		item.count++
		item.last = MaxInt64(item.last, ev.OccurredAtMS)
		item.sessions[ev.ExternalSessionID] = struct{}{}
		src := ev.Source
		if src == "" {
			src = opts.DefaultSource
		}
		if src != "" {
			item.sources[src] = struct{}{}
		}
		sessions[ev.ExternalSessionID] = struct{}{}
		switch ev.Outcome {
		case "succeeded":
			item.succeeded++
		case "failed":
			item.failed++
			failures++
		default:
			item.unknown++
		}
		if locErr == nil {
			start, end := BucketBounds(ev.OccurredAtMS, location, usagecost.TrendGranularity(request.Granularity))
			startMS := start.UnixMilli()
			counts[startMS]++
			ends[startMS] = end.UnixMilli()
		}
	}

	names := make([]string, 0, len(stats))
	for name := range stats {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		if stats[names[i]].count != stats[names[j]].count {
			return stats[names[i]].count > stats[names[j]].count
		}
		return names[i] < names[j]
	})
	limit := request.TopLimit
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if len(names) > limit {
		names = names[:limit]
	}

	items := make([]invocationusage.ToolUsageItem, 0, len(names))
	for _, name := range names {
		item := stats[name]
		sources := make([]string, 0, len(item.sources))
		for s := range item.sources {
			sources = append(sources, s)
		}
		sort.Strings(sources)
		items = append(items, invocationusage.ToolUsageItem{
			Name:              name,
			CallCount:         Known(item.count, basequery.NumericCount),
			SessionCount:      Known(int64(len(item.sessions)), basequery.NumericCount),
			SucceededCount:    Known(item.succeeded, basequery.NumericCount),
			FailedCount:       Known(item.failed, basequery.NumericCount),
			UnknownCount:      Known(item.unknown, basequery.NumericCount),
			AverageDurationMS: Unknown(basequery.NumericMilliseconds, basequery.UnknownUnavailable),
			LastSeenAtMS:      Known(item.last, basequery.NumericMilliseconds),
			Sources:           sources,
		})
	}

	trend := []invocationusage.InvocationTrendPoint{}
	if locErr == nil && len(counts) > 0 {
		keys := make([]int64, 0, len(counts))
		for k := range counts {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
		trend = make([]invocationusage.InvocationTrendPoint, 0, len(keys))
		for _, k := range keys {
			trend = append(trend, invocationusage.InvocationTrendPoint{
				Key:                strconv.FormatInt(k, 10),
				StartAtMS:          Known(k, basequery.NumericMilliseconds),
				EndAtMS:            Known(ends[k], basequery.NumericMilliseconds),
				ToolCallCount:      Known(counts[k], basequery.NumericCount),
				SkillActivityCount: Unknown(basequery.NumericCount, basequery.UnknownUnavailable),
			})
		}
	}

	return invocationusage.InvocationUsageResponse{
		ProviderContext: opts.ProviderContext,
		Meta:            opts.Meta,
		Range:           rangeValue,
		Granularity:     request.Granularity,
		SourceClass:     request.SourceClass,
		Totals: invocationusage.InvocationTotals{
			ToolCallCount:      Known(int64(len(tools)), basequery.NumericCount),
			DistinctToolCount:  Known(int64(len(stats)), basequery.NumericCount),
			SkillActivityCount: Unknown(basequery.NumericCount, basequery.UnknownUnavailable),
			DistinctSkillCount: Unknown(basequery.NumericCount, basequery.UnknownUnavailable),
			ToolFailureCount:   Known(failures, basequery.NumericCount),
			SessionCount:       Known(int64(len(sessions)), basequery.NumericCount),
			AIEditCount:        opts.AIEditCount,
		},
		Trend:  trend,
		Tools:  items,
		Skills: []invocationusage.SkillUsageItem{},
		Coverage: invocationusage.InvocationCoverage{
			StructuredEventCount: Known(int64(len(tools)), basequery.NumericCount),
			DetectedEventCount:   Known(0, basequery.NumericCount),
		},
	}
}
