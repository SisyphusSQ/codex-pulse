package reporting_srv

import (
	"context"
	"encoding/json/v2"
	"slices"
	"strings"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func nonEmptyPtr(v *string) bool {
	return v != nil && strings.TrimSpace(*v) != ""
}

func (s *Reporting) acceptAccountFacts(ctx context.Context, p access_dto.Principal, batch reportingv1.Batch, received int64) error {
	// 一次取得本批所有账号 owner，按全局键排序；不能先锁账号A再因
	// binding取得B，让另一设备以B、A的顺序形成交叉等待。
	owners := make(map[string]reporting_do.Account, len(batch.Accounts)+len(batch.Bindings))
	for _, a := range batch.Accounts {
		key := reportingv1.Key(a.Provider, a.ID)
		owners[key] = reporting_do.Account{ID: key, Provider: a.Provider, AccountID: a.ID, Email: a.Email, Plan: a.Plan, CollectedAtMS: a.CollectedAtMS}
	}
	for _, b := range batch.Bindings {
		key := reportingv1.Key(b.Provider, b.AccountID)
		if _, ok := owners[key]; !ok {
			owners[key] = reporting_do.Account{ID: key, Provider: b.Provider, AccountID: b.AccountID, CollectedAtMS: b.ConfirmedAtMS}
		}
	}
	if len(owners) > 0 {
		keys := make([]string, 0, len(owners))
		for key := range owners {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		ownerRows := make([]reporting_do.Account, 0, len(keys))
		for _, key := range keys {
			ownerRows = append(ownerRows, owners[key])
		}
		if err := s.repository.EnsureAccounts(ctx, ownerRows); err != nil {
			return err
		}
		currentAccounts, err := s.repository.LockAccounts(ctx, keys)
		if err != nil {
			return err
		}
		accountsToSave := make([]reporting_do.Account, 0, len(batch.Accounts))
		for _, a := range batch.Accounts {
			key := reportingv1.Key(a.Provider, a.ID)
			row := owners[key]
			cur := currentAccounts[key]
			if row.CollectedAtMS >= cur.CollectedAtMS {
				// 多机合并保护：某机发 nil/空串不得洗掉其他机器已采集的非空 Email/Plan。
				if !nonEmptyPtr(row.Email) && nonEmptyPtr(cur.Email) {
					row.Email = cur.Email
				}
				if !nonEmptyPtr(row.Plan) && nonEmptyPtr(cur.Plan) {
					row.Plan = cur.Plan
				}
				currentAccounts[key] = row
				accountsToSave = append(accountsToSave, row)
			} else if (!nonEmptyPtr(cur.Email) && nonEmptyPtr(row.Email)) || (!nonEmptyPtr(cur.Plan) && nonEmptyPtr(row.Plan)) {
				merged := cur
				if !nonEmptyPtr(merged.Email) && nonEmptyPtr(row.Email) {
					merged.Email = row.Email
				}
				if !nonEmptyPtr(merged.Plan) && nonEmptyPtr(row.Plan) {
					merged.Plan = row.Plan
				}
				currentAccounts[key] = merged
				accountsToSave = append(accountsToSave, merged)
			}
		}
		if err := s.repository.SaveAccounts(ctx, accountsToSave); err != nil {
			return err
		}
	}

	// 批量预查本批 bindings、quotas 与 credits 需要用到的所有 binding ID。
	bindingIDSet := make(map[string]struct{}, len(batch.Bindings)+len(batch.Quotas)+len(batch.Credits))
	for _, b := range batch.Bindings {
		bindingIDSet[reportingv1.Key(p.ID, b.Provider, b.LocalScope)] = struct{}{}
	}
	for _, q := range batch.Quotas {
		if q.HistoryOrigin == "legacy_unassigned" {
			continue
		}
		proofScope := q.LocalScope
		if q.AssociationScope != nil {
			proofScope = *q.AssociationScope
		}
		bindingIDSet[reportingv1.Key(p.ID, q.Provider, proofScope)] = struct{}{}
	}
	for _, c := range batch.Credits {
		bindingIDSet[reportingv1.Key(p.ID, c.Provider, c.LocalScope)] = struct{}{}
	}
	bindingIDs := make([]string, 0, len(bindingIDSet))
	for id := range bindingIDSet {
		bindingIDs = append(bindingIDs, id)
	}
	slices.Sort(bindingIDs)
	bindingsMap, err := s.repository.BindingsByIDs(ctx, bindingIDs)
	if err != nil {
		return err
	}

	bindingsToSave := make([]reporting_do.AccountBinding, 0, len(batch.Bindings))
	for _, binding := range batch.Bindings {
		if binding.LocalScope == "default" {
			return utils.ErrBadParamInput
		}
		accountKey := reportingv1.Key(binding.Provider, binding.AccountID)
		id := reportingv1.Key(p.ID, binding.Provider, binding.LocalScope)
		current := bindingsMap[id]
		if current.ID != "" && current.AccountKey != accountKey {
			return utils.ErrConflict
		}
		if current.ID == "" || binding.ConfirmedAtMS > current.ConfirmedAtMS {
			next := reporting_do.AccountBinding{ID: id, ClientID: p.ID, Provider: binding.Provider, LocalScope: binding.LocalScope, AccountKey: accountKey, ConfirmedAtMS: binding.ConfirmedAtMS}
			bindingsMap[id] = next
			bindingsToSave = append(bindingsToSave, next)
		}
	}
	if err := s.repository.SaveBindings(ctx, bindingsToSave); err != nil {
		return err
	}

	if len(batch.Quotas) > 0 {
		obsIDs := make([]string, len(batch.Quotas))
		for i, q := range batch.Quotas {
			obsIDs[i] = reportingv1.Key(p.ID, q.Provider, q.ID)
		}
		retiredMap, err := s.repository.RetiredObservationsByIDs(ctx, obsIDs)
		if err != nil {
			return err
		}
		obsMap, err := s.repository.ObservationsByIDs(ctx, obsIDs)
		if err != nil {
			return err
		}
		obsToSave := make([]reporting_do.QuotaObservation, 0, len(batch.Quotas))
		for i, q := range batch.Quotas {
			proofScope := q.LocalScope
			if q.AssociationScope != nil {
				proofScope = *q.AssociationScope
			}
			accountKey, err := resolveAccountFromMap(bindingsMap, p, q.Provider, proofScope, q.AccountID, q.HistoryOrigin)
			if err != nil {
				return err
			}
			id := obsIDs[i]
			row := reporting_do.QuotaObservation{AssociationScope: q.AssociationScope, WindowStartAtMS: q.WindowStartAtMS, ID: id, ClientID: p.ID, Provider: q.Provider, AccountKey: accountKey, LocalScope: q.LocalScope, ObservationID: q.ID, LimitID: q.LimitID, WindowKind: q.WindowKind, WindowMinutes: q.WindowMinutes, ResetsAtMS: q.ResetsAtMS, ObservedAtMS: q.ObservedAtMS, UsedPercent: normalizedPercent(q.UsedPercent), Validity: q.Validity, Source: q.Source, HistoryOrigin: q.HistoryOrigin, ReceivedAtMS: received}
			if accountKey != nil && row.HistoryOrigin == "pending_association" {
				row.HistoryOrigin = "confirmed"
			}
			if retired, ok := retiredMap[id]; ok {
				digest, err := reporting_do.ObservationDigest(row)
				if err != nil {
					return err
				}
				if digest != retired.Digest {
					return utils.ErrConflict
				}
				continue
			}
			if previous, ok := obsMap[id]; ok {
				before, after := previous, row
				before.AccountKey = nil
				after.AccountKey = nil
				before.AssociationScope = nil
				after.AssociationScope = nil
				before.HistoryOrigin = ""
				after.HistoryOrigin = ""
				before.ReceivedAtMS = 0
				after.ReceivedAtMS = 0
				_, first, err := jsonDigest(before)
				if err != nil {
					return err
				}
				_, second, err := jsonDigest(after)
				if err != nil {
					return err
				}
				if first != second {
					return utils.ErrConflict
				}
				row.ReceivedAtMS = previous.ReceivedAtMS
			}
			obsToSave = append(obsToSave, row)
		}
		if err := s.repository.SaveObservations(ctx, obsToSave); err != nil {
			return err
		}
	}

	if len(batch.Credits) > 0 {
		creditIDs := make([]string, len(batch.Credits))
		for i, c := range batch.Credits {
			creditIDs[i] = reportingv1.Key(p.ID, c.Provider, c.ID)
		}
		creditsMap, err := s.repository.CreditsByIDs(ctx, creditIDs)
		if err != nil {
			return err
		}
		creditsToSave := make([]reporting_do.ResetCredits, 0, len(batch.Credits))
		for i, c := range batch.Credits {
			accountKey, err := resolveAccountFromMap(bindingsMap, p, c.Provider, c.LocalScope, c.AccountID, "confirmed")
			if err != nil {
				return err
			}
			id := creditIDs[i]
			schedule, err := json.Marshal(c.ExpirySchedule)
			if err != nil {
				return err
			}
			row := reporting_do.ResetCredits{DetailsStatus: c.DetailsStatus, ExpirySchedule: string(schedule), NextExpiresAtMS: c.NextExpiresAtMS, ID: id, ClientID: p.ID, Provider: c.Provider, AccountKey: accountKey, LocalScope: c.LocalScope, ObservedAtMS: c.ObservedAtMS, Inventory: c.Inventory, Status: c.Status, NextResetAtMS: c.NextResetAtMS}
			if previous, ok := creditsMap[id]; ok {
				a, b := previous, row
				a.AccountKey = nil
				b.AccountKey = nil
				if !jsonEqual(a, b) {
					return utils.ErrConflict
				}
			}
			creditsToSave = append(creditsToSave, row)
		}
		if err := s.repository.SaveCreditsBatch(ctx, creditsToSave); err != nil {
			return err
		}
	}
	return nil
}

func resolveAccountFromMap(bindings map[string]reporting_do.AccountBinding, p access_dto.Principal, provider, scope string, rawID *string, origin string) (*string, error) {
	if origin == "legacy_unassigned" {
		if rawID != nil {
			return nil, utils.ErrBadParamInput
		}
		return nil, nil
	}
	binding := bindings[reportingv1.Key(p.ID, provider, scope)]
	if binding.ID == "" {
		if rawID != nil || origin == "linked_history" {
			return nil, utils.ErrBadParamInput
		}
		return nil, nil
	}
	if rawID != nil && reportingv1.Key(provider, *rawID) != binding.AccountKey {
		return nil, utils.ErrConflict
	}
	return &binding.AccountKey, nil
}

func jsonEqual(a, b any) bool {
	first, err := json.Marshal(a)
	if err != nil {
		return false
	}
	second, err := json.Marshal(b)
	return err == nil && string(first) == string(second)
}
