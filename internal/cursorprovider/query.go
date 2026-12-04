package cursorprovider

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"strings"
	"sync"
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

const (
	activityBucketTargetCount  = 36
	activityBucketMinimumCount = 24
	activityBucketMaximumCount = 48
)

var activityBucketMinuteOptions = [...]int{60, 120, 180, 360, 720, 1_440}

type SnapshotReader interface {
	CursorSnapshot(context.Context) (store.CursorSnapshot, error)
}

type Refresher interface {
	Refresh(context.Context) error
}

type conditionalRefresher interface {
	RefreshIfDue(context.Context) (bool, error)
}

type classifiedOnlineRefresher interface {
	RefreshClassified(context.Context, bool) OnlineRefreshClass
}

type QueryService struct {
	collector *Collector
	dashboard Refresher
	grokBotMu sync.Mutex
	grokBot   Refresher
	reader    SnapshotReader
	sessions  basequery.Specification
	projects  basequery.Specification
	cache     *providerquery.SnapshotCache[store.CursorSnapshot]
}

func NewQueryService(collector *Collector, reader SnapshotReader, dashboard ...Refresher) (*QueryService, error) {
	if collector == nil || reader == nil || len(dashboard) > 1 || len(dashboard) == 1 && dashboard[0] == nil {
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
	if len(dashboard) == 1 {
		service.dashboard = dashboard[0]
	}
	service.cache = providerquery.NewSnapshotCache[store.CursorSnapshot](
		agentprovider.Cursor,
		reader.CursorSnapshot,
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
	if service == nil || service.dashboard == nil || ctx == nil {
		return ErrCollector
	}
	return service.cache.WithOperation(ctx, 0, func(opCtx context.Context) error {
		if err := service.dashboard.Refresh(opCtx); err != nil {
			return err
		}
		service.cache.Invalidate()
		service.cache.NotifyRefresh()
		return nil
	})
}

func (service *QueryService) loadSnapshot(ctx context.Context) (store.CursorSnapshot, error) {
	return service.cache.Load(ctx)
}

func (service *QueryService) invalidateSnapshot() {
	service.cache.Invalidate()
}

func (service *QueryService) snapshot(ctx context.Context) (store.CursorSnapshot, error) {
	if service == nil || service.collector == nil || service.reader == nil {
		return store.CursorSnapshot{}, ErrCollector
	}
	snapshot, err := service.cache.Load(ctx)
	if err != nil {
		return store.CursorSnapshot{}, err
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

func (service *QueryService) SetGrokBotRefresher(refresher Refresher) {
	if service == nil {
		return
	}
	service.grokBotMu.Lock()
	service.grokBot = refresher
	service.grokBotMu.Unlock()
}

// SetRefreshNotifier registers a lightweight invalidation callback. Source
// credentials and results stay inside the Helper; the callback only tells
// clients to re-query the committed local snapshot.
func (service *QueryService) SetRefreshNotifier(notifier func()) {
	if service == nil {
		return
	}
	service.cache.SetRefreshNotifier(notifier)
}

func (service *QueryService) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	rangeValue, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil || !providerquery.ValidTrendGranularity(request.Granularity) {
		return usagecost.UsageCostResponse{}, fmt.Errorf("%w: cursor usage request", basequery.ErrValidation)
	}
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.UsageCostResponse{}, err
	}
	events := usageEventsInRange(snapshot.UsageEvents, *rangeValue)
	requests := requestEventsInRange(snapshot.RequestEvents, *rangeValue)
	exactUsage := exactUsageAvailable(snapshot)
	dashboardEvents, dashboardAvailable, dashboardStale := dashboardEventsInRange(snapshot, *rangeValue)
	response := usagecost.UsageCostResponse{
		ProviderContext:   contextFor(snapshot),
		Meta:              providerquery.CompleteMeta(nil),
		Range:             *rangeValue,
		ReportingTimeZone: rangeValue.TimeZone,
		PricingVersions:   []string{},
		Trend:             []usagecost.TrendPoint{},
		Models:            []usagecost.UsageModelItem{},
		UnpricedReasons:   []usagecost.ReasonCount{},
		CursorUsagePools:  []usagecost.CursorUsagePoolSummary{},
	}
	if dashboardAvailable {
		agg := aggregateDashboardUsage(
			dashboardEvents, *rangeValue, request.Granularity, true, !request.TokenTotalsOnly, true,
		)
		response.Totals = agg.totals
		response.CursorUsagePools = agg.pools
		response.Trend = agg.trend
		if request.IncludeActivityDistribution {
			response.ActivityDistribution = dashboardActivityDistribution(dashboardEvents, *rangeValue)
		}
		reported := known(agg.reportedMicros, basequery.NumericMicroUSD)
		cursorTokenFee := known(agg.tokenFeeMicros, basequery.NumericMicroUSD)
		dataAsOf := known(snapshot.DashboardWindowEndMS, basequery.NumericMilliseconds)
		reportedSource := SourceDashboard
		response.ReportedUSDMicros = &reported
		response.CursorTokenFeeUSDMicros = &cursorTokenFee
		response.ReportedCostSource = &reportedSource
		response.DataAsOfMS = &dataAsOf
		if snapshot.DashboardPlanUsage != nil {
			response.CursorBilling = cursorBillingSummary(snapshot)
		}
		if dashboardStale {
			response.Meta = providerquery.PartialMeta(nil)
		}
		currency := "USD"
		response.Currency = &currency
		if response.Totals.EstimatedUSDMicros.Value != nil {
			pricingSource := cursorPricingSourceURL
			response.PricingSource = &pricingSource
			response.PricingVersions = []string{cursorPricingVersion}
		}
		if !request.TokenTotalsOnly {
			response.Models = agg.models
			response.UnpricedReasons = cursorDashboardUnpricedReasons(agg.estimate)
		}
	} else {
		agg := aggregateLocalUsage(events, *rangeValue, request.Granularity, exactUsage, true, !request.TokenTotalsOnly)
		response.Totals = agg.totals
		response.Totals.TurnCount = known(int64(len(requests)), basequery.NumericCount)
		response.Trend = agg.trend
		if request.IncludeActivityDistribution && exactUsage {
			response.ActivityDistribution = localActivityDistribution(events, *rangeValue)
		}
		if !request.TokenTotalsOnly {
			response.Models = agg.models
			if len(events) > 0 {
				response.UnpricedReasons = []usagecost.ReasonCount{{
					Reason: pricing.CostReasonMissingPriceComponent,
					Count:  known(int64(len(events)), basequery.NumericCount),
				}}
			}
		}
	}
	response.ActivitySummary = usagecost.ComputeUsageCostActivitySummary(response, request.Granularity)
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
	sessions, err := cursorSessions(snapshot, validated)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	usageBySession := groupUsageBySession(snapshot.UsageEvents)
	exactUsage := exactUsageAvailable(snapshot)
	dashboardRange := dereferenceRange(validated.TimeRange, snapshot)
	dashboardEvents, dashboardAvailable, dashboardPartial := dashboardEventsInRange(snapshot, dashboardRange)
	dashboardBySession, dashboardAttributable := attributableDashboardEvents(snapshot.Sessions, dashboardEvents)
	lifecycleDashboardBySession, _ := attributableDashboardEvents(snapshot.Sessions, snapshot.DashboardUsageEvents)
	useDashboard := dashboardAvailable && dashboardAttributable
	sortCursorSessions(sessions, validated.Sort[0], usageBySession, exactUsage, lifecycleDashboardBySession, dashboardAvailable)
	lifecycleDashboardPartial := dashboardSessionLifecyclePartial(
		snapshot, sessions, lifecycleDashboardBySession, dashboardAvailable,
	)
	fp := providerquery.QueryFingerprint(validated)
	offset, limit, err := providerquery.Page(validated.Page, snapshot.Generation, fp)
	if err != nil {
		return usagecost.SessionListResponse{}, err
	}
	pageSessions := providerquery.SlicePage(sessions, offset, limit)
	items := make([]usagecost.SessionItem, 0, len(pageSessions))
	for _, session := range pageSessions {
		if dashboardAvailable && len(lifecycleDashboardBySession[session.ExternalSessionID]) > 0 {
			items = append(items, dashboardSessionItem(session, lifecycleDashboardBySession[session.ExternalSessionID]))
		} else {
			items = append(items, sessionItem(session, usageBySession[session.ExternalSessionID], exactUsage))
		}
	}
	next := providerquery.PageInfo(offset, limit, len(sessions), snapshot.Generation, fp)
	var matchedTotals, pageTotals usagecost.UsageTotals
	if useDashboard {
		matchedTotals = totalsForDashboardEvents(dashboardEventsForSessions(dashboardBySession, sessions))
		pageTotals = totalsForDashboardEvents(dashboardEventsForSessions(dashboardBySession, pageSessions))
	} else {
		allEvents := make([]store.CursorUsageEvent, 0)
		pageEvents := make([]store.CursorUsageEvent, 0)
		for _, session := range sessions {
			allEvents = append(allEvents, usageBySession[session.ExternalSessionID]...)
		}
		for _, item := range pageSessions {
			pageEvents = append(pageEvents, usageBySession[item.ExternalSessionID]...)
		}
		matchedTotals = totalsForUsageEvents(allEvents, exactUsage)
		pageTotals = totalsForUsageEvents(pageEvents, exactUsage)
		matchedTotals.TurnCount = known(cursorSessionRequestCount(sessions), basequery.NumericCount)
		pageTotals.TurnCount = known(cursorSessionRequestCount(pageSessions), basequery.NumericCount)
	}
	meta := providerquery.CompleteMeta(next)
	if dashboardAvailable && (dashboardPartial || !dashboardAttributable || lifecycleDashboardPartial) {
		meta = providerquery.PartialMeta(next)
	}
	return usagecost.SessionListResponse{
		ProviderContext: contextFor(snapshot), Meta: meta, Items: items,
		MatchedCount:  known(int64(len(sessions)), basequery.NumericCount),
		MatchedTotals: matchedTotals, PageTotals: pageTotals,
	}, nil
}

func (service *QueryService) SessionDetail(ctx context.Context, request usagecost.SessionDetailRequest) (usagecost.SessionDetailResponse, error) {
	snapshot, err := service.snapshot(ctx)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	var session *store.CursorSession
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
	dashboardRange := rangeValue
	if snapshot.DashboardGeneration > 0 && snapshot.DashboardWindowEndMS > snapshot.DashboardWindowStartMS {
		dashboardRange = basequery.UTCTimeRange{
			StartAtMS: snapshot.DashboardWindowStartMS, EndAtMS: snapshot.DashboardWindowEndMS,
			TimeZone: timezone,
		}
	}
	dashboardEvents, dashboardAvailable, _ := dashboardEventsInRange(snapshot, dashboardRange)
	dashboardPartial := dashboardAvailable && (snapshot.DashboardWindowStartMS > session.CreatedAtMS ||
		snapshot.DashboardWindowEndMS <= session.LastActivityAtMS)
	dashboardBySession, dashboardAttributable := attributableDashboardEvents(snapshot.Sessions, dashboardEvents)
	sessionDashboardEvents := dashboardBySession[session.ExternalSessionID]
	useDashboard := dashboardAvailable && len(sessionDashboardEvents) > 0
	if useDashboard {
		for _, event := range sessionDashboardEvents {
			rangeValue.StartAtMS = minPositive(rangeValue.StartAtMS, event.OccurredAtMS)
			rangeValue.EndAtMS = maxInt64(rangeValue.EndAtMS, event.OccurredAtMS+1)
		}
	}
	events := groupUsageBySession(snapshot.UsageEvents)[session.ExternalSessionID]
	exactUsage := exactUsageAvailable(snapshot)
	sort.Slice(events, func(i, j int) bool { return events[i].OccurredAtMS < events[j].OccurredAtMS })
	requests := requestEventsForSession(snapshot.RequestEvents, session.ExternalSessionID)
	sort.Slice(requests, func(i, j int) bool {
		if requests[i].OccurredAtMS != requests[j].OccurredAtMS {
			return requests[i].OccurredAtMS < requests[j].OccurredAtMS
		}
		return requests[i].EventID < requests[j].EventID
	})
	turnFP := digestString("session-turns:" + session.ExternalSessionID)[:16]
	offset, limit, err := providerquery.Page(request.TurnPage, snapshot.Generation, turnFP)
	if err != nil {
		return usagecost.SessionDetailResponse{}, err
	}
	turns := make([]usagecost.SessionTurnItem, 0)
	usageByID := make(map[string]store.CursorUsageEvent, len(events))
	for _, event := range events {
		usageByID[event.EventID] = event
	}
	for _, requestEvent := range providerquery.SlicePage(requests, offset, limit) {
		usageEvent, hasUsage := usageByID[requestEvent.EventID]
		turnTotals := unavailableUsageTotals()
		model := modelAttribution(nil)
		if hasUsage {
			turnTotals = totalsForUsageEvents([]store.CursorUsageEvent{usageEvent}, exactUsage)
			model = modelAttribution(usageEvent.ModelKey)
		}
		turnTotals.TurnCount = known(1, basequery.NumericCount)
		turns = append(turns, usagecost.SessionTurnItem{
			TimelineKey: requestEvent.EventID, State: usagecost.SessionTurnComplete,
			Model: model, StartedAt: known(requestEvent.OccurredAtMS, basequery.NumericMilliseconds),
			CompletedAt: known(requestEvent.OccurredAtMS, basequery.NumericMilliseconds),
			ObservedAt:  known(requestEvent.OccurredAtMS, basequery.NumericMilliseconds), Totals: turnTotals,
			PricingStatus:  usagecost.SessionTurnPricingUnpriced,
			UnpricedReason: pointerCostReason(pricing.CostReasonMissingPriceComponent),
		})
	}
	turnPage := providerquery.PageInfo(offset, limit, len(requests), snapshot.Generation, turnFP)
	meta := providerquery.CompleteMeta(nil)
	pricingVersions := []string{}
	var pricingSource, currency *string
	var item usagecost.SessionItem
	var models []usagecost.UsageModelItem
	var trend []usagecost.TrendPoint
	if useDashboard {
		agg := aggregateDashboardUsage(sessionDashboardEvents, rangeValue, usagecost.TrendDay, true, true, false)
		item = sessionItemWithTotals(*session, agg.totals)
		item.Model = dashboardModelAttribution(sessionDashboardEvents, session.ModelKey)
		models = agg.models
		trend = agg.trend
		if dashboardPartial || !dashboardAttributable {
			meta = providerquery.PartialMeta(nil)
		}
		if item.Totals.EstimatedUSDMicros.Value != nil {
			source, currencyValue := cursorPricingSourceURL, "USD"
			pricingSource, currency = &source, &currencyValue
			pricingVersions = []string{cursorPricingVersion}
		}
	} else {
		agg := aggregateLocalUsage(events, rangeValue, usagecost.TrendDay, exactUsage, true, true)
		totals := agg.totals
		totals.TurnCount = known(session.RequestCount, basequery.NumericCount)
		item = sessionItemWithTotals(*session, totals)
		models = agg.models
		trend = agg.trend
	}
	return usagecost.SessionDetailResponse{
		ProviderContext: contextFor(snapshot), Meta: meta, PricingSource: pricingSource, Currency: currency,
		PricingVersions: pricingVersions,
		UnpricedReasons: []usagecost.ReasonCount{}, Item: item, TurnPage: *turnPage,
		Turns: turns, ReportingTimeZone: timezone, TrendGranularity: usagecost.TrendDay,
		Trend: trend, Models: models,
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
	sessions, err := cursorSessionsForProjects(snapshot, validated)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	responseRange := *validated.TimeRange
	rangeEvents := usageEventsInRange(snapshot.UsageEvents, responseRange)
	rangeRequests := requestEventsInRange(snapshot.RequestEvents, responseRange)
	dashboardEvents, dashboardAvailable, dashboardPartial := dashboardEventsInRange(snapshot, responseRange)
	dashboardBySession, dashboardAttributable := attributableDashboardEvents(snapshot.Sessions, dashboardEvents)
	useDashboard := dashboardAvailable && dashboardAttributable
	groups := projectGroups(sessions, rangeEvents, rangeRequests, dashboardBySession)
	exactUsage := exactUsageAvailable(snapshot)
	sortCursorProjects(groups, validated.Sort[0], exactUsage, useDashboard)
	fp := providerquery.QueryFingerprint(validated)
	offset, limit, err := providerquery.Page(validated.Page, snapshot.Generation, fp)
	if err != nil {
		return usagecost.ProjectListResponse{}, err
	}
	pageGroups := providerquery.SlicePage(groups, offset, limit)
	items := make([]usagecost.ProjectItem, 0, len(pageGroups))
	for _, group := range pageGroups {
		items = append(items, projectItem(group, exactUsage, useDashboard))
	}
	var globalTotals, pageTotals usagecost.UsageTotals
	if useDashboard {
		globalTotals = totalsForDashboardEvents(dashboardEventsForProjectGroups(groups))
		pageTotals = totalsForDashboardEvents(dashboardEventsForProjectGroups(pageGroups))
	} else {
		pageEvents := make([]store.CursorUsageEvent, 0)
		pageRequests := make([]store.CursorRequestEvent, 0)
		for _, group := range pageGroups {
			pageEvents = append(pageEvents, group.events...)
			pageRequests = append(pageRequests, group.requests...)
		}
		globalTotals = totalsForUsageEvents(rangeEvents, exactUsage)
		pageTotals = totalsForUsageEvents(pageEvents, exactUsage)
		globalTotals.TurnCount = known(int64(len(rangeRequests)), basequery.NumericCount)
		pageTotals.TurnCount = known(int64(len(pageRequests)), basequery.NumericCount)
	}
	meta := providerquery.CompleteMeta(providerquery.PageInfo(offset, limit, len(groups), snapshot.Generation, fp))
	if useDashboard && dashboardPartial {
		meta = providerquery.PartialMeta(meta.Page)
	}
	return usagecost.ProjectListResponse{
		ProviderContext: contextFor(snapshot), Meta: meta,
		Range: responseRange, ReportingTimeZone: responseRange.TimeZone, PricingVersions: []string{}, Items: items,
		MatchedCount: known(int64(len(groups)), basequery.NumericCount), GlobalTotals: globalTotals,
		MatchedTotals: globalTotals, PageTotals: pageTotals,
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
	exactUsage := exactUsageAvailable(snapshot)
	rangeRequests := requestEventsInRange(snapshot.RequestEvents, *rangeValue)
	dashboardEvents, dashboardAvailable, dashboardPartial := dashboardEventsInRange(snapshot, *rangeValue)
	dashboardBySession, dashboardAttributable := attributableDashboardEvents(snapshot.Sessions, dashboardEvents)
	useDashboard := dashboardAvailable && dashboardAttributable
	groups := projectGroups(filterSessions(snapshot.Sessions, rangeValue), rangeEvents, rangeRequests, dashboardBySession)
	var selected *cursorProjectGroup
	for index := range groups {
		if groups[index].key == request.DimensionKey {
			selected = &groups[index]
			break
		}
	}
	if selected == nil {
		return usagecost.ProjectDetailResponse{}, basequery.NewNotFoundFailure(nil)
	}
	sessionFP := digestString("project-sessions:" + request.DimensionKey)[:16]
	sessionOffset, sessionLimit, err := providerquery.Page(request.SessionPage, snapshot.Generation, sessionFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	modelFP := digestString("project-models:" + request.DimensionKey)[:16]
	modelOffset, modelLimit, err := providerquery.Page(request.ModelPage, snapshot.Generation, modelFP)
	if err != nil {
		return usagecost.ProjectDetailResponse{}, err
	}
	usageBySession := groupUsageBySession(selected.events)
	sessionItems := make([]usagecost.ProjectSessionItem, 0)
	for _, session := range providerquery.SlicePage(selected.sessions, sessionOffset, sessionLimit) {
		var item usagecost.SessionItem
		if useDashboard {
			item = dashboardSessionItem(session, dashboardBySession[session.ExternalSessionID])
		} else {
			item = sessionItem(session, usageBySession[session.ExternalSessionID], exactUsage)
		}
		sessionItems = append(sessionItems, usagecost.ProjectSessionItem{
			SessionID: item.SessionID, DisplayTitle: item.DisplayTitle, TitleConfidence: item.TitleConfidence,
			TitleSource: item.TitleSource, TitleReason: item.TitleReason, Model: item.Model,
			Activity: item.Activity, LastActivityAt: item.LastActivityAt, Totals: item.Totals,
		})
	}
	var models []usagecost.UsageModelItem
	var daily []usagecost.ProjectDailyPoint
	var item usagecost.ProjectItem
	var globalTotals usagecost.UsageTotals
	if useDashboard {
		agg := aggregateDashboardUsage(selected.dashboardEvents, *rangeValue, usagecost.TrendDay, true, true, false)
		models = agg.models
		daily = providerquery.ProjectDaily(agg.trend, "high", SourceDashboard, "official_usage_event")
		item = projectItemWithTotals(*selected, agg.totals)
		globalTotals = totalsForDashboardEvents(dashboardEvents)
	} else {
		agg := aggregateLocalUsage(selected.events, *rangeValue, usagecost.TrendDay, exactUsage, true, true)
		models = agg.models
		daily = providerquery.ProjectDaily(agg.trend, "high", "cursor_state_usage", "exact_usage_event")
		totals := agg.totals
		totals.TurnCount = known(int64(len(selected.requests)), basequery.NumericCount)
		item = projectItemWithTotals(*selected, totals)
		globalTotals = totalsForUsageEvents(rangeEvents, exactUsage)
		globalTotals.TurnCount = known(int64(len(rangeRequests)), basequery.NumericCount)
	}
	modelItems := make([]usagecost.ProjectModelItem, 0)
	for _, m := range providerquery.SlicePage(models, modelOffset, modelLimit) {
		modelItems = append(modelItems, usagecost.ProjectModelItem{DimensionKey: m.DimensionKey, Model: m.Model, Totals: m.Totals})
	}
	meta := providerquery.CompleteMeta(nil)
	if useDashboard && dashboardPartial {
		meta = providerquery.PartialMeta(nil)
	}
	return usagecost.ProjectDetailResponse{
		ProviderContext: contextFor(snapshot), Meta: meta, Range: *rangeValue,
		ReportingTimeZone: rangeValue.TimeZone, PricingVersions: []string{}, Item: item,
		Daily:       daily,
		SessionPage: *providerquery.PageInfo(sessionOffset, sessionLimit, len(selected.sessions), snapshot.Generation, sessionFP), Sessions: sessionItems,
		ModelPage: *providerquery.PageInfo(modelOffset, modelLimit, len(models), snapshot.Generation, modelFP), Models: modelItems,
		GlobalTotals: globalTotals,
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
	tools := make([]store.CursorToolEvent, 0)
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
			AIEditCount:     cursorAIEditCount(snapshot, *rangeValue),
		},
		func(event store.CursorToolEvent) providerquery.ToolFact {
			return providerquery.ToolFact{
				OccurredAtMS:      event.OccurredAtMS,
				ExternalSessionID: event.ExternalSessionID,
				ToolName:          event.ToolName,
				Outcome:           event.Outcome,
				Source:            event.Provenance,
			}
		},
	), nil
}

func contextFor(snapshot store.CursorSnapshot) agentprovider.Context {
	ctx := agentprovider.Context{
		EffectiveProvider: agentprovider.Cursor,
		Capabilities:      []string{"sessions", "projects", "models", "tools", "ai_edits", "requests"},
		Coverage:          []agentprovider.Coverage{},
	}
	tokensAvailable := false
	if len(snapshot.DashboardQuotaObservations) > 0 {
		ctx.Capabilities = append(ctx.Capabilities, "quota")
	}
	for _, source := range snapshot.Sources {
		ctx.Sources = append(ctx.Sources, source.SourceKey)
		capability := sourceCapability(source.SourceKey)
		ctx.Coverage = append(ctx.Coverage, agentprovider.Coverage{
			Capability: capability, State: source.State, Source: source.SourceKey, Reason: source.CoverageState,
			ItemCount: &source.RowCount,
		})
		if source.SourceKey == SourceState && source.State == "available" {
			tokensAvailable = true
		}
		if source.SourceKey == SourceDashboardGrokBot && !providerquery.ContainsString(ctx.Capabilities, "quota") {
			ctx.Capabilities = append(ctx.Capabilities, "quota")
		}
		if source.SourceKey == SourceDashboard && source.LastSuccessAtMS != nil {
			tokensAvailable = true
			if !providerquery.ContainsString(ctx.Capabilities, "reported_cost") {
				ctx.Capabilities = append(ctx.Capabilities, "reported_cost")
			}
			if !providerquery.ContainsString(ctx.Capabilities, "estimated_cost") {
				ctx.Capabilities = append(ctx.Capabilities, "estimated_cost")
			}
		}
	}
	if tokensAvailable {
		ctx.Capabilities = append(ctx.Capabilities, "tokens")
	}
	return ctx
}

func sourceCapability(source string) string {
	switch source {
	case SourceTranscripts, SourceConversationSearch:
		return "sessions"
	case SourceState:
		return "tokens"
	case SourceAITracking:
		return "ai_edits"
	case SourceHooks:
		return "realtime"
	case SourceDashboard:
		return "reported_cost"
	case SourceDashboardGrokBot:
		return "quota"
	default:
		return "unknown"
	}
}

func usageEventsInRange(events []store.CursorUsageEvent, rangeValue basequery.UTCTimeRange) []store.CursorUsageEvent {
	return providerquery.FilterSlice(events, func(event store.CursorUsageEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
}

func requestEventsInRange(events []store.CursorRequestEvent, rangeValue basequery.UTCTimeRange) []store.CursorRequestEvent {
	return providerquery.FilterSlice(events, func(event store.CursorRequestEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
}

func dashboardEventsInRange(snapshot store.CursorSnapshot, rangeValue basequery.UTCTimeRange) ([]store.CursorDashboardUsageEvent, bool, bool) {
	if snapshot.DashboardGeneration <= 0 || snapshot.DashboardWindowStartMS >= rangeValue.EndAtMS ||
		snapshot.DashboardWindowEndMS <= rangeValue.StartAtMS {
		return nil, false, false
	}
	result := providerquery.FilterSlice(snapshot.DashboardUsageEvents, func(event store.CursorDashboardUsageEvent) bool {
		return event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS
	})
	partial := snapshot.DashboardWindowStartMS > rangeValue.StartAtMS ||
		snapshot.DashboardWindowEndMS < rangeValue.EndAtMS
	return result, true, partial
}

type dashboardTotalsAcc struct {
	turns, input, output, cacheWrite, cacheRead int64
	first, last                                 int64
	reportedMicros, tokenFeeMicros              int64
	eventCount                                  int
	hasPriceable                                bool
	pricedTurns, unpricedTurns                  int64
	unpricedReasons                             map[pricing.CostReason]int64
	numerator                                   *big.Int
}

func (a *dashboardTotalsAcc) add(
	event store.CursorDashboardUsageEvent,
	reason pricing.CostReason,
	eventNumerator *big.Int,
) {
	occ := event.OccurrenceCount
	a.eventCount++
	a.turns += occ
	a.input += event.InputTokens * occ
	a.output += event.OutputTokens * occ
	a.cacheWrite += event.CacheWriteTokens * occ
	a.cacheRead += event.CacheReadTokens * occ
	a.first = minPositive(a.first, event.OccurredAtMS)
	a.last = maxInt64(a.last, event.OccurredAtMS)
	a.reportedMicros += event.ReportedChargeMicros * occ
	a.tokenFeeMicros += event.CursorTokenFeeMicros * occ
	if reason != pricing.CostReasonPriced {
		a.unpricedTurns += occ
		if a.unpricedReasons == nil {
			a.unpricedReasons = make(map[pricing.CostReason]int64)
		}
		a.unpricedReasons[reason] += occ
		return
	}
	a.hasPriceable = true
	a.pricedTurns += occ
	if a.numerator == nil {
		a.numerator = new(big.Int)
	}
	if eventNumerator != nil {
		a.numerator.Add(a.numerator, eventNumerator)
	}
}

func (a *dashboardTotalsAcc) build() (usagecost.UsageTotals, cursorDashboardCostEstimate) {
	estimate := cursorDashboardCostEstimate{
		pricedTurnCount:     a.pricedTurns,
		unpricedTurnCount:   a.unpricedTurns,
		unpricedReasonCount: a.unpricedReasons,
	}
	if estimate.unpricedReasonCount == nil {
		estimate.unpricedReasonCount = make(map[pricing.CostReason]int64)
	}
	if a.eventCount == 0 || a.hasPriceable {
		num := a.numerator
		if num == nil {
			num = new(big.Int)
		}
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(num, big.NewInt(cursorTokensPerMillion), remainder)
		if remainder.Cmp(big.NewInt(cursorTokensPerMillion/2)) >= 0 {
			quotient.Add(quotient, big.NewInt(1))
		}
		if quotient.IsInt64() {
			estimate.estimatedUSDMicros = quotient.Int64()
			estimate.pricingVersion = cursorPricingVersion
			estimate.hasKnownEstimate = true
		}
	}
	estimated := unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable)
	if estimate.hasKnownEstimate {
		estimated = known(estimate.estimatedUSDMicros, basequery.NumericMicroUSD)
	}
	firstActivity, lastActivity := providerquery.ActivityBoundaries(a.turns, a.first, a.last)
	return usagecost.UsageTotals{
		TurnCount:          known(a.turns, basequery.NumericCount),
		InputTokens:        known(a.input+a.cacheWrite, basequery.NumericTokens),
		CachedInputTokens:  known(a.cacheRead, basequery.NumericTokens),
		OutputTokens:       known(a.output, basequery.NumericTokens),
		ReasoningTokens:    unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		TotalTokens:        known(a.input+a.output+a.cacheWrite+a.cacheRead, basequery.NumericTokens),
		EstimatedUSDMicros: estimated,
		PricedTurnCount:    known(estimate.pricedTurnCount, basequery.NumericCount),
		UnpricedTurnCount:  known(estimate.unpricedTurnCount, basequery.NumericCount),
		FirstActivityAtMS:  firstActivity,
		LastActivityAtMS:   lastActivity,
	}, estimate
}

func computeDashboardEventNumerator(event store.CursorDashboardUsageEvent) (pricing.CostReason, *big.Int) {
	reason, rate := cursorDashboardEventPrice(event)
	if reason != pricing.CostReasonPriced {
		return reason, nil
	}
	num := new(big.Int)
	occurrences := big.NewInt(event.OccurrenceCount)
	addCursorCostComponent(num, event.InputTokens, rate.InputMicros, occurrences)
	if rate.CacheWriteMicros != nil {
		addCursorCostComponent(num, event.CacheWriteTokens, *rate.CacheWriteMicros, occurrences)
	}
	addCursorCostComponent(num, event.CacheReadTokens, rate.CacheReadMicros, occurrences)
	addCursorCostComponent(num, event.OutputTokens, rate.OutputMicros, occurrences)
	return reason, num
}

type dashboardAggregateResult struct {
	totals         usagecost.UsageTotals
	estimate       cursorDashboardCostEstimate
	reportedMicros int64
	tokenFeeMicros int64
	trend          []usagecost.TrendPoint
	models         []usagecost.UsageModelItem
	pools          []usagecost.CursorUsagePoolSummary
}

func aggregateDashboardUsage(
	events []store.CursorDashboardUsageEvent,
	rangeValue basequery.UTCTimeRange,
	granularity usagecost.TrendGranularity,
	includeTrend, includeModels, includePools bool,
) dashboardAggregateResult {
	var location *time.Location
	if includeTrend || includeModels {
		if loc, err := time.LoadLocation(rangeValue.TimeZone); err == nil {
			location = loc
		}
	}
	type trendBucket struct {
		start, end time.Time
		acc        dashboardTotalsAcc
	}
	type modelGroup struct {
		acc     dashboardTotalsAcc
		buckets map[int64]*trendBucket
	}

	var global dashboardTotalsAcc
	var trendBuckets map[int64]*trendBucket
	if includeTrend && location != nil {
		trendBuckets = make(map[int64]*trendBucket)
	}
	var modelGroups map[string]*modelGroup
	if includeModels {
		modelGroups = make(map[string]*modelGroup)
	}
	var poolAccs map[string]*dashboardTotalsAcc
	if includePools {
		poolAccs = map[string]*dashboardTotalsAcc{
			pricing.CursorUsagePoolModels:      {},
			pricing.CursorUsagePoolOtherModels: {},
		}
	}

	for _, event := range events {
		reason, num := computeDashboardEventNumerator(event)
		global.add(event, reason, num)

		if includePools {
			poolID := pricing.CursorUsagePoolUnknown
			if event.ModelKey != nil {
				poolID = pricing.CursorUsagePoolForModel(*event.ModelKey, event.OccurredAtMS)
			}
			acc := poolAccs[poolID]
			if acc == nil {
				acc = &dashboardTotalsAcc{}
				poolAccs[poolID] = acc
			}
			acc.add(event, reason, num)
		}

		var bucketKey int64
		var bucketStart, bucketEnd time.Time
		if location != nil {
			bucketStart, bucketEnd = providerquery.BucketBounds(event.OccurredAtMS, location, granularity)
			bucketKey = bucketStart.UnixMilli()
		}

		if trendBuckets != nil {
			tb := trendBuckets[bucketKey]
			if tb == nil {
				tb = &trendBucket{start: bucketStart, end: bucketEnd}
				trendBuckets[bucketKey] = tb
			}
			tb.acc.add(event, reason, num)
		}

		if modelGroups != nil {
			mKey := "unknown"
			if event.ModelKey != nil {
				mKey = *event.ModelKey
			}
			mg := modelGroups[mKey]
			if mg == nil {
				mg = &modelGroup{}
				if location != nil {
					mg.buckets = make(map[int64]*trendBucket)
				}
				modelGroups[mKey] = mg
			}
			mg.acc.add(event, reason, num)
			if mg.buckets != nil {
				mtb := mg.buckets[bucketKey]
				if mtb == nil {
					mtb = &trendBucket{start: bucketStart, end: bucketEnd}
					mg.buckets[bucketKey] = mtb
				}
				mtb.acc.add(event, reason, num)
			}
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
			t, _ := b.acc.build()
			points = append(points, usagecost.TrendPoint{
				Key:       providerquery.TrendKey(b.start, granularity),
				StartAtMS: known(b.start.UnixMilli(), basequery.NumericMilliseconds),
				EndAtMS:   known(b.end.UnixMilli(), basequery.NumericMilliseconds),
				Totals:    t,
			})
		}
		return points
	}

	totals, estimate := global.build()
	res := dashboardAggregateResult{
		totals:         totals,
		estimate:       estimate,
		reportedMicros: global.reportedMicros,
		tokenFeeMicros: global.tokenFeeMicros,
		trend:          []usagecost.TrendPoint{},
		models:         []usagecost.UsageModelItem{},
		pools:          []usagecost.CursorUsagePoolSummary{},
	}
	if includeTrend && location != nil {
		res.trend = buildTrend(trendBuckets)
	}
	if includeModels && len(modelGroups) > 0 {
		keys := make([]string, 0, len(modelGroups))
		for k := range modelGroups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		models := make([]usagecost.UsageModelItem, 0, len(keys))
		for _, k := range keys {
			var modelPtr *string
			if k != "unknown" {
				v := k
				modelPtr = &v
			}
			mg := modelGroups[k]
			t, _ := mg.acc.build()
			models = append(models, usagecost.UsageModelItem{
				DimensionKey: k,
				Model:        modelAttribution(modelPtr),
				Totals:       t,
				Trend:        buildTrend(mg.buckets),
			})
		}
		res.models = models
	}
	if includePools {
		poolIDs := []string{pricing.CursorUsagePoolModels, pricing.CursorUsagePoolOtherModels}
		if unknownAcc := poolAccs[pricing.CursorUsagePoolUnknown]; unknownAcc != nil && unknownAcc.eventCount > 0 {
			poolIDs = append(poolIDs, pricing.CursorUsagePoolUnknown)
		}
		pools := make([]usagecost.CursorUsagePoolSummary, 0, len(poolIDs))
		for _, poolID := range poolIDs {
			acc := poolAccs[poolID]
			t, _ := acc.build()
			pools = append(pools, usagecost.CursorUsagePoolSummary{
				PoolID:                  poolID,
				Totals:                  t,
				ReportedUSDMicros:       known(acc.reportedMicros, basequery.NumericMicroUSD),
				CursorTokenFeeUSDMicros: known(acc.tokenFeeMicros, basequery.NumericMicroUSD),
			})
		}
		res.pools = pools
	}
	return res
}

type localAggregateResult struct {
	totals usagecost.UsageTotals
	trend  []usagecost.TrendPoint
	models []usagecost.UsageModelItem
}

func aggregateLocalUsage(
	events []store.CursorUsageEvent,
	rangeValue basequery.UTCTimeRange,
	granularity usagecost.TrendGranularity,
	exactUsage, includeTrend, includeModels bool,
) localAggregateResult {
	var location *time.Location
	if includeTrend || includeModels {
		if loc, err := time.LoadLocation(rangeValue.TimeZone); err == nil {
			location = loc
		}
	}
	type localAcc struct {
		count, input, output, first, last int64
	}
	addLocal := func(a *localAcc, e store.CursorUsageEvent) {
		a.count++
		a.input += e.InputTokens
		a.output += e.OutputTokens
		a.first = minPositive(a.first, e.OccurredAtMS)
		a.last = maxInt64(a.last, e.OccurredAtMS)
	}
	buildLocal := func(a localAcc) usagecost.UsageTotals {
		if !exactUsage {
			return unavailableUsageTotals()
		}
		firstAct, lastAct := providerquery.ActivityBoundaries(a.count, a.first, a.last)
		return usagecost.UsageTotals{
			TurnCount:          known(a.count, basequery.NumericCount),
			InputTokens:        known(a.input, basequery.NumericTokens),
			CachedInputTokens:  unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
			OutputTokens:       known(a.output, basequery.NumericTokens),
			ReasoningTokens:    unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
			TotalTokens:        known(a.input+a.output, basequery.NumericTokens),
			EstimatedUSDMicros: unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable),
			PricedTurnCount:    known(0, basequery.NumericCount),
			UnpricedTurnCount:  known(a.count, basequery.NumericCount),
			FirstActivityAtMS:  firstAct,
			LastActivityAtMS:   lastAct,
		}
	}

	type bucket struct {
		start, end time.Time
		acc        localAcc
	}
	type modelGroup struct {
		acc     localAcc
		buckets map[int64]*bucket
	}
	var global localAcc
	var trendBuckets map[int64]*bucket
	if includeTrend && location != nil {
		trendBuckets = make(map[int64]*bucket)
	}
	var modelGroups map[string]*modelGroup
	if includeModels {
		modelGroups = make(map[string]*modelGroup)
	}

	for _, ev := range events {
		addLocal(&global, ev)
		var bKey int64
		var bStart, bEnd time.Time
		if location != nil {
			bStart, bEnd = providerquery.BucketBounds(ev.OccurredAtMS, location, granularity)
			bKey = bStart.UnixMilli()
		}
		if trendBuckets != nil {
			tb := trendBuckets[bKey]
			if tb == nil {
				tb = &bucket{start: bStart, end: bEnd}
				trendBuckets[bKey] = tb
			}
			addLocal(&tb.acc, ev)
		}
		if modelGroups != nil {
			mKey := "unknown"
			if ev.ModelKey != nil {
				mKey = *ev.ModelKey
			}
			mg := modelGroups[mKey]
			if mg == nil {
				mg = &modelGroup{}
				if location != nil {
					mg.buckets = make(map[int64]*bucket)
				}
				modelGroups[mKey] = mg
			}
			addLocal(&mg.acc, ev)
			if mg.buckets != nil {
				mtb := mg.buckets[bKey]
				if mtb == nil {
					mtb = &bucket{start: bStart, end: bEnd}
					mg.buckets[bKey] = mtb
				}
				addLocal(&mtb.acc, ev)
			}
		}
	}

	buildTrend := func(buckets map[int64]*bucket) []usagecost.TrendPoint {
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
			points = append(points, usagecost.TrendPoint{
				Key:       providerquery.TrendKey(b.start, granularity),
				StartAtMS: known(b.start.UnixMilli(), basequery.NumericMilliseconds),
				EndAtMS:   known(b.end.UnixMilli(), basequery.NumericMilliseconds),
				Totals:    buildLocal(b.acc),
			})
		}
		return points
	}

	res := localAggregateResult{
		totals: buildLocal(global),
		trend:  []usagecost.TrendPoint{},
		models: []usagecost.UsageModelItem{},
	}
	if includeTrend && location != nil {
		res.trend = buildTrend(trendBuckets)
	}
	if includeModels && len(modelGroups) > 0 {
		keys := make([]string, 0, len(modelGroups))
		for k := range modelGroups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		models := make([]usagecost.UsageModelItem, 0, len(keys))
		for _, k := range keys {
			var modelPtr *string
			if k != "unknown" {
				v := k
				modelPtr = &v
			}
			mg := modelGroups[k]
			models = append(models, usagecost.UsageModelItem{
				DimensionKey: k,
				Model:        modelAttribution(modelPtr),
				Totals:       buildLocal(mg.acc),
				Trend:        buildTrend(mg.buckets),
			})
		}
		res.models = models
	}
	return res
}

func cursorBillingSummary(snapshot store.CursorSnapshot) *usagecost.CursorBillingSummary {
	usage := snapshot.DashboardPlanUsage
	if usage == nil {
		return nil
	}
	return &usagecost.CursorBillingSummary{
		BillingCycleStartAtMS: known(snapshot.DashboardWindowStartMS, basequery.NumericMilliseconds),
		BillingCycleEndAtMS:   known(snapshot.DashboardBillingCycleEndMS, basequery.NumericMilliseconds),
		TotalSpendUSDMicros:   known(usage.TotalSpendMicros, basequery.NumericMicroUSD),
		IncludedUSDMicros:     known(usage.IncludedSpendMicros, basequery.NumericMicroUSD),
		BonusUSDMicros:        known(usage.BonusSpendMicros, basequery.NumericMicroUSD),
		RemainingUSDMicros:    known(usage.RemainingMicros, basequery.NumericMicroUSD),
		LimitUSDMicros:        known(usage.LimitMicros, basequery.NumericMicroUSD),
	}
}

func totalsForDashboardEvents(events []store.CursorDashboardUsageEvent) usagecost.UsageTotals {
	var acc dashboardTotalsAcc
	for _, ev := range events {
		reason, num := computeDashboardEventNumerator(ev)
		acc.add(ev, reason, num)
	}
	totals, _ := acc.build()
	return totals
}

func cursorDashboardUnpricedReasons(estimate cursorDashboardCostEstimate) []usagecost.ReasonCount {
	order := []pricing.CostReason{
		pricing.CostReasonMissingToken,
		pricing.CostReasonMissingModel,
		pricing.CostReasonModelNotListed,
		pricing.CostReasonMissingPriceComponent,
	}
	result := make([]usagecost.ReasonCount, 0, len(estimate.unpricedReasonCount))
	for _, reason := range order {
		count := estimate.unpricedReasonCount[reason]
		if count <= 0 {
			continue
		}
		result = append(result, usagecost.ReasonCount{
			Reason: reason,
			Count:  known(count, basequery.NumericCount),
		})
	}
	return result
}

type cursorActivityEvent struct {
	occurredAtMS int64
	totalTokens  int64
	sessionID    string
	hasSessionID bool
}

type cursorActivityBucket struct {
	startAtMS       int64
	endAtMS         int64
	totalTokens     int64
	sessionIDs      map[string]struct{}
	sessionsUnknown bool
}

func dashboardActivityDistribution(
	events []store.CursorDashboardUsageEvent,
	rangeValue basequery.UTCTimeRange,
) *usagecost.ActivityDistribution {
	activityEvents := make([]cursorActivityEvent, 0, len(events))
	for _, event := range events {
		sessionID := ""
		if event.ExternalSessionID != nil {
			sessionID = strings.TrimSpace(*event.ExternalSessionID)
		}
		activityEvents = append(activityEvents, cursorActivityEvent{
			occurredAtMS: event.OccurredAtMS,
			totalTokens:  (event.InputTokens + event.OutputTokens + event.CacheWriteTokens + event.CacheReadTokens) * event.OccurrenceCount,
			sessionID:    sessionID, hasSessionID: sessionID != "",
		})
	}
	return buildCursorActivityDistribution(activityEvents, rangeValue)
}

func localActivityDistribution(
	events []store.CursorUsageEvent,
	rangeValue basequery.UTCTimeRange,
) *usagecost.ActivityDistribution {
	activityEvents := make([]cursorActivityEvent, 0, len(events))
	for _, event := range events {
		sessionID := strings.TrimSpace(event.ExternalSessionID)
		activityEvents = append(activityEvents, cursorActivityEvent{
			occurredAtMS: event.OccurredAtMS,
			totalTokens:  event.InputTokens + event.OutputTokens,
			sessionID:    sessionID, hasSessionID: sessionID != "",
		})
	}
	return buildCursorActivityDistribution(activityEvents, rangeValue)
}

func buildCursorActivityDistribution(
	events []cursorActivityEvent,
	rangeValue basequery.UTCTimeRange,
) *usagecost.ActivityDistribution {
	location, err := time.LoadLocation(rangeValue.TimeZone)
	if err != nil {
		return nil
	}
	bucketMinutes := adaptiveCursorActivityBucketMinutes(rangeValue)
	timelineBuckets := make(map[int64]*cursorActivityBucket)
	weekdayHourBuckets := make(map[int]*cursorActivityBucket)
	for _, event := range events {
		at := time.UnixMilli(event.occurredAtMS).In(location)
		bucketStart := cursorActivityBucketStart(at, bucketMinutes)
		startAtMS := maxInt64(bucketStart.UnixMilli(), rangeValue.StartAtMS)
		endAtMS := cursorActivityBucketEnd(bucketStart, bucketMinutes).UnixMilli()
		if endAtMS > rangeValue.EndAtMS {
			endAtMS = rangeValue.EndAtMS
		}
		bucket := timelineBuckets[startAtMS]
		if bucket == nil {
			bucket = &cursorActivityBucket{
				startAtMS: startAtMS, endAtMS: endAtMS, sessionIDs: make(map[string]struct{}),
			}
			timelineBuckets[startAtMS] = bucket
		}
		addCursorActivityEvent(bucket, event)

		weekday := int(at.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		cellKey := weekday*24 + at.Hour()
		cell := weekdayHourBuckets[cellKey]
		if cell == nil {
			cell = &cursorActivityBucket{sessionIDs: make(map[string]struct{})}
			weekdayHourBuckets[cellKey] = cell
		}
		addCursorActivityEvent(cell, event)
	}

	result := &usagecost.ActivityDistribution{
		TimelineGranularity: usagecost.TrendHour, TimelineBucketMinutes: int32(bucketMinutes),
		Timeline: []usagecost.ActivityTimelinePoint{}, WeekdayHours: []usagecost.ActivityWeekdayHourPoint{},
	}
	if bucketMinutes == 1_440 {
		result.TimelineGranularity = usagecost.TrendDay
	}
	timelineKeys := make([]int64, 0, len(timelineBuckets))
	for key := range timelineBuckets {
		timelineKeys = append(timelineKeys, key)
	}
	sort.Slice(timelineKeys, func(left, right int) bool { return timelineKeys[left] < timelineKeys[right] })
	for _, key := range timelineKeys {
		bucket := timelineBuckets[key]
		result.Timeline = append(result.Timeline, usagecost.ActivityTimelinePoint{
			StartAtMS: known(bucket.startAtMS, basequery.NumericMilliseconds),
			EndAtMS:   known(bucket.endAtMS, basequery.NumericMilliseconds),
			Metrics:   cursorActivityMetrics(bucket),
		})
	}
	weekdayHourKeys := make([]int, 0, len(weekdayHourBuckets))
	for key := range weekdayHourBuckets {
		weekdayHourKeys = append(weekdayHourKeys, key)
	}
	sort.Ints(weekdayHourKeys)
	for _, key := range weekdayHourKeys {
		bucket := weekdayHourBuckets[key]
		result.WeekdayHours = append(result.WeekdayHours, usagecost.ActivityWeekdayHourPoint{
			Weekday: key / 24, Hour: key % 24, Metrics: cursorActivityMetrics(bucket),
		})
	}
	return result
}

func addCursorActivityEvent(bucket *cursorActivityBucket, event cursorActivityEvent) {
	bucket.totalTokens += event.totalTokens
	if event.hasSessionID {
		bucket.sessionIDs[event.sessionID] = struct{}{}
	} else {
		bucket.sessionsUnknown = true
	}
}

func cursorActivityMetrics(bucket *cursorActivityBucket) usagecost.ActivityMetrics {
	sessions := known(int64(len(bucket.sessionIDs)), basequery.NumericCount)
	if bucket.sessionsUnknown {
		sessions = unknown(basequery.NumericCount, basequery.UnknownUnavailable)
	}
	return usagecost.ActivityMetrics{
		TotalTokens: known(bucket.totalTokens, basequery.NumericTokens), SessionCount: sessions,
	}
}

func cursorActivityBucketStart(at time.Time, bucketMinutes int) time.Time {
	if bucketMinutes == 1_440 {
		return time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	}
	minutesSinceMidnight := at.Hour()*60 + at.Minute()
	startMinutes := minutesSinceMidnight - minutesSinceMidnight%bucketMinutes
	return time.Date(at.Year(), at.Month(), at.Day(), startMinutes/60, startMinutes%60, 0, 0, at.Location())
}

func cursorActivityBucketEnd(start time.Time, bucketMinutes int) time.Time {
	if bucketMinutes == 1_440 {
		return start.AddDate(0, 0, 1)
	}
	return start.Add(time.Duration(bucketMinutes) * time.Minute)
}

func adaptiveCursorActivityBucketMinutes(rangeValue basequery.UTCTimeRange) int {
	durationMS := rangeValue.EndAtMS - rangeValue.StartAtMS
	selected := activityBucketMinuteOptions[0]
	bestDistance := int(^uint(0) >> 1)
	found := false
	for _, minutes := range activityBucketMinuteOptions {
		bucketMS := int64(minutes) * int64(time.Minute/time.Millisecond)
		count := int((durationMS + bucketMS - 1) / bucketMS)
		if count < activityBucketMinimumCount || count > activityBucketMaximumCount {
			continue
		}
		distance := count - activityBucketTargetCount
		if distance < 0 {
			distance = -distance
		}
		if !found || distance < bestDistance {
			selected = minutes
			bestDistance = distance
			found = true
		}
	}
	if found {
		return selected
	}
	finestBucketMS := int64(activityBucketMinuteOptions[0]) * int64(time.Minute/time.Millisecond)
	if (durationMS+finestBucketMS-1)/finestBucketMS < activityBucketMinimumCount {
		return activityBucketMinuteOptions[0]
	}
	return activityBucketMinuteOptions[len(activityBucketMinuteOptions)-1]
}

func totalsForUsageEvents(events []store.CursorUsageEvent, exact ...bool) usagecost.UsageTotals {
	if len(exact) > 0 && !exact[0] {
		return unavailableUsageTotals()
	}
	var input, output, first, last int64
	for _, event := range events {
		input += event.InputTokens
		output += event.OutputTokens
		first = minPositive(first, event.OccurredAtMS)
		last = maxInt64(last, event.OccurredAtMS)
	}
	count := int64(len(events))
	firstActivity, lastActivity := providerquery.ActivityBoundaries(count, first, last)
	return usagecost.UsageTotals{
		TurnCount:          known(count, basequery.NumericCount),
		InputTokens:        known(input, basequery.NumericTokens),
		CachedInputTokens:  unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		OutputTokens:       known(output, basequery.NumericTokens),
		ReasoningTokens:    unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		TotalTokens:        known(input+output, basequery.NumericTokens),
		EstimatedUSDMicros: unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable),
		PricedTurnCount:    known(0, basequery.NumericCount),
		UnpricedTurnCount:  known(count, basequery.NumericCount),
		FirstActivityAtMS:  firstActivity,
		LastActivityAtMS:   lastActivity,
	}
}

func unavailableUsageTotals() usagecost.UsageTotals {
	return usagecost.UsageTotals{
		TurnCount:          unknown(basequery.NumericCount, basequery.UnknownUnavailable),
		InputTokens:        unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		CachedInputTokens:  unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		OutputTokens:       unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		ReasoningTokens:    unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		TotalTokens:        unknown(basequery.NumericTokens, basequery.UnknownUnavailable),
		EstimatedUSDMicros: unknown(basequery.NumericMicroUSD, basequery.UnknownUnavailable),
		PricedTurnCount:    unknown(basequery.NumericCount, basequery.UnknownUnavailable),
		UnpricedTurnCount:  unknown(basequery.NumericCount, basequery.UnknownUnavailable),
		FirstActivityAtMS:  unknown(basequery.NumericMilliseconds, basequery.UnknownUnavailable),
		LastActivityAtMS:   unknown(basequery.NumericMilliseconds, basequery.UnknownUnavailable),
	}
}

func exactUsageAvailable(snapshot store.CursorSnapshot) bool {
	for _, source := range snapshot.Sources {
		if source.SourceKey == SourceState && source.State == "available" && source.CoverageState == "exact" {
			return true
		}
	}
	return false
}

func sessionItem(session store.CursorSession, events []store.CursorUsageEvent, exact ...bool) usagecost.SessionItem {
	totals := totalsForUsageEvents(events, exact...)
	totals.TurnCount = known(session.RequestCount, basequery.NumericCount)
	return sessionItemWithTotals(session, totals)
}

func dashboardSessionItem(session store.CursorSession, events []store.CursorDashboardUsageEvent) usagecost.SessionItem {
	item := sessionItemWithTotals(session, totalsForDashboardEvents(events))
	item.Model = dashboardModelAttribution(events, session.ModelKey)
	return item
}

func dashboardModelAttribution(
	events []store.CursorDashboardUsageEvent,
	fallback *string,
) usagecost.AttributionValue {
	var selected *store.CursorDashboardUsageEvent
	for index := range events {
		event := &events[index]
		if event.ModelKey == nil || strings.TrimSpace(*event.ModelKey) == "" {
			continue
		}
		if selected == nil || event.OccurredAtMS > selected.OccurredAtMS ||
			(event.OccurredAtMS == selected.OccurredAtMS && event.EventFingerprint < selected.EventFingerprint) {
			selected = event
		}
	}
	if selected == nil {
		return modelAttribution(fallback)
	}
	value := *selected.ModelKey
	return usagecost.AttributionValue{
		ID: &value, DisplayName: &value, Confidence: "high",
		Source: SourceDashboard, Reason: "official_usage_event",
	}
}

func sessionItemWithTotals(session store.CursorSession, totals usagecost.UsageTotals) usagecost.SessionItem {
	displayTitle, titleSource, titleConfidence, titleReason := cursorSessionTitlePresentation(session)
	return usagecost.SessionItem{
		SessionID: session.ExternalSessionID, DisplayTitle: displayTitle,
		TitleConfidence: titleConfidence, TitleSource: titleSource, TitleReason: titleReason,
		Project: usagecost.AttributionValue{ID: &session.ProjectKey, DisplayName: &session.ProjectDisplayName, Confidence: "high", Source: "cursor_workspace", Reason: "path_redacted"},
		Model:   modelAttribution(session.ModelKey), Activity: "idle",
		LastActivityAt: known(session.LastActivityAtMS, basequery.NumericMilliseconds), Totals: totals,
	}
}

func cursorSessionTitlePresentation(session store.CursorSession) (string, string, string, string) {
	if session.DisplayTitle == "" || session.TitleSource == "fallback" {
		title := session.DisplayTitle
		if title == "" {
			title = fallbackSessionTitle(session.LastActivityAtMS)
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
	return usagecost.AttributionValue{ID: &value, DisplayName: &value, Confidence: "high", Source: "cursor_state", Reason: "provider_metadata"}
}

func filterSessions(sessions []store.CursorSession, rangeValue *basequery.UTCTimeRange) []store.CursorSession {
	return providerquery.FilterSlice(sessions, func(session store.CursorSession) bool {
		return rangeValue == nil || (session.LastActivityAtMS >= rangeValue.StartAtMS && session.LastActivityAtMS < rangeValue.EndAtMS)
	})
}

func cursorSessions(snapshot store.CursorSnapshot, request basequery.ValidatedRequest) ([]store.CursorSession, error) {
	return providerquery.FilterSessions(snapshot.Sessions, request, func(session store.CursorSession) providerquery.SessionFilterMeta {
		return providerquery.SessionFilterMeta{
			ProjectKey:         session.ProjectKey,
			ProjectDisplayName: session.ProjectDisplayName,
			ModelKey:           session.ModelKey,
			LastActivityAtMS:   session.LastActivityAtMS,
			Confidence:         "high",
		}
	})
}

func cursorSessionsForProjects(snapshot store.CursorSnapshot, request basequery.ValidatedRequest) ([]store.CursorSession, error) {
	return providerquery.FilterSessionsForProjects(snapshot.Sessions, request, func(session store.CursorSession) providerquery.SessionFilterMeta {
		projectKey, projectName, confidence, _, _ := cursorProjectGroupIdentity(session)
		return providerquery.SessionFilterMeta{
			ProjectKey:         projectKey,
			ProjectDisplayName: projectName,
			ModelKey:           session.ModelKey,
			LastActivityAtMS:   session.LastActivityAtMS,
			Confidence:         confidence,
		}
	})
}

func sortCursorSessions(
	sessions []store.CursorSession,
	primary basequery.SortTerm,
	usage map[string][]store.CursorUsageEvent,
	exactUsage bool,
	dashboard map[string][]store.CursorDashboardUsageEvent,
	useDashboard bool,
) {
	providerquery.SortWithKeys(sessions, primary.Direction, func(session store.CursorSession) providerquery.SortKey {
		key := providerquery.SortKey{Tie: session.ExternalSessionID}
		switch primary.Field {
		case "lastActivityAt":
			key.IntVal = session.LastActivityAtMS
		case "totalTokens":
			total, isKnown := cursorSessionTokenTotal(session.ExternalSessionID, usage, exactUsage, dashboard, useDashboard)
			if isKnown {
				key.IntVal = total
			} else {
				key.IntVal = -1
			}
		case "estimatedCost":
			// Session-scoped Dashboard cost attribution is not yet projected onto local
			// session rows, so only the stable identity tie-breaker applies.
		default:
			key.UseStr = true
			key.StrVal = session.ExternalSessionID
		}
		return key
	})
}

func cursorSessionTokenTotal(
	sessionID string,
	usage map[string][]store.CursorUsageEvent,
	exactUsage bool,
	dashboard map[string][]store.CursorDashboardUsageEvent,
	useDashboard bool,
) (int64, bool) {
	if events := dashboard[sessionID]; useDashboard && len(events) > 0 {
		return dashboardTokenTotal(events), true
	}
	if exactUsage {
		return cursorTokenTotal(usage[sessionID]), true
	}
	return 0, false
}

func dashboardSessionLifecyclePartial(
	snapshot store.CursorSnapshot,
	sessions []store.CursorSession,
	dashboard map[string][]store.CursorDashboardUsageEvent,
	useDashboard bool,
) bool {
	if !useDashboard {
		return false
	}
	for _, session := range sessions {
		if len(dashboard[session.ExternalSessionID]) == 0 {
			continue
		}
		if snapshot.DashboardWindowStartMS > session.CreatedAtMS ||
			snapshot.DashboardWindowEndMS <= session.LastActivityAtMS {
			return true
		}
	}
	return false
}

func sortCursorProjects(
	groups []cursorProjectGroup,
	primary basequery.SortTerm,
	exactUsage bool,
	useDashboard bool,
) {
	providerquery.SortWithKeys(groups, primary.Direction, func(group cursorProjectGroup) providerquery.SortKey {
		key := providerquery.SortKey{Tie: group.key}
		switch primary.Field {
		case "lastActivityAt":
			key.IntVal = projectLastActivity(group)
		case "totalTokens":
			if useDashboard {
				key.IntVal = dashboardTokenTotal(group.dashboardEvents)
			} else if exactUsage {
				key.IntVal = cursorTokenTotal(group.events)
			}
		case "displayName":
			key.UseStr = true
			key.StrVal = group.name
		case "estimatedCost":
			// Project-scoped Dashboard cost attribution is not yet projected onto local
			// project rows, so only the stable identity tie-breaker applies.
		default:
			key.UseStr = true
			key.StrVal = group.key
		}
		return key
	})
}

func cursorTokenTotal(events []store.CursorUsageEvent) int64 {
	var total int64
	for _, event := range events {
		total += event.InputTokens + event.OutputTokens
	}
	return total
}

func dashboardTokenTotal(events []store.CursorDashboardUsageEvent) int64 {
	var total int64
	for _, event := range events {
		total += (event.InputTokens + event.OutputTokens + event.CacheWriteTokens + event.CacheReadTokens) * event.OccurrenceCount
	}
	return total
}

func cursorSessionRequestCount(sessions []store.CursorSession) int64 {
	var total int64
	for _, session := range sessions {
		total += session.RequestCount
	}
	return total
}

type cursorProjectGroup struct {
	key, name       string
	confidence      string
	source          string
	reason          string
	sessions        []store.CursorSession
	events          []store.CursorUsageEvent
	requests        []store.CursorRequestEvent
	dashboardEvents []store.CursorDashboardUsageEvent
}

var cursorOtherProjectKey = digestString("cursor:project:other")

func projectGroups(
	sessions []store.CursorSession,
	events []store.CursorUsageEvent,
	requests []store.CursorRequestEvent,
	dashboardBySession map[string][]store.CursorDashboardUsageEvent,
) []cursorProjectGroup {
	usageBySession := groupUsageBySession(events)
	requestsBySession := groupRequestsBySession(requests)
	groups := map[string]*cursorProjectGroup{}
	for _, session := range sessions {
		projectKey, projectName, confidence, source, reason := cursorProjectGroupIdentity(session)
		group := groups[projectKey]
		if group == nil {
			group = &cursorProjectGroup{
				key: projectKey, name: projectName, confidence: confidence,
				source: source, reason: reason,
			}
			groups[projectKey] = group
		}
		group.sessions = append(group.sessions, session)
		group.events = append(group.events, usageBySession[session.ExternalSessionID]...)
		group.requests = append(group.requests, requestsBySession[session.ExternalSessionID]...)
		group.dashboardEvents = append(group.dashboardEvents, dashboardBySession[session.ExternalSessionID]...)
	}
	result := make([]cursorProjectGroup, 0, len(groups))
	for _, group := range groups {
		result = append(result, *group)
	}
	sort.Slice(result, func(i, j int) bool { return projectLastActivity(result[i]) > projectLastActivity(result[j]) })
	return result
}

func cursorProjectGroupIdentity(session store.CursorSession) (string, string, string, string, string) {
	if name := strings.TrimSpace(session.ProjectDisplayName); name != "" && name != "未识别项目" {
		return session.ProjectKey, name, "high", "cursor_workspace", "path_redacted"
	}
	return cursorOtherProjectKey, "其他", "low", "cursor_local", "workspace_unavailable"
}

func projectItem(group cursorProjectGroup, exactUsage, useDashboard bool) usagecost.ProjectItem {
	var totals usagecost.UsageTotals
	if useDashboard {
		totals = totalsForDashboardEvents(group.dashboardEvents)
	} else {
		totals = totalsForUsageEvents(group.events, exactUsage)
		totals.TurnCount = known(int64(len(group.requests)), basequery.NumericCount)
	}
	return projectItemWithTotals(group, totals)
}

func projectItemWithTotals(group cursorProjectGroup, totals usagecost.UsageTotals) usagecost.ProjectItem {
	return usagecost.ProjectItem{
		DimensionKey: group.key,
		Project: usagecost.AttributionValue{
			ID: &group.key, DisplayName: &group.name, Confidence: group.confidence,
			Source: group.source, Reason: group.reason,
		},
		SessionCount: known(int64(len(group.sessions)), basequery.NumericCount),
		Trend:        []usagecost.ProjectDailyPoint{}, Totals: totals,
	}
}

func attributableDashboardEvents(
	sessions []store.CursorSession,
	events []store.CursorDashboardUsageEvent,
) (map[string][]store.CursorDashboardUsageEvent, bool) {
	sessionIDs := make(map[string]struct{}, len(sessions))
	for _, session := range sessions {
		sessionIDs[session.ExternalSessionID] = struct{}{}
	}
	result := make(map[string][]store.CursorDashboardUsageEvent)
	complete := true
	for _, event := range events {
		if event.ExternalSessionID == nil {
			complete = false
			continue
		}
		if _, ok := sessionIDs[*event.ExternalSessionID]; !ok {
			complete = false
			continue
		}
		result[*event.ExternalSessionID] = append(result[*event.ExternalSessionID], event)
	}
	return result, complete
}

func dashboardEventsForSessions(
	bySession map[string][]store.CursorDashboardUsageEvent,
	sessions []store.CursorSession,
) []store.CursorDashboardUsageEvent {
	result := make([]store.CursorDashboardUsageEvent, 0)
	for _, session := range sessions {
		result = append(result, bySession[session.ExternalSessionID]...)
	}
	return result
}

func dashboardEventsForProjectGroups(groups []cursorProjectGroup) []store.CursorDashboardUsageEvent {
	result := make([]store.CursorDashboardUsageEvent, 0)
	for _, group := range groups {
		result = append(result, group.dashboardEvents...)
	}
	return result
}

func groupUsageBySession(events []store.CursorUsageEvent) map[string][]store.CursorUsageEvent {
	result := make(map[string][]store.CursorUsageEvent)
	for _, event := range events {
		result[event.ExternalSessionID] = append(result[event.ExternalSessionID], event)
	}
	return result
}

func groupRequestsBySession(events []store.CursorRequestEvent) map[string][]store.CursorRequestEvent {
	result := make(map[string][]store.CursorRequestEvent)
	for _, event := range events {
		result[event.ExternalSessionID] = append(result[event.ExternalSessionID], event)
	}
	return result
}

func requestEventsForSession(
	events []store.CursorRequestEvent,
	externalSessionID string,
) []store.CursorRequestEvent {
	return append([]store.CursorRequestEvent(nil), groupRequestsBySession(events)[externalSessionID]...)
}

func projectLastActivity(group cursorProjectGroup) int64 {
	var value int64
	for _, session := range group.sessions {
		value = maxInt64(value, session.LastActivityAtMS)
	}
	return value
}

func cursorAIEditCount(snapshot store.CursorSnapshot, rangeValue basequery.UTCTimeRange) basequery.NumericValue {
	available := false
	for _, source := range snapshot.Sources {
		if source.SourceKey == SourceAITracking && source.State == "available" {
			available = true
			break
		}
	}
	if !available {
		return unknown(basequery.NumericCount, basequery.UnknownUnavailable)
	}
	var count int64
	for _, event := range snapshot.AIEditEvents {
		if event.OccurredAtMS >= rangeValue.StartAtMS && event.OccurredAtMS < rangeValue.EndAtMS {
			count += event.EditCount
		}
	}
	return known(count, basequery.NumericCount)
}

func completeMeta(page *basequery.PageInfo) basequery.ResponseMeta {
	return providerquery.CompleteMeta(page)
}

func partialMeta(page *basequery.PageInfo) basequery.ResponseMeta {
	return providerquery.PartialMeta(page)
}

func known(value int64, unit basequery.NumericUnit) basequery.NumericValue {
	return providerquery.Known(maxInt64(value, 0), unit)
}

func unknown(unit basequery.NumericUnit, reason basequery.UnknownReason) basequery.NumericValue {
	return providerquery.Unknown(unit, reason)
}

func pointerCostReason(value pricing.CostReason) *pricing.CostReason { return &value }

func sessionRange(session store.CursorSession, timezone string) basequery.UTCTimeRange {
	start := session.CreatedAtMS
	end := session.LastActivityAtMS + 1
	if end <= start {
		end = start + 1
	}
	return basequery.UTCTimeRange{StartAtMS: start, EndAtMS: end, TimeZone: timezone}
}

func dereferenceRange(value *basequery.UTCTimeRange, snapshot store.CursorSnapshot) basequery.UTCTimeRange {
	if value != nil {
		return *value
	}
	start := int64(0)
	end := snapshot.CollectedAtMS + 1
	for _, session := range snapshot.Sessions {
		start = minPositive(start, session.CreatedAtMS)
	}
	return basequery.UTCTimeRange{StartAtMS: start, EndAtMS: end, TimeZone: "UTC"}
}
