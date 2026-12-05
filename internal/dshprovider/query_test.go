package dshprovider

import (
	"errors"
	"strings"
	"testing"
	"time"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestDSHUnknownFactsPropagateToActivityAndTotals(t *testing.T) {
	event := store.DSHUsageEvent{ExternalSessionID: "synthetic", OccurredAtMS: 1000, InputTokens: 20, OutputTokens: 10}
	totals, priced := totalsForUsageEvents([]store.DSHUsageEvent{event})
	if priced || totals.TotalTokens.Value != nil || totals.InputTokens.Value != nil || totals.OutputTokens.Value == nil {
		t.Fatal("missing optional facts became known")
	}
	activity := activityDistribution([]store.DSHUsageEvent{event}, basequery.UTCTimeRange{StartAtMS: 0, EndAtMS: 2000, TimeZone: "UTC"})
	if activity.Timeline[0].Metrics.TotalTokens.Value != nil || activity.WeekdayHours[0].Metrics.TotalTokens.Value != nil {
		t.Fatal("activity fabricated total")
	}
	snapshot := store.DSHSnapshot{Sources: []store.CursorSourceStatus{{State: "partial", CoverageState: "partial"}}}
	meta := snapshotMeta(snapshot, nil)
	if meta.Status != basequery.ResponsePartial || meta.Version != basequery.ContractVersion || len(meta.Issues) != 1 {
		t.Fatal("partial source presented as complete")
	}
	event.TotalKnown, event.CacheReadKnown, event.CacheWriteKnown = true, true, true
	event.TotalTokens = 30
	totals, _ = totalsForUsageEvents([]store.DSHUsageEvent{event})
	applyRequestGaps(&totals, requestGaps{count: 1}, 1)
	if *totals.TotalTokens.Value != 30 || *totals.MissingUsageRequestCount != 1 || *totals.TurnCount.Value != 2 {
		t.Fatal("recorded usage or missing request count was lost")
	}
}

func TestDSHPricingUsesIndependentRequestStart(t *testing.T) {
	// Completion crosses the peak boundary, but official price follows request start.
	start := time.Date(2026, 10, 8, 0, 59, 59, 0, time.UTC).UnixMilli()
	end := start + 2000
	model := "deepseek-flash"
	event := store.DSHUsageEvent{ModelProvider: "deepseek-account", ModelKey: &model, StartedAtMS: &start, OccurredAtMS: end, InputTokens: 1_000_000, CacheReadKnown: true, CacheWriteKnown: true}
	if cost, ok := estimateEvent(event); !ok || cost != 150_000 {
		t.Fatal("completion time changed price", cost, ok)
	}
	event.StartedAtMS = nil
	if _, ok := estimateEvent(event); ok {
		t.Fatal("missing retry start fabricated peak price")
	}
	parsed, err := parseSession(t.Context(), strings.NewReader(fixture(false)), 4, 2000)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.usage[0].StartedAtMS == nil || parsed.usage[1].StartedAtMS != nil {
		t.Fatal("retry reused first attempt start")
	}
}

func TestDSHInvalidConfigurationBackendIsUnavailable(t *testing.T) {
	service, err := NewDisabledQueryService()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.snapshot(t.Context()); !errors.Is(err, basequery.ErrUnavailable) {
		t.Fatal("disabled backend fabricated empty data", err)
	}
	if _, err := service.RefreshIfDue(t.Context()); !errors.Is(err, basequery.ErrUnavailable) {
		t.Fatal("disabled backend scanned files", err)
	}
}

func TestDSHProjectRangeAndFilterKeepSelectedFacts(t *testing.T) {
	service, err := NewDisabledQueryService()
	if err != nil {
		t.Fatal(err)
	}
	service.disabled = false
	service.cache.SetDisabled(false)
	service.cache.SetRefreshing("local", true)
	service.cache.Seed(store.DSHSnapshot{
		Generation: 1,
		Sessions: []store.DSHSession{
			{ExternalSessionID: "a", ProjectKey: "first", CreatedAtMS: 1000, LastActivityAtMS: 3000, RequestCount: 2, CoverageState: "exact"},
			{ExternalSessionID: "b", ProjectKey: "second", CreatedAtMS: 1000, LastActivityAtMS: 3000, RequestCount: 1, CoverageState: "exact"},
		},
		UsageEvents: []store.DSHUsageEvent{
			{ExternalSessionID: "a", OccurredAtMS: 1500, InputTokens: 10, TotalTokens: 10, TotalKnown: true, CacheReadKnown: true, CacheWriteKnown: true},
			{ExternalSessionID: "a", OccurredAtMS: 2500, InputTokens: 20, TotalTokens: 20, TotalKnown: true, CacheReadKnown: true, CacheWriteKnown: true},
			{ExternalSessionID: "b", OccurredAtMS: 2500, InputTokens: 30, TotalTokens: 30, TotalKnown: true, CacheReadKnown: true, CacheWriteKnown: true},
		},
	})
	rangeValue := &basequery.UTCTimeRange{StartAtMS: 2000, EndAtMS: 4000, TimeZone: "UTC"}
	list, err := service.ListProjects(t.Context(), basequery.Request{ExactTimeRange: rangeValue,
		Filters: []basequery.FilterTerm{{Field: "projectId", Operator: basequery.FilterEqual, Values: []string{"first"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || *list.GlobalTotals.TotalTokens.Value != 50 || *list.MatchedTotals.TotalTokens.Value != 20 || *list.Items[0].Totals.TurnCount.Value != 1 {
		t.Fatal("project filter mixed global facts or lifetime request count")
	}
	detail, err := service.ProjectDetail(t.Context(), usagecost.ProjectDetailRequest{DimensionKey: "first", ExactRange: rangeValue})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Sessions) != 1 || detail.Sessions[0].Totals.TotalTokens.Value == nil || *detail.Sessions[0].Totals.TotalTokens.Value != 20 || *detail.Sessions[0].Totals.TurnCount.Value != 1 {
		t.Fatal("range session facts became unknown because of lifetime requests")
	}
}

func TestDSHCodexPricingMetadataMixedModelsAndUnknownRetry(t *testing.T) {
	at := time.Date(2026, 10, 6, 2, 0, 0, 0, time.UTC).UnixMilli()
	codex := store.DSHUsageEvent{EventID: "codex", ExternalSessionID: "a", ModelProvider: "openai-codex", ModelKey: new("gpt-6.1-sol"), StartedAtMS: new(at - 100), OccurredAtMS: at, InputTokens: 100, CachedReadTokens: 300, OutputTokens: 200, TotalTokens: 600, TotalKnown: true, CacheReadKnown: true, CacheWriteKnown: true, ReasoningKnown: true, ReasoningTokens: 100}
	cost, rate, ok := priceEvent(codex)
	if !ok || cost != 2230 || rate.PricingVersion() != "openai-api-2026-09-29" {
		t.Fatal("reasoning or cached input counted twice", cost, rate, ok)
	}
	service, err := NewDisabledQueryService()
	if err != nil {
		t.Fatal(err)
	}
	service.disabled = false
	service.cache.SetDisabled(false)
	service.cache.SetRefreshing("local", true)
	snap := store.DSHSnapshot{Generation: 1, Sessions: []store.DSHSession{{ExternalSessionID: "a", ProjectKey: "project", CreatedAtMS: at - 1000, LastActivityAtMS: at + 1000, RequestCount: 1, CoverageState: "exact"}}, UsageEvents: []store.DSHUsageEvent{codex}}
	service.cache.Seed(snap)
	request := usagecost.UsageCostRequest{ExactRange: &basequery.UTCTimeRange{StartAtMS: at - 1000, EndAtMS: at + 2000, TimeZone: "UTC"}, Granularity: usagecost.TrendDay}
	usage, err := service.UsageCost(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if usage.PricingSource == nil || *usage.PricingSource != "https://developers.openai.com/api/docs/pricing" || len(usage.PricingVersions) != 1 || usage.PricingVersions[0] != rate.PricingVersion() || usage.Totals.EstimatedUSDMicros.Value == nil || *usage.Totals.EstimatedUSDMicros.Value != 2230 {
		t.Fatal("OpenAI metadata lost", usage)
	}
	detail, err := service.SessionDetail(t.Context(), usagecost.SessionDetailRequest{SessionID: "a"})
	if err != nil || len(detail.Turns) != 1 || detail.Turns[0].PricingVersion == nil || *detail.Turns[0].PricingVersion != rate.PricingVersion() {
		t.Fatal("turn price version lost", detail, err)
	}
	project, err := service.ProjectDetail(t.Context(), usagecost.ProjectDetailRequest{DimensionKey: "project", ExactRange: request.ExactRange})
	if err != nil || len(project.PricingVersions) != 1 || project.PricingVersions[0] != rate.PricingVersion() {
		t.Fatal("project price version lost", project, err)
	}
	deepseek := codex
	deepseek.EventID, deepseek.ModelProvider, deepseek.ModelKey = "deepseek", "deepseek-account", new("deepseek-flash")
	snap.UsageEvents = append(snap.UsageEvents, deepseek)
	snap.Sessions[0].RequestCount = 2
	service.cache.Seed(snap)
	usage, err = service.UsageCost(t.Context(), request)
	if err != nil || usage.PricingSource != nil || len(usage.PricingVersions) != 2 {
		t.Fatal("mixed sources mislabeled", usage, err)
	}
	unknown := codex
	unknown.EventID = "retry"
	unknown.StartedAtMS = nil
	snap.UsageEvents = append(snap.UsageEvents, unknown)
	snap.Sessions[0].RequestCount = 3
	service.cache.Seed(snap)
	usage, err = service.UsageCost(t.Context(), request)
	if err != nil || len(usage.PricingVersions) != 2 || len(usage.Trend) != 1 {
		t.Fatal("partial usage lost pricing evidence", usage, err)
	}
	for _, subtotal := range []usagecost.UsageTotals{usage.Totals, usage.Trend[0].Totals} {
		if subtotal.EstimatedUSDMicros.Value == nil || *subtotal.EstimatedUSDMicros.Value != 2230+136 ||
			*subtotal.PricedTurnCount.Value != 2 || *subtotal.UnpricedTurnCount.Value != 1 {
			t.Fatal("partial estimate must include only priced events and preserve its coverage", subtotal)
		}
	}
	snap.UsageEvents, snap.Sessions[0].RequestCount = []store.DSHUsageEvent{unknown}, 1
	service.cache.Seed(snap)
	usage, err = service.UsageCost(t.Context(), request)
	if err != nil || usage.Totals.EstimatedUSDMicros.Value != nil || *usage.Totals.UnpricedTurnCount.Value != 1 {
		t.Fatal("unpriced range presented a cost", usage, err)
	}
	codex.CacheWriteKnown = false
	if _, _, ok := priceEvent(codex); ok {
		t.Fatal("missing cache bucket invented")
	}
}

func TestDSHRecordedUsageIncludesOnlyGapsInsideRange(t *testing.T) {
	day := int64(24 * time.Hour / time.Millisecond)
	service, err := NewDisabledQueryService()
	if err != nil {
		t.Fatal(err)
	}
	service.disabled = false
	service.cache.SetDisabled(false)
	service.cache.SetRefreshing("local", true)
	now := time.Date(2026, 10, 6, 0, 0, 0, 0, time.UTC).UnixMilli()
	session := store.DSHSession{ExternalSessionID: "a", ProjectKey: "work", ProjectDisplayName: "work", CreatedAtMS: now, LastActivityAtMS: now + 2*day, RequestCount: 5, CoverageState: "partial", MissingUsageAtMS: []int64{now + 100, now + day, now + 2*day}}
	first := store.DSHUsageEvent{ExternalSessionID: "a", OccurredAtMS: now, StartedAtMS: &now, TotalTokens: 30, InputTokens: 20, OutputTokens: 10, TotalKnown: true, CacheReadKnown: true, CacheWriteKnown: true, ModelProvider: "deepseek-account", ModelKey: new("deepseek-flash")}
	partial := first
	partial.TotalKnown = false
	partial.OccurredAtMS++
	snap := store.DSHSnapshot{Sessions: []store.DSHSession{session}, UsageEvents: []store.DSHUsageEvent{first, partial}}
	query := func(start, end int64) usagecost.UsageCostResponse {
		t.Helper()
		service.cache.Seed(snap)
		response, err := service.UsageCost(t.Context(), usagecost.UsageCostRequest{ExactRange: &basequery.UTCTimeRange{StartAtMS: start, EndAtMS: end, TimeZone: "UTC"}, Granularity: usagecost.TrendDay, IncludeActivityDistribution: true})
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	got := query(now, now+day)
	if got.Meta.Status != basequery.ResponsePartial || *got.Totals.TotalTokens.Value != 30 || *got.Totals.MissingUsageRequestCount != 2 || *got.Totals.TurnCount.Value != 3 || *got.Totals.PricedTurnCount.Value != 2 || *got.Totals.UnpricedTurnCount.Value != 1 {
		t.Fatalf("mixed usage totals = %+v", got.Totals)
	}
	if len(got.Models) != 1 || len(got.Trend) != 1 || *got.Models[0].Totals.TotalTokens.Value != 30 || *got.Trend[0].Totals.TotalTokens.Value != 30 || *got.ActivityDistribution.Timeline[0].Metrics.TotalTokens.Value != 30 {
		t.Fatal("observed subtotal lost from model or timeline")
	}
	dayOne := &basequery.UTCTimeRange{StartAtMS: now, EndAtMS: now + day, TimeZone: "UTC"}
	projects, err := service.ListProjects(t.Context(), basequery.Request{ExactTimeRange: dayOne})
	if err != nil || len(projects.Items) != 1 {
		t.Fatalf("cross-day project missing: %+v %v", projects.Items, err)
	}
	detail, err := service.ProjectDetail(t.Context(), usagecost.ProjectDetailRequest{DimensionKey: "work", ExactRange: dayOne})
	if err != nil || len(detail.Sessions) != 1 {
		t.Fatalf("cross-day project details missing: %+v %v", detail.Sessions, err)
	}
	for _, totals := range []usagecost.UsageTotals{projects.Items[0].Totals, projects.PageTotals, projects.MatchedTotals, detail.Item.Totals, detail.Sessions[0].Totals} {
		if *totals.TotalTokens.Value != 30 || *totals.MissingUsageRequestCount != 2 || *totals.TurnCount.Value != 3 {
			t.Fatalf("project double-counted or omitted gaps: %+v", totals)
		}
	}
	missingOnly := query(now+day, now+2*day).Totals
	if *missingOnly.MissingUsageRequestCount != 1 || *missingOnly.TurnCount.Value != 1 || missingOnly.TotalTokens.Value != nil || missingOnly.EstimatedUSDMicros.Value != nil {
		t.Fatalf("gap-only range = %+v", missingOnly)
	}
	snap.Sessions[0].MissingUsageAtMS = nil // Previously indexed without per-request timestamps.
	if narrow := query(now, now+day).Totals; narrow.MissingUsageRequestCount != nil || narrow.TurnCount.Value != nil || *narrow.TotalTokens.Value != 30 {
		t.Fatalf("undated historic gap attributed to a day: %+v", narrow)
	}
	if entire := query(now, now+3*day).Totals; *entire.MissingUsageRequestCount != 4 || *entire.TurnCount.Value != 5 {
		t.Fatalf("historical full-session range = %+v", entire)
	}
	snap = store.DSHSnapshot{Sources: []store.CursorSourceStatus{{SourceKey: SourceUpdates, State: "unavailable", CoverageState: "unknown"}}}
	if unreadable := query(now, now+day).Totals; unreadable.MissingUsageRequestCount != nil || unreadable.TotalTokens.Value != nil {
		t.Fatal("unreadable source reported zero")
	}
}
