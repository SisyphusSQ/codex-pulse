package store

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func TestAnalyticsQueriesReadConsistentSnapshotsUnderConcurrentWrites(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	repository := openLightRuntimeRepository(t)

	dayStart := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	dayOne := dayStart.Add(2 * time.Hour).UnixMilli()
	dayTwo := dayStart.Add(26 * time.Hour).UnixMilli()
	rangeFilter := AnalyticsRange{
		ReportingTimezone: "UTC",
		Granularity:       AnalyticsGranularityDay,
		StartAtMS:         dayStart.UnixMilli(),
		EndAtMS:           dayStart.Add(48 * time.Hour).UnixMilli(),
	}

	home := storelight.LightHomeIdentity{
		Path:     lightTestPath("/confirmed-home"),
		DeviceID: "1",
		Inode:    2,
	}
	alphaRollout := lightTestPath("/confirmed-home/sessions/snap-alpha.jsonl")
	betaRollout := lightTestPath("/confirmed-home/sessions/snap-beta.jsonl")
	if err := repository.ReplaceLightMetadata(ctx, storelight.LightMetadataSnapshot{
		Home:       home,
		Generation: 1,
		ReadyAtMS:  dayStart.UnixMilli(),
		Sessions: []storelight.LightSessionMetadata{
			{
				SessionID:   "snap-alpha",
				CWD:         lightTestPath("/workspace/alpha"),
				RolloutPath: &alphaRollout,
				CreatedAtMS: dayOne,
				UpdatedAtMS: dayOne,
			},
			{
				SessionID:   "snap-beta",
				CWD:         lightTestPath("/workspace/beta"),
				RolloutPath: &betaRollout,
				CreatedAtMS: dayTwo,
				UpdatedAtMS: dayTwo,
			},
		},
	}); err != nil {
		t.Fatalf("ReplaceLightMetadata() error = %v", err)
	}

	seedGeneration := func(generation int64) error {
		tokens := generation * 1000
		model := "gpt-5.4"
		for idx, spec := range []struct {
			sessionID string
			path      string
			observed  int64
		}{
			{sessionID: "snap-alpha", path: alphaRollout, observed: dayOne},
			{sessionID: "snap-beta", path: betaRollout, observed: dayTwo},
		} {
			identity := storelight.LightRolloutIdentity{
				Path:              spec.path,
				SourceFileID:      spec.sessionID + "-file",
				Home:              home,
				DeviceID:          "1",
				Inode:             int64(100 + idx),
				SizeBytes:         generation * 100,
				MTimeNS:           generation * 1000,
				PrefixBytes:       16,
				PrefixSHA256:      fmt.Sprintf("%064d", generation),
				FingerprintSHA256: fmt.Sprintf("%064d", generation+1000),
			}
			gen, err := repository.StartLightTokenRebuild(ctx, spec.sessionID, identity, "parser-v1", spec.observed+generation)
			if err != nil {
				return err
			}
			if err := repository.CommitLightTokenBatch(ctx, storelight.LightTokenBatch{
				SessionID:   spec.sessionID,
				Generation:  gen,
				UpdatedAtMS: spec.observed + generation,
				Activate:    true,
				Checkpoint: storelight.LightTokenCheckpoint{
					DurableOffset: identity.SizeBytes,
					Complete:      true,
					InputTokens:   tokens,
				},
				DailyDeltas: []storelight.LightTokenDailyDelta{{
					DayStartMS:  time.UnixMilli(spec.observed).UTC().Truncate(24 * time.Hour).UnixMilli(),
					InputTokens: tokens,
				}},
				TimedDeltas: []storelight.LightTokenTimedDelta{{
					SourceOffset: 10,
					ObservedAtMS: spec.observed,
					ModelKey:     pointerTo(model),
					ModelSource:  attribution.SourceModelCanonical,
					InputTokens:  tokens,
				}},
			}); err != nil {
				return err
			}
		}
		return nil
	}

	if err := seedGeneration(1); err != nil {
		t.Fatalf("seed generation 1: %v", err)
	}

	initialProjects, err := repository.ListProjectAnalytics(ctx, ProjectAnalyticsFilter{
		Range:         rangeFilter,
		Limit:         10,
		SortField:     ProjectAnalyticsSortTotalTokens,
		SortDirection: AnalyticsSortDescending,
	})
	if err != nil {
		t.Fatalf("ListProjectAnalytics(initial) error = %v", err)
	}
	if len(initialProjects.Records) != 2 {
		t.Fatalf("initial project count = %d, want 2", len(initialProjects.Records))
	}
	alphaDimensionKey := initialProjects.Records[0].DimensionKey

	var stop atomic.Bool
	errCh := make(chan error, 8)
	var wg sync.WaitGroup

	// Concurrent writer repeatedly advancing both sessions across generations.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for gen := int64(2); gen <= 20; gen++ {
			if err := seedGeneration(gen); err != nil {
				errCh <- fmt.Errorf("writer gen %d: %w", gen, err)
				break
			}
		}
		stop.Store(true)
	}()

	// Reader 1: UsageCostRange with IncludeActivityDistribution.
	wg.Add(1)
	go func() {
		defer wg.Done()
		filter := rangeFilter
		filter.IncludeActivityDistribution = true
		for !stop.Load() {
			snap, err := repository.UsageCostRange(ctx, filter)
			if err != nil {
				errCh <- fmt.Errorf("UsageCostRange: %w", err)
				return
			}
			var dailySum int64
			for _, bucket := range snap.Daily {
				if bucket.TotalTokens != nil {
					dailySum += *bucket.TotalTokens
				}
			}
			var timelineSum, heatmapSum int64
			if snap.ActivityDistribution == nil {
				errCh <- fmt.Errorf("UsageCostRange missing ActivityDistribution")
				return
			}
			for _, point := range snap.ActivityDistribution.Timeline {
				if point.TotalTokens != nil {
					timelineSum += *point.TotalTokens
				}
			}
			for _, cell := range snap.ActivityDistribution.WeekdayHours {
				if cell.TotalTokens != nil {
					heatmapSum += *cell.TotalTokens
				}
			}
			if dailySum != timelineSum || dailySum != heatmapSum {
				errCh <- fmt.Errorf("UsageCostRange torn snapshot: daily=%d timeline=%d heatmap=%d", dailySum, timelineSum, heatmapSum)
				return
			}
		}
	}()

	// Reader 2: ListProjectAnalytics.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			page, err := repository.ListProjectAnalytics(ctx, ProjectAnalyticsFilter{
				Range:         rangeFilter,
				Limit:         10,
				SortField:     ProjectAnalyticsSortTotalTokens,
				SortDirection: AnalyticsSortDescending,
			})
			if err != nil {
				errCh <- fmt.Errorf("ListProjectAnalytics: %w", err)
				return
			}
			var recordSum int64
			for _, rec := range page.Records {
				if rec.Totals.TotalTokens != nil {
					recordSum += *rec.Totals.TotalTokens
				}
			}
			globalTotal := int64(0)
			if page.GlobalTotals.TotalTokens != nil {
				globalTotal = *page.GlobalTotals.TotalTokens
			}
			matchedTotal := int64(0)
			if page.MatchedTotals.TotalTokens != nil {
				matchedTotal = *page.MatchedTotals.TotalTokens
			}
			if globalTotal != matchedTotal || globalTotal != recordSum {
				errCh <- fmt.Errorf("ListProjectAnalytics torn snapshot: global=%d matched=%d sum=%d", globalTotal, matchedTotal, recordSum)
				return
			}
		}
	}()

	// Reader 3: ProjectAnalytics detail.
	wg.Add(1)
	go func() {
		defer wg.Done()
		for !stop.Load() {
			detail, err := repository.ProjectAnalytics(ctx, ProjectAnalyticsDetailFilter{
				Range:        rangeFilter,
				DimensionKey: alphaDimensionKey,
				SessionLimit: 10,
				ModelLimit:   10,
			})
			if err != nil {
				errCh <- fmt.Errorf("ProjectAnalytics: %w", err)
				return
			}
			recordTotal := int64(0)
			if detail.Record.Totals.TotalTokens != nil {
				recordTotal = *detail.Record.Totals.TotalTokens
			}
			var dailySum, sessionSum, modelSum int64
			for _, day := range detail.Daily {
				if day.TotalTokens != nil {
					dailySum += *day.TotalTokens
				}
			}
			for _, sess := range detail.Sessions {
				if sess.Totals.TotalTokens != nil {
					sessionSum += *sess.Totals.TotalTokens
				}
			}
			for _, m := range detail.Models {
				if m.Totals.TotalTokens != nil {
					modelSum += *m.Totals.TotalTokens
				}
			}
			if recordTotal != dailySum || recordTotal != sessionSum || recordTotal != modelSum {
				errCh <- fmt.Errorf(
					"ProjectAnalytics torn snapshot: record=%d daily=%d sessions=%d models=%d",
					recordTotal, dailySum, sessionSum, modelSum,
				)
				return
			}
		}
	}()

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}
