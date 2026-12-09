package sessionmerge

import (
	"reflect"
	"slices"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

// UsageCutoff 使用中心时钟计算自动修订的最早事实时间，与统计页时区无关。
func UsageCutoff(now time.Time) int64 {
	return now.Add(-7 * 24 * time.Hour).UnixMilli()
}

// ProtectUsage 将已接收明细与新快照合成。更早的贡献只能按稳定身份补入；
// 如果新来源在声称覆盖的历史里遗漏旧 ID，不能把可能的改量当作新增。
func ProtectUsage(previous, incoming reportingv1.SessionSnapshot, cutoff int64) reportingv1.SessionSnapshot {
	if previous.Provider == "cursor" && previous.SourceKind == "cursor_local" && incoming.SourceKind == "cursor_dashboard" {
		// 本机估算被已有的 Dashboard 权威口径替代，不能合并两种度量。
		return incoming
	}
	if incoming.Deleted && incoming.Provider == "codex" && !previous.Deleted {
		// 旧 Codex Helper 用列表缺失生成删除，协议无法证明它是手动删除。
		previous.Revision = incoming.Revision
		return previous
	}
	if len(previous.Contributions) == 0 {
		return incoming
	}
	start := incoming.HistoryStartAtMS
	contains := make(map[string]bool, len(incoming.Contributions))
	for _, fact := range incoming.Contributions {
		contains[fact.ID] = true
		if fact.ObservedAtMS != nil {
			start = min(start, *fact.ObservedAtMS)
		}
	}
	frozen := make(map[string]reportingv1.Contribution)
	allowBackfill := true
	keepRecent := false
	for _, fact := range previous.Contributions {
		if beforeUsageCutoff(fact, cutoff) {
			frozen[fact.ID] = fact
			if inUsageCoverage(fact, start) && !contains[fact.ID] {
				allowBackfill = false
			}
		} else if !incoming.Deleted && !authoritativeRevision(incoming) &&
			inUsageCoverage(fact, start) && !contains[fact.ID] {
			keepRecent = true
		}
	}
	if len(frozen) == 0 && !keepRecent && start <= previous.HistoryStartAtMS {
		return incoming
	}

	facts := make([]reportingv1.Contribution, 0, len(incoming.Contributions))
	for _, fact := range incoming.Contributions {
		if accepted, ok := frozen[fact.ID]; ok {
			facts = append(facts, enrichHistoricalPrice(accepted, fact))
			continue
		}
		historical := beforeUsageCutoff(fact, cutoff)
		if historical && !allowBackfill || !historical && keepRecent {
			continue
		}
		facts = append(facts, fact)
	}
	for _, fact := range previous.Contributions {
		if beforeUsageCutoff(fact, cutoff) {
			if !contains[fact.ID] {
				facts = append(facts, fact)
			}
		} else if keepRecent || !inUsageCoverage(fact, start) {
			facts = append(facts, fact)
		}
	}

	if reflect.DeepEqual(facts, incoming.Contributions) || len(facts) == 0 && len(incoming.Contributions) == 0 {
		return incoming
	}
	if incoming.Deleted {
		// 留存的用量继续使用原来源及其采集时间。
		complete := previous.Complete && incoming.Complete
		previous.Revision = incoming.Revision
		incoming = previous
		incoming.Complete = complete
	}
	if len(facts) != len(incoming.Contributions) || slices.ContainsFunc(facts, func(fact reportingv1.Contribution) bool {
		return !contains[fact.ID]
	}) {
		// 合成明细不能再沿用原快照声明的生命周期分母。
		incoming.CacheUsage, incoming.Throughput = nil, nil
	}
	incoming.Contributions = facts
	incoming.HistoryStartAtMS = min(previous.HistoryStartAtMS, start)
	return incoming
}

func enrichHistoricalPrice(accepted, incoming reportingv1.Contribution) reportingv1.Contribution {
	// 相同用量 ID 仍允许补充缺失的价格。原来已有的模型归属和计价证据继续保留。
	if accepted.CostStatus != "unpriced" || incoming.CostStatus != "known" ||
		(incoming.CostMicroUSD == nil && incoming.Rates == nil) || !reflect.DeepEqual(accepted.Model, incoming.Model) {
		return accepted
	}
	accepted.CostStatus, accepted.PricingMode, accepted.PricingVersion = incoming.CostStatus, incoming.PricingMode, incoming.PricingVersion
	accepted.CostMicroUSD, accepted.Rates = incoming.CostMicroUSD, incoming.Rates
	return accepted
}

func beforeUsageCutoff(fact reportingv1.Contribution, cutoff int64) bool {
	return fact.ObservedAtMS == nil || *fact.ObservedAtMS < cutoff
}

func inUsageCoverage(fact reportingv1.Contribution, start int64) bool {
	return fact.ObservedAtMS == nil || *fact.ObservedAtMS >= start
}
