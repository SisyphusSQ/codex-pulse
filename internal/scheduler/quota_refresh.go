package scheduler

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/google/uuid"

	quotaonline "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/diagnostics"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

const (
	defaultRefreshClaimLease        = 2 * time.Minute
	defaultRefreshCompletionTimeout = 5 * time.Second
	defaultRefreshDueLimit          = 10
	defaultMaxWakeInterval          = 60 * time.Second
)

var ErrInvalidQuotaRefreshCoordinator = errors.New("invalid quota refresh coordinator")

type RefreshPreferencesReader interface {
	LoadPreferences(context.Context) (preferences.Snapshot, error)
}

type SourceRefreshFetcher interface {
	Fetch(context.Context, quotaonline.BoundRefreshRequest) error
}

type SourceRefreshFunc func(context.Context, quotaonline.BoundRefreshRequest) error

func (function SourceRefreshFunc) Fetch(ctx context.Context, request quotaonline.BoundRefreshRequest) error {
	if function == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	return function(ctx, request)
}

type QuotaFetchService interface {
	FetchBound(context.Context, quotaonline.BoundRefreshRequest) (quotaonline.Result, error)
}

type ResetCreditsFetchService interface {
	FetchBound(context.Context, quotaonline.BoundRefreshRequest) (quotaonline.ResetCreditsResult, error)
}

// AdaptQuotaFetchService and AdaptResetCreditsFetchService bridge the typed
// clients/services into the scheduler without exposing HTTP result payloads to
// scheduling policy. Each service records its own attempt before returning.
func AdaptQuotaFetchService(service QuotaFetchService) SourceRefreshFetcher {
	if service == nil {
		return nil
	}
	return SourceRefreshFunc(func(ctx context.Context, request quotaonline.BoundRefreshRequest) error {
		_, err := service.FetchBound(ctx, request)
		return err
	})
}

func AdaptResetCreditsFetchService(service ResetCreditsFetchService) SourceRefreshFetcher {
	if service == nil {
		return nil
	}
	return SourceRefreshFunc(func(ctx context.Context, request quotaonline.BoundRefreshRequest) error {
		_, err := service.FetchBound(ctx, request)
		return err
	})
}

type RefreshRequestIDFactory func(quotaonline.RefreshSource) (string, error)

type QuotaRefreshCoordinatorConfig struct {
	Repository          *store.Repository
	Preferences         RefreshPreferencesReader
	QuotaFetcher        SourceRefreshFetcher
	ResetCreditsFetcher SourceRefreshFetcher
	Policy              *quotaonline.RefreshPolicy
	Clock               func() time.Time
	NewRequestID        RefreshRequestIDFactory
	ClaimLease          time.Duration
	CompletionTimeout   time.Duration
	DueLimit            int
	RefreshCommitted    func(context.Context, quotaonline.RefreshSource)
}

type QuotaRefreshCoordinator struct {
	repository          *store.Repository
	preferences         RefreshPreferencesReader
	quotaFetcher        SourceRefreshFetcher
	resetCreditsFetcher SourceRefreshFetcher
	policy              quotaonline.RefreshPolicy
	clock               func() time.Time
	newRequestID        RefreshRequestIDFactory
	claimLeaseMS        int64
	completionTimeout   time.Duration
	dueLimit            int
	refreshCommitted    func(context.Context, quotaonline.RefreshSource)

	cycleMu      sync.Mutex
	planRevision uint64
	wakeCh       chan struct{}
}

type quotaRefreshCycleErrors struct {
	fatal       error
	recoverable error
}

func (cycleErrors *quotaRefreshCycleErrors) Error() string {
	return errors.Join(cycleErrors.fatal, cycleErrors.recoverable).Error()
}

func (cycleErrors *quotaRefreshCycleErrors) Unwrap() []error {
	result := make([]error, 0, 2)
	if cycleErrors.fatal != nil {
		result = append(result, cycleErrors.fatal)
	}
	if cycleErrors.recoverable != nil {
		result = append(result, cycleErrors.recoverable)
	}
	return result
}

func (cycleErrors *quotaRefreshCycleErrors) add(err error, fatal bool) {
	if err == nil {
		return
	}
	if fatal {
		cycleErrors.fatal = errors.Join(cycleErrors.fatal, err)
		return
	}
	cycleErrors.recoverable = errors.Join(cycleErrors.recoverable, err)
}

func (cycleErrors *quotaRefreshCycleErrors) result() error {
	if cycleErrors.fatal == nil && cycleErrors.recoverable == nil {
		return nil
	}
	return cycleErrors
}

type refreshSourceDescriptor struct {
	source            quotaonline.RefreshSource
	sourceInstanceID  string
	sourceType        string
	scopeKey          string
	bindingGeneration int64
	enabled           bool
	intervalSeconds   int64
	fetcher           SourceRefreshFetcher
}

func NewQuotaRefreshCoordinator(config QuotaRefreshCoordinatorConfig) (*QuotaRefreshCoordinator, error) {
	if config.Repository == nil || config.Preferences == nil || config.QuotaFetcher == nil ||
		config.ResetCreditsFetcher == nil {
		return nil, ErrInvalidQuotaRefreshCoordinator
	}
	if config.Clock == nil {
		config.Clock = time.Now
	}
	if config.NewRequestID == nil {
		config.NewRequestID = randomRefreshRequestID
	}
	if config.ClaimLease == 0 {
		config.ClaimLease = defaultRefreshClaimLease
	}
	if config.CompletionTimeout == 0 {
		config.CompletionTimeout = defaultRefreshCompletionTimeout
	}
	if config.DueLimit == 0 {
		config.DueLimit = defaultRefreshDueLimit
	}
	if config.ClaimLease <= 0 || config.ClaimLease > 24*time.Hour ||
		config.CompletionTimeout <= 0 || config.CompletionTimeout > time.Minute ||
		config.DueLimit < 1 || config.DueLimit > 100 {
		return nil, ErrInvalidQuotaRefreshCoordinator
	}
	policy := config.Policy
	if policy == nil {
		created, err := quotaonline.NewRefreshPolicy(rand.Float64)
		if err != nil {
			return nil, ErrInvalidQuotaRefreshCoordinator
		}
		policy = &created
	}
	return &QuotaRefreshCoordinator{
		repository: config.Repository, preferences: config.Preferences,
		quotaFetcher: config.QuotaFetcher, resetCreditsFetcher: config.ResetCreditsFetcher,
		policy: *policy, clock: config.Clock, newRequestID: config.NewRequestID,
		claimLeaseMS: config.ClaimLease.Milliseconds(), completionTimeout: config.CompletionTimeout,
		dueLimit: config.DueLimit, refreshCommitted: config.RefreshCommitted,
		wakeCh: make(chan struct{}, 1),
	}, nil
}

// WakeChannel 返回调度状态变更时的非阻塞唤醒信号通道。
func (coordinator *QuotaRefreshCoordinator) WakeChannel() <-chan struct{} {
	if coordinator == nil {
		return nil
	}
	return coordinator.wakeCh
}

func (coordinator *QuotaRefreshCoordinator) signalWake() {
	if coordinator == nil || coordinator.wakeCh == nil {
		return
	}
	select {
	case coordinator.wakeCh <- struct{}{}:
	default:
	}
}

// NextWakeDelay 基于 SQLite 中的 min(nextDueAtMS, activeClaimExpiresAtMS) 计算下一次精确唤醒间隔，
// 消除固定 1Hz 空转轮询。
func (coordinator *QuotaRefreshCoordinator) NextWakeDelay(ctx context.Context, maxDelay time.Duration) (time.Duration, error) {
	if coordinator == nil || coordinator.repository == nil {
		return maxDelay, ErrInvalidQuotaRefreshCoordinator
	}
	if maxDelay <= 0 {
		maxDelay = defaultMaxWakeInterval
	}
	schedules, err := coordinator.repository.ListSourceRefreshSchedules(ctx)
	if err != nil {
		return maxDelay, err
	}
	nowMS := coordinator.clock().UnixMilli()
	var earliestMS int64
	hasTarget := false
	for _, schedule := range schedules {
		var candidate int64
		switch {
		case schedule.ActiveClaimID != nil && schedule.ClaimExpiresAtMS != nil:
			candidate = *schedule.ClaimExpiresAtMS
		case schedule.ActiveClaimID == nil && schedule.NextDueAtMS != nil:
			candidate = *schedule.NextDueAtMS
		default:
			continue
		}
		if !hasTarget || candidate < earliestMS {
			earliestMS = candidate
			hasTarget = true
		}
	}
	if !hasTarget {
		return maxDelay, nil
	}
	diffMS := earliestMS - nowMS
	if diffMS <= 0 {
		return 0, nil
	}
	delay := time.Duration(diffMS) * time.Millisecond
	if delay > maxDelay {
		return maxDelay, nil
	}
	return delay, nil
}

// Initialize recovers expired durable claims, revalidates both source plans
// against the current wall clock and preferences, then performs one immediate
// due cycle before timer scheduling starts.
func (coordinator *QuotaRefreshCoordinator) Initialize(ctx context.Context) error {
	if coordinator == nil || ctx == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	coordinator.cycleMu.Lock()
	nowMS := coordinator.clock().UnixMilli()
	snapshot, err := coordinator.preferences.LoadPreferences(ctx)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	cycleErrors := &quotaRefreshCycleErrors{}
	descriptors, err := coordinator.descriptors(ctx, snapshot)
	if err != nil {
		coordinator.cycleMu.Unlock()
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		return cycleErrors.result()
	}
	byInstance := indexDescriptorsByInstance(descriptors)
	recoveredIDs, err := coordinator.recoverExpiredClaimsLocked(ctx, snapshot, byInstance, nowMS)
	if err != nil {
		coordinator.cycleMu.Unlock()
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		return cycleErrors.result()
	}
	for _, descriptor := range descriptors {
		trigger := store.RefreshTriggerStartup
		if _, found := recoveredIDs[descriptor.sourceInstanceID]; found {
			trigger = store.RefreshTriggerRecovery
		}
		if _, err := coordinator.replanSource(ctx, descriptor, trigger, nowMS); err != nil {
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		}
	}
	if cycleErrors.result() != nil {
		coordinator.cycleMu.Unlock()
		return cycleErrors.result()
	}
	coordinator.planRevision++
	planRev := coordinator.planRevision
	due, prepErr := coordinator.prepareDueListLocked(ctx, snapshot, descriptors, nowMS)
	coordinator.cycleMu.Unlock()
	defer coordinator.signalWake()
	return coordinator.executeDueList(ctx, snapshot, descriptors, due, planRev, nowMS, prepErr)
}

func (coordinator *QuotaRefreshCoordinator) RunDueCycle(ctx context.Context) error {
	if coordinator == nil || ctx == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	coordinator.cycleMu.Lock()
	snapshot, err := coordinator.preferences.LoadPreferences(ctx)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	nowMS := coordinator.clock().UnixMilli()
	descriptors, err := coordinator.descriptors(ctx, snapshot)
	if err != nil {
		coordinator.cycleMu.Unlock()
		cycleErrors := &quotaRefreshCycleErrors{}
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		return cycleErrors.result()
	}
	planRev := coordinator.planRevision
	due, prepErr := coordinator.prepareDueListLocked(ctx, snapshot, descriptors, nowMS)
	coordinator.cycleMu.Unlock()
	return coordinator.executeDueList(ctx, snapshot, descriptors, due, planRev, nowMS, prepErr)
}

// ReconcilePreferences is the settings-commit hook. It persists disabled
// sources immediately and starts newly enabled, never-loaded sources without
// waiting for their previous due time.
func (coordinator *QuotaRefreshCoordinator) ReconcilePreferences(ctx context.Context) error {
	if coordinator == nil || ctx == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	coordinator.cycleMu.Lock()
	snapshot, err := coordinator.preferences.LoadPreferences(ctx)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	nowMS := coordinator.clock().UnixMilli()
	descriptors, err := coordinator.descriptors(ctx, snapshot)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	for _, descriptor := range descriptors {
		if _, err := coordinator.replanSource(ctx, descriptor, store.RefreshTriggerStartup, nowMS); err != nil {
			coordinator.cycleMu.Unlock()
			return err
		}
	}
	coordinator.planRevision++
	planRev := coordinator.planRevision
	due, prepErr := coordinator.prepareDueListLocked(ctx, snapshot, descriptors, nowMS)
	coordinator.cycleMu.Unlock()
	defer coordinator.signalWake()
	return coordinator.executeDueList(ctx, snapshot, descriptors, due, planRev, nowMS, prepErr)
}

// RearmAfterHomeChange clears durable automatic-refresh pauses that belong to
// the previous confirmed Home, then immediately probes every enabled online
// source with the credentials from the new Home.
func (coordinator *QuotaRefreshCoordinator) RearmAfterHomeChange(ctx context.Context) error {
	if coordinator == nil || ctx == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	coordinator.cycleMu.Lock()
	snapshot, err := coordinator.preferences.LoadPreferences(ctx)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	nowMS := coordinator.clock().UnixMilli()
	if err := coordinator.repository.ClearSourceRefreshGlobalFence(ctx); err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	descriptors, err := coordinator.descriptors(ctx, snapshot)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return err
	}
	for _, descriptor := range descriptors {
		schedule, err := coordinator.loadSchedule(ctx, descriptor.sourceInstanceID)
		if err != nil {
			coordinator.cycleMu.Unlock()
			return err
		}
		if schedule != nil && schedule.ActiveClaimID != nil {
			continue
		}
		decision := quotaonline.RefreshDecision{Reason: store.RefreshReasonDisabled}
		if descriptor.enabled {
			dueAtMS := nowMS
			decision = quotaonline.RefreshDecision{
				NextDueAtMS: &dueAtMS,
				Reason:      store.RefreshReasonRecovery,
				ShouldFetch: true,
			}
		}
		if _, err := coordinator.persistDecision(ctx, descriptor, schedule, decision, nowMS); err != nil {
			coordinator.cycleMu.Unlock()
			return err
		}
	}
	coordinator.planRevision++
	planRev := coordinator.planRevision
	due, prepErr := coordinator.prepareDueListLocked(ctx, snapshot, descriptors, nowMS)
	coordinator.cycleMu.Unlock()
	defer coordinator.signalWake()
	return coordinator.executeDueList(ctx, snapshot, descriptors, due, planRev, nowMS, prepErr)
}

func (coordinator *QuotaRefreshCoordinator) RequestRefresh(
	ctx context.Context,
	source quotaonline.RefreshSource,
	trigger store.SourceRefreshTrigger,
) (store.SourceRefreshSchedule, error) {
	schedule, _, err := coordinator.RequestRefreshResult(ctx, source, trigger)
	return schedule, err
}

func (coordinator *QuotaRefreshCoordinator) RequestRefreshResult(
	ctx context.Context,
	source quotaonline.RefreshSource,
	trigger store.SourceRefreshTrigger,
) (store.SourceRefreshSchedule, bool, error) {
	if coordinator == nil || ctx == nil ||
		(trigger != store.RefreshTriggerManual && trigger != store.RefreshTriggerForeground &&
			trigger != store.RefreshTriggerWake && trigger != store.RefreshTriggerStartup &&
			trigger != store.RefreshTriggerScheduled) {
		return store.SourceRefreshSchedule{}, false, ErrInvalidQuotaRefreshCoordinator
	}
	coordinator.cycleMu.Lock()
	snapshot, err := coordinator.preferences.LoadPreferences(ctx)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return store.SourceRefreshSchedule{}, false, err
	}
	descriptor, found, err := coordinator.descriptor(ctx, snapshot, source)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return store.SourceRefreshSchedule{}, false, err
	}
	if !found {
		coordinator.cycleMu.Unlock()
		return store.SourceRefreshSchedule{}, false, ErrInvalidQuotaRefreshCoordinator
	}
	nowMS := coordinator.clock().UnixMilli()
	schedule, decision, err := coordinator.planSource(ctx, descriptor, trigger, nowMS)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return store.SourceRefreshSchedule{}, false, err
	}
	if !decision.ShouldFetch {
		if schedule == nil {
			persisted, persistErr := coordinator.persistDecision(ctx, descriptor, nil, decision, nowMS)
			coordinator.cycleMu.Unlock()
			coordinator.signalWake()
			return persisted, false, persistErr
		}
		coordinator.cycleMu.Unlock()
		return *schedule, false, nil
	}
	persisted, err := coordinator.persistDecision(ctx, descriptor, schedule, decision, nowMS)
	if err != nil {
		coordinator.cycleMu.Unlock()
		return store.SourceRefreshSchedule{}, false, err
	}
	requestID, err := coordinator.newRequestID(source)
	if err != nil || requestID == "" {
		if err == nil {
			err = ErrInvalidQuotaRefreshCoordinator
		}
		coordinator.cycleMu.Unlock()
		return persisted, false, err
	}
	claimed, ok, err := coordinator.repository.ClaimSourceRefresh(
		ctx, descriptor.sourceInstanceID, persisted.Revision, requestID, trigger, nowMS, coordinator.claimLeaseMS,
		descriptor.bindingGeneration,
	)
	coordinator.cycleMu.Unlock()
	if err != nil || !ok {
		return claimed, false, err
	}
	// 在锁外执行网络拉取，避免慢外网请求阻塞 ReconcilePreferences 或另一来源的手动刷新。
	completed, execErr := coordinator.executeClaim(ctx, snapshot, descriptor, claimed, requestID)
	coordinator.signalWake()
	if execErr == nil && trigger == store.RefreshTriggerManual {
		readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(ctx), coordinator.completionTimeout)
		defer cancelRead()
		attempt, readErr := coordinator.repository.SourceAttempt(readCtx, requestID)
		if readErr != nil {
			return completed, true, readErr
		}
		if attempt.Outcome == store.SourceAttemptFailed {
			return completed, true, ErrQuotaRefreshSourceFailed
		}
	}
	return completed, true, execErr
}

func (coordinator *QuotaRefreshCoordinator) prepareDueListLocked(
	ctx context.Context,
	snapshot preferences.Snapshot,
	descriptors []refreshSourceDescriptor,
	nowMS int64,
) ([]store.SourceRefreshSchedule, error) {
	cycleErrors := &quotaRefreshCycleErrors{}
	byInstance := indexDescriptorsByInstance(descriptors)
	bySource := indexDescriptorsBySource(descriptors)

	if err := coordinator.rearmResetCreditsAfterQuotaRecovery(ctx, bySource, nowMS); err != nil {
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
	}
	recoveredIDs, err := coordinator.recoverExpiredClaimsLocked(ctx, snapshot, byInstance, nowMS)
	if err != nil {
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		return nil, cycleErrors.result()
	}
	for sourceInstanceID := range recoveredIDs {
		descriptor, found := byInstance[sourceInstanceID]
		if !found {
			cycleErrors.add(ErrInvalidQuotaRefreshCoordinator, true)
			continue
		}
		if _, err := coordinator.replanSource(ctx, descriptor, store.RefreshTriggerRecovery, nowMS); err != nil {
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		}
	}
	if cycleErrors.result() != nil {
		return nil, cycleErrors.result()
	}
	due, err := coordinator.repository.ListDueSourceRefreshSchedules(ctx, nowMS, coordinator.dueLimit)
	if err != nil {
		cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		return nil, cycleErrors.result()
	}
	return due, cycleErrors.result()
}

func (coordinator *QuotaRefreshCoordinator) executeDueList(
	ctx context.Context,
	snapshot preferences.Snapshot,
	descriptors []refreshSourceDescriptor,
	due []store.SourceRefreshSchedule,
	planRev uint64,
	nowMS int64,
	prepErr error,
) error {
	cycleErrors := &quotaRefreshCycleErrors{}
	if prepErr != nil {
		var existing *quotaRefreshCycleErrors
		if errors.As(prepErr, &existing) {
			if existing.fatal != nil {
				cycleErrors.add(existing.fatal, true)
			}
			if existing.recoverable != nil {
				cycleErrors.add(existing.recoverable, false)
			}
		} else {
			cycleErrors.add(prepErr, isPermanentQuotaRefreshCycleError(prepErr))
		}
		return cycleErrors.result()
	}
	byInstance := indexDescriptorsByInstance(descriptors)
	executedAny := false
	for _, schedule := range due {
		if err := ctx.Err(); err != nil {
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
			break
		}
		coordinator.cycleMu.Lock()
		// 若并发 ReconcilePreferences / RearmAfterHomeChange 已更新计划，重新加载最新偏好与描述符，
		// 防止旧循环持有的过时 enabled=false 覆盖新启用的来源。
		if coordinator.planRevision != planRev {
			refreshedSnap, snapErr := coordinator.preferences.LoadPreferences(ctx)
			if snapErr != nil {
				coordinator.cycleMu.Unlock()
				cycleErrors.add(snapErr, isPermanentQuotaRefreshCycleError(snapErr))
				break
			}
			refreshedDescs, descErr := coordinator.descriptors(ctx, refreshedSnap)
			if descErr != nil {
				coordinator.cycleMu.Unlock()
				cycleErrors.add(descErr, isPermanentQuotaRefreshCycleError(descErr))
				break
			}
			snapshot = refreshedSnap
			byInstance = indexDescriptorsByInstance(refreshedDescs)
			planRev = coordinator.planRevision
		}
		descriptor, found := byInstance[schedule.SourceInstanceID]
		if !found {
			coordinator.cycleMu.Unlock()
			cycleErrors.add(ErrInvalidQuotaRefreshCoordinator, true)
			continue
		}
		current, loadErr := coordinator.loadSchedule(ctx, descriptor.sourceInstanceID)
		if loadErr != nil {
			coordinator.cycleMu.Unlock()
			cycleErrors.add(loadErr, isPermanentQuotaRefreshCycleError(loadErr))
			continue
		}
		if current == nil || current.ActiveClaimID != nil || current.NextDueAtMS == nil || *current.NextDueAtMS > nowMS {
			coordinator.cycleMu.Unlock()
			continue
		}
		if !descriptor.enabled {
			_, err := coordinator.persistDecision(ctx, descriptor, current, quotaonline.RefreshDecision{
				Reason: store.RefreshReasonDisabled,
			}, nowMS)
			coordinator.cycleMu.Unlock()
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
			continue
		}
		requestID, err := coordinator.newRequestID(descriptor.source)
		if err != nil || requestID == "" {
			coordinator.cycleMu.Unlock()
			if err == nil {
				err = ErrInvalidQuotaRefreshCoordinator
			}
			cycleErrors.add(err, true)
			continue
		}
		trigger := triggerForRefreshReason(current.Reason)
		claimed, ok, err := coordinator.repository.ClaimSourceRefresh(
			ctx, descriptor.sourceInstanceID, current.Revision, requestID, trigger, nowMS, coordinator.claimLeaseMS,
			descriptor.bindingGeneration,
		)
		coordinator.cycleMu.Unlock()
		if err != nil {
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
			continue
		}
		if !ok {
			continue
		}
		executedAny = true
		if _, err := coordinator.executeClaim(ctx, snapshot, descriptor, claimed, requestID); err != nil {
			cycleErrors.add(err, isPermanentQuotaRefreshCycleError(err))
		}
	}
	if executedAny {
		coordinator.signalWake()
	}
	return cycleErrors.result()
}

func (coordinator *QuotaRefreshCoordinator) recoverExpiredClaimsLocked(
	ctx context.Context,
	snapshot preferences.Snapshot,
	byInstance map[string]refreshSourceDescriptor,
	nowMS int64,
) (map[string]struct{}, error) {
	expired, err := coordinator.repository.ListExpiredSourceRefreshClaims(ctx, nowMS, 100)
	if err != nil {
		return nil, err
	}
	unrecorded := make(map[string]struct{}, len(expired))
	for _, claimed := range expired {
		descriptor, found := byInstance[claimed.SourceInstanceID]
		if !found || claimed.ActiveClaimID == nil {
			return nil, ErrInvalidQuotaRefreshCoordinator
		}
		claimID := *claimed.ActiveClaimID
		diagnosticCtx := diagnostics.WithRequest(ctx, claimID, string(descriptor.source), "recovery")
		diagnostics.Emit(diagnosticCtx, diagnostics.Event{Stage: "recover_claim", Outcome: "started", Reason: "claim_recovery"})
		attempt, attemptErr := coordinator.repository.SourceAttempt(ctx, claimID)
		switch {
		case attemptErr == nil:
			if attempt.SourceInstanceID != claimed.SourceInstanceID {
				return nil, ErrInvalidQuotaRefreshCoordinator
			}
			if _, err := coordinator.completeRecordedClaim(diagnosticCtx, snapshot, descriptor, claimed, claimID); err != nil {
				return nil, err
			}
			diagnostics.Emit(diagnosticCtx, diagnostics.Event{Stage: "recover_claim", Outcome: "recovered", Reason: "claim_recovery"})
		case errors.Is(attemptErr, store.ErrNotFound):
			recovered, released, err := coordinator.repository.ReleaseExpiredSourceRefreshClaim(ctx, store.SourceRefreshClaimRecovery{
				SourceInstanceID: claimed.SourceInstanceID, ClaimID: claimID,
				ExpectedRevision: claimed.Revision, AtMS: nowMS,
			})
			if err != nil {
				return nil, err
			}
			if !released {
				attempt, err := coordinator.repository.SourceAttempt(ctx, claimID)
				if err != nil || attempt.SourceInstanceID != claimed.SourceInstanceID {
					if err != nil {
						return nil, err
					}
					return nil, ErrInvalidQuotaRefreshCoordinator
				}
				if _, err := coordinator.completeRecordedClaim(diagnosticCtx, snapshot, descriptor, recovered, claimID); err != nil {
					return nil, err
				}
				diagnostics.Emit(diagnosticCtx, diagnostics.Event{Stage: "recover_claim", Outcome: "recovered", Reason: "claim_recovery"})
				continue
			}
			unrecorded[claimed.SourceInstanceID] = struct{}{}
			diagnostics.Emit(diagnosticCtx, diagnostics.Event{Stage: "recover_claim", Outcome: "recovered", Reason: "claim_recovery"})
		default:
			return nil, attemptErr
		}
	}
	return unrecorded, nil
}

func (coordinator *QuotaRefreshCoordinator) executeClaim(
	ctx context.Context,
	snapshot preferences.Snapshot,
	descriptor refreshSourceDescriptor,
	claimed store.SourceRefreshSchedule,
	requestID string,
) (store.SourceRefreshSchedule, error) {
	trigger := "scheduled"
	if claimed.ActiveTrigger != nil {
		trigger = string(*claimed.ActiveTrigger)
	}
	ctx = diagnostics.WithRequest(ctx, requestID, string(descriptor.source), trigger)
	started := time.Now()
	diagnostics.Emit(ctx, diagnostics.Event{Stage: "refresh", Outcome: "started"})
	if err := descriptor.fetcher.Fetch(ctx, quotaonline.BoundRefreshRequest{
		RequestID: requestID,
		Binding: quotaonline.AccountBindingFence{
			AccountScope: descriptor.scopeKey, BindingGeneration: descriptor.bindingGeneration,
		},
	}); err != nil {
		diagnostics.Emit(ctx, diagnostics.FromError(err, "persist_attempt", quotaonline.DiagnosticReason(err)))
		if errors.Is(err, store.ErrCodexAccountBindingChanged) {
			coordinator.cycleMu.Lock()
			abandoned, abandonErr := coordinator.repository.AbandonSourceRefreshClaim(ctx, store.SourceRefreshClaimRecovery{
				SourceInstanceID: descriptor.sourceInstanceID, ClaimID: requestID,
				ExpectedRevision: claimed.Revision, AtMS: coordinator.clock().UnixMilli(),
			})
			coordinator.cycleMu.Unlock()
			return abandoned, errors.Join(err, abandonErr)
		}
		// A recorder/storage error makes durability unknown. Keep the claim until
		// its lease expires so recovery, rather than an immediate duplicate call,
		// decides the next request.
		return claimed, err
	}
	coordinator.cycleMu.Lock()
	completed, err := coordinator.completeRecordedClaim(ctx, snapshot, descriptor, claimed, requestID)
	coordinator.cycleMu.Unlock()
	if err != nil {
		err = diagnostics.Wrap(err, "complete_claim", quotaonline.DiagnosticReason(err))
		diagnostics.Emit(ctx, diagnostics.FromError(err, "complete_claim", quotaonline.DiagnosticReason(err)))
		return completed, err
	}
	diagnostics.Emit(ctx, diagnostics.Event{Stage: "complete_claim", Outcome: "succeeded"})
	readCtx, cancelRead := context.WithTimeout(context.WithoutCancel(ctx), coordinator.completionTimeout)
	defer cancelRead()
	attempt, readErr := coordinator.repository.SourceAttempt(readCtx, requestID)
	if readErr != nil {
		return completed, readErr
	}
	event := diagnostics.Event{Stage: "refresh", Outcome: string(attempt.Outcome), DurationMS: time.Since(started).Milliseconds(), NextDueAtMS: completed.NextDueAtMS}
	if attempt.FailureCode != nil {
		event.Reason = string(*attempt.FailureCode)
	}
	diagnostics.Emit(ctx, event)
	return completed, nil
}

// ErrQuotaRefreshSourceFailed 表示请求已实际执行，但来源未成功更新；不能反馈“已更新”。
var ErrQuotaRefreshSourceFailed = errors.New("quota refresh source failed")

// CanRecoverQuotaRefreshError 仅允许已知的暂态退出重新启动，不绕过存储或内部约束保护。
func CanRecoverQuotaRefreshError(err error) bool {
	if isPermanentQuotaRefreshCycleError(err) || errors.Is(err, ErrSchedulerCronPanic) {
		return false
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, storesqlite.ErrBusy) || errors.Is(err, storesqlite.ErrIO) || errors.Is(err, storesqlite.ErrQueueFull)
}

func (coordinator *QuotaRefreshCoordinator) completeRecordedClaim(
	ctx context.Context,
	snapshot preferences.Snapshot,
	descriptor refreshSourceDescriptor,
	claimed store.SourceRefreshSchedule,
	requestID string,
) (store.SourceRefreshSchedule, error) {
	completionCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), coordinator.completionTimeout)
	defer cancel()
	nowMS := coordinator.clock().UnixMilli()
	binding, err := coordinator.repository.CodexAccountBinding(completionCtx)
	if err != nil {
		return claimed, err
	}
	if binding.State != store.CodexAccountBindingConfirmed || binding.AccountScope == nil ||
		*binding.AccountScope != descriptor.scopeKey || binding.BindingGeneration != descriptor.bindingGeneration {
		abandoned, abandonErr := coordinator.repository.AbandonSourceRefreshClaim(completionCtx, store.SourceRefreshClaimRecovery{
			SourceInstanceID: descriptor.sourceInstanceID, ClaimID: requestID,
			ExpectedRevision: claimed.Revision, AtMS: nowMS,
		})
		return abandoned, errors.Join(store.ErrCodexAccountBindingChanged, abandonErr)
	}
	state, err := coordinator.loadSourceState(completionCtx, descriptor.sourceInstanceID)
	if err != nil {
		return claimed, err
	}
	windows, err := coordinator.loadQuotaWindows(completionCtx, descriptor, nowMS)
	if err != nil {
		return claimed, err
	}
	decision, err := coordinator.policy.Plan(quotaonline.RefreshPlanInput{
		Source: descriptor.source, Trigger: store.RefreshTriggerScheduled,
		Enabled: descriptor.enabled, NowMS: nowMS, IntervalSeconds: descriptor.intervalSeconds,
		Schedule: &claimed, SourceState: state, Windows: windows,
	})
	if err != nil {
		return claimed, err
	}
	completed, err := coordinator.repository.CompleteSourceRefresh(completionCtx, store.SourceRefreshCompletion{
		SourceInstanceID: descriptor.sourceInstanceID, ClaimID: requestID,
		ExpectedRevision: claimed.Revision, NextDueAtMS: decision.NextDueAtMS,
		Reason: decision.Reason, AtMS: nowMS,
	})
	if err != nil {
		return claimed, err
	}
	coordinator.notifyRefreshCommitted(completionCtx, descriptor.source)
	return completed, nil
}

func (coordinator *QuotaRefreshCoordinator) rearmResetCreditsAfterQuotaRecovery(
	ctx context.Context,
	bySource map[quotaonline.RefreshSource]refreshSourceDescriptor,
	nowMS int64,
) error {
	quotaDescriptor, quotaFound := bySource[quotaonline.RefreshSourceQuota]
	resetDescriptor, resetFound := bySource[quotaonline.RefreshSourceResetCredits]
	if !quotaFound || !resetFound || !quotaDescriptor.enabled || !resetDescriptor.enabled {
		return nil
	}
	quotaState, err := coordinator.loadSourceState(ctx, quotaDescriptor.sourceInstanceID)
	if err != nil {
		return err
	}
	resetState, err := coordinator.loadSourceState(ctx, resetDescriptor.sourceInstanceID)
	if err != nil {
		return err
	}
	if quotaState == nil || quotaState.LastSuccessAtMS == nil || resetState == nil ||
		resetState.LastFailureCode == nil || *resetState.LastFailureCode != store.SourceFailureAuthRequired ||
		resetState.LastAttemptAtMS == nil || *quotaState.LastSuccessAtMS <= *resetState.LastAttemptAtMS {
		return nil
	}
	schedule, err := coordinator.loadSchedule(ctx, resetDescriptor.sourceInstanceID)
	if err != nil {
		return err
	}
	if schedule != nil && (schedule.ActiveClaimID != nil ||
		schedule.Reason != store.RefreshReasonAuthRequired && schedule.Reason != store.RefreshReasonNetworkBackoff) {
		return nil
	}
	decision := quotaonline.RefreshDecision{
		NextDueAtMS: &nowMS,
		Reason:      store.RefreshReasonRecovery,
	}
	_, err = coordinator.persistDecision(ctx, resetDescriptor, schedule, decision, nowMS)
	return err
}

func (coordinator *QuotaRefreshCoordinator) notifyRefreshCommitted(
	ctx context.Context,
	source quotaonline.RefreshSource,
) {
	if coordinator == nil || coordinator.refreshCommitted == nil || ctx == nil {
		return
	}
	defer func() { _ = recover() }()
	coordinator.refreshCommitted(ctx, source)
}

func isPermanentQuotaRefreshCycleError(err error) bool {
	return errors.Is(err, ErrInvalidQuotaRefreshCoordinator) ||
		errors.Is(err, quotaonline.ErrInvalidRefreshPolicy) ||
		errors.Is(err, store.ErrInvalidRepository) || errors.Is(err, store.ErrInvalidRecord) ||
		errors.Is(err, storesqlite.ErrInvalidConfig) || errors.Is(err, storesqlite.ErrInvalidPath) ||
		errors.Is(err, storesqlite.ErrClosing) || errors.Is(err, storesqlite.ErrClosed) ||
		errors.Is(err, storesqlite.ErrDiskFull) || errors.Is(err, storesqlite.ErrReadOnly) ||
		errors.Is(err, storesqlite.ErrPermission) || errors.Is(err, storesqlite.ErrCorrupt)
}

func shouldStopQuotaRefreshRunner(err error) bool {
	if err == nil {
		return false
	}
	var cycleErrors *quotaRefreshCycleErrors
	return !errors.As(err, &cycleErrors) || cycleErrors.fatal != nil
}

func (coordinator *QuotaRefreshCoordinator) replanSource(
	ctx context.Context,
	descriptor refreshSourceDescriptor,
	trigger store.SourceRefreshTrigger,
	nowMS int64,
) (store.SourceRefreshSchedule, error) {
	schedule, decision, err := coordinator.planSource(ctx, descriptor, trigger, nowMS)
	if err != nil {
		return store.SourceRefreshSchedule{}, err
	}
	if schedule != nil && schedule.ActiveClaimID != nil {
		return *schedule, nil
	}
	return coordinator.persistDecision(ctx, descriptor, schedule, decision, nowMS)
}

func (coordinator *QuotaRefreshCoordinator) planSource(
	ctx context.Context,
	descriptor refreshSourceDescriptor,
	trigger store.SourceRefreshTrigger,
	nowMS int64,
) (*store.SourceRefreshSchedule, quotaonline.RefreshDecision, error) {
	schedule, err := coordinator.loadSchedule(ctx, descriptor.sourceInstanceID)
	if err != nil {
		return nil, quotaonline.RefreshDecision{}, err
	}
	state, err := coordinator.loadSourceState(ctx, descriptor.sourceInstanceID)
	if err != nil {
		return nil, quotaonline.RefreshDecision{}, err
	}
	windows, err := coordinator.loadQuotaWindows(ctx, descriptor, nowMS)
	if err != nil {
		return nil, quotaonline.RefreshDecision{}, err
	}
	decision, err := coordinator.policy.Plan(quotaonline.RefreshPlanInput{
		Source: descriptor.source, Trigger: trigger, Enabled: descriptor.enabled,
		NowMS: nowMS, IntervalSeconds: descriptor.intervalSeconds,
		Schedule: schedule, SourceState: state, Windows: windows,
		BindingChanged: schedule != nil && schedule.BindingGeneration != descriptor.bindingGeneration,
	})
	return schedule, decision, err
}

func (coordinator *QuotaRefreshCoordinator) persistDecision(
	ctx context.Context,
	descriptor refreshSourceDescriptor,
	schedule *store.SourceRefreshSchedule,
	decision quotaonline.RefreshDecision,
	atMS int64,
) (store.SourceRefreshSchedule, error) {
	if schedule != nil && equalRefreshDecision(*schedule, decision) &&
		schedule.BindingGeneration == descriptor.bindingGeneration {
		return *schedule, nil
	}
	expectedRevision := int64(0)
	if schedule != nil {
		expectedRevision = schedule.Revision
	}
	return coordinator.repository.UpsertSourceRefreshSchedule(ctx, store.SourceRefreshScheduleUpdate{
		SourceInstanceID: descriptor.sourceInstanceID, SourceType: descriptor.sourceType,
		ScopeKey: descriptor.scopeKey, BindingGeneration: descriptor.bindingGeneration,
		ExpectedRevision: expectedRevision,
		NextDueAtMS:      decision.NextDueAtMS, Reason: decision.Reason, AtMS: atMS,
	})
}

func (coordinator *QuotaRefreshCoordinator) loadSchedule(
	ctx context.Context,
	sourceInstanceID string,
) (*store.SourceRefreshSchedule, error) {
	schedule, err := coordinator.repository.SourceRefreshSchedule(ctx, sourceInstanceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &schedule, nil
}

func (coordinator *QuotaRefreshCoordinator) loadSourceState(
	ctx context.Context,
	sourceInstanceID string,
) (*store.SourceState, error) {
	state, err := coordinator.repository.SourceState(ctx, sourceInstanceID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &state, nil
}

func (coordinator *QuotaRefreshCoordinator) loadQuotaWindows(
	ctx context.Context,
	descriptor refreshSourceDescriptor,
	nowMS int64,
) ([]store.QuotaCurrent, error) {
	if descriptor.source != quotaonline.RefreshSourceQuota || descriptor.scopeKey == "" {
		return nil, nil
	}
	return coordinator.repository.ListQuotaCurrent(ctx, descriptor.scopeKey, nowMS)
}

func (coordinator *QuotaRefreshCoordinator) descriptors(
	ctx context.Context,
	snapshot preferences.Snapshot,
) ([]refreshSourceDescriptor, error) {
	if coordinator == nil || coordinator.repository == nil {
		return nil, ErrInvalidQuotaRefreshCoordinator
	}
	binding, err := coordinator.repository.CodexAccountBinding(ctx)
	if err != nil {
		return nil, err
	}
	nowMS := coordinator.clock().UnixMilli()
	if binding.State != store.CodexAccountBindingConfirmed || binding.AccountScope == nil {
		if err := coordinator.deactivateAccountSchedules(ctx, "", nowMS); err != nil {
			return nil, err
		}
		return nil, nil
	}
	scope := *binding.AccountScope
	if err := coordinator.deactivateAccountSchedules(ctx, scope, nowMS); err != nil {
		return nil, err
	}
	generation := binding.BindingGeneration
	return []refreshSourceDescriptor{
		{
			source: quotaonline.RefreshSourceQuota, sourceInstanceID: store.QuotaSourceInstanceAppServer(scope),
			sourceType: store.QuotaSourceTypeAppServerRateLimits, scopeKey: scope,
			bindingGeneration: generation,
			enabled:           snapshot.Online.QuotaEnabled, intervalSeconds: snapshot.Refresh.QuotaIntervalSeconds,
			fetcher: coordinator.quotaFetcher,
		},
		{
			source: quotaonline.RefreshSourceResetCredits, sourceInstanceID: store.ResetCreditsSourceInstanceAppServer(scope),
			sourceType: store.ResetCreditsSourceTypeAppServer, scopeKey: scope,
			bindingGeneration: generation,
			enabled:           snapshot.Online.ResetCreditsEnabled,
			intervalSeconds:   snapshot.Refresh.ResetCreditsIntervalSeconds,
			fetcher:           coordinator.resetCreditsFetcher,
		},
	}, nil
}

func (coordinator *QuotaRefreshCoordinator) deactivateAccountSchedules(
	ctx context.Context,
	activeScope string,
	nowMS int64,
) error {
	schedules, err := coordinator.repository.ListSourceRefreshSchedules(ctx)
	if err != nil {
		return err
	}
	for _, schedule := range schedules {
		if !accountScopedRefreshSchedule(schedule) {
			continue
		}
		if activeScope != "" && schedule.ScopeKey == activeScope {
			continue
		}
		if schedule.Reason == store.RefreshReasonInactiveAccount && schedule.NextDueAtMS == nil &&
			schedule.ActiveClaimID == nil {
			continue
		}
		if schedule.ActiveClaimID != nil {
			if _, err := coordinator.repository.AbandonSourceRefreshClaim(ctx, store.SourceRefreshClaimRecovery{
				SourceInstanceID: schedule.SourceInstanceID, ClaimID: *schedule.ActiveClaimID,
				ExpectedRevision: schedule.Revision, AtMS: nowMS,
			}); err != nil && !errors.Is(err, store.ErrSourceRefreshConflict) {
				return err
			}
			continue
		}
		if _, err := coordinator.repository.UpsertSourceRefreshSchedule(ctx, store.SourceRefreshScheduleUpdate{
			SourceInstanceID: schedule.SourceInstanceID, SourceType: schedule.SourceType,
			ScopeKey: schedule.ScopeKey, BindingGeneration: schedule.BindingGeneration,
			ExpectedRevision: schedule.Revision, Reason: store.RefreshReasonInactiveAccount, AtMS: nowMS,
		}); err != nil {
			return err
		}
	}
	return nil
}

func accountScopedRefreshSchedule(schedule store.SourceRefreshSchedule) bool {
	return schedule.SourceType == store.QuotaSourceTypeAppServerRateLimits ||
		schedule.SourceType == store.ResetCreditsSourceTypeAppServer
}

func indexDescriptorsByInstance(descriptors []refreshSourceDescriptor) map[string]refreshSourceDescriptor {
	result := make(map[string]refreshSourceDescriptor, len(descriptors))
	for _, descriptor := range descriptors {
		result[descriptor.sourceInstanceID] = descriptor
	}
	return result
}

func indexDescriptorsBySource(descriptors []refreshSourceDescriptor) map[quotaonline.RefreshSource]refreshSourceDescriptor {
	result := make(map[quotaonline.RefreshSource]refreshSourceDescriptor, len(descriptors))
	for _, descriptor := range descriptors {
		result[descriptor.source] = descriptor
	}
	return result
}

func (coordinator *QuotaRefreshCoordinator) descriptor(
	ctx context.Context,
	snapshot preferences.Snapshot,
	source quotaonline.RefreshSource,
) (refreshSourceDescriptor, bool, error) {
	descriptors, err := coordinator.descriptors(ctx, snapshot)
	if err != nil {
		return refreshSourceDescriptor{}, false, err
	}
	for _, descriptor := range descriptors {
		if descriptor.source == source {
			return descriptor, true, nil
		}
	}
	return refreshSourceDescriptor{}, false, nil
}

func equalRefreshDecision(schedule store.SourceRefreshSchedule, decision quotaonline.RefreshDecision) bool {
	if schedule.Reason != decision.Reason || (schedule.NextDueAtMS == nil) != (decision.NextDueAtMS == nil) {
		return false
	}
	return schedule.NextDueAtMS == nil || *schedule.NextDueAtMS == *decision.NextDueAtMS
}

func triggerForRefreshReason(reason store.SourceRefreshReason) store.SourceRefreshTrigger {
	switch reason {
	case store.RefreshReasonManual:
		return store.RefreshTriggerManual
	case store.RefreshReasonForeground:
		return store.RefreshTriggerForeground
	case store.RefreshReasonWakeStale:
		return store.RefreshTriggerWake
	case store.RefreshReasonStartup:
		return store.RefreshTriggerStartup
	case store.RefreshReasonRecovery:
		return store.RefreshTriggerRecovery
	default:
		return store.RefreshTriggerScheduled
	}
}

func randomRefreshRequestID(source quotaonline.RefreshSource) (string, error) {
	if source != quotaonline.RefreshSourceQuota && source != quotaonline.RefreshSourceResetCredits {
		return "", ErrInvalidQuotaRefreshCoordinator
	}
	return fmt.Sprintf("refresh-%s-%s", source, uuid.NewString()), nil
}
