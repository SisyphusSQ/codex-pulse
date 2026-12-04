package agyprovider

import (
	"context"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// SnapshotReader 读取 AGY 已提交的本地轨迹与来源状态快照。
type SnapshotReader interface {
	AGYSnapshot(context.Context) (store.AGYSnapshot, error)
}

// QueryService 提供 Antigravity 的 UsageCost、Sessions 与 Projects 查询闭环。
type QueryService struct {
	disabled       bool
	collector      *Collector
	reader         SnapshotReader
	quotaCollector *QuotaCollector
	quotaStore     QuotaStore
	sessions       basequery.Specification
	projects       basequery.Specification
	cache          *providerquery.SnapshotCache[store.AGYSnapshot]

	quotaNotifyMu  sync.Mutex
	onQuotaRefresh func()
}

type discardSnapshotWriter struct{}

func (discardSnapshotWriter) ReplaceAGYSnapshot(context.Context, store.AGYSnapshot) error {
	return nil
}

type emptySnapshotReader struct{}

func (emptySnapshotReader) AGYSnapshot(context.Context) (store.AGYSnapshot, error) {
	return store.AGYSnapshot{}, nil
}

func NewDisabledQueryService() (*QueryService, error) {
	collector, err := NewCollector(discardSnapshotWriter{}, Config{
		BaseRoot:       os.TempDir(),
		MinimumRefresh: time.Hour,
		Now:            time.Now,
	})
	if err != nil {
		return nil, err
	}
	service, err := NewQueryService(collector, emptySnapshotReader{})
	if err == nil {
		service.disabled = true
		service.cache.SetDisabled(true)
	}
	return service, err
}

func NewQueryService(collector *Collector, reader SnapshotReader) (*QueryService, error) {
	if collector == nil || reader == nil {
		return nil, ErrCollector
	}
	sessions, err := providerquery.NewSessionSpec()
	if err != nil {
		return nil, ErrCollector
	}
	projects, err := providerquery.NewProjectSpec()
	if err != nil {
		return nil, ErrCollector
	}
	service := &QueryService{
		collector: collector,
		reader:    reader,
		sessions:  sessions,
		projects:  projects,
	}
	service.cache = providerquery.NewSnapshotCache[store.AGYSnapshot](
		agentprovider.AGY,
		reader.AGYSnapshot,
		collector.Refresh,
	)
	return service, nil
}

func (service *QueryService) BindBeginner(beginner providercontrol.Beginner) {
	if service == nil {
		return
	}
	service.cache.BindBeginner(beginner)
}

func (service *QueryService) SetRefreshNotifier(notifier func()) {
	if service == nil {
		return
	}
	service.cache.SetRefreshNotifier(notifier)
}

func (service *QueryService) SetQuotaRefreshNotifier(notifier func()) {
	if service == nil {
		return
	}
	service.quotaNotifyMu.Lock()
	service.onQuotaRefresh = notifier
	service.quotaNotifyMu.Unlock()
}

func (service *QueryService) BindQuota(collector *QuotaCollector, storeRepo QuotaStore) {
	if service == nil {
		return
	}
	service.quotaCollector = collector
	service.quotaStore = storeRepo
}

func (service *QueryService) notifyQuotaRefresh() {
	service.quotaNotifyMu.Lock()
	notifier := service.onQuotaRefresh
	service.quotaNotifyMu.Unlock()
	if notifier != nil {
		notifier()
	}
}

func (service *QueryService) RefreshForGlobal(ctx context.Context, interactive bool) GlobalRefreshReport {
	var report GlobalRefreshReport
	if service == nil || service.disabled {
		report.Local.Err = basequery.NewUnavailableFailure(nil)
		report.Quota = OnlineRefreshClass{Err: basequery.NewUnavailableFailure(nil)}
		return report
	}
	performed, localErr := service.RefreshIfDue(ctx)
	report.Local.Attempted = performed
	report.Local.Err = localErr
	if service.quotaCollector == nil {
		report.Quota = OnlineRefreshClass{Err: basequery.NewUnavailableFailure(nil)}
		return report
	}
	// 由 providerrefresh.Orchestrator 统一发出 core.InvalidationQuotaAGY，此处不再重复调用 notifyQuotaRefresh。
	_ = service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		report.Quota = service.quotaCollector.RefreshIfDue(opCtx, interactive)
		if report.Quota.Attempted && report.Quota.Err == nil {
			service.cache.Invalidate()
		}
		return report.Quota.Err
	})
	return report
}

func (service *QueryService) Refresh(ctx context.Context) error {
	_, err := service.RefreshIfDue(ctx)
	return err
}

func (service *QueryService) RefreshIfDue(ctx context.Context) (bool, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return false, ErrCollector
	}
	performed := false
	err := service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		var refreshErr error
		performed, refreshErr = service.collector.RefreshIfDue(opCtx)
		if performed && refreshErr == nil {
			service.cache.Invalidate()
		}
		return refreshErr
	})
	return performed, err
}

func (service *QueryService) snapshot(ctx context.Context) (store.AGYSnapshot, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return store.AGYSnapshot{}, ErrCollector
	}
	if service.disabled {
		return store.AGYSnapshot{}, basequery.NewUnavailableFailure(nil)
	}
	snap, err := service.cache.Load(ctx)
	if err != nil {
		return store.AGYSnapshot{}, err
	}
	service.cache.ScheduleRefresh("local", time.Minute, service.collector.RefreshIfDue)
	return snap, nil
}

func (service *QueryService) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	rangeValue, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil || !providerquery.ValidTrendGranularity(request.Granularity) {
		return usagecost.UsageCostResponse{}, fmt.Errorf("%w: agy usage request", basequery.ErrValidation)
	}
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.UsageCostResponse{}, err
	}
	events := usageEventsInRange(snapshot.UsageEvents, *rangeValue)
	agg := providerquery.AggregateUsage(
		events,
		*rangeValue,
		request.Granularity,
		providerquery.AggregateOptions{
			IncludeTrend:     true,
			IncludeModels:    !request.TokenTotalsOnly,
			IncludeActivity:  request.IncludeActivityDistribution,
			ModelAttribution: modelAttribution,
		},
		agyUsageFact,
	)
	response := usagecost.UsageCostResponse{
		ProviderContext:      contextFor(snapshot),
		Meta:                 snapshotMeta(snapshot, nil),
		Range:                *rangeValue,
		ReportingTimeZone:    rangeValue.TimeZone,
		Totals:               agg.Totals,
		Trend:                agg.Trend,
		ActivityDistribution: agg.ActivityDistribution,
		PricingSource:        agg.PricingSource,
		PricingVersions:      agg.PricingVersions,
		Models:               agg.Models,
		UnpricedReasons:      []usagecost.ReasonCount{},
	}
	if len(response.PricingVersions) > 0 {
		currency := "USD"
		response.Currency = &currency
	}
	if !request.TokenTotalsOnly && agg.UnpricedCount > 0 {
		response.UnpricedReasons = []usagecost.ReasonCount{{
			Reason: pricing.CostReasonMissingPriceComponent,
			Count:  providerquery.Known(agg.UnpricedCount, basequery.NumericCount),
		}}
	}
	response.ActivitySummary = usagecost.ComputeUsageCostActivitySummary(response, request.Granularity)
	response.CacheHitRate = usagecost.ComputeCacheHitRatePercent(response.Totals)
	return response, nil
}

func (service *QueryService) ListSessions(ctx context.Context, request basequery.Request) (usagecost.SessionListResponse, error) {
	validated, err := service.sessions.Validate(ctx, request)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	sessions, err := providerquery.FilterSessions(snapshot.Sessions, validated, agySessionFilterMeta)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	usageBySession := groupUsageBySession(snapshot.UsageEvents)
	providerquery.SortSessions(sessions, validated.Sort[0], usageBySession, agySessionFilterMeta, tokenTotal, estimatedTotal)
	page, err := providerquery.CollectUsagePage(sessions, validated, snapshot.Generation,
		func(s store.AGYSession) []store.AGYUsageEvent { return usageBySession[s.ExternalSessionID] },
		agyUsageFact, sessionItemWithTotals)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	page.MatchedTotals.TurnCount = providerquery.Known(sessionRequestCount(sessions), basequery.NumericCount)
	page.PageTotals.TurnCount = providerquery.Known(sessionRequestCount(page.Rows), basequery.NumericCount)
	return usagecost.SessionListResponse{
		ProviderContext: contextFor(snapshot),
		Meta:            snapshotMeta(snapshot, page.Info),
		Items:           page.Items,
		MatchedCount:    page.MatchedCount,
		MatchedTotals:   page.MatchedTotals,
		PageTotals:      page.PageTotals,
	}, nil
}

func (service *QueryService) SessionDetail(ctx context.Context, request usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error) {
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	var session *store.AGYSession
	for index := range snapshot.Sessions {
		if snapshot.Sessions[index].ExternalSessionID == request.SessionID {
			session = &snapshot.Sessions[index]
			break
		}
	}
	if session == nil {
		return usagecost.SessionDetailResponse{}, basequery.NewNotFoundFailure(nil)
	}
	timezone := "UTC"
	if request.ReportingTimezone != nil && *request.ReportingTimezone != "" {
		if _, loadErr := time.LoadLocation(*request.ReportingTimezone); loadErr != nil {
			return usagecost.SessionDetailResponse{}, basequery.NewValidationFailure("reportingTimezone", nil)
		}
		timezone = *request.ReportingTimezone
	}
	rangeValue := sessionRange(*session, timezone)
	events := groupUsageBySession(snapshot.UsageEvents)[session.ExternalSessionID]
	sort.Slice(events, func(i, j int) bool {
		if events[i].OccurredAtMS == events[j].OccurredAtMS {
			return events[i].StepIndex < events[j].StepIndex
		}
		return events[i].OccurredAtMS < events[j].OccurredAtMS
	})
	turnFP := providerquery.DigestString("agy-session-turns:" + session.ExternalSessionID)[:16]
	offset, limit, err := providerquery.Page(request.TurnPage, snapshot.Generation, turnFP)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	turns := make([]usagecost.SessionTurnItem, 0)
	for _, event := range providerquery.SlicePage(events, offset, limit) {
		fact := agyUsageFact(event)
		var turnAcc providerquery.TotalsAccumulator
		turnAcc.Add(fact)
		turnTotals, estimatedOK := turnAcc.Build()
		turnTotals.TurnCount = providerquery.Known(1, basequery.NumericCount)
		status := usagecost.SessionTurnPricingUnpriced
		var version *string
		var unpricedReason *pricing.CostReason
		if estimatedOK && turnTotals.EstimatedUSDMicros.Value != nil {
			status = usagecost.SessionTurnPricingPriced
			v := fact.PricingVersion
			version = &v
		} else {
			r := pricing.CostReasonMissingPriceComponent
			unpricedReason = &r
		}
		startedMS := event.OccurredAtMS
		if event.StartedAtMS != nil {
			startedMS = *event.StartedAtMS
		}
		endedMS := event.OccurredAtMS
		if event.EndedAtMS != nil {
			endedMS = *event.EndedAtMS
		}
		turns = append(turns, usagecost.SessionTurnItem{
			TimelineKey:    event.EventID,
			State:          usagecost.SessionTurnComplete,
			Model:          modelAttribution(event.ModelKey),
			StartedAt:      providerquery.Known(startedMS, basequery.NumericMilliseconds),
			CompletedAt:    providerquery.Known(endedMS, basequery.NumericMilliseconds),
			ObservedAt:     providerquery.Known(event.OccurredAtMS, basequery.NumericMilliseconds),
			Totals:         turnTotals,
			PricingStatus:  status,
			PricingVersion: version,
			UnpricedReason: unpricedReason,
		})
	}
	agg := providerquery.AggregateUsage(
		events,
		rangeValue,
		usagecost.TrendDay,
		providerquery.AggregateOptions{
			IncludeTrend:     true,
			IncludeModels:    true,
			ModelAttribution: modelAttribution,
		},
		agyUsageFact,
	)
	item := sessionItemWithTotals(*session, len(events), agg.Totals)
	var currency *string
	if len(agg.PricingVersions) > 0 {
		c := "USD"
		currency = &c
	}
	unpricedReasons := []usagecost.ReasonCount{}
	if agg.UnpricedCount > 0 {
		unpricedReasons = []usagecost.ReasonCount{{
			Reason: pricing.CostReasonMissingPriceComponent,
			Count:  providerquery.Known(agg.UnpricedCount, basequery.NumericCount),
		}}
	}
	return usagecost.SessionDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		PricingSource:     agg.PricingSource,
		Currency:          currency,
		PricingVersions:   agg.PricingVersions,
		UnpricedReasons:   unpricedReasons,
		Item:              item,
		TurnPage:          *providerquery.PageInfo(offset, limit, len(events), snapshot.Generation, turnFP),
		ThroughputTurns:   providerquery.ThroughputTurns(session.Throughput),
		Turns:             turns,
		ReportingTimeZone: timezone,
		TrendGranularity:  usagecost.TrendDay,
		Trend:             agg.Trend,
		Models:            agg.Models,
	}, nil
}

func (service *QueryService) ListProjects(ctx context.Context, request basequery.Request) (usagecost.ProjectListResponse, error) {
	validated, err := service.projects.Validate(ctx, request)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	if validated.TimeRange == nil {
		return usagecost.ProjectListResponse{}, basequery.NewValidationFailure("timeRange", nil)
	}
	sessions, err := providerquery.FilterSessionsForProjects(snapshot.Sessions, validated, agySessionFilterMeta)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	rangeEvents := usageEventsInRange(snapshot.UsageEvents, *validated.TimeRange)
	groups := projectGroups(sessions, rangeEvents)
	providerquery.SortProjects(groups, validated.Sort[0], tokenTotal, estimatedTotal)
	page, err := providerquery.CollectUsagePage(groups, validated, snapshot.Generation,
		func(group agyProjectGroup) []store.AGYUsageEvent { return group.Events },
		agyUsageFact, func(group agyProjectGroup, _ int, totals usagecost.UsageTotals) usagecost.ProjectItem {
			return projectItemWithTotals(group, totals)
		})
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	globalAgg := providerquery.AggregateUsage(rangeEvents, *validated.TimeRange, usagecost.TrendDay, providerquery.AggregateOptions{}, agyUsageFact)
	var currency *string
	if len(globalAgg.PricingVersions) > 0 {
		c := "USD"
		currency = &c
	}
	return usagecost.ProjectListResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, page.Info),
		Range:             *validated.TimeRange,
		ReportingTimeZone: validated.TimeRange.TimeZone,
		PricingSource:     globalAgg.PricingSource,
		Currency:          currency,
		PricingVersions:   globalAgg.PricingVersions,
		Items:             page.Items,
		MatchedCount:      page.MatchedCount,
		GlobalTotals:      globalAgg.Totals,
		MatchedTotals:     page.MatchedTotals,
		PageTotals:        page.PageTotals,
	}, nil
}

func (service *QueryService) ProjectDetail(ctx context.Context, request usagecost.ProjectDetailRequest) (usagecost.ProjectDetailResponse, error) {
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	rangeValue, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	rangeEvents := usageEventsInRange(snapshot.UsageEvents, *rangeValue)
	groups := projectGroups(filterSessions(snapshot.Sessions, rangeValue), rangeEvents)
	var selected *agyProjectGroup
	for index := range groups {
		if groups[index].Key == request.DimensionKey {
			selected = &groups[index]
			break
		}
	}
	if selected == nil {
		return usagecost.ProjectDetailResponse{}, basequery.NewNotFoundFailure(nil)
	}
	sessionFP := providerquery.DigestString("agy-project-sessions:" + request.DimensionKey)[:16]
	modelFP := providerquery.DigestString("agy-project-models:" + request.DimensionKey)[:16]
	sessionOffset, sessionLimit, err := providerquery.Page(request.SessionPage, snapshot.Generation, sessionFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	modelOffset, modelLimit, err := providerquery.Page(request.ModelPage, snapshot.Generation, modelFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	usageBySession := groupUsageBySession(selected.Events)
	sessionItems := make([]usagecost.ProjectSessionItem, 0)
	for _, session := range providerquery.SlicePage(selected.Sessions, sessionOffset, sessionLimit) {
		session.RequestCount = int64(len(usageBySession[session.ExternalSessionID]))
		item := sessionItem(session, usageBySession[session.ExternalSessionID])
		sessionItems = append(sessionItems, usagecost.ProjectSessionItem{
			SessionID:       item.SessionID,
			DisplayTitle:    item.DisplayTitle,
			TitleConfidence: item.TitleConfidence,
			TitleSource:     item.TitleSource,
			TitleReason:     item.TitleReason,
			Model:           item.Model,
			Activity:        item.Activity,
			LastActivityAt:  item.LastActivityAt,
			Totals:          item.Totals,
		})
	}
	selectedAgg := providerquery.AggregateUsage(
		selected.Events,
		*rangeValue,
		usagecost.TrendDay,
		providerquery.AggregateOptions{
			IncludeTrend:     true,
			IncludeModels:    true,
			ModelAttribution: modelAttribution,
		},
		agyUsageFact,
	)
	modelItems := make([]usagecost.ProjectModelItem, 0)
	for _, item := range providerquery.SlicePage(selectedAgg.Models, modelOffset, modelLimit) {
		modelItems = append(modelItems, usagecost.ProjectModelItem{
			DimensionKey: item.DimensionKey,
			Model:        item.Model,
			Totals:       item.Totals,
		})
	}
	globalTotals, _ := providerquery.TotalsForEvents(rangeEvents, agyUsageFact)
	var currency *string
	if len(selectedAgg.PricingVersions) > 0 {
		c := "USD"
		currency = &c
	}
	return usagecost.ProjectDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		Range:             *rangeValue,
		ReportingTimeZone: rangeValue.TimeZone,
		PricingSource:     selectedAgg.PricingSource,
		Currency:          currency,
		PricingVersions:   selectedAgg.PricingVersions,
		Item:              projectItemWithTotals(*selected, selectedAgg.Totals),
		Daily:             providerquery.ProjectDaily(selectedAgg.Trend, "high", "agy_step_metadata", "step_usage"),
		SessionPage:       *providerquery.PageInfo(sessionOffset, sessionLimit, len(selected.Sessions), snapshot.Generation, sessionFP),
		Sessions:          sessionItems,
		ModelPage:         *providerquery.PageInfo(modelOffset, modelLimit, len(selectedAgg.Models), snapshot.Generation, modelFP),
		Models:            modelItems,
		GlobalTotals:      globalTotals,
	}, nil
}

func contextFor(snapshot store.AGYSnapshot) agentprovider.Context {
	ctx := agentprovider.Context{
		EffectiveProvider: agentprovider.AGY,
		Capabilities:      []string{"sessions", "projects", "models", "tokens"},
		Coverage:          []agentprovider.Coverage{},
	}
	for _, source := range snapshot.Sources {
		ctx.Sources = append(ctx.Sources, source.SourceKey)
		ctx.Coverage = append(ctx.Coverage, agentprovider.Coverage{
			Capability: sourceCapability(source.SourceKey),
			State:      source.State,
			Source:     source.SourceKey,
			Reason:     source.CoverageState,
			ItemCount:  &source.RowCount,
		})
	}
	if hasEstimatedCost(snapshot.UsageEvents) && !providerquery.ContainsString(ctx.Capabilities, "estimated_cost") {
		ctx.Capabilities = append(ctx.Capabilities, "estimated_cost")
	}
	return ctx
}

func sourceCapability(source string) string {
	switch source {
	case SourceSummaries:
		return "sessions"
	case SourceTrajectories, SourceTranscripts:
		return "tokens"
	case SourceLSRPC:
		return "quota"
	default:
		return "unknown"
	}
}
