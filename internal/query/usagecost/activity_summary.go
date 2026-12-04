package usagecost

import (
	"math"
	"time"

	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

const activityDateLayout = "2006-01-02"

// ActivityDayPoint represents one daily token bucket for activity summary computation.
type ActivityDayPoint struct {
	Key         string
	TotalTokens basequery.NumericValue
}

// ComputeUsageCostActivitySummary computes the daily activity summary for a UsageCostResponse
// using the same reconciliation and streak semantics as TokenActivityPresentation.
func ComputeUsageCostActivitySummary(
	response UsageCostResponse,
	granularity TrendGranularity,
) *ActivitySummary {
	if granularity != TrendDay {
		return nil
	}
	if response.Totals.TotalTokens.Value == nil || *response.Totals.TotalTokens.Value < 0 {
		return nil
	}
	timeZoneID := response.ReportingTimeZone
	if timeZoneID == "" {
		timeZoneID = response.Range.TimeZone
	}
	points := make([]ActivityDayPoint, len(response.Trend))
	for i, point := range response.Trend {
		points[i] = ActivityDayPoint{Key: point.Key, TotalTokens: point.Totals.TotalTokens}
	}
	expectedTotal := *response.Totals.TotalTokens.Value
	return ComputeActivitySummary(timeZoneID, response.Range, response.Meta.Status, &expectedTotal, points)
}

// ComputeActivitySummary calculates active days, streaks, total tokens, average active-day tokens,
// and peak day metrics over the calendar days spanned by rangeValue in timeZoneID.
func ComputeActivitySummary(
	timeZoneID string,
	rangeValue basequery.UTCTimeRange,
	status basequery.ResponseStatus,
	expectedTotal *int64,
	points []ActivityDayPoint,
) *ActivitySummary {
	if status != basequery.ResponseComplete && status != basequery.ResponsePartial {
		return nil
	}
	if timeZoneID == "" || timeZoneID == "Local" || rangeValue.EndAtMS <= rangeValue.StartAtMS {
		return nil
	}
	location, err := time.LoadLocation(timeZoneID)
	if err != nil {
		return nil
	}
	startLocal := time.UnixMilli(rangeValue.StartAtMS).In(location)
	endLocal := time.UnixMilli(rangeValue.EndAtMS - 1).In(location)
	firstDay := time.Date(startLocal.Year(), startLocal.Month(), startLocal.Day(), 0, 0, 0, 0, time.UTC)
	lastDay := time.Date(endLocal.Year(), endLocal.Month(), endLocal.Day(), 0, 0, 0, 0, time.UTC)
	if lastDay.Before(firstDay) {
		return nil
	}
	totalDays := int(lastDay.Sub(firstDay)/(24*time.Hour)) + 1
	if totalDays <= 0 || totalDays > basequery.HardMaxRangeDays {
		return nil
	}

	pointsByDate := make(map[string]int64, len(points))
	var dailyTotal int64
	for _, point := range points {
		if point.Key == "" || point.TotalTokens.Value == nil || *point.TotalTokens.Value < 0 {
			return nil
		}
		parsed, err := time.Parse(activityDateLayout, point.Key)
		if err != nil || parsed.Format(activityDateLayout) != point.Key {
			return nil
		}
		if parsed.Before(firstDay) || parsed.After(lastDay) {
			return nil
		}
		if _, duplicate := pointsByDate[point.Key]; duplicate {
			return nil
		}
		value := *point.TotalTokens.Value
		if value > math.MaxInt64-dailyTotal {
			return nil
		}
		dailyTotal += value
		pointsByDate[point.Key] = value
	}
	if expectedTotal != nil && *expectedTotal != dailyTotal {
		return nil
	}

	tokenValues := make([]int64, totalDays)
	var (
		activeDays int32
		peakTokens int64
		peakDate   string
		longest    int32
		running    int32
	)
	for offset := 0; offset < totalDays; offset++ {
		key := firstDay.AddDate(0, 0, offset).Format(activityDateLayout)
		tokens := pointsByDate[key]
		tokenValues[offset] = tokens
		if tokens > 0 {
			activeDays++
			running++
			if running > longest {
				longest = running
			}
			if tokens > peakTokens {
				peakTokens = tokens
				peakDate = key
			}
		} else {
			running = 0
		}
	}

	currentIndex := len(tokenValues) - 1
	if currentIndex >= 0 && tokenValues[currentIndex] == 0 {
		currentIndex--
	}
	var current int32
	for currentIndex >= 0 && tokenValues[currentIndex] > 0 {
		current++
		currentIndex--
	}

	totalTokensCopy := dailyTotal
	peakTokensCopy := peakTokens
	summary := &ActivitySummary{
		ActiveDays:        activeDays,
		CurrentStreakDays: current,
		LongestStreakDays: longest,
		TotalDays:         int32(totalDays),
		TotalTokens:       &totalTokensCopy,
		PeakDayTokens:     &peakTokensCopy,
	}
	if activeDays > 0 {
		avg := dailyTotal / int64(activeDays)
		summary.AverageActiveDayTokens = &avg
		peakDateCopy := peakDate
		summary.PeakDayDate = &peakDateCopy
	}
	return summary
}
