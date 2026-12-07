package reporting

import (
	"context"
	"strconv"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// ExportCapacityEvidence 只发送完整范围声明，预测结果不进入额度事实队列。
func (e *Exporter) ExportCapacityEvidence(ctx context.Context, partition, provider string, historyStart int64) error {
	if provider == "agy" {
		return e.exportAGYCapacity(ctx, partition, historyStart)
	}
	if provider != "codex" {
		return nil
	}
	source, err := e.source(ctx, "codex", max(historyStart, e.now().UnixMilli()-28*86_400_000))
	if err != nil {
		return err
	}
	if err = e.captureIdentities(ctx); err != nil {
		return err
	}
	identities, err := e.state.Identities(ctx)
	if err != nil {
		return err
	}
	at := e.now().UnixMilli()
	groups := []FactsGroup{}
	for _, identity := range identities {
		if identity.Provider != "codex" {
			continue
		}
		evidence, err := e.repository.CapacityEvidence(ctx, "codex", identity.LocalScope, source, at)
		if err != nil {
			return err
		}
		if evidence.Reason != "" {
			continue
		}
		for window, observations := range evidence.Observations {
			periods := retainedUsagePeriods(observations, at)
			if len(periods) == 0 {
				continue
			}
			last := periods[0]
			if last.ResetMS <= at {
				continue
			}
			historyFrom := last.StartMS
			for _, p := range periods {
				historyFrom = min(historyFrom, p.StartMS)
			}
			ruleStart := source.StartAtMS
			for _, o := range observations {
				if o.Rule != last.Rule {
					ruleStart = 0
				} else if ruleStart == 0 {
					ruleStart = o.AtMS
				}
			}
			for _, c := range evidence.Coverage {
				if !c.Complete {
					continue
				}
				from, through := max(c.FromMS, historyFrom, ruleStart), min(c.ThroughMS, last.ResetMS-1)
				if from >= through {
					continue
				}
				ids := []string{}
				for _, f := range evidence.Facts {
					if f.Epoch == c.Epoch && f.AtMS > from && f.AtMS <= through {
						ids = append(ids, f.ID)
					}
				}
				epoch := reportingv1.Key(source.HomeID, strconv.FormatUint(source.HomeGeneration, 10), c.Epoch)
				proof := reportingv1.CapacityEvidence{Provider: "codex", AccountID: identity.AccountID, LocalScope: e.state.PublicScope("codex", identity.LocalScope), PoolID: "codex", Rule: last.Rule, SourceEpoch: epoch, HomeID: source.HomeID, FromMS: from, ThroughMS: through, CollectedAtMS: max(through, last.AtMS), FactCount: int64(len(ids)), FactsDigest: reportingv1.CapacityFactsDigest(ids)}
				groups = append(groups, FactsGroup{Key: reportingv1.Key("capacity-evidence-v1", source.HomeID, identity.AccountID, window, last.Rule, epoch, strconv.FormatInt(from, 10)), Batch: reportingv1.Batch{Bindings: []reportingv1.AccountBinding{bindingForIdentity(e.state, identity)}, CapacityEvidence: []reportingv1.CapacityEvidence{proof}}})
			}
		}
	}
	later, err := e.source(ctx, "codex", source.StartAtMS)
	if err != nil || later.HomeID != source.HomeID || later.HomeGeneration != source.HomeGeneration || later.HomeConfirmedAtMS != source.HomeConfirmedAtMS {
		return store.ErrReportingSource
	}
	_, err = e.state.EnqueueFactGroups(ctx, partition, groups, -1)
	return err
}
