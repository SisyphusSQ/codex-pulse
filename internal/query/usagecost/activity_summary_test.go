package usagecost

import (
	"testing"
	"time"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

func TestComputeActivitySummaryMatchesTokenActivitySemantics(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("UTC")
	if err != nil {
		t.Fatal(err)
	}
	firstDay := time.Date(2025, 12, 5, 0, 0, 0, 0, loc)
	endExclusive := firstDay.AddDate(0, 0, 365) // 2026-12-05T00:00:00Z -> covers 2025-12-05..2026-12-04 (365 days)
	rangeValue := basequery.UTCTimeRange{
		StartAtMS: firstDay.UnixMilli(),
		EndAtMS:   endExclusive.UnixMilli(),
		TimeZone:  "UTC",
	}

	known := func(v int64) basequery.NumericValue {
		n, err := basequery.KnownNumeric(v, basequery.NumericTokens)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	// Longest streak: 3 days (2026-01-01..2026-01-03), peak 500 on 2026-01-02
	// Current streak: yesterday (2026-12-03) and day before (2026-12-02) active, today (2026-12-04) zero -> currentStreak = 2
	points := []ActivityDayPoint{
		{Key: "2026-01-01", TotalTokens: known(100)},
		{Key: "2026-01-02", TotalTokens: known(500)},
		{Key: "2026-01-03", TotalTokens: known(200)},
		{Key: "2026-12-02", TotalTokens: known(150)},
		{Key: "2026-12-03", TotalTokens: known(250)},
	}
	expectedTotal := int64(1_200)
	summary := ComputeActivitySummary("UTC", rangeValue, basequery.ResponseComplete, &expectedTotal, points)
	if summary == nil {
		t.Fatal("ComputeActivitySummary returned nil")
	}
	if summary.TotalDays != 365 || summary.ActiveDays != 5 ||
		summary.CurrentStreakDays != 2 || summary.LongestStreakDays != 3 {
		t.Fatalf("summary counts = %+v", summary)
	}
	if summary.TotalTokens == nil || *summary.TotalTokens != 1_200 {
		t.Fatalf("TotalTokens = %v, want 1200", summary.TotalTokens)
	}
	if summary.AverageActiveDayTokens == nil || *summary.AverageActiveDayTokens != 240 {
		t.Fatalf("AverageActiveDayTokens = %v, want 240", summary.AverageActiveDayTokens)
	}
	if summary.PeakDayDate == nil || *summary.PeakDayDate != "2026-01-02" ||
		summary.PeakDayTokens == nil || *summary.PeakDayTokens != 500 {
		t.Fatalf("peak = date:%v tokens:%v", summary.PeakDayDate, summary.PeakDayTokens)
	}

	// Empty range (0 active days)
	zero := int64(0)
	empty := ComputeActivitySummary("UTC", rangeValue, basequery.ResponseComplete, &zero, nil)
	if empty == nil || empty.TotalDays != 365 || empty.ActiveDays != 0 ||
		empty.CurrentStreakDays != 0 || empty.LongestStreakDays != 0 ||
		empty.TotalTokens == nil || *empty.TotalTokens != 0 ||
		empty.PeakDayTokens == nil || *empty.PeakDayTokens != 0 ||
		empty.PeakDayDate != nil || empty.AverageActiveDayTokens != nil {
		t.Fatalf("empty summary = %+v", empty)
	}

	// Mismatched expected total -> nil
	wrong := int64(999)
	if got := ComputeActivitySummary("UTC", rangeValue, basequery.ResponseComplete, &wrong, points); got != nil {
		t.Fatalf("mismatched total summary = %+v, want nil", got)
	}
	// Unavailable status -> nil
	if got := ComputeActivitySummary("UTC", rangeValue, basequery.ResponseUnavailable, &expectedTotal, points); got != nil {
		t.Fatalf("unavailable summary = %+v, want nil", got)
	}
	// Non-day granularity -> nil
	if got := ComputeUsageCostActivitySummary(UsageCostResponse{
		Meta:              basequery.ResponseMeta{Status: basequery.ResponseComplete},
		Range:             rangeValue,
		ReportingTimeZone: "UTC",
		Totals:            UsageTotals{TotalTokens: known(0)},
	}, TrendHour); got != nil {
		t.Fatalf("hourly granularity summary = %+v, want nil", got)
	}
}

func TestComputeCacheHitRatePercent(t *testing.T) {
	t.Parallel()

	known := func(v int64) basequery.NumericValue {
		n, err := basequery.KnownNumeric(v, basequery.NumericTokens)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	rate := ComputeCacheHitRatePercent(UsageTotals{
		InputTokens:       known(5_000_000),
		CachedInputTokens: known(4_000_000),
	})
	if rate == nil || *rate != 80.0 {
		t.Fatalf("rate = %v, want 80.0", rate)
	}

	if got := ComputeCacheHitRatePercent(UsageTotals{
		InputTokens:       known(0),
		CachedInputTokens: known(0),
	}); got != nil {
		t.Fatalf("zero input rate = %v, want nil", *got)
	}

	if got := ComputeCacheHitRatePercent(UsageTotals{
		InputTokens:       known(100),
		CachedInputTokens: known(101),
	}); got != nil {
		t.Fatalf("cached > input rate = %v, want nil", *got)
	}
}
