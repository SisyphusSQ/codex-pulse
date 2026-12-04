package reporting_srv

import (
	"context"
	"reflect"
	"slices"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func (s *Reporting) acceptPaidCredits(ctx context.Context, p access_dto.Principal, batch reportingv1.Batch, received int64) error {
	if len(batch.PaidCredits) == 0 {
		return nil
	}
	bindingIDSet := make(map[string]struct{}, len(batch.PaidCredits))
	creditIDs := make([]string, len(batch.PaidCredits))
	for i, c := range batch.PaidCredits {
		bindingIDSet[reportingv1.Key(p.ID, c.Provider, c.LocalScope)] = struct{}{}
		creditIDs[i] = reportingv1.Key(p.ID, "paid-credit", c.ID)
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
	existingMap, err := s.repository.PaidCreditsByIDs(ctx, creditIDs)
	if err != nil {
		return err
	}
	toSave := make([]reporting_do.PaidCredit, 0, len(batch.PaidCredits))
	for i, c := range batch.PaidCredits {
		account, err := resolveAccountFromMap(bindingsMap, p, c.Provider, c.LocalScope, c.AccountID, "confirmed")
		if err != nil {
			return err
		}
		if account == nil {
			return utils.ErrBadParamInput
		}
		v := c.Snapshot
		row := reporting_do.PaidCredit{ID: creditIDs[i], ClientID: p.ID, Provider: c.Provider, AccountKey: *account, LocalScope: c.LocalScope, LimitID: v.LimitID, State: v.State, Balance: v.Balance, HasCredits: v.HasCredits, Unlimited: v.Unlimited, ObservedAtMS: v.ObservedAtMS, ReceivedAtMS: received}
		if previous, ok := existingMap[row.ID]; ok {
			row.ReceivedAtMS = previous.ReceivedAtMS
			if !reflect.DeepEqual(row, previous) {
				return utils.ErrConflict
			}
			continue
		}
		toSave = append(toSave, row)
	}
	return s.repository.SavePaidCredits(ctx, toSave)
}
