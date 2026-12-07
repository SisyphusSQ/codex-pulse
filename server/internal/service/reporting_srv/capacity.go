package reporting_srv

import (
	"context"
	"encoding/json/v2"
	"strconv"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (s *Reporting) acceptCapacityEvidence(ctx context.Context, p access_dto.Principal, b reportingv1.Batch, now int64) error {
	ids := []string{}
	for _, e := range b.CapacityEvidence {
		ids = append(ids, reportingv1.Key(p.ID, e.Provider, e.LocalScope))
	}
	bindings, err := s.repository.BindingsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, e := range b.CapacityEvidence {
		if e.CollectedAtMS > now+5*60_000 {
			return utils.ErrBadParamInput
		}
		account, err := resolveAccountFromMap(bindings, p, e.Provider, e.LocalScope, &e.AccountID, "confirmed")
		if err != nil {
			return err
		}
		models, err := json.Marshal(e.Models)
		if err != nil {
			return err
		}
		key := reportingv1.Key(p.ID, *account, e.PoolID, e.Rule, e.SourceEpoch, e.HomeID, strconv.FormatInt(e.FromMS, 10), strconv.FormatInt(e.ThroughMS, 10), strconv.FormatInt(e.FactCount, 10), e.FactsDigest, string(models))
		row := reporting_do.CapacityEvidence{EvidenceKey: key, AccountKey: *account, ClientID: p.ID, Provider: e.Provider, PoolID: e.PoolID, Rule: e.Rule, SourceEpoch: e.SourceEpoch, HomeID: e.HomeID, FromMS: e.FromMS, ThroughMS: e.ThroughMS, CollectedAtMS: e.CollectedAtMS, ReceivedAtMS: now, FactCount: e.FactCount, FactsDigest: e.FactsDigest, ModelsJSON: new(string(models))}
		if err := s.repository.SaveCapacityEvidence(ctx, row); err != nil {
			return err
		}
	}
	return nil
}
