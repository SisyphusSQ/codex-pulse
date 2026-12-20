package store

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
	"github.com/SisyphusSQ/codex-pulse/internal/runtimeclock"
)

// QuotaCurrentWindowSnapshot keeps one verified current projection next to the
// immutable observations and evidence that explain it. Callers must not join
// independently committed reader results into an official current response.
type QuotaCurrentWindowSnapshot struct {
	Current                       QuotaCurrent
	Observations                  []QuotaObservation
	Evidence                      []QuotaArbitrationEvidence
	AssociatedHistoryScope        *string
	AssociatedHistoryObservations []QuotaObservation
	AssociatedHistoryEvidence     []QuotaArbitrationEvidence
}

// QuotaCurrentSnapshot is the read-only fact boundary for the M5 quota query.
// Every field is loaded from one explicit SQLite read transaction.
// Window observations, evidence and nested pointers are shared read-only.
// Callers preparing mutable responses must copy the fields they publish.
type QuotaCurrentSnapshot struct {
	// HistoryVersion 只标识同一仓储内已校验的历史。其他 Provider 的临时快照为零。
	HistoryVersion      int64
	NextPaidCreditAtMS  *int64
	PaidCredits         []creditbalance.View
	Binding             CodexAccountBinding
	AccountScope        string
	BindingGeneration   int64
	EvaluatedAtMS       int64
	Windows             []QuotaCurrentWindowSnapshot
	OnlineSourceState   *SourceState
	QuotaRefresh        *SourceRefreshSchedule
	ResetCredits        ResetCreditsSummary
	ResetCreditsRefresh *SourceRefreshSchedule
}

// QuotaCurrentSnapshot verifies all projectable observation/current/evidence
// keys and returns their query facts from one SQLite snapshot. A missing
// projection is recoverable through explicit RebuildQuotaProjection, but this
// query never writes or silently turns missing facts into an empty response.
// Codex callers must not pass an arbitrary HMAC scope; this method reads the
// current binding inside the same snapshot and ignores accountScope except for
// Cursor/Grok adapters that still construct in-memory default snapshots.
func (repository *Repository) QuotaCurrentSnapshot(
	ctx context.Context,
	accountScope string,
	evaluatedAtMS int64,
) (QuotaCurrentSnapshot, error) {
	if repository == nil || repository.database == nil {
		return QuotaCurrentSnapshot{}, ErrInvalidRepository
	}
	if evaluatedAtMS < 0 || evaluatedAtMS > runtimeclock.MaxTimestampMS {
		return QuotaCurrentSnapshot{}, invalidRecord("quota current snapshot input is invalid")
	}
	snapshot := QuotaCurrentSnapshot{EvaluatedAtMS: evaluatedAtMS}
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Transaction(func(transaction *gorm.DB) error {
			binding, err := loadStoredCodexAccountBinding(ctx, transaction)
			if err != nil {
				return err
			}
			snapshot.Binding = binding.CodexAccountBinding
			snapshot.BindingGeneration = binding.BindingGeneration
			if binding.State != CodexAccountBindingConfirmed || binding.AccountScope == nil {
				snapshot.Windows = []QuotaCurrentWindowSnapshot{}
				snapshot.ResetCredits = ResetCreditsSummary{AccountScope: ""}
				return nil
			}
			scope := *binding.AccountScope
			if accountScope != "" && accountScope != QuotaAccountScopeDefault && accountScope != scope {
				return invalidRecord("quota current snapshot input is invalid")
			}
			snapshot.AccountScope = scope
			if err := repository.verifiedQuotaHistory(ctx, transaction, &snapshot); err != nil {
				return err
			}
			for i := range snapshot.Windows {
				window := &snapshot.Windows[i]
				window.Current = dynamicallyDegradeQuotaCurrent(window.Current, evaluatedAtMS)
			}

			quotaInstanceID := QuotaSourceInstanceAppServer(scope)
			resetInstanceID := ResetCreditsSourceInstanceAppServer(scope)
			state, found, err := sourceStateByID(ctx, transaction, quotaInstanceID)
			if err != nil {
				return err
			}
			if found {
				if state.SourceInstanceID != quotaInstanceID ||
					state.SourceType != QuotaSourceTypeAppServerRateLimits || state.ScopeKey != scope {
					return invalidRecord("stored quota source state identity is invalid")
				}
				if err := validateSourceState(state); err != nil {
					return invalidRecord("stored quota source state is invalid")
				}
				snapshot.OnlineSourceState = cloneQuotaQuerySourceState(state)
			}
			samples, next, err := repository.paidHistory.load(transaction, scope, evaluatedAtMS)
			if err != nil {
				return err
			}
			snapshot.PaidCredits = paidCreditViews(samples, evaluatedAtMS, state)
			if len(snapshot.PaidCredits) == 0 {
				snapshot.NextPaidCreditAtMS = next
			}
			quotaRefresh, found, err := sourceRefreshScheduleByID(ctx, transaction, quotaInstanceID)
			if err != nil {
				return err
			}
			if found {
				snapshot.QuotaRefresh = cloneQuotaQueryRefreshSchedule(quotaRefresh)
			}

			resetCredits, err := resetCreditsSummaryFromDatabase(
				ctx, transaction, scope, evaluatedAtMS,
			)
			if err != nil {
				return err
			}
			snapshot.ResetCredits = resetCredits
			resetRefresh, found, err := sourceRefreshScheduleByID(ctx, transaction, resetInstanceID)
			if err != nil {
				return err
			}
			if found {
				snapshot.ResetCreditsRefresh = cloneQuotaQueryRefreshSchedule(resetRefresh)
			}
			return nil
		})
	})
	return snapshot, err
}

// 仅保留最近一个绑定的不可变历史。读取版本与校验历史使用调用方已经打开的
// SQLite 快照。付费、重置、调度和新鲜度不属于这个缓存，每次按请求时刻求值。
type quotaHistoryCache struct {
	mu                  sync.Mutex
	scope               string
	generation, version int64
	windows             []QuotaCurrentWindowSnapshot
}

func (repository *Repository) verifiedQuotaHistory(ctx context.Context, transaction *gorm.DB, snapshot *QuotaCurrentSnapshot) error {
	revision, err := quotaRevision(transaction, "codex", "projection")
	if err != nil {
		return err
	}
	snapshot.HistoryVersion = revision + 1
	scope := snapshot.AccountScope
	cache := &repository.quotaHistory
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if (cache.version == snapshot.HistoryVersion && cache.scope == scope && cache.generation == snapshot.BindingGeneration) || repository.quotaTail.Load().advanceHistory(cache, snapshot) {
		snapshot.Windows = slices.Clone(cache.windows)
		return nil
	}
	associatedHistoryScope, err := quotaAssociatedHistoryScope(ctx, transaction, scope)
	if err != nil {
		return err
	}
	observationKeys, err := quotaQueryProjectionKeys(
		ctx, transaction, &quotaObservationModel{}, scope, "limit_id IS NOT NULL",
	)
	if err != nil {
		return err
	}
	currentKeys, err := quotaQueryProjectionKeys(ctx, transaction, &quotaCurrentModel{}, scope, "")
	if err != nil {
		return err
	}
	evidenceKeys, err := quotaQueryProjectionKeys(
		ctx, transaction, &quotaArbitrationEvidenceModel{}, scope, "",
	)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(observationKeys, currentKeys) || !reflect.DeepEqual(observationKeys, evidenceKeys) {
		return ErrNotFound
	}
	snapshot.Windows = make([]QuotaCurrentWindowSnapshot, 0, len(observationKeys))
	for _, key := range observationKeys {
		windowSnapshot, retired, err := repository.readQuotaWindowSnapshot(ctx, transaction, key)
		if err != nil {
			return err
		}
		if retired {
			continue
		}
		var associatedObservations []QuotaObservation
		var associatedEvidence []QuotaArbitrationEvidence
		if associatedHistoryScope != nil {
			historyKey := key
			historyKey.accountScope = *associatedHistoryScope
			associatedObservations, err = quotaQueryWindowObservations(ctx, transaction, historyKey)
			if err != nil {
				return err
			}
			associatedEvidence, err = quotaQueryWindowEvidence(ctx, transaction, historyKey)
			if err != nil {
				return err
			}
		}

		windowSnapshot.AssociatedHistoryScope = clonePtr(associatedHistoryScope)
		windowSnapshot.AssociatedHistoryObservations = associatedObservations
		windowSnapshot.AssociatedHistoryEvidence = associatedEvidence
		snapshot.Windows = append(snapshot.Windows, windowSnapshot)
	}

	// 旧读事务可能晚于新事务到达，不能挤掉较新的绑定或历史。
	if snapshot.HistoryVersion >= cache.version && snapshot.BindingGeneration >= cache.generation {
		cache.scope, cache.generation, cache.version = scope, snapshot.BindingGeneration, snapshot.HistoryVersion
		cache.windows = slices.Clone(snapshot.Windows)
	}
	return nil
}

func quotaAssociatedHistoryScope(
	ctx context.Context,
	database *gorm.DB,
	accountScope string,
) (*string, error) {
	var model quotaHistoryAssociationModel
	err := database.WithContext(ctx).
		Where("account_scope = ?", accountScope).
		Take(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if model.LegacyAccountScope != QuotaAccountScopeDefault ||
		model.AccountScope != accountScope || model.Revision <= 0 ||
		model.LinkedAtMS < 0 || model.UpdatedAtMS < model.LinkedAtMS {
		return nil, invalidRecord("stored quota history association is invalid")
	}
	return clonePtr(&model.LegacyAccountScope), nil
}

func quotaQueryProjectionKeys(
	ctx context.Context,
	database *gorm.DB,
	model any,
	accountScope string,
	extraWhere string,
) ([]quotaProjectionKey, error) {
	query := database.WithContext(ctx).Model(model).
		Distinct("account_scope", "window_kind", "limit_id").
		Where("account_scope = ?", accountScope)
	if extraWhere != "" {
		query = query.Where(extraWhere)
	}
	var models []quotaProjectionKeyModel
	if err := query.Order("window_kind").Order("limit_id").Find(&models).Error; err != nil {
		return nil, err
	}
	keys := make([]quotaProjectionKey, 0, len(models))
	for _, model := range models {
		key := quotaProjectionKey{
			accountScope: model.AccountScope,
			windowKind:   QuotaWindowKind(model.WindowKind),
			limitID:      model.LimitID,
		}
		if err := validateQuotaProjectionKey(key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}

func (repository *Repository) readQuotaWindowSnapshot(
	ctx context.Context,
	database *gorm.DB,
	key quotaProjectionKey,
) (QuotaCurrentWindowSnapshot, bool, error) {
	var currentModel quotaCurrentModel
	err := database.WithContext(ctx).Take(
		&currentModel,
		"account_scope = ? AND window_kind = ? AND limit_id = ?",
		key.accountScope, string(key.windowKind), key.limitID,
	).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return QuotaCurrentWindowSnapshot{}, false, ErrNotFound
	}
	if err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	current, err := quotaCurrentFromModel(currentModel)
	if err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	if _, found := quotaArbitrationRuleByVersion(current.RuleVersion); !found {
		return QuotaCurrentWindowSnapshot{}, false, invalidRecord("stored quota projection rule is unsupported")
	}
	if err := repository.callQuotaProjectionReadHook("after_current"); err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	if retiredCodexQuotaLimit(key.limitID) {
		return QuotaCurrentWindowSnapshot{}, true, nil
	}

	observations, err := quotaQueryWindowObservations(ctx, database, key)
	if err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	if len(observations) == 0 {
		return QuotaCurrentWindowSnapshot{}, false, invalidRecord("stored quota projection has no raw observation")
	}
	evidence, err := quotaQueryWindowEvidence(ctx, database, key)
	if err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	if err := validateQuotaWindowSnapshotConsistency(current, observations, evidence); err != nil {
		return QuotaCurrentWindowSnapshot{}, false, err
	}
	return QuotaCurrentWindowSnapshot{
		Current:      current,
		Observations: observations,
		Evidence:     evidence,
	}, false, nil
}

func validateQuotaWindowSnapshotConsistency(
	current QuotaCurrent,
	observations []QuotaObservation,
	evidence []QuotaArbitrationEvidence,
) error {
	if len(observations) != len(evidence) {
		return invalidRecord("stored quota projection evidence count differs from observations")
	}
	obsByID := make(map[string]QuotaObservation, len(observations))
	for _, observation := range observations {
		obsByID[observation.ObservationID] = observation
	}
	selectedDispositionMatched := current.ObservationID == nil
	for _, item := range evidence {
		if _, found := obsByID[item.ObservationID]; !found {
			return invalidRecord("stored quota projection evidence references missing observation")
		}
		if item.WindowGeneration == nil || *item.WindowGeneration < 0 {
			return invalidRecord("stored quota projection evidence generation is invalid")
		}
		if current.ObservationID != nil && item.ObservationID == *current.ObservationID {
			if item.Disposition != QuotaEvidenceSelected {
				return invalidRecord("stored quota projection selected observation is not marked selected")
			}
			selectedDispositionMatched = true
		}
	}
	if !selectedDispositionMatched {
		return invalidRecord("stored quota projection selected observation is missing")
	}
	if current.ObservationID != nil {
		selected, found := obsByID[*current.ObservationID]
		if !found ||
			current.EffectiveUsedPercent == nil || *current.EffectiveUsedPercent != selected.UsedPercent ||
			current.WindowMinutes == nil || *current.WindowMinutes != selected.WindowMinutes ||
			current.ResetsAtMS == nil || current.WindowGeneration == nil || *current.ResetsAtMS != *current.WindowGeneration ||
			current.SelectedSource == nil || *current.SelectedSource != selected.Source {
			return invalidRecord("stored quota projection selected observation differs from current")
		}
	}
	return nil
}

func quotaQueryWindowObservations(
	ctx context.Context,
	database *gorm.DB,
	key quotaProjectionKey,
) ([]QuotaObservation, error) {
	// 早期的投影迁移发生在 limit_name 加入前。
	nameColumn := "limit_name"
	if ctx.Value(quotaMigrationEvaluationTimeKey{}) != nil {
		nameColumn = "NULL"
	}
	rows, err := database.WithContext(ctx).Raw(`SELECT observation_id,source,`+nameColumn+`,used_percent,window_minutes,resets_at_ms,
		plan_type,validity,rejection_reason,first_observed_at_ms,last_observed_at_ms,sample_count,
		request_id,session_id,source_file_id,first_source_generation,first_source_offset,source_generation,source_offset
		FROM quota_observations WHERE account_scope=? AND window_kind=? AND limit_id=?
		ORDER BY last_observed_at_ms, observation_id`, key.accountScope, string(key.windowKind), key.limitID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	observations := make([]QuotaObservation, 0)
	m := quotaObservationModel{AccountScope: key.accountScope, WindowKind: string(key.windowKind), LimitID: &key.limitID}
	for rows.Next() {
		if err := rows.Scan(&m.ObservationID, &m.Source, &m.LimitName, &m.UsedPercent, &m.WindowMinutes, &m.ResetsAtMS,
			&m.PlanType, &m.Validity, &m.RejectionReason, &m.FirstObservedAtMS, &m.LastObservedAtMS, &m.SampleCount,
			&m.RequestID, &m.SessionID, &m.SourceFileID, &m.FirstSourceGeneration, &m.FirstSourceOffset, &m.SourceGeneration, &m.SourceOffset); err != nil {
			return nil, err
		}
		observation, err := quotaObservationFromModel(m)
		if err != nil {
			return nil, err
		}
		observations = append(observations, observation)
	}
	return observations, rows.Err()
}

func scanQuotaEvidence(ctx context.Context, database *gorm.DB, key quotaProjectionKey, visit func(quotaArbitrationEvidenceModel) error) error {
	rows, err := database.WithContext(ctx).Raw(`SELECT observation_id, window_generation, disposition, reason, explanation_code
		FROM quota_arbitration_evidence WHERE account_scope=? AND window_kind=? AND limit_id=?
		ORDER BY observation_id`, key.accountScope, string(key.windowKind), key.limitID).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	m := quotaArbitrationEvidenceModel{AccountScope: key.accountScope, WindowKind: string(key.windowKind), LimitID: key.limitID}
	for rows.Next() {
		if err := rows.Scan(&m.ObservationID, &m.WindowGeneration, &m.Disposition, &m.Reason, &m.ExplanationCode); err != nil {
			return err
		}
		if err := visit(m); err != nil {
			return err
		}
	}
	return rows.Err()
}

func quotaQueryWindowEvidence(ctx context.Context, database *gorm.DB, key quotaProjectionKey) ([]QuotaArbitrationEvidence, error) {
	evidence := make([]QuotaArbitrationEvidence, 0)
	err := scanQuotaEvidence(ctx, database, key, func(model quotaArbitrationEvidenceModel) error {
		item, err := quotaEvidenceFromModel(model)
		if err != nil {
			return err
		}
		evidence = append(evidence, item)
		return nil
	})
	return evidence, err
}

func cloneQuotaQuerySourceState(value SourceState) *SourceState {
	cloned := value
	cloned.LastAttemptAtMS = clonePtr(value.LastAttemptAtMS)
	cloned.LastSuccessAtMS = clonePtr(value.LastSuccessAtMS)
	cloned.NextDueAtMS = clonePtr(value.NextDueAtMS)
	cloned.LastErrorClass = clonePtr(value.LastErrorClass)
	cloned.LastFailureCode = clonePtr(value.LastFailureCode)
	return &cloned
}

func cloneQuotaQueryRefreshSchedule(value SourceRefreshSchedule) *SourceRefreshSchedule {
	cloned := value
	cloned.NextDueAtMS = clonePtr(value.NextDueAtMS)
	cloned.LastManualAtMS = clonePtr(value.LastManualAtMS)
	cloned.ActiveClaimID = clonePtr(value.ActiveClaimID)
	cloned.ClaimStartedAtMS = clonePtr(value.ClaimStartedAtMS)
	cloned.ClaimExpiresAtMS = clonePtr(value.ClaimExpiresAtMS)
	if value.ActiveTrigger != nil {
		trigger := *value.ActiveTrigger
		cloned.ActiveTrigger = &trigger
	}
	return &cloned
}
