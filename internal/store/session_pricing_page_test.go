package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func pricedSessionFixture(t testing.TB, sessions, events int) *lightTestRepository {
	t.Helper()
	repo := openLightRuntimeRepository(t)
	for _, version := range pricing.BuiltinOpenAICatalog() {
		if err := repo.AddPricingVersion(t.Context(), version); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 7, 19, 1, 0, 0, 0, time.UTC).UnixMilli()
	batch := storelight.LightMetadataSnapshot{Home: lightRolloutFixture().Home, Generation: 1, ReadyAtMS: at}
	for i := 0; i < sessions; i++ {
		id := fmt.Sprintf("session-%03d", i)
		path := lightTestPath("/confirmed-home/sessions/" + id + ".jsonl")
		batch.Sessions = append(batch.Sessions, storelight.LightSessionMetadata{SessionID: id, CWD: lightTestPath("/workspace"), RolloutPath: &path, CreatedAtMS: at, UpdatedAtMS: at + int64(i)})
	}
	if err := repo.ReplaceLightMetadata(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	for i, s := range batch.Sessions {
		identity := lightRolloutFixture()
		identity.Path = *s.RolloutPath
		generation, err := repo.StartLightTokenRebuild(t.Context(), s.SessionID, identity, "parser-v2", at)
		if err != nil {
			t.Fatal(err)
		}
		model := "gpt-5.4-mini"
		input := int64(i+1) * 1_000_000
		tokens := storelight.LightTokenBatch{SessionID: s.SessionID, Generation: generation, UpdatedAtMS: at + int64(events), Activate: true,
			Checkpoint: storelight.LightTokenCheckpoint{Complete: true, DurableOffset: identity.SizeBytes, InputTokens: input * int64(events)}}
		for row := 0; row < events; row++ {
			tokens.TimedDeltas = append(tokens.TimedDeltas, storelight.LightTokenTimedDelta{SourceOffset: int64(row + 1), ObservedAtMS: at + int64(row), ModelKey: &model, ModelSource: attribution.SourceModelCanonical, InputTokens: input})
		}
		if err := repo.CommitLightTokenBatch(t.Context(), tokens); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func TestLightSessionMatchedPriceSurvivesPagination(t *testing.T) {
	t.Parallel()
	repo := pricedSessionFixture(t, 2, 1)
	for _, sort := range []SessionAnalyticsSortField{SessionAnalyticsSortLastActivity, SessionAnalyticsSortTotalTokens, SessionAnalyticsSortEstimatedCost} {
		t.Run(string(sort), func(t *testing.T) {
			filter := SessionAnalyticsFilter{ReportingTimezone: pointerTo("UTC"), Limit: 1, SortField: sort, SortDirection: AnalyticsSortDescending}
			for _, want := range []int64{1_500_000, 750_000} {
				page, err := repo.ListSessionAnalytics(t.Context(), filter)
				if err != nil {
					t.Fatal(err)
				}
				if page.MatchedCount != 2 || page.MatchedTotals.EstimatedUSDMicros == nil || *page.MatchedTotals.EstimatedUSDMicros != 2_250_000 ||
					page.PageTotals.EstimatedUSDMicros == nil || *page.PageTotals.EstimatedUSDMicros != want {
					t.Fatalf("matched=%v page=%v want matched=2250000 page=%d", page.MatchedTotals.EstimatedUSDMicros, page.PageTotals.EstimatedUSDMicros, want)
				}
				filter.Cursor = page.NextCursor
			}
		})
	}
}

func TestLightSessionPricingCacheScopesMatchedRows(t *testing.T) {
	t.Parallel()
	repo := pricedSessionFixture(t, 2, 1)
	at := time.Date(2026, 7, 19, 1, 0, 0, 0, time.UTC).UnixMilli()
	filter := SessionAnalyticsFilter{ReportingTimezone: pointerTo("UTC"), Limit: 1, SortField: SessionAnalyticsSortLastActivity, SortDirection: AnalyticsSortDescending}
	for _, tc := range []struct {
		start       *int64
		count, cost int64
	}{
		{nil, 2, 2_250_000}, {pointerTo(at + 1), 1, 1_500_000}, {nil, 2, 2_250_000},
	} {
		filter.LastActivityAtOrAfterMS = tc.start
		filter.LastActivityBeforeMS = nil
		if tc.start != nil {
			filter.LastActivityBeforeMS = pointerTo(at + 5)
		}
		page, err := repo.ListSessionAnalytics(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		if page.MatchedCount != tc.count || page.MatchedTotals.EstimatedUSDMicros == nil || *page.MatchedTotals.EstimatedUSDMicros != tc.cost {
			t.Fatalf("start %v: matched %d, price %v; want %d, %d", tc.start, page.MatchedCount, page.MatchedTotals.EstimatedUSDMicros, tc.count, tc.cost)
		}
	}
}

func TestLightSessionPricingCacheFollowsAppendAndPriceChange(t *testing.T) {
	t.Parallel()
	repo := pricedSessionFixture(t, 1, 1)
	filter := SessionAnalyticsFilter{ReportingTimezone: pointerTo("UTC"), Limit: 1, SortField: SessionAnalyticsSortLastActivity, SortDirection: AnalyticsSortDescending}
	check := func(want int64) {
		t.Helper()
		page, err := repo.ListSessionAnalytics(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		if page.MatchedTotals.EstimatedUSDMicros == nil || *page.MatchedTotals.EstimatedUSDMicros != want {
			t.Fatalf("matched cost=%v, want %d", page.MatchedTotals.EstimatedUSDMicros, want)
		}
	}
	check(750_000)
	grown := lightRolloutFixture()
	grown.Path = lightTestPath("/confirmed-home/sessions/session-000.jsonl")
	grown.SizeBytes += 100
	grown.MTimeNS++
	grown.FingerprintSHA256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	gen, err := repo.StartLightTokenAppend(t.Context(), "session-000", grown, "parser-v2", 3_000)
	if err != nil {
		t.Fatal(err)
	}
	check(750_000)
	at := time.Date(2026, 7, 19, 1, 0, 0, 0, time.UTC).UnixMilli()
	for idx, offset := range []int64{grown.SizeBytes - 50, grown.SizeBytes} {
		final := offset == grown.SizeBytes
		if err := repo.CommitLightTokenBatch(t.Context(), storelight.LightTokenBatch{
			SessionID: "session-000", Generation: gen, UpdatedAtMS: at + int64(idx+1), Activate: final,
			Checkpoint:  storelight.LightTokenCheckpoint{DurableOffset: offset, Complete: final, InputTokens: int64(idx+2) * 1_000_000},
			TimedDeltas: []storelight.LightTokenTimedDelta{{SourceOffset: offset, ObservedAtMS: at + int64(idx+1), ModelKey: pointerTo("gpt-5.4-mini"), ModelSource: attribution.SourceModelCanonical, InputTokens: 1_000_000}},
		}); err != nil {
			t.Fatal(err)
		}
		check(int64(idx+2) * 750_000)
	}
	version := pricing.CatalogVersion{
		PricingVersion: "session-price-after-append", Source: "openai-api", Currency: "USD", EffectiveFromMS: at + 1, CreatedAtMS: at + 3,
		Models: []pricing.ModelPrice{{MatchKind: pricing.ModelMatchExact, ModelPattern: "gpt-5.4-mini", Priority: 100, InputMicrosPerMillion: pointerTo(int64(3_000_000))}},
	}
	if err := repo.AddPricingVersion(t.Context(), version); err != nil {
		t.Fatal(err)
	}
	check(6_750_000)
	filter.RangeExact = true
	filter.LastActivityAtOrAfterMS = pointerTo(at + 1)
	filter.LastActivityBeforeMS = pointerTo(at + 3)
	check(6_000_000)
	filter.LastActivityAtOrAfterMS = pointerTo(at + 2)
	check(3_000_000)
}

func BenchmarkLightSessionPricingPage(b *testing.B) {
	repo := pricedSessionFixture(b, 64, 128)
	for _, sort := range []SessionAnalyticsSortField{SessionAnalyticsSortLastActivity, SessionAnalyticsSortEstimatedCost} {
		for _, mode := range []string{"cold", "warm"} {
			b.Run(string(sort)+"/"+mode, func(b *testing.B) {
				filter := SessionAnalyticsFilter{ReportingTimezone: pointerTo("UTC"), Limit: 8, SortField: sort, SortDirection: AnalyticsSortDescending}
				b.ReportAllocs()
				for b.Loop() {
					if mode == "cold" {
						repo.coreTestRepository.Repository.sessionPrices.Store(nil)
					}
					if _, err := repo.ListSessionAnalytics(b.Context(), filter); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func BenchmarkLightProjectsEmptyWindow(b *testing.B) {
	for _, n := range []int{8, 1024} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			repo := openLightRuntimeRepository(b)
			at := int64(1_784_000_000_000)
			snapshot := storelight.LightMetadataSnapshot{Home: lightRolloutFixture().Home, Generation: 1, ReadyAtMS: at}
			for i := 0; i < n; i++ {
				snapshot.Sessions = append(snapshot.Sessions, storelight.LightSessionMetadata{
					SessionID: fmt.Sprintf("history-%04d", i), CWD: lightTestPath(fmt.Sprintf("/projects/history-%04d", i)), CreatedAtMS: at, UpdatedAtMS: at,
				})
			}
			if err := repo.ReplaceLightMetadata(b.Context(), snapshot); err != nil {
				b.Fatal(err)
			}
			filter := ProjectAnalyticsFilter{Range: AnalyticsRange{ReportingTimezone: "UTC", StartAtMS: 0, EndAtMS: 86_400_000}, Limit: 8, SortField: ProjectAnalyticsSortTotalTokens, SortDirection: AnalyticsSortDescending}
			b.ReportAllocs()
			for b.Loop() {
				page, err := repo.ListProjectAnalytics(b.Context(), filter)
				if err != nil || page.MatchedCount != 0 || page.GlobalTotals.TotalTokens == nil || *page.GlobalTotals.TotalTokens != 0 {
					b.Fatalf("empty historical project window: %v, matched %d", err, page.MatchedCount)
				}
			}
		})
	}
}
