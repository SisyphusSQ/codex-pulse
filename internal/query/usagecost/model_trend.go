package usagecost

import (
	"math"
	"slices"
	"strconv"
)

// WithModelBreakdowns reconciles per-model trends against each displayed bucket.
// The provider response may refer to cached slices shared by concurrent readers.
func WithModelBreakdowns(trend []TrendPoint, models []UsageModelItem) []TrendPoint {
	if len(trend) == 0 {
		return trend
	}
	type bucket struct {
		segments []ModelTrendSegment
		byModel  map[string]int
		total    int64
		invalid  bool
	}
	buckets := make(map[trendBucketID]*bucket, len(trend))
	for i, model := range models {
		key := model.DimensionKey
		if key == "" {
			key = "model-" + strconv.Itoa(i)
		}
		for _, point := range model.Trend {
			if point.Key == "" {
				continue
			}
			id := bucketID(point)
			b := buckets[id]
			if b == nil {
				b = &bucket{byModel: make(map[string]int)}
				buckets[id] = b
			}
			value := point.Totals.TotalTokens.Value
			if value == nil || *value < 0 || *value > math.MaxInt64-b.total {
				b.invalid = true
				continue
			}
			b.total += *value
			if index, ok := b.byModel[key]; ok {
				b.segments[index].Tokens += *value
			} else {
				b.byModel[key] = len(b.segments)
				b.segments = append(b.segments, ModelTrendSegment{ModelKey: key, DisplayName: model.Model.DisplayName, Tokens: *value})
			}
		}
	}
	trend = slices.Clone(trend)
	for i := range trend {
		point := &trend[i]
		total := point.Totals.TotalTokens.Value
		if point.Key == "" || total == nil || *total < 0 {
			continue
		}
		breakdown := &ModelTrendBreakdown{}
		if b := buckets[bucketID(*point)]; b == nil {
			breakdown.Available = *total == 0
		} else if !b.invalid && b.total == *total {
			breakdown.Available = true
			breakdown.Segments = b.segments
		}
		point.ModelBreakdown = breakdown
	}
	return trend
}

// Include the boundaries: two local hours can share their label when DST ends.
type trendBucketID struct {
	key        string
	start, end int64
}

func bucketID(point TrendPoint) trendBucketID {
	id := trendBucketID{key: point.Key, start: -1, end: -1}
	if point.StartAtMS.Value != nil {
		id.start = *point.StartAtMS.Value
	}
	if point.EndAtMS.Value != nil {
		id.end = *point.EndAtMS.Value
	}
	return id
}
