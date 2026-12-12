package quota_srv

import (
	"context"
	"errors"
	"slices"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	quota_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/quota_vo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/quotacapacity"
	access_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (s *Quota) Capacity(ctx context.Context, p access_dto.Principal, q quota_dto.Query) (quota_vo.CapacityResponse, error) {
	if err := access_srv.RequireAdmin(p); err != nil {
		return quota_vo.CapacityResponse{}, err
	}
	if q.WindowKey != "" || q.Provider != "" && !slices.Contains([]string{"codex", "cursor", "grok", "agy"}, q.Provider) {
		return quota_vo.CapacityResponse{}, utils.ErrBadParamInput
	}
	at := s.now().UnixMilli()
	if q.AccountKey == "" {
		if !slices.Contains([]string{"codex", "cursor", "grok", "agy"}, q.Provider) {
			return quota_vo.CapacityResponse{}, utils.ErrBadParamInput
		}
		result, err := quotacapacity.Unconfirmed(q.Provider, "center_observed_only", at)
		if err != nil {
			return quota_vo.CapacityResponse{}, err
		}
		return quota_vo.CapacityResponse(quotacapacity.Assemble(at, "center_observed_only", []quotacapacity.Result{result})), nil
	}
	results := []quotacapacity.Result{}
	err := s.repository.Snapshot(ctx, func(ctx context.Context) error {
		evidenceByPool := map[[3]string]quotacapacity.SourceEvidence{}
		loadEvidence := func(provider, pool, clientID string) (quotacapacity.SourceEvidence, error) {
			key := [3]string{provider, pool, clientID}
			if evidence, ok := evidenceByPool[key]; ok {
				return evidence, nil
			}
			filter := q
			filter.ClientID = clientID
			evidence, err := s.repository.CapacityEvidence(ctx, filter, provider, q.AccountKey, pool, at)
			if err == nil {
				evidenceByPool[key] = evidence
			}
			return evidence, err
		}
		accounts, err := s.repository.Accounts(ctx, q)
		if err != nil {
			return err
		}
		windows, err := s.repository.Windows(ctx, q)
		if err != nil {
			return err
		}
		for _, scope := range windows {
			if scope.Provider != "codex" {
				continue
			}
			if scope.AccountKey == nil || *scope.AccountKey != q.AccountKey {
				continue
			}
			headers, err := s.repository.Headers(ctx, q, scope, at, 5*60_000)
			if err != nil {
				return err
			}
			if len(headers) == 0 {
				continue
			}
			w, err := buildWindow(scopeKey(scope), headers, nil, at)
			if err != nil {
				return err
			}
			in := quotacapacity.Input{Provider: scope.Provider, Account: q.AccountKey, Pool: scope.LimitID, Window: w.Key, Scope: "center_observed_only", EvaluatedAtMS: at, State: w.Current.Freshness, RemainingPercent: w.Current.RemainingPercent, PrecisionPP: 1}
			if scope.WindowMinutes != nil {
				in.WindowMinutes = *scope.WindowMinutes
			}
			for _, a := range accounts {
				if a.ID == q.AccountKey && a.Plan != nil {
					in.Rule = *a.Plan
				}
			}
			if w.Current.WindowStartAtMS != nil {
				in.StartMS = *w.Current.WindowStartAtMS
			}
			if w.Current.ResetsAtMS != nil {
				in.ResetMS = *w.Current.ResetsAtMS
			}
			if w.Current.ObservedAtMS != nil {
				in.SnapshotAtMS = *w.Current.ObservedAtMS
			}
			if w.Current.Conflict {
				in.Reason = "source_conflict"
			}
			// 历史端点与完整证明沿用当前额度所选设备，避免多机观测交错打断配对。
			sourceQuery := q
			if sourceQuery.ClientID == "" && w.Current.SelectedClientID != nil {
				sourceQuery.ClientID = *w.Current.SelectedClientID
			}
			evidence, err := loadEvidence(scope.Provider, scope.LimitID, sourceQuery.ClientID)
			if err != nil {
				return err
			}
			in.Facts, in.Coverage = evidence.Facts, evidence.Coverage
			if in.Reason == "" {
				in.Reason = evidence.Reason
			}
			models, version := quotacapacity.ReferenceModels(scope.Provider, at)
			in.PriceVersion = version
			in.Targets = quotacapacity.ForecastTargets(scope.Provider)
			in.Models = quotacapacity.ConfirmObserved(quotacapacity.ReferencePool(models, scope.Provider, scope.LimitID), scope.Provider, scope.LimitID, in.Facts, at)
			rows, err := s.repository.WindowObservations(ctx, sourceQuery, scope, retainedResets(w))
			if err != nil {
				return err
			}
			native := []store.QuotaObservation{}
			for _, row := range rows {
				if row.HistoryOrigin != "linked_history" && row.HistoryOrigin != "legacy_unassigned" {
					native = append(native, nativeObservation(row, in.Window))
				}
			}
			allowed := map[string]bool{}
			resets := map[string]int64{}
			if len(native) > 0 {
				projection, err := store.ComputeQuotaWindow(native, at, store.DefaultQuotaArbitrationRule())
				if err != nil {
					return err
				}
				for _, decision := range projection.Evidence {
					allowed[decision.ObservationID] = eligible(decision)
					if decision.WindowGeneration != nil {
						resets[decision.ObservationID] = *decision.WindowGeneration
					}
				}
			}
			for _, o := range rows {
				if o.UsedPercent == nil || o.ResetsAtMS == nil || o.WindowMinutes == nil {
					continue
				}
				epoch := ""
				rule := ""
				for _, c := range in.Coverage {
					if c.Source == o.ClientID && c.FromMS <= o.ObservedAtMS && o.ObservedAtMS <= c.ThroughMS {
						if epoch != "" && epoch != c.Epoch {
							epoch, rule = "", ""
							break
						}
						epoch = c.Epoch
						rule = evidence.Rules[c.Epoch]
					}
				}
				reset := *o.ResetsAtMS
				if allowed[o.ID] && resets[o.ID] > 0 {
					reset = resets[o.ID]
				}
				in.Observations = append(in.Observations, quotacapacity.Observation{AtMS: o.ObservedAtMS, StartMS: reset - *o.WindowMinutes*60_000, ResetMS: reset, UsedPercent: *o.UsedPercent, Epoch: epoch, Rule: rule, Trusted: allowed[o.ID] && o.Validity == "accepted" && epoch != ""})
			}
			result, err := quotacapacity.Compute(in)
			if errors.Is(err, quotacapacity.ErrBudget) {
				return utils.ErrRequestBudget
			}
			if err != nil {
				return err
			}
			results = append(results, result)
		}
		for _, account := range accounts {
			if account.ID == q.AccountKey && account.Provider == "agy" {
				evidence, err := loadEvidence("agy", "agy.account", q.ClientID)
				if err != nil {
					return err
				}
				for _, in := range quotacapacity.AGYInputs(q.AccountKey, evidence, at) {
					result, err := quotacapacity.Compute(in)
					if err != nil {
						return err
					}
					results = append(results, result)
				}
			}
		}
		credits, err := s.paidCredits(ctx, q, at)
		if err != nil {
			return err
		}
		for _, credit := range credits {
			if credit.AccountKey != q.AccountKey {
				continue
			}
			evidence, err := loadEvidence("codex", "codex", q.ClientID)
			if err != nil {
				return err
			}
			models, version := quotacapacity.ReferenceModels("codex", at)
			models = quotacapacity.ConfirmObserved(quotacapacity.ReferencePool(models, "codex", "codex"), "codex", "codex", evidence.Facts, at)
			base := quotacapacity.Input{Provider: "codex", Account: q.AccountKey, Scope: "center_observed_only", EvaluatedAtMS: at, Targets: quotacapacity.ForecastTargets("codex"), PriceVersion: version, Facts: evidence.Facts, Coverage: evidence.Coverage}
			for _, a := range accounts {
				if a.ID == q.AccountKey && a.Plan != nil {
					base.Rule = *a.Plan
				}
			}
			in := quotacapacity.CreditInput(base, credit.Credit, models)
			result, err := quotacapacity.Compute(in)
			if errors.Is(err, quotacapacity.ErrBudget) {
				return utils.ErrRequestBudget
			}
			if err != nil {
				return err
			}
			results = append(results, result)
		}
		return nil
	})
	if err != nil {
		return quota_vo.CapacityResponse{}, err
	}
	return quota_vo.CapacityResponse(quotacapacity.Assemble(at, "center_observed_only", results)), nil
}
