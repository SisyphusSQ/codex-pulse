package reporting_srv

import (
	"context"
	"slices"
	"strconv"
	"strings"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (s *Reporting) acceptAccountTokens(ctx context.Context, p access_dto.Principal, batch reportingv1.Batch, received int64) error {
	rows := map[string]reporting_do.AccountTokenFact{}
	bindingIDs := make([]string, 0, len(batch.AccountUsage))
	for _, usage := range batch.AccountUsage {
		bindingIDs = append(bindingIDs, reportingv1.Key(p.ID, usage.Provider, usage.LocalScope))
	}
	bindings, err := s.repository.BindingsByIDs(ctx, bindingIDs)
	if err != nil {
		return err
	}
	possibleOld := map[string]bool{}
	corrections := map[string]reporting_do.CodexUsageCorrection{}
	periods := map[string]reporting_do.AccountTokenPeriod{}
	for _, u := range batch.AccountUsage {
		// 允许离线旧周期补传以保持原队列幂等，但查询永远只读当前窗口。
		if u.CollectedAtMS > received+5*60*1000 {
			return utils.ErrBadParamInput
		}
		account, err := resolveAccountFromMap(bindings, p, u.Provider, u.LocalScope, &u.AccountID, "confirmed")
		if err != nil {
			return err
		}
		accountKey := *account
		for _, f := range u.Facts {
			if u.Provider == "codex" {
				possibleOld[f.ID] = true
			}
			if f.CodexOwnership != nil || f.CodexInclusiveOrdinal != nil {
				c := codexCorrection(u.Provider, f.SessionID, f.Contribution())
				corrections[f.ID] = c
			}
			row := reporting_do.AccountTokenFact{ID: f.ID, AccountKey: accountKey, Provider: u.Provider, ObservedAtMS: f.ObservedAtMS, TotalTokens: f.TotalTokens}
			if previous, ok := rows[row.ID]; ok && previous != row {
				return utils.ErrConflict
			}
			rows[row.ID] = row
		}
		periodID := reportingv1.Key(p.ID, accountKey, strconv.FormatInt(u.WindowStartAtMS, 10), strconv.FormatInt(u.ResetsAtMS, 10))
		if u.Provider == "codex" && u.ResetsAtMS-u.WindowStartAtMS == 10080*60000 {
			periodID = reportingv1.Key(p.ID, accountKey, strconv.FormatInt(u.ResetsAtMS, 10))
		}
		period := reporting_do.AccountTokenPeriod{ID: periodID, AccountKey: accountKey, Provider: u.Provider, ClientID: p.ID, WindowStartAtMS: u.WindowStartAtMS, ResetsAtMS: u.ResetsAtMS, CollectedAtMS: u.CollectedAtMS}
		if previous, ok := periods[period.ID]; !ok || previous.CollectedAtMS < period.CollectedAtMS {
			periods[period.ID] = period
		}
	}
	periodIDs := make([]string, 0, len(periods))
	for id := range periods {
		periodIDs = append(periodIDs, id)
	}
	slices.Sort(periodIDs)
	for _, id := range periodIDs {
		if err := s.repository.SaveAccountTokenPeriod(ctx, periods[id]); err != nil {
			return err
		}
	}
	ids := make([]string, 0, len(rows))
	for id := range rows {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, strings.Compare)
	changes := make([]reporting_do.CodexUsageCorrection, 0, len(corrections))
	for _, c := range corrections {
		changes = append(changes, c)
	}
	if err := s.repository.ApplyCodexCorrections(ctx, changes); err != nil {
		return err
	}
	facts := make([]reporting_do.AccountTokenFact, len(ids))
	sources := make([]reporting_do.AccountTokenSource, len(ids))
	for i, id := range ids {
		facts[i] = rows[id]
		sources[i] = reporting_do.AccountTokenSource{ID: reportingv1.Key(p.ID, id), FactID: id, ClientID: p.ID}
	}
	previous, err := s.repository.LockAccountTokenFacts(ctx, facts)
	if err != nil {
		return err
	}
	if len(previous) != len(facts) {
		return utils.ErrConflict
	}
	// Read the ledger after locking the account rows so that concurrent first arrivals
	// cannot insert the retired total between publication and the account write.
	known, err := s.repository.LockCodexCorrections(ctx, slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return !possibleOld[id] }))
	if err != nil {
		return err
	}
	var repair []string
	for i, f := range facts {
		old := previous[i]
		if c, ok := known[f.ID]; ok {
			if f.Provider != "codex" || f.ObservedAtMS != c.ObservedAtMS || !c.Accepts(f.TotalTokens) {
				return utils.ErrConflict
			}
			f.TotalTokens = c.Effective()
			if old.TotalTokens != c.Effective() && c.Accepts(old.TotalTokens) {
				repair = append(repair, old.ID)
				old.TotalTokens = c.Effective()
			}
		}
		if old != f {
			return utils.ErrConflict
		}
	}
	if err := s.repository.CorrectAccountTotals(ctx, repair); err != nil {
		return err
	}
	return s.repository.SaveAccountTokenSources(ctx, sources)
}

func codexCorrection(provider, session string, c reportingv1.Contribution) reporting_do.CodexUsageCorrection {
	if prior := c.CodexOwnership; prior != nil {
		v1 := prior.Total()
		v0 := v1
		if prior.Inclusive {
			v0 += prior.Reasoning
		}
		return reporting_do.CodexUsageCorrection{ID: c.ID, SessionKey: reportingv1.Key(provider, session), ObservedAtMS: *c.ObservedAtMS, OldTotal: v0, NewTotal: v1, OwnedBasis: prior.Basis, OwnedTotal: c.TotalTokens}
	}
	return reporting_do.CodexUsageCorrection{ID: c.ID, SessionKey: reportingv1.Key(provider, session), ObservedAtMS: *c.ObservedAtMS, OldTotal: *c.TotalTokens + *c.ReasoningTokens, NewTotal: *c.TotalTokens}
}
