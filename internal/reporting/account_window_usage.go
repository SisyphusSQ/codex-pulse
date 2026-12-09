package reporting

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// ExportCodexWindowUsage 经能力协商补传最多28天/每窗口4个实际周期；旧周窗队列保持不变。
func (e *Exporter) ExportCodexWindowUsage(ctx context.Context, partition string, historyStart int64) (bool, error) {
	source, err := e.source(ctx, "codex", 0)
	if err != nil {
		return false, err
	}
	if err = e.captureIdentities(ctx); err != nil {
		return false, err
	}
	identities, err := e.state.Identities(ctx)
	if err != nil {
		return false, err
	}
	now := e.now().UnixMilli()
	lower := max(now-28*quotaevidence.DayMS, source.HomeConfirmedAtMS, historyStart)
	ranges, err := e.repository.ReportingAccountRanges(ctx, lower, now)
	if err != nil {
		return false, err
	}
	ranges = disjointAccountRanges(ranges)
	plans := []accountUsagePlan{}
	cutoff := now + 1
	for _, identity := range identities {
		if identity.Provider != "codex" {
			continue
		}
		evidenceSource := source
		evidenceSource.StartAtMS = lower
		observationsByWindow, err := e.repository.CodexWindowObservations(ctx, identity.LocalScope, evidenceSource, now)
		if err != nil {
			return false, err
		}
		for key, observations := range observationsByWindow {
			if !strings.HasSuffix(key, ":codex") {
				continue
			}
			for _, q := range retainedUsagePeriods(observations, now) {
				plan := accountUsagePlan{identity: identity, period: reportingv1.AccountTokenUsage{Version: 2, Provider: "codex", AccountID: identity.AccountID, LocalScope: e.state.PublicScope("codex", identity.LocalScope), WindowStartAtMS: q.StartMS, ResetsAtMS: q.ResetMS, CollectedAtMS: q.AtMS, Facts: []reportingv1.AccountTokenFact{}}}
				for _, r := range ranges {
					r.FromMS = max(r.FromMS, q.StartMS, lower)
					r.ThroughMS = min(r.ThroughMS, q.ResetMS-1)
					if r.AccountScope == identity.LocalScope && r.FromMS <= r.ThroughMS {
						plan.ranges = append(plan.ranges, r)
						cutoff = min(cutoff, r.FromMS)
					}
				}
				if len(plan.ranges) > 0 {
					plans = append(plans, plan)
				}
			}
		}
	}
	if len(plans) == 0 {
		return false, nil
	}
	cursor, err := e.state.cursor(ctx, partition, "codex-window-history-v2", reportingv1.Key(source.HomeID, strconv.FormatUint(source.HomeGeneration, 10)))
	if err != nil {
		return false, err
	}
	source.RecentAfterMS = cutoff
	page, err := e.repository.ReportingCodexAccountPage(ctx, source, cursor.After)
	if err != nil {
		return false, err
	}
	later, err := e.source(ctx, "codex", 0)
	if err != nil || later.HomeID != source.HomeID || later.HomeGeneration != source.HomeGeneration || later.HomeConfirmedAtMS != source.HomeConfirmedAtMS {
		return false, store.ErrReportingSource
	}
	groups := []FactsGroup{}
	for _, plan := range plans {
		for _, g := range e.accountUsageGroups(source.HomeID, []accountUsagePlan{plan}, page.Sessions) {
			g.Key = reportingv1.Key("window-v2", strconv.FormatInt(plan.period.WindowStartAtMS, 10), g.Key)
			groups = append(groups, g)
		}
	}
	if _, err = e.state.EnqueueFactGroups(ctx, partition, groups, -1); err != nil {
		return false, err
	}
	cursor.After = page.Next
	if err = e.state.saveCursor(ctx, cursor); err != nil {
		return false, err
	}
	return cursor.After != "", nil
}

// retainedUsagePeriods 复用仲裁后的实际 reset；同一窗口只保留最近4个周期。
func retainedUsagePeriods(observations []quotaevidence.Observation, at int64) []quotaevidence.Observation {
	periods := map[[2]int64]quotaevidence.Observation{}
	for _, o := range observations {
		if !o.Trusted || o.AtMS > at || o.AtMS < at-28*quotaevidence.DayMS || o.StartMS < 0 || o.AtMS < o.StartMS || o.AtMS >= o.ResetMS {
			continue
		}
		key := [2]int64{o.StartMS, o.ResetMS}
		if old, ok := periods[key]; !ok || o.AtMS > old.AtMS {
			periods[key] = o
		}
	}
	out := make([]quotaevidence.Observation, 0, len(periods))
	for _, o := range periods {
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b quotaevidence.Observation) int { return cmp.Compare(b.AtMS, a.AtMS) })
	return out[:min(4, len(out))]
}
