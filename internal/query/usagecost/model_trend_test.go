package usagecost

import (
	"math"
	"testing"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

func TestModelBreakdownsReconcileEachActualTimeBucket(t *testing.T) {
	point := func(key string, start, total int64) TrendPoint {
		return TrendPoint{Key: key, StartAtMS: basequery.NumericValue{Value: &start}, Totals: UsageTotals{TotalTokens: basequery.NumericValue{Value: &total}}}
	}
	a, b := point("01:00", 10, 7), point("01:00", 20, 9)
	unknown := point("unknown", 30, 4)
	unknown.Totals.TotalTokens.Value = nil
	trend := []TrendPoint{a, b, point("zero", 40, 0), point("missing", 50, 1), point("unknown", 30, 4), point("overflow", 60, math.MaxInt64), unknown}
	got := WithModelBreakdowns(trend, []UsageModelItem{
		{DimensionKey: "model-a", Trend: []TrendPoint{point("01:00", 10, 3), point("01:00", 10, 4), b, unknown,
			point("overflow", 60, math.MaxInt64), point("overflow", 60, 1)}},
	})
	for i, want := range []int64{7, 9} {
		bd := got[i].ModelBreakdown
		if bd == nil || !bd.Available || len(bd.Segments) != 1 || bd.Segments[0].ModelKey != "model-a" || bd.Segments[0].Tokens != want {
			t.Fatalf("bucket %d = %+v", i, bd)
		}
	}
	if z := got[2].ModelBreakdown; z == nil || !z.Available || len(z.Segments) != 0 {
		t.Fatalf("zero bucket = %+v", z)
	}
	for i := 3; i < 6; i++ {
		if bd := got[i].ModelBreakdown; bd == nil || bd.Available || len(bd.Segments) != 0 {
			t.Fatalf("unreconciled bucket %d = %+v", i, bd)
		}
	}
	if got[6].ModelBreakdown != nil || trend[0].ModelBreakdown != nil {
		t.Fatal("unknown bucket gained a breakdown or cached input mutated")
	}
}
