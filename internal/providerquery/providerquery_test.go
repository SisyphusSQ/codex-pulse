package providerquery

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/invocationusage"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestSnapshotCacheLoadBootstrapAndInvalidate(t *testing.T) {
	t.Parallel()

	var reads, bootstraps, notifies atomic.Int32
	cache := NewSnapshotCache[int](
		agentprovider.AGY,
		func(context.Context) (int, error) {
			if reads.Add(1) == 1 {
				return 0, store.ErrNotFound
			}
			return 42, nil
		},
		func(context.Context) error {
			bootstraps.Add(1)
			return nil
		},
	)
	cache.SetRefreshNotifier(func() { notifies.Add(1) })

	if _, ok := cache.Peek(); ok {
		t.Fatal("Peek before load = ok, want false")
	}
	v, err := cache.Load(context.Background())
	if err != nil || v != 42 {
		t.Fatalf("Load() = %d, %v, want 42, nil", v, err)
	}
	if bootstraps.Load() != 1 || reads.Load() != 2 {
		t.Fatalf("bootstraps=%d reads=%d, want 1, 2", bootstraps.Load(), reads.Load())
	}
	// Cached hit should not re-read.
	v2, err := cache.Load(context.Background())
	if err != nil || v2 != 42 || reads.Load() != 2 {
		t.Fatalf("cached Load() = %d, %v, reads=%d", v2, err, reads.Load())
	}
	if peeked, ok := cache.Peek(); !ok || peeked != 42 {
		t.Fatalf("Peek() = %d, %v, want 42, true", peeked, ok)
	}

	// ScheduleRefresh with performed=false must NOT invalidate or notify.
	done := make(chan struct{})
	cache.ScheduleRefresh("local", time.Second, func(context.Context) (bool, error) {
		defer close(done)
		return false, nil
	})
	<-done
	time.Sleep(10 * time.Millisecond)
	if notifies.Load() != 0 {
		t.Fatalf("notifies after no-op refresh = %d, want 0", notifies.Load())
	}
	if _, ok := cache.Peek(); !ok {
		t.Fatal("cache was invalidated after no-op refresh")
	}

	// ScheduleRefresh with performed=true invalidates & notifies.
	notified := make(chan struct{})
	cache.SetRefreshNotifier(func() { close(notified) })
	cache.ScheduleRefresh("local", time.Second, func(context.Context) (bool, error) {
		return true, nil
	})
	select {
	case <-notified:
	case <-time.After(time.Second):
		t.Fatal("refresh notifier not called")
	}
	if _, ok := cache.Peek(); ok {
		t.Fatal("cache was not invalidated after performed refresh")
	}
}

func TestAggregateUsageSinglePassPricingAndSortWithKeys(t *testing.T) {
	t.Parallel()

	type sampleEvent struct {
		id     string
		model  string
		atMS   int64
		input  int64
		output int64
		cost   int64
	}
	events := []sampleEvent{
		{id: "e1", model: "m1", atMS: 1_700_000_000_000, input: 100, output: 50, cost: 10},
		{id: "e2", model: "m2", atMS: 1_700_000_060_000, input: 200, output: 100, cost: 25},
		{id: "e3", model: "m1", atMS: 1_700_000_120_000, input: 300, output: 150, cost: 0},
	}
	var extractCalls int
	agg := AggregateUsage(
		events,
		basequery.UTCTimeRange{StartAtMS: 1_699_999_000_000, EndAtMS: 1_700_100_000_000, TimeZone: "UTC"},
		usagecost.TrendDay,
		AggregateOptions{
			IncludeTrend:    true,
			IncludeModels:   true,
			IncludeActivity: true,
		},
		func(e sampleEvent) UsageFact {
			extractCalls++
			return UsageFact{
				OccurredAtMS:        e.atMS,
				ExternalSessionID:   "s1",
				ModelKey:            e.model,
				InputTokens:         e.input,
				OutputTokens:        e.output,
				TotalTokens:         e.input + e.output,
				ActivityTokens:      e.input + e.output,
				CacheKnown:          true,
				TotalKnown:          true,
				ReasoningKnown:      true,
				InputOutputKnown:    true,
				EstimatedCostMicros: e.cost,
				EstimatedOK:         e.cost > 0,
				PricingSource:       "https://example.test",
				PricingVersion:      "v1",
			}
		},
	)
	if extractCalls != len(events) {
		t.Fatalf("extractCalls = %d, want single pass %d", extractCalls, len(events))
	}
	if agg.UnpricedCount != 1 || len(agg.Models) != 2 || len(agg.Trend) != 1 || agg.ActivityDistribution == nil {
		t.Fatalf("unexpected aggregate = %#v", agg)
	}
	if agg.PricingSource == nil || *agg.PricingSource != "https://example.test" || len(agg.PricingVersions) != 1 {
		t.Fatalf("unexpected pricing metadata = %v %v", agg.PricingSource, agg.PricingVersions)
	}

	// Verify Schwartzian transform computes key once per item.
	items := []int{5, 2, 9, 1, 7, 3, 8, 4, 6}
	var keyCalls int
	SortWithKeys(items, basequery.SortDescending, func(v int) SortKey {
		keyCalls++
		return SortKey{IntVal: int64(v), Tie: string(rune('a' + v))}
	})
	if keyCalls != len(items) {
		t.Fatalf("keyCalls = %d, want %d (once per item)", keyCalls, len(items))
	}
	if items[0] != 9 || items[len(items)-1] != 1 {
		t.Fatalf("sorted items = %v, want descending 9..1", items)
	}
}

func TestRepeatedLocalHourRemainsDistinctInElapsedTimeSeries(t *testing.T) {
	first := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC)
	window := basequery.UTCTimeRange{StartAtMS: first.UnixMilli(), EndAtMS: first.Add(2 * time.Hour).UnixMilli(), TimeZone: "America/New_York"}
	events := []int64{first.Add(30 * time.Minute).UnixMilli(), first.Add(90 * time.Minute).UnixMilli()}
	usage := AggregateUsage(events, window, usagecost.TrendHour, AggregateOptions{IncludeTrend: true, IncludeActivity: true, IncludeModels: true}, func(at int64) UsageFact { return UsageFact{OccurredAtMS: at, ActivityTokens: 1, ModelKey: "model"} })
	tools := BuildInvocationResponse(events, window, invocationusage.InvocationUsageRequest{Granularity: invocationusage.GranularityHour}, InvocationOptions{}, func(at int64) ToolFact { return ToolFact{OccurredAtMS: at, ToolName: "tool"} })
	dist := usage.ActivityDistribution
	if len(usage.Trend) != 2 || len(usage.Models) != 1 || len(usage.Models[0].Trend) != 2 || len(dist.Timeline) != 2 || len(tools.Trend) != 2 {
		t.Fatal("different UTC hours merged in usage, model, activity or tool trends")
	}
	for i := range events {
		want := first.Add(time.Duration(i) * time.Hour).UnixMilli()
		for _, start := range []basequery.NumericValue{usage.Trend[i].StartAtMS, usage.Models[0].Trend[i].StartAtMS, dist.Timeline[i].StartAtMS, tools.Trend[i].StartAtMS} {
			if start.Value == nil || *start.Value != want {
				t.Fatalf("hour start = %v, want %d", start, want)
			}
		}
	}
	if len(dist.WeekdayHours) != 1 || *dist.WeekdayHours[0].Metrics.TotalTokens.Value != 2 {
		t.Fatal("wall-clock heatmap should combine both events")
	}
}

func TestUsageListPageKeepsMatchedTotalsAcrossCursor(t *testing.T) {
	rows := []int64{2, 3}
	request := basequery.ValidatedRequest{Page: basequery.PageRequest{Limit: 1}}
	fact := func(amount int64) UsageFact { return UsageFact{TotalKnown: true, TotalTokens: amount} }
	read := func() UsagePage[int64, int64] {
		page, err := CollectUsagePage(rows, request, 4, func(row int64) []int64 { return []int64{row} }, fact,
			func(_ int64, _ int, totals usagecost.UsageTotals) int64 { return *totals.TotalTokens.Value })
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := read()
	if len(first.Items) != 1 || first.Items[0] != 2 || first.Info.NextCursor == nil {
		t.Fatal(first)
	}
	request.Page.Cursor = first.Info.NextCursor
	next := read()
	if len(next.Items) != 1 || next.Items[0] != 3 || next.Info.HasMore || *next.MatchedTotals.TotalTokens.Value != 5 ||
		*first.MatchedTotals.TotalTokens.Value != 5 || *next.PageTotals.TotalTokens.Value != 3 {
		t.Fatal(next)
	}
}
