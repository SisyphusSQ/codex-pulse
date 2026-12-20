package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func (e *Exporter) exportAGYCapacity(ctx context.Context, partition string, historyStart int64) error {
	at := e.now().UnixMilli()
	start := max(historyStart, at-28*86_400_000)
	source, err := e.source(ctx, "agy", start)
	if errors.Is(err, store.ErrReportingProviderDisabled) {
		return nil
	}
	if err != nil {
		return err
	}
	catalogs, err := e.repository.AGYCapacityCatalogs(ctx, start, at)
	if err != nil {
		return err
	}
	if len(catalogs) == 0 {
		return nil
	}
	if err := e.captureIdentities(ctx); err != nil {
		return err
	}
	identities, err := e.state.Identities(ctx)
	if err != nil {
		return err
	}
	ranges, err := e.repository.ReportingAGYAccountRanges(ctx, start, at)
	if err != nil {
		return err
	}
	eligible := make(map[string]bool)
	for _, identity := range identities {
		if identity.Provider == "agy" {
			eligible[identity.LocalScope] = true
		}
	}
	active := make(map[string]bool)
	for _, c := range catalogs {
		if eligible[c.AccountScope] && c.ObservedAtMS != 0 {
			active[c.AccountScope] = true
		}
	}
	targets := ranges[:0]
	for _, r := range ranges {
		if active[r.AccountScope] && r.FromMS < r.ThroughMS {
			targets = append(targets, r)
		}
	}
	var facts map[store.ReportingAccountRange][]string
	var complete bool
	if len(targets) > 0 {
		facts, complete, err = e.repository.AGYCapacityFacts(ctx, source, targets)
		if err != nil {
			return err
		}
	}
	groups := []FactsGroup{}
	for _, identity := range identities {
		if identity.Provider != "agy" {
			continue
		}
		models := []reportingv1.CapacityModel{}
		history := map[string][]reportingv1.CapacityModelObservation{}
		windowHistory := map[string][]reportingv1.CapacityModelObservation{}
		modelPools := map[string]string{}
		rule := ""
		catalogAt := int64(0)
		for _, c := range catalogs {
			if c.AccountScope != identity.LocalScope {
				continue
			}
			var current []reportingv1.CapacityModel
			if err := json.Unmarshal([]byte(c.ModelsJSON), &current); err != nil {
				return err
			}
			if rule != c.Plan {
				history = map[string][]reportingv1.CapacityModelObservation{}
				windowHistory = map[string][]reportingv1.CapacityModelObservation{}
				modelPools = map[string]string{}
			}
			rule = c.Plan
			// 仅按标准 ID 连接历史观测，导出保留本轮官方目录的原始 ID 和别名。
			models = current
			catalogAt = c.ObservedAtMS
			for _, m := range current {
				id := *pricing.AGYModelKey(&m.ID)
				if modelPools[id] != m.PoolID {
					history[id] = nil
					for _, kind := range []string{"primary", "secondary"} {
						delete(windowHistory, id+":"+kind)
					}
				}
				modelPools[id] = m.PoolID
				history[id] = append(history[id], m.Observations...)
				for _, w := range m.Windows {
					key := id + ":" + w.Kind
					windowHistory[key] = append(windowHistory[key], w.Observations...)
				}
			}
		}
		for i := range models {
			id := *pricing.AGYModelKey(&models[i].ID)
			models[i].Observations = history[id]
			for j := range models[i].Windows {
				w := &models[i].Windows[j]
				w.Observations = windowHistory[id+":"+w.Kind]
			}
		}
		if rule == "" {
			rule = "unknown"
		}
		if catalogAt == 0 {
			continue
		}
		// (t,t] 是真实空消费范围，只承载当前目录；不能形成校准区间。
		catalog := reportingv1.CapacityEvidence{Provider: "agy", AccountID: identity.AccountID, LocalScope: e.state.PublicScope("agy", identity.LocalScope), PoolID: "agy.account", Rule: rule, SourceEpoch: reportingv1.Key(source.HomeID, identity.LocalScope, "catalog"), HomeID: source.HomeID, FromMS: catalogAt, ThroughMS: catalogAt, CollectedAtMS: catalogAt, FactsDigest: reportingv1.CapacityFactsDigest(nil), Models: models}
		groups = append(groups, FactsGroup{Key: reportingv1.Key("agy-current-model-catalog", source.HomeID, identity.AccountID), Batch: reportingv1.Batch{Bindings: []reportingv1.AccountBinding{bindingForIdentity(e.state, identity)}, CapacityEvidence: []reportingv1.CapacityEvidence{catalog}}})
		for _, r := range targets {
			if r.AccountScope != identity.LocalScope || r.FromMS >= r.ThroughMS {
				continue
			}
			ids := facts[r]
			if !complete {
				continue
			}
			epoch := reportingv1.Key(source.HomeID, identity.LocalScope, strconv.FormatInt(r.FromMS, 10))
			proof := reportingv1.CapacityEvidence{Provider: "agy", AccountID: identity.AccountID, LocalScope: e.state.PublicScope("agy", identity.LocalScope), PoolID: "agy.account", Rule: rule, SourceEpoch: epoch, HomeID: source.HomeID, FromMS: r.FromMS, ThroughMS: r.ThroughMS, CollectedAtMS: at, FactCount: int64(len(ids)), FactsDigest: reportingv1.CapacityFactsDigest(ids), Models: models}
			groups = append(groups, FactsGroup{Key: reportingv1.Key("capacity-agy-v1", identity.AccountID, epoch), Batch: reportingv1.Batch{Bindings: []reportingv1.AccountBinding{bindingForIdentity(e.state, identity)}, CapacityEvidence: []reportingv1.CapacityEvidence{proof}}})
		}
	}
	later, err := e.source(ctx, "agy", start)
	if err != nil || source.HomeID != later.HomeID || source.Partition != later.Partition {
		return store.ErrReportingSource
	}
	_, err = e.state.EnqueueFactGroups(ctx, partition, groups, -1)
	return err
}
