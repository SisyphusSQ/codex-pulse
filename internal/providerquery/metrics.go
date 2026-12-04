package providerquery

import (
	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/cachehitrate"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

// CacheRate 按输入与缓存命中 Token 计算缓存命中率（basis points）。
func CacheRate(t usagecost.UsageTotals) basequery.NumericValue {
	if t.InputTokens.Value == nil || t.CachedInputTokens.Value == nil {
		return Unknown(basequery.NumericBasisPoints, basequery.UnknownUnavailable)
	}
	value := cachehitrate.BasisPoints(*t.InputTokens.Value, *t.CachedInputTokens.Value)
	if value == nil {
		return Unknown(basequery.NumericBasisPoints, basequery.UnknownNotApplicable)
	}
	return Known(*value, basequery.NumericBasisPoints)
}

// OptionalNumber 将可空 int64 转换为带单位的 NumericValue。
func OptionalNumber(value *int64, unit basequery.NumericUnit) basequery.NumericValue {
	if value == nil {
		return Unknown(unit, basequery.UnknownUnavailable)
	}
	return Known(*value, unit)
}

// MeasureStats 将持久化的 ThroughputMeasures 转换为对外查询的 ThroughputStats。
func MeasureStats(m reportingv1.ThroughputMeasures) *usagecost.ThroughputStats {
	var average *int64
	if m.OutputTokens != nil && m.ActiveDurationMS != nil {
		average = throughput.Measure(*m.OutputTokens, *m.ActiveDurationMS).AverageMilliTPS
	}
	return &usagecost.ThroughputStats{
		AverageOutputMilliTPS: OptionalNumber(average, basequery.NumericMilliTPS),
		OutputTokens:          OptionalNumber(m.OutputTokens, basequery.NumericTokens),
		ActiveDurationMS:      OptionalNumber(m.ActiveDurationMS, basequery.NumericMilliseconds),
		IncludedTurns:         Known(m.IncludedTurns, basequery.NumericCount),
		ExcludedTurns:         Known(m.ExcludedTurns, basequery.NumericCount),
		OpenTurns:             Known(m.OpenTurns, basequery.NumericCount),
		UnattributedEvents:    Known(m.UnattributedEvents, basequery.NumericCount),
		Status:                m.Status,
		Reason:                m.Reason,
		DurationSource:        m.DurationSource,
		Basis:                 "closed_turn_lifetime_output",
	}
}

// SessionThroughput 提取会话级吞吐指标。
func SessionThroughput(c *reportingv1.ThroughputCapsule) *usagecost.ThroughputStats {
	if c == nil {
		return nil
	}
	return MeasureStats(c.Measures)
}

// ThroughputTurns 提取会话最近轮次的吞吐明细。
func ThroughputTurns(c *reportingv1.ThroughputCapsule) []usagecost.ThroughputTurn {
	if c == nil {
		return nil
	}
	items := make([]usagecost.ThroughputTurn, 0, len(c.RecentTurns))
	for _, turn := range c.RecentTurns {
		items = append(items, usagecost.ThroughputTurn{
			TimelineKey: turn.Key,
			StartedAt:   OptionalNumber(turn.StartedAtMS, basequery.NumericMilliseconds),
			CompletedAt: OptionalNumber(turn.EndedAtMS, basequery.NumericMilliseconds),
			Throughput:  MeasureStats(turn.Measures),
		})
	}
	return items
}
