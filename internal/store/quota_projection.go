package store

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const quotaEvidenceWriteBatchSize = 256

type quotaProjectionKey struct {
	accountScope string
	windowKind   QuotaWindowKind
	limitID      string
}

type quotaMigrationEvaluationTimeKey struct{}

func rebuildQuotaProjectionDuringMigration(ctx context.Context, database *gorm.DB) error {
	evaluatedAtMS, found := ctx.Value(quotaMigrationEvaluationTimeKey{}).(int64)
	if !found || evaluatedAtMS < 0 {
		return invalidRecord("quota migration trusted clock is unavailable")
	}
	repository := &Repository{}
	return repository.rebuildQuotaScopeProjectionInTransaction(
		ctx, database, QuotaAccountScopeDefault, evaluatedAtMS, defaultQuotaArbitrationRule(),
	)
}

// RebuildQuotaProjection recomputes every logical quota window from immutable
// observations using the repository's trusted wall clock in one queue-owned
// transaction.
func (repository *Repository) RebuildQuotaProjection(
	ctx context.Context,
	rule QuotaArbitrationRule,
) error {
	if repository == nil || repository.database == nil {
		return ErrInvalidRepository
	}
	evaluatedAtMS, err := repository.quotaEvaluationTimeMS()
	if err != nil {
		return err
	}
	return repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		database := transaction.WithContext(ctx)
		var scopes []string
		if err := database.Model(&quotaObservationModel{}).
			Distinct("account_scope").
			Order("account_scope").
			Pluck("account_scope", &scopes).Error; err != nil {
			return err
		}
		if len(scopes) == 0 {
			return nil
		}
		for _, scope := range scopes {
			if err := repository.rebuildQuotaScopeProjectionInTransaction(
				ctx, database, scope, evaluatedAtMS, rule,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

func (repository *Repository) rebuildQuotaScopeProjectionInTransaction(
	ctx context.Context,
	database *gorm.DB,
	accountScope string,
	evaluatedAtMS int64,
	rule QuotaArbitrationRule,
) error {
	return repository.rebuildQuotaScope(ctx, database, accountScope, evaluatedAtMS, rule, nil)
}

func (repository *Repository) rebuildQuotaScope(ctx context.Context, database *gorm.DB, accountScope string, evaluatedAtMS int64, rule QuotaArbitrationRule, tail *quotaAppendTail) error {
	var models []quotaProjectionKeyModel
	if err := database.WithContext(ctx).Model(&quotaObservationModel{}).
		Distinct("account_scope", "window_kind", "limit_id").
		Where("account_scope = ? AND limit_id IS NOT NULL", accountScope).
		Order("window_kind").Order("limit_id").Find(&models).Error; err != nil {
		return err
	}
	for _, model := range models {
		key := quotaProjectionKey{
			accountScope: model.AccountScope, windowKind: QuotaWindowKind(model.WindowKind), limitID: model.LimitID,
		}
		if err := repository.rebuildQuotaWindowProjectionInTransaction(
			ctx, database, key, evaluatedAtMS, rule, tail,
		); err != nil {
			return err
		}
	}
	return nil
}

func (repository *Repository) rebuildQuotaWindowProjectionInTransaction(
	ctx context.Context,
	database *gorm.DB,
	key quotaProjectionKey,
	evaluatedAtMS int64,
	rule QuotaArbitrationRule,
	tail *quotaAppendTail,
) error {
	if err := validateQuotaProjectionKey(key); err != nil {
		return err
	}
	if err := repository.callQuotaProjectionHook("rebuild"); err != nil {
		return err
	}
	observations, err := quotaQueryWindowObservations(ctx, database, key)
	if err != nil {
		return err
	}
	if len(observations) == 0 {
		return invalidRecord("quota projection window has no observation")
	}
	sourceStates, err := quotaProjectionSources(ctx, database, key.accountScope)
	if err != nil {
		return err
	}
	projection, err := arbitrateQuotaWindow(observations, evaluatedAtMS, rule)
	if err != nil {
		return err
	}
	raw := projection.Current
	applyQuotaSourceStates(&projection.Current, sourceStates)
	if tail != nil {
		tail.capture(observations, projection, sourceStates)
		// Once every observation is in the past, advancing time alone cannot
		// change the winner or evidence. Retain the value before source overrides.
		if retiredCodexQuotaLimit(key.limitID) && observations[len(observations)-1].LastObservedAtMS <= evaluatedAtMS {
			tail.windows[key] = quotaWindowTail{retired: &raw}
		}
	}
	return repository.writeProjection(ctx, database, key, projection, false)
}

func (repository *Repository) writeProjection(ctx context.Context, database *gorm.DB, key quotaProjectionKey, projection quotaWindowProjection, appendOnly bool) error {
	currentModel, err := quotaCurrentModelFromDomain(projection.Current)
	if err != nil {
		return err
	}
	evidenceModels, err := quotaEvidenceModelsFromDomain(projection.Evidence)
	if err != nil {
		return err
	}

	// 仲裁和数据库都按 observation_id 排序。一次合并即可找到新增、变化和过期的证据。
	var changedEvidence []quotaArbitrationEvidenceModel
	var staleObservationIDs []string
	if appendOnly {
		changedEvidence = evidenceModels
	} else {
		next := 0
		err = scanQuotaEvidence(ctx, database, key, func(stored quotaArbitrationEvidenceModel) error {
			for next < len(evidenceModels) && evidenceModels[next].ObservationID < stored.ObservationID {
				changedEvidence = append(changedEvidence, evidenceModels[next])
				next++
			}
			if next == len(evidenceModels) || evidenceModels[next].ObservationID != stored.ObservationID {
				staleObservationIDs = append(staleObservationIDs, stored.ObservationID)
				return nil
			}
			if !equalEvidenceModel(stored, evidenceModels[next]) {
				changedEvidence = append(changedEvidence, evidenceModels[next])
			}
			next++
			return nil
		})
		if err != nil {
			return err
		}
		changedEvidence = append(changedEvidence, evidenceModels[next:]...)
	}
	for start := 0; start < len(staleObservationIDs); start += quotaEvidenceWriteBatchSize {
		end := min(start+quotaEvidenceWriteBatchSize, len(staleObservationIDs))
		if err := database.WithContext(ctx).Where(
			"account_scope = ? AND window_kind = ? AND limit_id = ? AND observation_id IN ?",
			key.accountScope, string(key.windowKind), key.limitID, staleObservationIDs[start:end],
		).Delete(&quotaArbitrationEvidenceModel{}).Error; err != nil {
			return err
		}
	}
	if err := repository.callQuotaProjectionHook("after_delete"); err != nil {
		return err
	}
	if err := database.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "account_scope"}, {Name: "window_kind"}, {Name: "limit_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"observation_id", "effective_used_percent", "window_minutes", "resets_at_ms",
			"window_generation", "selected_source", "freshness_state", "conflict_state",
			"fresh_until_ms", "last_success_at_ms", "last_attempt_at_ms", "rule_version",
			"explanation_code", "evaluated_at_ms",
		}),
	}).Create(&currentModel).Error; err != nil {
		return err
	}
	if len(changedEvidence) > 0 {
		if err := database.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "account_scope"}, {Name: "window_kind"}, {Name: "limit_id"}, {Name: "observation_id"},
			},
			DoUpdates: clause.AssignmentColumns([]string{
				"window_generation", "disposition", "reason", "explanation_code",
			}),
		}).CreateInBatches(&changedEvidence, quotaEvidenceWriteBatchSize).Error; err != nil {
			return err
		}
	}
	if err := repository.callQuotaProjectionHook("after_write"); err != nil {
		return err
	}
	return repository.verifyQuotaProjectionReadback(
		ctx, database, projection, changedEvidence, staleObservationIDs, appendOnly,
	)
}

func (repository *Repository) callQuotaProjectionHook(stage string) error {
	if repository != nil && repository.quotaProjectionHook != nil {
		return repository.quotaProjectionHook(stage)
	}
	return nil
}

func (repository *Repository) callQuotaProjectionReadHook(stage string) error {
	if repository != nil && repository.quotaProjectionReadHook != nil {
		return repository.quotaProjectionReadHook(stage)
	}
	return nil
}

// QuotaCurrent reads one current row and applies only monotonic time-based
// degradation. It never upgrades a persisted suspicious/stale/expired state.
func (repository *Repository) QuotaCurrent(
	ctx context.Context,
	accountScope string,
	windowKind QuotaWindowKind,
	limitID string,
	evaluatedAtMS int64,
) (QuotaCurrent, error) {
	if repository == nil || repository.database == nil {
		return QuotaCurrent{}, ErrInvalidRepository
	}
	key := quotaProjectionKey{accountScope: accountScope, windowKind: windowKind, limitID: limitID}
	if err := validateQuotaProjectionKey(key); err != nil || evaluatedAtMS < 0 {
		if err != nil {
			return QuotaCurrent{}, err
		}
		return QuotaCurrent{}, invalidRecord("quota current evaluation time is invalid")
	}
	var current QuotaCurrent
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		// Store.View binds the read-only pool but does not itself establish a
		// multi-statement SQLite snapshot. Keep current, raw candidates, source
		// state, and evidence in one explicit transaction so a concurrent writer
		// cannot make the verifier compare two valid commits.
		return connection.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
			projection, err := repository.readAndVerifyQuotaProjection(ctx, transaction, key)
			if err != nil {
				return err
			}
			current = dynamicallyDegradeQuotaCurrent(projection.Current, evaluatedAtMS)
			return nil
		})
	})
	return current, err
}

// ListQuotaCurrent verifies and reads every current window from one explicit
// SQLite snapshot. Scheduler policy must not combine independently committed
// per-window reads when calculating the next reset.
func (repository *Repository) ListQuotaCurrent(
	ctx context.Context,
	accountScope string,
	evaluatedAtMS int64,
) ([]QuotaCurrent, error) {
	if repository == nil || repository.database == nil {
		return nil, ErrInvalidRepository
	}
	if !validCodexAccountScope(accountScope) || evaluatedAtMS < 0 {
		return nil, invalidRecord("quota current list input is invalid")
	}
	var currents []QuotaCurrent
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
			var models []quotaCurrentModel
			if err := transaction.Where("account_scope = ?", accountScope).Order("window_kind").Order("limit_id").Find(&models).Error; err != nil {
				return err
			}
			currents = make([]QuotaCurrent, 0, len(models))
			for _, model := range models {
				key := quotaProjectionKey{model.AccountScope, QuotaWindowKind(model.WindowKind), model.LimitID}
				var current QuotaCurrent
				if repository.verifiedQuotaTail(ctx, transaction, key) {
					var err error
					current, err = quotaCurrentFromModel(model)
					if err != nil {
						return err
					}
				} else {
					history := repository.listWindowHistory(transaction, key)
					projection, err := repository.verifyQuotaWindow(ctx, transaction, key, model, history)
					if err != nil {
						return err
					}
					current = projection.Current
				}
				if retiredCodexQuotaLimit(key.limitID) {
					continue
				}
				currents = append(currents, dynamicallyDegradeQuotaCurrent(current, evaluatedAtMS))
			}
			return nil
		})
	})
	return currents, err
}

func (repository *Repository) ListQuotaArbitrationEvidence(
	ctx context.Context,
	accountScope string,
	windowKind QuotaWindowKind,
	limitID string,
) ([]QuotaArbitrationEvidence, error) {
	if repository == nil || repository.database == nil {
		return nil, ErrInvalidRepository
	}
	key := quotaProjectionKey{accountScope: accountScope, windowKind: windowKind, limitID: limitID}
	if err := validateQuotaProjectionKey(key); err != nil {
		return nil, err
	}
	var evidence []QuotaArbitrationEvidence
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
			projection, err := repository.readAndVerifyQuotaProjection(ctx, transaction, key)
			if err != nil {
				return err
			}
			evidence = projection.Evidence
			return nil
		})
	})
	return evidence, err
}

// VerifyQuotaProjection explicitly replays full arbitration from immutable
// observations and compares against persisted quota_current and
// quota_arbitration_evidence rows. Hot read paths use lightweight structural
// checks instead; callers invoke this method for explicit integrity checks.
func (repository *Repository) VerifyQuotaProjection(
	ctx context.Context,
	accountScope string,
	windowKind QuotaWindowKind,
	limitID string,
) error {
	if repository == nil || repository.database == nil {
		return ErrInvalidRepository
	}
	key := quotaProjectionKey{accountScope: accountScope, windowKind: windowKind, limitID: limitID}
	if err := validateQuotaProjectionKey(key); err != nil {
		return err
	}
	return repository.database.ViewSnapshot(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		_, err := repository.readAndVerifyQuotaProjection(ctx, transaction, key)
		return err
	})
}

func validateQuotaProjectionKey(key quotaProjectionKey) error {
	if !validCodexAccountScope(key.accountScope) || !validQuotaWindowKind(key.windowKind) ||
		key.limitID == "" || len(key.limitID) > 512 {
		return invalidRecord("quota projection key is invalid")
	}
	return nil
}

func quotaCurrentModelFromDomain(current QuotaCurrent) (quotaCurrentModel, error) {
	if err := validateQuotaCurrent(current); err != nil {
		return quotaCurrentModel{}, err
	}
	return quotaCurrentModel{
		AccountScope: current.AccountScope, WindowKind: string(current.WindowKind), LimitID: current.LimitID,
		ObservationID:        clonePtr(current.ObservationID),
		EffectiveUsedPercent: clonePtr(current.EffectiveUsedPercent),
		WindowMinutes:        clonePtr(current.WindowMinutes), ResetsAtMS: clonePtr(current.ResetsAtMS),
		WindowGeneration: clonePtr(current.WindowGeneration),
		SelectedSource:   optionalQuotaSourceString(current.SelectedSource),
		FreshnessState:   string(current.FreshnessState), ConflictState: string(current.ConflictState),
		FreshUntilMS: clonePtr(current.FreshUntilMS), LastSuccessAtMS: clonePtr(current.LastSuccessAtMS),
		LastAttemptAtMS: clonePtr(current.LastAttemptAtMS), RuleVersion: current.RuleVersion,
		ExplanationCode: string(current.ExplanationCode), EvaluatedAtMS: current.EvaluatedAtMS,
	}, nil
}

func quotaCurrentFromModel(model quotaCurrentModel) (QuotaCurrent, error) {
	var source *QuotaSource
	if model.SelectedSource != nil {
		parsed := QuotaSource(*model.SelectedSource)
		source = &parsed
	}
	current := QuotaCurrent{
		AccountScope: model.AccountScope, WindowKind: QuotaWindowKind(model.WindowKind), LimitID: model.LimitID,
		ObservationID:        clonePtr(model.ObservationID),
		EffectiveUsedPercent: clonePtr(model.EffectiveUsedPercent),
		WindowMinutes:        clonePtr(model.WindowMinutes), ResetsAtMS: clonePtr(model.ResetsAtMS),
		WindowGeneration: clonePtr(model.WindowGeneration), SelectedSource: source,
		FreshnessState: QuotaCurrentFreshness(model.FreshnessState), ConflictState: QuotaConflictState(model.ConflictState),
		FreshUntilMS: clonePtr(model.FreshUntilMS), LastSuccessAtMS: clonePtr(model.LastSuccessAtMS),
		LastAttemptAtMS: clonePtr(model.LastAttemptAtMS), RuleVersion: model.RuleVersion,
		ExplanationCode: QuotaExplanationCode(model.ExplanationCode), EvaluatedAtMS: model.EvaluatedAtMS,
	}
	if err := validateQuotaCurrent(current); err != nil {
		return QuotaCurrent{}, invalidRecord("stored quota current is invalid")
	}
	return current, nil
}

func validateQuotaCurrent(current QuotaCurrent) error {
	if err := validateQuotaProjectionKey(quotaProjectionKey{
		accountScope: current.AccountScope, windowKind: current.WindowKind, limitID: current.LimitID,
	}); err != nil || current.EvaluatedAtMS < 0 || current.RuleVersion == "" || len(current.RuleVersion) > 128 ||
		!validQuotaCurrentFreshness(current.FreshnessState) || !validQuotaConflictState(current.ConflictState) ||
		!validQuotaExplanation(current.ExplanationCode) {
		return invalidRecord("quota current is invalid")
	}
	if _, found := quotaArbitrationRuleByVersion(current.RuleVersion); !found {
		return invalidRecord("quota current rule version is unsupported")
	}
	selected := current.ObservationID != nil
	if selected != (current.EffectiveUsedPercent != nil) || selected != (current.WindowMinutes != nil) ||
		selected != (current.ResetsAtMS != nil) || selected != (current.WindowGeneration != nil) ||
		selected != (current.SelectedSource != nil) || selected != (current.FreshUntilMS != nil) ||
		selected != (current.LastSuccessAtMS != nil) {
		return invalidRecord("quota current selected fields are incomplete")
	}
	if current.ExplanationCode != quotaCurrentExplanation(current.FreshnessState, current.ConflictState) {
		return invalidRecord("quota current explanation is inconsistent")
	}
	if !selected {
		if current.FreshnessState != QuotaCurrentNeverLoaded || current.ConflictState != QuotaConflictNone ||
			current.ExplanationCode != QuotaExplanationUnavailable {
			return invalidRecord("quota current never-loaded state is inconsistent")
		}
		return nil
	}
	if current.FreshnessState == QuotaCurrentNeverLoaded {
		return invalidRecord("quota current selected value cannot be never-loaded")
	}
	if *current.ObservationID == "" || math.IsNaN(*current.EffectiveUsedPercent) ||
		math.IsInf(*current.EffectiveUsedPercent, 0) || *current.EffectiveUsedPercent < 0 ||
		*current.EffectiveUsedPercent > 100 || *current.WindowMinutes <= 0 ||
		*current.WindowMinutes > maxQuotaWindowMinutes || *current.ResetsAtMS < 0 ||
		*current.WindowGeneration < 0 || *current.WindowGeneration != *current.ResetsAtMS ||
		!validQuotaSource(*current.SelectedSource) ||
		*current.FreshUntilMS > *current.ResetsAtMS || current.LastAttemptAtMS == nil ||
		*current.LastSuccessAtMS > *current.LastAttemptAtMS {
		return invalidRecord("quota current selected value is invalid")
	}
	return nil
}

func equalQuotaReason[T ~string](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func equalEvidenceModel(a, b quotaArbitrationEvidenceModel) bool {
	if !equalQuotaReason(a.Reason, b.Reason) {
		return false
	}
	a.Reason = b.Reason
	return a == b
}

func quotaEvidenceModelsFromDomain(evidence []QuotaArbitrationEvidence) ([]quotaArbitrationEvidenceModel, error) {
	models := make([]quotaArbitrationEvidenceModel, 0, len(evidence))
	for _, item := range evidence {
		if err := validateQuotaEvidence(item); err != nil {
			return nil, err
		}
		models = append(models, quotaArbitrationEvidenceModel{
			AccountScope: item.AccountScope, WindowKind: string(item.WindowKind), LimitID: item.LimitID,
			ObservationID: item.ObservationID, WindowGeneration: *item.WindowGeneration,
			Disposition: string(item.Disposition), Reason: optionalQuotaReasonString(item.Reason),
			ExplanationCode: string(item.ExplanationCode),
		})
	}
	return models, nil
}

func quotaEvidenceFromModel(model quotaArbitrationEvidenceModel) (QuotaArbitrationEvidence, error) {
	generation := model.WindowGeneration
	var reason *QuotaRejectionReason
	if model.Reason != nil {
		parsed := QuotaRejectionReason(*model.Reason)
		reason = &parsed
	}
	evidence := QuotaArbitrationEvidence{
		AccountScope: model.AccountScope, WindowKind: QuotaWindowKind(model.WindowKind), LimitID: model.LimitID,
		ObservationID: model.ObservationID, WindowGeneration: &generation,
		Disposition: QuotaEvidenceDisposition(model.Disposition), Reason: reason,
		ExplanationCode: QuotaExplanationCode(model.ExplanationCode),
	}
	if err := validateQuotaEvidence(evidence); err != nil {
		return QuotaArbitrationEvidence{}, invalidRecord("stored quota arbitration evidence is invalid")
	}
	return evidence, nil
}

func validateQuotaEvidence(evidence QuotaArbitrationEvidence) error {
	if err := validateQuotaProjectionKey(quotaProjectionKey{
		accountScope: evidence.AccountScope, windowKind: evidence.WindowKind, limitID: evidence.LimitID,
	}); err != nil || evidence.ObservationID == "" || evidence.WindowGeneration == nil || *evidence.WindowGeneration < 0 ||
		!validQuotaEvidenceDisposition(evidence.Disposition) || !validQuotaExplanation(evidence.ExplanationCode) {
		return invalidRecord("quota arbitration evidence is invalid")
	}
	switch evidence.Disposition {
	case QuotaEvidenceSuspicious, QuotaEvidenceRejected:
		if evidence.Reason == nil || !validQuotaRejectionReason(*evidence.Reason) {
			return invalidRecord("quota arbitration finding needs an allowlisted reason")
		}
	case QuotaEvidenceSelected, QuotaEvidenceEligible:
		if evidence.Reason != nil && *evidence.Reason != QuotaReasonSourceConflict {
			return invalidRecord("quota arbitration eligible reason is invalid")
		}
	case QuotaEvidenceSuperseded:
		if evidence.Reason != nil {
			return invalidRecord("quota arbitration superseded reason is invalid")
		}
	}
	if evidence.ExplanationCode != quotaEvidenceDomainExplanation(evidence) {
		return invalidRecord("quota arbitration evidence explanation is inconsistent")
	}
	return nil
}

func quotaEvidenceDomainExplanation(evidence QuotaArbitrationEvidence) QuotaExplanationCode {
	if evidence.Reason != nil && *evidence.Reason == QuotaReasonSourceConflict {
		return QuotaExplanationSourceConflict
	}
	switch evidence.Disposition {
	case QuotaEvidenceSelected, QuotaEvidenceEligible, QuotaEvidenceSuperseded:
		return QuotaExplanationTrusted
	case QuotaEvidenceSuspicious:
		return QuotaExplanationSuspicious
	default:
		return QuotaExplanationUnavailable
	}
}

func (repository *Repository) readAndVerifyQuotaProjection(
	ctx context.Context,
	database *gorm.DB,
	key quotaProjectionKey,
) (quotaWindowProjection, error) {
	var currentModel quotaCurrentModel
	err := database.WithContext(ctx).Take(
		&currentModel,
		"account_scope = ? AND window_kind = ? AND limit_id = ?",
		key.accountScope, string(key.windowKind), key.limitID,
	).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return quotaWindowProjection{}, ErrNotFound
	}
	if err != nil {
		return quotaWindowProjection{}, err
	}
	return repository.verifyQuotaWindow(ctx, database, key, currentModel, nil)
}

// 调度器冷启动时，首屏往往已经在同一版本读取了观测和证据。
// 仅共享原始输入，仍以本次事务的 current 和来源状态重算仲裁。
// 显式完整性校验始终直接读取数据库。
func (repository *Repository) listWindowHistory(db *gorm.DB, key quotaProjectionKey) *QuotaCurrentWindowSnapshot {
	revision, err := quotaRevision(db, "codex", "projection")
	if err != nil {
		return nil
	}
	cache := &repository.quotaHistory
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.scope != key.accountScope || cache.version != revision+1 {
		return nil
	}
	for _, w := range cache.windows {
		if w.Current.LimitID == key.limitID && w.Current.WindowKind == key.windowKind {
			return &w
		}
	}
	return nil
}

func (repository *Repository) verifyQuotaWindow(ctx context.Context, database *gorm.DB, key quotaProjectionKey, currentModel quotaCurrentModel, history *QuotaCurrentWindowSnapshot) (quotaWindowProjection, error) {
	current, err := quotaCurrentFromModel(currentModel)
	if err != nil {
		return quotaWindowProjection{}, err
	}
	rule, found := quotaArbitrationRuleByVersion(current.RuleVersion)
	if !found {
		return quotaWindowProjection{}, invalidRecord("stored quota projection rule is unsupported")
	}
	if err := repository.callQuotaProjectionReadHook("after_current"); err != nil {
		return quotaWindowProjection{}, err
	}

	var observations []QuotaObservation
	var evidence []QuotaArbitrationEvidence
	if history != nil {
		observations, evidence = history.Observations, history.Evidence
	} else {
		observations, err = quotaQueryWindowObservations(ctx, database, key)
		if err != nil {
			return quotaWindowProjection{}, err
		}
		evidence, err = quotaQueryWindowEvidence(ctx, database, key)
		if err != nil {
			return quotaWindowProjection{}, err
		}
	}
	if len(observations) == 0 {
		return quotaWindowProjection{}, invalidRecord("stored quota projection has no raw observation")
	}
	sourceStates, err := quotaProjectionSources(ctx, database, key.accountScope)
	if err != nil {
		return quotaWindowProjection{}, err
	}
	want, err := arbitrateQuotaWindowWithSourceStates(observations, current.EvaluatedAtMS, rule, sourceStates)
	if err != nil {
		return quotaWindowProjection{}, err
	}

	stored := quotaWindowProjection{Current: current, Evidence: evidence}
	if !reflect.DeepEqual(current, want.Current) || !slices.EqualFunc(evidence, want.Evidence, func(a, b QuotaArbitrationEvidence) bool {
		// 已校验的证据必有 WindowGeneration，Reason 可空。
		if *a.WindowGeneration != *b.WindowGeneration || !equalQuotaReason(a.Reason, b.Reason) {
			return false
		}
		a.WindowGeneration, a.Reason = b.WindowGeneration, b.Reason
		return a == b
	}) {
		return quotaWindowProjection{}, invalidRecord("stored quota projection differs from recomputed arbitration")
	}
	return stored, nil
}

func quotaArbitrationRuleByVersion(version string) (QuotaArbitrationRule, bool) {
	rule := defaultQuotaArbitrationRule()
	if version != rule.Version {
		return QuotaArbitrationRule{}, false
	}
	return rule, true
}

// verifyQuotaProjectionReadback checks the exact rows written by the current
// transaction without repeating arbitration over the immutable observations.
// An append checks both affected rows and the exact revision delta instead of
// recounting all previously verified evidence.
func (repository *Repository) verifyQuotaProjectionReadback(
	ctx context.Context,
	database *gorm.DB,
	want quotaWindowProjection,
	changedEvidence []quotaArbitrationEvidenceModel,
	staleObservationIDs []string,
	appendOnly bool,
) error {
	key := quotaProjectionKey{
		accountScope: want.Current.AccountScope, windowKind: want.Current.WindowKind, limitID: want.Current.LimitID,
	}
	var currentModel quotaCurrentModel
	if err := database.WithContext(ctx).Take(
		&currentModel,
		"account_scope = ? AND window_kind = ? AND limit_id = ?",
		key.accountScope, string(key.windowKind), key.limitID,
	).Error; err != nil {
		return err
	}
	current, err := quotaCurrentFromModel(currentModel)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, want.Current) {
		return invalidRecord("stored quota projection differs from arbitration write result")
	}
	if !appendOnly {
		var evidenceCount int64
		if err := database.WithContext(ctx).Model(&quotaArbitrationEvidenceModel{}).Where(
			"account_scope = ? AND window_kind = ? AND limit_id = ?",
			key.accountScope, string(key.windowKind), key.limitID,
		).Count(&evidenceCount).Error; err != nil {
			return err
		}
		if evidenceCount != int64(len(want.Evidence)) {
			return invalidRecord("stored quota projection differs from arbitration write result")
		}
	}
	for start := 0; start < len(changedEvidence); start += quotaEvidenceWriteBatchSize {
		end := min(start+quotaEvidenceWriteBatchSize, len(changedEvidence))
		chunk := changedEvidence[start:end]
		observationIDs := make([]string, len(chunk))
		expected := make(map[string]quotaArbitrationEvidenceModel, len(chunk))
		for index, model := range chunk {
			observationIDs[index] = model.ObservationID
			expected[model.ObservationID] = model
		}
		var stored []quotaArbitrationEvidenceModel
		if err := database.WithContext(ctx).Where(
			"account_scope = ? AND window_kind = ? AND limit_id = ? AND observation_id IN ?",
			key.accountScope, string(key.windowKind), key.limitID, observationIDs,
		).Find(&stored).Error; err != nil {
			return err
		}
		if len(stored) != len(chunk) {
			return invalidRecord("stored quota projection differs from arbitration write result")
		}
		for _, model := range stored {
			if expectedModel, found := expected[model.ObservationID]; !found ||
				!equalEvidenceModel(model, expectedModel) {
				return invalidRecord("stored quota projection differs from arbitration write result")
			}
		}
	}
	for start := 0; start < len(staleObservationIDs); start += quotaEvidenceWriteBatchSize {
		end := min(start+quotaEvidenceWriteBatchSize, len(staleObservationIDs))
		var staleCount int64
		if err := database.WithContext(ctx).Model(&quotaArbitrationEvidenceModel{}).Where(
			"account_scope = ? AND window_kind = ? AND limit_id = ? AND observation_id IN ?",
			key.accountScope, string(key.windowKind), key.limitID, staleObservationIDs[start:end],
		).Count(&staleCount).Error; err != nil {
			return err
		}
		if staleCount != 0 {
			return invalidRecord("stored quota projection differs from arbitration write result")
		}
	}
	return nil
}

func dynamicallyDegradeQuotaCurrent(current QuotaCurrent, evaluatedAtMS int64) QuotaCurrent {
	current.EvaluatedAtMS = evaluatedAtMS
	if current.ObservationID == nil {
		return current
	}
	if current.ResetsAtMS != nil && evaluatedAtMS >= *current.ResetsAtMS {
		current.FreshnessState = QuotaCurrentExpiredUnknown
	} else if current.FreshnessState == QuotaCurrentFresh && current.FreshUntilMS != nil && evaluatedAtMS > *current.FreshUntilMS {
		current.FreshnessState = QuotaCurrentStale
	}
	current.ExplanationCode = quotaCurrentExplanation(current.FreshnessState, current.ConflictState)
	return current
}

func validQuotaCurrentFreshness(value QuotaCurrentFreshness) bool {
	switch value {
	case QuotaCurrentNeverLoaded, QuotaCurrentFresh, QuotaCurrentStale, QuotaCurrentExpiredUnknown, QuotaCurrentSuspicious:
		return true
	default:
		return false
	}
}

func validQuotaConflictState(value QuotaConflictState) bool {
	return value == QuotaConflictNone || value == QuotaConflictPresent
}

func validQuotaExplanation(value QuotaExplanationCode) bool {
	switch value {
	case QuotaExplanationTrusted, QuotaExplanationStale, QuotaExplanationExpired,
		QuotaExplanationSuspicious, QuotaExplanationSourceConflict, QuotaExplanationUnavailable:
		return true
	default:
		return false
	}
}

func validQuotaEvidenceDisposition(value QuotaEvidenceDisposition) bool {
	switch value {
	case QuotaEvidenceSelected, QuotaEvidenceEligible, QuotaEvidenceSuperseded,
		QuotaEvidenceSuspicious, QuotaEvidenceRejected:
		return true
	default:
		return false
	}
}

func optionalQuotaSourceString(source *QuotaSource) *string {
	if source == nil {
		return nil
	}
	value := string(*source)
	return &value
}

func quotaProjectionSources(ctx context.Context, database *gorm.DB, scope string) (map[QuotaSource]SourceState, error) {
	sourceStates := make(map[QuotaSource]SourceState)
	if state, found, err := sourceStateByID(ctx, database, QuotaSourceInstanceWhamDefault); err != nil {
		return nil, err
	} else if found {
		sourceStates[QuotaSourceWham] = state
	}
	if validDerivedCodexAccountScope(scope) {
		if state, found, err := sourceStateByID(ctx, database, QuotaSourceInstanceAppServer(scope)); err != nil {
			return nil, err
		} else if found {
			sourceStates[QuotaSourceAppServer] = state
		}
	}
	return sourceStates, nil
}
