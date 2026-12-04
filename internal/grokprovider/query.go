package grokprovider

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

type SnapshotReader interface {
	GrokSnapshot(context.Context) (store.GrokSnapshot, error)
}

type Refresher interface {
	Refresh(context.Context) error
}

type conditionalRefresher interface {
	RefreshIfDue(context.Context) (bool, error)
}

type QueryService struct {
	collector *Collector
	billing   Refresher
	reader    SnapshotReader
	sessions  basequery.Specification
	projects  basequery.Specification
	cache     *providerquery.SnapshotCache[store.GrokSnapshot]
}

type discardSnapshotWriter struct{}

func (discardSnapshotWriter) ReplaceGrokSnapshot(context.Context, store.GrokSnapshot) error {
	return nil
}

type emptySnapshotReader struct{}

func (emptySnapshotReader) GrokSnapshot(context.Context) (store.GrokSnapshot, error) {
	return store.GrokSnapshot{}, nil
}

func NewDisabledQueryService() (*QueryService, error) {
	collector, err := NewCollector(discardSnapshotWriter{}, Config{
		SessionsRoot:   os.TempDir(),
		MinimumRefresh: time.Hour,
		Now:            time.Now,
	})
	if err != nil {
		return nil, err
	}
	return NewQueryService(collector, emptySnapshotReader{})
}

func NewQueryService(collector *Collector, reader SnapshotReader, billing ...Refresher) (*QueryService, error) {
	if collector == nil || reader == nil || len(billing) > 1 || (len(billing) == 1 && billing[0] == nil) {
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
	service := &QueryService{collector: collector, reader: reader, sessions: sessions, projects: projects}
	if len(billing) == 1 {
		service.billing = billing[0]
	}
	service.cache = providerquery.NewSnapshotCache[store.GrokSnapshot](
		agentprovider.Grok,
		reader.GrokSnapshot,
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

func (service *QueryService) Refresh(ctx context.Context) error {
	if service == nil || service.collector == nil || service.reader == nil {
		return ErrCollector
	}
	return service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		performed, err := service.collector.RefreshIfDue(opCtx)
		if err != nil {
			return err
		}
		if performed {
			service.cache.Invalidate()
		}
		return nil
	})
}

func (service *QueryService) RefreshQuota(ctx context.Context) error {
	if service == nil || service.billing == nil || ctx == nil {
		return ErrCollector
	}
	return service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		if err := service.billing.Refresh(opCtx); err != nil {
			return err
		}
		service.cache.Invalidate()
		service.cache.NotifyRefresh()
		return nil
	})
}

func (service *QueryService) SetRefreshNotifier(notifier func()) {
	if service == nil {
		return
	}
	service.cache.SetRefreshNotifier(notifier)
}

func (service *QueryService) snapshot(ctx context.Context) (store.GrokSnapshot, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return store.GrokSnapshot{}, ErrCollector
	}
	snapshot, err := service.cache.Load(ctx)
	if err != nil {
		return store.GrokSnapshot{}, err
	}
	service.scheduleLocalRefresh()
	return snapshot, nil
}

func (service *QueryService) scheduleLocalRefresh() {
	if service == nil || service.cache == nil {
		return
	}
	service.cache.ScheduleRefresh("local", time.Minute, func(ctx context.Context) (bool, error) {
		if service.collector == nil {
			return false, nil
		}
		return service.collector.RefreshIfDue(ctx)
	})
}

func (service *QueryService) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	rangeValue, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil || !providerquery.ValidTrendGranularity(request.Granularity) {
		return usagecost.UsageCostResponse{}, fmt.Errorf("%w: grok usage request", basequery.ErrValidation)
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
		grokUsageFact,
	)
	response := usagecost.UsageCostResponse{
		ProviderContext:      contextFor(snapshot),
		Meta:                 snapshotMeta(snapshot, nil),
		Range:                *rangeValue,
		ReportingTimeZone:    rangeValue.TimeZone,
		Totals:               agg.Totals,
		Trend:                agg.Trend,
		ActivityDistribution: agg.ActivityDistribution,
		PricingVersions:      []string{},
		Models:               agg.Models,
		UnpricedReasons:      []usagecost.ReasonCount{},
	}
	if len(events) > 0 && agg.AllReported {
		value := providerquery.Known(agg.ReportedMicros, basequery.NumericMicroUSD)
		source := SourceUpdates
		currency := "USD"
		response.ReportedUSDMicros = &value
		response.ReportedCostSource = &source
		response.Currency = &currency
	}
	if response.Totals.EstimatedUSDMicros.Value != nil {
		source := pricing.GrokPricingSourceURL
		currency := "USD"
		response.PricingSource = &source
		response.PricingVersions = []string{pricing.GrokPricingVersion}
		response.Currency = &currency
	}
	if snapshot.Billing != nil {
		dataAsOf := providerquery.Known(snapshot.Billing.CollectedAtMS, basequery.NumericMilliseconds)
		response.DataAsOfMS = &dataAsOf
		if snapshot.BillingStale {
			response.Meta = providerquery.PartialMeta(nil)
		}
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
	sessions, err := providerquery.FilterSessions(snapshot.Sessions, validated, grokSessionFilterMeta)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	usageBySession := groupUsageBySession(snapshot.UsageEvents)
	providerquery.SortSessions(sessions, validated.Sort[0], usageBySession, grokSessionFilterMeta, tokenTotal, estimatedTotal)
	page, err := providerquery.CollectUsagePage(sessions, validated, snapshot.Generation,
		func(s store.GrokSession) []store.GrokUsageEvent { return usageBySession[s.ExternalSessionID] },
		grokUsageFact, sessionItemWithTotals)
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
	var session *store.GrokSession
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
	sort.Slice(events, func(i, j int) bool { return events[i].OccurredAtMS < events[j].OccurredAtMS })
	turnFP := providerquery.DigestString("session-turns:" + session.ExternalSessionID)[:16]
	offset, limit, err := providerquery.Page(request.TurnPage, snapshot.Generation, turnFP)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	turns := make([]usagecost.SessionTurnItem, 0)
	for _, event := range providerquery.SlicePage(events, offset, limit) {
		var turnAcc providerquery.TotalsAccumulator
		turnAcc.Add(grokUsageFact(event))
		turnTotals, estimatedOK := turnAcc.Build()
		turnTotals.TurnCount = providerquery.Known(1, basequery.NumericCount)
		status := usagecost.SessionTurnPricingUnpriced
		var version *string
		if estimatedOK && turnTotals.EstimatedUSDMicros.Value != nil {
			status = usagecost.SessionTurnPricingPriced
			value := pricing.GrokPricingVersion
			version = &value
		}
		turns = append(turns, usagecost.SessionTurnItem{
			TimelineKey:    event.EventID,
			State:          usagecost.SessionTurnComplete,
			Model:          modelAttribution(event.ModelKey),
			StartedAt:      providerquery.Known(event.OccurredAtMS, basequery.NumericMilliseconds),
			CompletedAt:    providerquery.Known(event.OccurredAtMS, basequery.NumericMilliseconds),
			ObservedAt:     providerquery.Known(event.OccurredAtMS, basequery.NumericMilliseconds),
			Totals:         turnTotals,
			PricingStatus:  status,
			PricingVersion: version,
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
		grokUsageFact,
	)
	item := sessionItemWithTotals(*session, len(events), agg.Totals)
	var pricingSource, currency *string
	versions := []string{}
	if item.Totals.EstimatedUSDMicros.Value != nil {
		source, currencyValue := pricing.GrokPricingSourceURL, "USD"
		pricingSource, currency = &source, &currencyValue
		versions = []string{pricing.GrokPricingVersion}
	}
	return usagecost.SessionDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		PricingSource:     pricingSource,
		Currency:          currency,
		PricingVersions:   versions,
		UnpricedReasons:   []usagecost.ReasonCount{},
		Item:              item,
		TurnPage:          *providerquery.PageInfo(offset, limit, len(events), snapshot.Generation, turnFP),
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
	sessions, err := providerquery.FilterSessionsForProjects(snapshot.Sessions, validated, grokSessionFilterMeta)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	rangeEvents := usageEventsInRange(snapshot.UsageEvents, *validated.TimeRange)
	groups := projectGroups(sessions, rangeEvents)
	providerquery.SortProjects(groups, validated.Sort[0], tokenTotal, estimatedTotal)
	globalTotals, _ := providerquery.TotalsForEvents(rangeEvents, grokUsageFact)
	page, err := providerquery.CollectUsagePage(groups, validated, snapshot.Generation,
		func(group grokProjectGroup) []store.GrokUsageEvent { return group.Events },
		grokUsageFact, func(group grokProjectGroup, _ int, totals usagecost.UsageTotals) usagecost.ProjectItem {
			return projectItemWithTotals(group, totals)
		})
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	return usagecost.ProjectListResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, page.Info),
		Range:             *validated.TimeRange,
		ReportingTimeZone: validated.TimeRange.TimeZone,
		PricingVersions:   []string{},
		Items:             page.Items,
		MatchedCount:      page.MatchedCount,
		GlobalTotals:      globalTotals,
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
	var selected *grokProjectGroup
	for index := range groups {
		if groups[index].Key == request.DimensionKey {
			selected = &groups[index]
			break
		}
	}
	if selected == nil {
		return usagecost.ProjectDetailResponse{}, basequery.NewNotFoundFailure(nil)
	}
	sessionFP := providerquery.DigestString("project-sessions:" + request.DimensionKey)[:16]
	sessionOffset, sessionLimit, err := providerquery.Page(request.SessionPage, snapshot.Generation, sessionFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	modelFP := providerquery.DigestString("project-models:" + request.DimensionKey)[:16]
	modelOffset, modelLimit, err := providerquery.Page(request.ModelPage, snapshot.Generation, modelFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	usageBySession := groupUsageBySession(selected.Events)
	sessionItems := make([]usagecost.ProjectSessionItem, 0)
	for _, session := range providerquery.SlicePage(selected.Sessions, sessionOffset, sessionLimit) {
		item := sessionItem(session, usageBySession[session.ExternalSessionID])
		sessionItems = append(sessionItems, usagecost.ProjectSessionItem{
			SessionID: item.SessionID, DisplayTitle: item.DisplayTitle, TitleConfidence: item.TitleConfidence,
			TitleSource: item.TitleSource, TitleReason: item.TitleReason, Model: item.Model,
			Activity: item.Activity, LastActivityAt: item.LastActivityAt, Totals: item.Totals,
		})
	}
	agg := providerquery.AggregateUsage(
		selected.Events,
		*rangeValue,
		usagecost.TrendDay,
		providerquery.AggregateOptions{
			IncludeTrend:     true,
			IncludeModels:    true,
			ModelAttribution: modelAttribution,
		},
		grokUsageFact,
	)
	modelItems := make([]usagecost.ProjectModelItem, 0)
	for _, item := range providerquery.SlicePage(agg.Models, modelOffset, modelLimit) {
		modelItems = append(modelItems, usagecost.ProjectModelItem{DimensionKey: item.DimensionKey, Model: item.Model, Totals: item.Totals})
	}
	globalTotals, _ := providerquery.TotalsForEvents(rangeEvents, grokUsageFact)
	return usagecost.ProjectDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		Range:             *rangeValue,
		ReportingTimeZone: rangeValue.TimeZone,
		PricingVersions:   []string{},
		Item:              projectItemWithTotals(*selected, agg.Totals),
		Daily:             providerquery.ProjectDaily(agg.Trend, "high", "grok_updates", "turn_completed_usage"),
		SessionPage:       *providerquery.PageInfo(sessionOffset, sessionLimit, len(selected.Sessions), snapshot.Generation, sessionFP),
		Sessions:          sessionItems,
		ModelPage:         *providerquery.PageInfo(modelOffset, modelLimit, len(agg.Models), snapshot.Generation, modelFP),
		Models:            modelItems,
		GlobalTotals:      globalTotals,
	}, nil
}

func (service *QueryService) InvocationUsage(ctx context.Context, request invocationusage.InvocationUsageRequest) (invocationusage.InvocationUsageResponse, error) {
	rangeValue, err := basequery.NormalizeExactTimeRange(request.Range, providerquery.MaxRangeDays)
	if err != nil || (request.Granularity != invocationusage.GranularityHour && request.Granularity != invocationusage.GranularityDay) ||
		(request.SourceClass != invocationusage.SourceClassAll && request.SourceClass != invocationusage.SourceClassStructured && request.SourceClass != invocationusage.SourceClassDetected) {
		return invocationusage.InvocationUsageResponse{}, basequery.NewValidationFailure("invocationUsage", nil)
	}
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return invocationusage.InvocationUsageResponse{}, err
	}
	tools := make([]store.GrokToolEvent, 0)
	if request.SourceClass != invocationusage.SourceClassDetected {
		for _, event := range snapshot.ToolEvents {
			if event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS {
				tools = append(tools, event)
			}
		}
	}
	return providerquery.BuildInvocationResponse(
		tools,
		*rangeValue,
		request,
		providerquery.InvocationOptions{
			ProviderContext: contextFor(snapshot),
			Meta:            providerquery.CompleteMeta(nil),
			DefaultSource:   SourceUpdates,
			AIEditCount:     providerquery.Unknown(basequery.NumericCount, basequery.UnknownNotApplicable),
		},
		func(event store.GrokToolEvent) providerquery.ToolFact {
			return providerquery.ToolFact{
				OccurredAtMS:      event.OccurredAtMS,
				ExternalSessionID: event.ExternalSessionID,
				ToolName:          event.ToolName,
				Outcome:           event.Outcome,
			}
		},
	), nil
}

func contextFor(snapshot store.GrokSnapshot) agentprovider.Context {
	ctx := agentprovider.Context{
		EffectiveProvider: agentprovider.Grok,
		Capabilities:      []string{"sessions", "projects", "models", "tools", "tokens", "account"},
		Coverage:          []agentprovider.Coverage{},
	}
	for _, source := range snapshot.Sources {
		ctx.Sources = append(ctx.Sources, source.SourceKey)
		ctx.Coverage = append(ctx.Coverage, agentprovider.Coverage{
			Capability: sourceCapability(source.SourceKey), State: source.State, Source: source.SourceKey,
			Reason: source.CoverageState, ItemCount: &source.RowCount,
		})
		if source.SourceKey == SourceBilling && source.LastSuccessAtMS != nil {
			if !providerquery.ContainsString(ctx.Capabilities, "quota") {
				ctx.Capabilities = append(ctx.Capabilities, "quota")
			}
		}
	}
	if hasReportedCost(snapshot.UsageEvents) && !providerquery.ContainsString(ctx.Capabilities, "reported_cost") {
		ctx.Capabilities = append(ctx.Capabilities, "reported_cost")
	}
	if hasEstimatedCost(snapshot.UsageEvents) && !providerquery.ContainsString(ctx.Capabilities, "estimated_cost") {
		ctx.Capabilities = append(ctx.Capabilities, "estimated_cost")
	}
	return ctx
}

func sourceCapability(source string) string {
	switch source {
	case SourceSummary:
		return "sessions"
	case SourceUpdates:
		return "tokens"
	case SourceBilling:
		return "quota"
	case SourceSessionSearch:
		return "search"
	default:
		return "unknown"
	}
}
