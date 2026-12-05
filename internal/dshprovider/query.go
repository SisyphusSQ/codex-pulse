package dshprovider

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
	DSHSnapshot(context.Context) (store.DSHSnapshot, error)
}

type QueryService struct {
	disabled  bool
	collector *Collector
	reader    SnapshotReader
	sessions  basequery.Specification
	projects  basequery.Specification
	cache     *providerquery.SnapshotCache[store.DSHSnapshot]
}

type discardSnapshotWriter struct{}

func (discardSnapshotWriter) ReplaceDSHSnapshot(context.Context, store.DSHSnapshot) error {
	return nil
}

type emptySnapshotReader struct{}

func (emptySnapshotReader) DSHSnapshot(context.Context) (store.DSHSnapshot, error) {
	return store.DSHSnapshot{}, nil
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
	service := &QueryService{collector: collector, reader: reader, sessions: sessions, projects: projects}
	service.cache = providerquery.NewSnapshotCache[store.DSHSnapshot](
		agentprovider.DSH,
		reader.DSHSnapshot,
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
	_, err := service.RefreshIfDue(ctx)
	return err
}

func (service *QueryService) RefreshIfDue(ctx context.Context) (bool, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return false, ErrCollector
	}
	performed := false
	err := service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		var err error
		performed, err = service.collector.RefreshIfDue(opCtx)
		if performed && err == nil {
			service.cache.Invalidate()
		}
		return err
	})
	return performed, err
}

func (service *QueryService) SetRefreshNotifier(notifier func()) {
	if service == nil {
		return
	}
	service.cache.SetRefreshNotifier(notifier)
}

func (service *QueryService) snapshot(ctx context.Context) (store.DSHSnapshot, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return store.DSHSnapshot{}, ErrCollector
	}
	if service.disabled {
		return store.DSHSnapshot{}, basequery.NewUnavailableFailure(nil)
	}
	snapshot, err := service.cache.Load(ctx)
	if err != nil {
		return store.DSHSnapshot{}, err
	}
	service.cache.ScheduleRefresh("local", time.Minute, service.collector.RefreshIfDue)
	return snapshot, nil
}

func (service *QueryService) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	rangeValue, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil || !providerquery.ValidTrendGranularity(request.Granularity) {
		return usagecost.UsageCostResponse{}, fmt.Errorf("%w: dsh usage request", basequery.ErrValidation)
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
			IncludeTrend:          true,
			IncludeModels:         !request.TokenTotalsOnly,
			IncludeActivity:       request.IncludeActivityDistribution,
			IncludePricedSubtotal: true,
			ModelAttribution:      modelAttribution,
		},
		dshUsageFact,
	)
	totals := agg.Totals
	gaps := summedGaps(snapshot.Sessions, gapsInRange(snapshot, *rangeValue))
	for _, source := range snapshot.Sources {
		if len(events) == 0 && gaps.count == 0 && source.SourceKey == SourceUpdates && (source.State == "unavailable" || source.State == "not_configured") {
			gaps.undated = true
		}
	}
	applyRequestGaps(&totals, gaps, int64(len(events)))
	meta := snapshotMeta(snapshot, nil)
	if gaps.undated || (totals.MissingUsageRequestCount != nil && *totals.MissingUsageRequestCount > 0) {
		meta = providerquery.PartialMeta(nil)
	}
	response := usagecost.UsageCostResponse{
		ProviderContext:      contextFor(snapshot),
		Meta:                 meta,
		Range:                *rangeValue,
		ReportingTimeZone:    rangeValue.TimeZone,
		Totals:               totals,
		Trend:                agg.Trend,
		ActivityDistribution: agg.ActivityDistribution,
		PricingSource:        agg.PricingSource,
		PricingVersions:      agg.PricingVersions,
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
	sessions, err := providerquery.FilterSessions(snapshot.Sessions, validated, dshSessionFilterMeta)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	usageBySession := groupUsageBySession(snapshot.UsageEvents)
	providerquery.SortSessions(sessions, validated.Sort[0], usageBySession, dshSessionFilterMeta, tokenTotal, estimatedTotal)
	page, err := providerquery.CollectUsagePage(sessions, validated, snapshot.Generation,
		func(s store.DSHSession) []store.DSHUsageEvent { return usageBySession[s.ExternalSessionID] },
		dshUsageFact, sessionItemWithTotals)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	for _, scope := range []struct {
		totals   *usagecost.UsageTotals
		sessions []store.DSHSession
	}{{&page.MatchedTotals, sessions}, {&page.PageTotals, page.Rows}} {
		recorded := *scope.totals.TurnCount.Value
		applyRequestGaps(scope.totals, requestGaps{count: sessionRequestCount(scope.sessions) - recorded}, recorded)
	}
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
	var session *store.DSHSession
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
		fact := dshUsageFact(event)
		var turnAcc providerquery.TotalsAccumulator
		turnAcc.Add(fact)
		turnTotals, estimatedOK := turnAcc.Build()
		turnTotals.TurnCount = providerquery.Known(1, basequery.NumericCount)
		status := usagecost.SessionTurnPricingUnpriced
		var version *string
		if estimatedOK && turnTotals.EstimatedUSDMicros.Value != nil {
			status = usagecost.SessionTurnPricingPriced
			v := fact.PricingVersion
			version = &v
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
		dshUsageFact,
	)
	item := sessionItemWithTotals(*session, len(events), agg.Totals)
	var currency *string
	if len(agg.PricingVersions) > 0 {
		c := "USD"
		currency = &c
	}
	return usagecost.SessionDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		PricingSource:     agg.PricingSource,
		Currency:          currency,
		PricingVersions:   agg.PricingVersions,
		UnpricedReasons:   []usagecost.ReasonCount{},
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
	rangeEvents := usageEventsInRange(snapshot.UsageEvents, *validated.TimeRange)
	rangeGaps := gapsInRange(snapshot, *validated.TimeRange)
	candidates := projectSessionsInRange(snapshot.Sessions, rangeEvents, rangeGaps, *validated.TimeRange)
	filters := validated
	filters.TimeRange = nil // candidates already include all observed activity in range.
	sessions, err := providerquery.FilterSessionsForProjects(candidates, filters, dshSessionFilterMeta)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	groups := projectGroups(sessions, rangeEvents)
	providerquery.SortProjects(groups, validated.Sort[0], tokenTotal, estimatedTotal)
	page, err := providerquery.CollectUsagePage(groups, validated, snapshot.Generation,
		func(group dshProjectGroup) []store.DSHUsageEvent { return group.Events },
		dshUsageFact, func(group dshProjectGroup, _ int, totals usagecost.UsageTotals) usagecost.ProjectItem {
			applyRequestGaps(&totals, summedGaps(group.Sessions, rangeGaps), int64(len(group.Events)))
			return projectItemWithTotals(group, totals)
		})
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	globalTotals, _ := providerquery.TotalsForEvents(rangeEvents, dshUsageFact)
	applyRequestGaps(&globalTotals, summedGaps(snapshot.Sessions, rangeGaps), int64(len(rangeEvents)))
	applyRequestGaps(&page.MatchedTotals, summedGaps(sessions, rangeGaps), *page.MatchedTotals.TurnCount.Value)
	var pageSessions []store.DSHSession
	for _, group := range page.Rows {
		pageSessions = append(pageSessions, group.Sessions...)
	}
	applyRequestGaps(&page.PageTotals, summedGaps(pageSessions, rangeGaps), *page.PageTotals.TurnCount.Value)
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
	rangeGaps := gapsInRange(snapshot, *rangeValue)
	groups := projectGroups(projectSessionsInRange(snapshot.Sessions, rangeEvents, rangeGaps, *rangeValue), rangeEvents)
	var selected *dshProjectGroup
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
	modelFP := providerquery.DigestString("project-models:" + request.DimensionKey)[:16]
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
		events := usageBySession[session.ExternalSessionID]
		totals, _ := totalsForUsageEvents(events)
		item := sessionItemWithGaps(session, len(events), totals, rangeGaps[session.ExternalSessionID])
		sessionItems = append(sessionItems, usagecost.ProjectSessionItem{
			SessionID: item.SessionID, DisplayTitle: item.DisplayTitle, TitleConfidence: item.TitleConfidence,
			TitleSource: item.TitleSource, TitleReason: item.TitleReason, Model: item.Model,
			Activity: item.Activity, LastActivityAt: item.LastActivityAt, Totals: item.Totals,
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
		dshUsageFact,
	)
	modelItems := make([]usagecost.ProjectModelItem, 0)
	for _, item := range providerquery.SlicePage(selectedAgg.Models, modelOffset, modelLimit) {
		modelItems = append(modelItems, usagecost.ProjectModelItem{DimensionKey: item.DimensionKey, Model: item.Model, Totals: item.Totals})
	}
	globalTotals, _ := providerquery.TotalsForEvents(rangeEvents, dshUsageFact)
	applyRequestGaps(&globalTotals, summedGaps(snapshot.Sessions, rangeGaps), int64(len(rangeEvents)))
	applyRequestGaps(&selectedAgg.Totals, summedGaps(selected.Sessions, rangeGaps), int64(len(selected.Events)))
	return usagecost.ProjectDetailResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              snapshotMeta(snapshot, nil),
		Range:             *rangeValue,
		ReportingTimeZone: rangeValue.TimeZone,
		PricingVersions:   selectedAgg.PricingVersions,
		Item:              projectItemWithTotals(*selected, selectedAgg.Totals),
		Daily:             providerquery.ProjectDaily(selectedAgg.Trend, "high", "dsh_updates", "turn_completed_usage"),
		SessionPage:       *providerquery.PageInfo(sessionOffset, sessionLimit, len(selected.Sessions), snapshot.Generation, sessionFP),
		Sessions:          sessionItems,
		ModelPage:         *providerquery.PageInfo(modelOffset, modelLimit, len(selectedAgg.Models), snapshot.Generation, modelFP),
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
	tools := make([]store.DSHToolEvent, 0)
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
			Meta:            snapshotMeta(snapshot, nil),
			DefaultSource:   SourceUpdates,
			AIEditCount:     providerquery.Unknown(basequery.NumericCount, basequery.UnknownNotApplicable),
		},
		func(event store.DSHToolEvent) providerquery.ToolFact {
			return providerquery.ToolFact{
				ToolName:          event.ToolName,
				ExternalSessionID: event.ExternalSessionID,
				OccurredAtMS:      event.OccurredAtMS,
				Outcome:           event.Outcome,
				Source:            SourceUpdates,
			}
		},
	), nil
}

func contextFor(snapshot store.DSHSnapshot) agentprovider.Context {
	ctx := agentprovider.Context{
		EffectiveProvider: agentprovider.DSH,
		Capabilities:      []string{"sessions", "projects", "models", "tools", "tokens"},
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
	default:
		return "unknown"
	}
}
