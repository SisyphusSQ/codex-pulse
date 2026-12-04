package dashboardsummary

import (
	"testing"
	"time"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

func TestComputeDashboardActivitySummary(t *testing.T) {
	t.Parallel()

	loc, err := time.LoadLocation("UTC")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 5)
	activityRange := basequery.UTCTimeRange{
		StartAtMS: start.UnixMilli(),
		EndAtMS:   end.UnixMilli(),
		TimeZone:  "UTC",
	}
	tok := func(v int64) basequery.NumericValue {
		n, err := basequery.KnownNumeric(v, basequery.NumericTokens)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	summary := computeDashboardActivitySummary(activityRange, CoverageComplete, []TrendPoint{
		{Key: "2026-12-02", TotalTokens: tok(300)},
		{Key: "2026-12-03", TotalTokens: tok(700)},
		{Key: "2026-12-04", TotalTokens: tok(200)},
	})
	if summary == nil || summary.TotalDays != 5 || summary.ActiveDays != 3 ||
		summary.CurrentStreakDays != 3 || summary.LongestStreakDays != 3 ||
		summary.TotalTokens == nil || *summary.TotalTokens != 1_200 ||
		summary.AverageActiveDayTokens == nil || *summary.AverageActiveDayTokens != 400 ||
		summary.PeakDayDate == nil || *summary.PeakDayDate != "2026-12-03" ||
		summary.PeakDayTokens == nil || *summary.PeakDayTokens != 700 {
		t.Fatalf("summary = %+v", summary)
	}
}
