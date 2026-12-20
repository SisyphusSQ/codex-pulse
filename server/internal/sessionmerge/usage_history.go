package sessionmerge

import (
	"reflect"
	"slices"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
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
	if previous.Provider == "codex" && incoming.Provider == "codex" && previous.SessionID == incoming.SessionID && previous.ParentSessionKey != "" && incoming.ParentSessionKey == "" && incoming.CodexUsageVersion == 0 {
		incoming.ParentSessionKey, incoming.SessionRole = previous.ParentSessionKey, previous.SessionRole
	}
	// Older helpers omit a known role, even on versioned Codex usage.
	if previous.Provider == "codex" && incoming.Provider == "codex" && previous.SessionID == incoming.SessionID && previous.ParentSessionKey == "" && incoming.SessionRole == "" && !incoming.Deleted {
		switch previous.SessionRole {
		case "exec", "fork", "agent", "subagent":
			incoming.SessionRole = previous.SessionRole
		}
	}
	if len(previous.Contributions) == 0 {
		return incoming
	}
	// Keep the stable ID used by historical account and capacity references. Only
	// source-proven Codex corrections can cross the freeze boundary.
	missingPageEvidence := false
	if previous.Provider == "codex" && incoming.Provider == "codex" && previous.SessionID == incoming.SessionID && !incoming.Deleted && (previous.CodexUsageVersion != 0 || incoming.CodexUsageVersion != 0) {
		prior := make(map[string]reportingv1.Contribution, len(previous.Contributions))
		// A page-blind client can send a complete but shorter snapshot. Keep
		// restored prefix facts when its coverage omits a verified page proof.
		pageProofs := map[string]bool{}
		for _, c := range previous.Contributions {
			prior[c.ID] = c
			if c.CodexOwnership != nil && c.CodexOwnership.Basis == reportingv1.RolloutPageBasis && inUsageCoverage(c, incoming.HistoryStartAtMS) {
				pageProofs[c.ID] = true
			}
		}
		incoming.Contributions = slices.Clone(incoming.Contributions)
		for i, c := range incoming.Contributions {
			if c.CodexOwnership != nil && c.CodexOwnership.Basis == reportingv1.RolloutPageBasis {
				delete(pageProofs, c.ID)
			}
			old, found := prior[c.ID]
			if !found {
				continue
			}
			if (old.CodexOwnership != nil && c.CodexOwnership == nil) || (old.CodexInclusiveOrdinal != nil && c.CodexInclusiveOrdinal == nil && c.CodexOwnership == nil) {
				if old.CodexOwnership != nil {
					incoming.CacheUsage = nil
					incoming.Throughput = nil
				}
				incoming.Contributions[i] = old
				incoming.CodexUsageVersion = 1
				prior[c.ID] = old
			} else if correctsCodex(incoming.SessionID, old, c) {
				if beforeUsageCutoff(old, cutoff) && old.Rates != nil && old.CostStatus == "known" {
					c.Model, c.Rates, c.CostStatus, c.PricingMode, c.PricingVersion = old.Model, old.Rates, old.CostStatus, old.PricingMode, old.PricingVersion
					c.CostMicroUSD = nil
				}
				prior[c.ID] = c
			}
		}
		missingPageEvidence = len(pageProofs) > 0
		previous.Contributions = slices.Clone(previous.Contributions)
		for i, c := range previous.Contributions {
			previous.Contributions[i] = prior[c.ID]
		}
	}
	// AGY 的模型和价格不参与贡献 ID。相同事实允许从占位符补到对应档位，
	// 旧客户端重传同一未定价别名时不能抹去已经确认的价格。
	if previous.Provider == "agy" && incoming.Provider == "agy" && previous.SessionID == incoming.SessionID && !incoming.Deleted {
		prior := make(map[string]reportingv1.Contribution, len(previous.Contributions))
		for _, c := range previous.Contributions {
			prior[c.ID] = c
		}
		cloned := false
		for i, c := range incoming.Contributions {
			old, found := prior[c.ID]
			if !found || old.CostStatus != "known" || c.CostStatus != "unpriced" || !sameAGYModel(old.Model, c.Model) {
				continue
			}
			if !cloned {
				incoming.Contributions = slices.Clone(incoming.Contributions)
				cloned = true
			}
			incoming.Contributions[i] = old
		}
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
		} else if !incoming.Deleted && (!authoritativeRevision(incoming) || missingPageEvidence) &&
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
			if previous.Provider == "agy" && incoming.Provider == "agy" && sameAGYModel(accepted.Model, fact.Model) {
				accepted.Model = pricing.AGYModelKey(accepted.Model)
				fact.Model = accepted.Model
			}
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
	if slices.ContainsFunc(facts, func(c reportingv1.Contribution) bool { return c.CodexInclusiveOrdinal != nil }) {
		incoming.CodexUsageVersion = 1
	}
	incoming.Contributions = facts
	incoming.HistoryStartAtMS = min(previous.HistoryStartAtMS, start)
	return incoming
}

func sameAGYModel(a, b *string) bool {
	if a == nil || b == nil {
		return false
	}
	return *pricing.AGYModelKey(a) == *pricing.AGYModelKey(b)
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

func correctsCodex(session string, old, corrected reportingv1.Contribution) bool {
	if p := corrected.CodexOwnership; p != nil {
		return old.CodexOwnership == nil && old.ID == corrected.ID && reportingv1.ValidCodexOwnership("codex", session, corrected) && reportingv1.ContributionID("codex", session, old, p.Ordinal) == corrected.ID
	}
	return old.CodexOwnership == nil && old.CodexInclusiveOrdinal == nil && corrected.CodexInclusiveOrdinal != nil && old.ID == corrected.ID && reportingv1.ValidCodexCorrection("codex", session, corrected) && reportingv1.ContributionID("codex", session, old, *corrected.CodexInclusiveOrdinal) == corrected.ID
}
