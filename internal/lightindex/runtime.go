package lightindex

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/codex/appserver"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

const (
	defaultScanBatchBytes         int64 = 8 << 20
	defaultScanSliceBytes         int64 = 4 << 20
	interactiveScanSliceBytes     int64 = 16 << 20
	backgroundScanSliceTime             = 50 * time.Millisecond
	backgroundScanYield                 = 150 * time.Millisecond
	interactiveScanSliceTime            = 200 * time.Millisecond
	backgroundIndexNoticeInterval       = 30 * time.Second
	maxSessionScanAttempts              = 8
	maxChangedDuringScanRetries         = 2
)

var errTokenScanLineTooLong = errors.New("token scan line exceeds maximum")
var errScanSliceExhausted = errors.New("light token scan slice exhausted")

type scanSliceBudget struct {
	remaining     int64
	deadline      time.Time
	unchanged     int
	bytesRead     int64
	batches       int
	readDuration  time.Duration
	writeDuration time.Duration
}

func (budget *scanSliceBudget) exhausted() bool {
	return budget != nil && (budget.remaining <= 0 || !time.Now().Before(budget.deadline))
}

type scanContinuation struct {
	sessions []storelight.LightSessionScanSnapshot
	index    int
	loaded   bool
	deferred bool
}

type indexNoticeGate struct {
	last    time.Time
	pending bool
}

func (gate *indexNoticeGate) publish(
	now time.Time,
	changed bool,
	metadataChanged bool,
	interactive bool,
	complete bool,
	notify func(),
) {
	gate.pending = gate.pending || changed || metadataChanged
	if !gate.pending {
		return
	}
	if metadataChanged || interactive || complete || gate.last.IsZero() ||
		now.Sub(gate.last) >= backgroundIndexNoticeInterval {
		notify()
		gate.last = now
		gate.pending = false
	}
}

func (continuation *scanContinuation) reset() {
	*continuation = scanContinuation{}
}

type MetadataProvider interface {
	List(context.Context, string) (appserver.ThreadList, error)
}

// RefreshObservation contains only aggregate timing and work counts. It never
// includes Session IDs, paths, source content, or App Server responses.
type RefreshObservation struct {
	Phase         string
	Duration      time.Duration
	FetchDuration time.Duration
	StoreDuration time.Duration
	ReadDuration  time.Duration
	WriteDuration time.Duration
	Sessions      int
	Unchanged     int
	BytesRead     int64
	Batches       int
	Interactive   bool
	Complete      bool
	Failed        bool
}

type rolloutInspector interface {
	MatchesFingerprint(context.Context, string, string) (bool, error)
	Inspect(context.Context, string, *logsource.Snapshot) (logsource.Snapshot, error)
	Unchanged(context.Context, string, logsource.Snapshot) (bool, error)
}

type RuntimeConfig struct {
	Repository        *storelight.Repository
	DeepRepository    *store.Repository
	Metadata          MetadataProvider
	ScanBatchBytes    int64
	ScanSliceBytes    int64
	RefreshInterval   time.Duration
	Clock             func() time.Time
	BeforeTokenScan   func(context.Context) error
	MetadataCommitted func()
	BatchCommitted    func(storelight.LightTokenScan)
	RefreshCommitted  func()
	RefreshFailed     func(error)
	ObserveRefresh    func(RefreshObservation)
}

type Runtime struct {
	pathsMu           sync.RWMutex
	parentPaths       map[string]string
	pagePaths         rolloutIndex
	forkRetry         map[string]forkRetry
	parentCache       ParentCounterCache
	repository        *storelight.Repository
	deepRepository    *store.Repository
	metadata          MetadataProvider
	scanBatchBytes    int64
	scanSliceBytes    int64
	refreshInterval   time.Duration
	clock             func() time.Time
	beforeTokenScan   func(context.Context) error
	metadataCommitted func()
	batchCommitted    func(storelight.LightTokenScan)
	refreshCommitted  func()
	refreshFailed     func(error)
	observeRefresh    func(RefreshObservation)
	deepMu            sync.Mutex
	singleFiles       map[string]string
	pageHistory       map[string]*pageHistory
	compressedScans   map[string]compressedScanIdentity
}

type Run struct {
	cancel     context.CancelFunc
	trigger    chan struct{}
	background chan struct{}
	done       chan error
	finished   chan struct{}
	once       sync.Once
}

func NewRuntime(config RuntimeConfig) (*Runtime, error) {
	if config.Repository == nil || config.Metadata == nil || config.RefreshInterval < 0 {
		return nil, errors.New("invalid lightweight index runtime")
	}
	batchBytes := config.ScanBatchBytes
	if batchBytes <= 0 {
		batchBytes = defaultScanBatchBytes
	}
	sliceBytes := config.ScanSliceBytes
	if sliceBytes <= 0 {
		sliceBytes = defaultScanSliceBytes
	}
	if sliceBytes <= logsource.PrefixLimitBytes {
		return nil, errors.New("invalid lightweight index scan slice")
	}
	clock := config.Clock
	if clock == nil {
		clock = time.Now
	}
	return &Runtime{
		repository: config.Repository, deepRepository: config.DeepRepository,
		metadata: config.Metadata, scanBatchBytes: batchBytes, scanSliceBytes: sliceBytes,
		refreshInterval: config.RefreshInterval, clock: clock, beforeTokenScan: config.BeforeTokenScan,
		metadataCommitted: config.MetadataCommitted, batchCommitted: config.BatchCommitted,
		refreshCommitted: config.RefreshCommitted, refreshFailed: config.RefreshFailed,
		observeRefresh: config.ObserveRefresh,
	}, nil
}

func (runtime *Runtime) Start(ctx context.Context, home storelight.LightHomeIdentity) (*Run, error) {
	if !runtime.validStart(ctx, home) {
		return nil, errors.New("invalid lightweight index start")
	}
	started := time.Now()
	metadata, err := runtime.metadata.List(ctx, home.Path)
	fetched := time.Since(started)
	if err != nil {
		runtime.observe(RefreshObservation{Phase: "metadata", Duration: fetched, FetchDuration: fetched, Failed: true})
		if ctx.Err() != nil || fatalRefreshError(err) {
			return nil, err
		}
		runtime.notifyRefreshFailed(err)
		return runtime.startWorker(ctx, home, false), nil
	}
	metadataChanged, err := runtime.reconcileMetadata(ctx, home, metadata)
	runtime.observe(RefreshObservation{
		Phase: "metadata", Duration: time.Since(started), FetchDuration: fetched,
		StoreDuration: time.Since(started) - fetched, Sessions: len(metadata.Threads), Failed: err != nil,
	})
	if err != nil {
		return nil, err
	}
	return runtime.startWorker(ctx, home, metadataChanged), nil
}

// StartHomeSwitch publishes metadata for a newly confirmed Home only when the
// currently indexed Home still matches expected. The metadata RPC completes
// before old lightweight derived rows are replaced.
func (runtime *Runtime) StartHomeSwitch(
	ctx context.Context,
	expected storelight.LightHomeIdentity,
	next storelight.LightHomeIdentity,
) (*Run, error) {
	if !runtime.validStart(ctx, expected) || !runtime.validStart(ctx, next) || expected == next {
		return nil, errors.New("invalid lightweight Home switch")
	}
	metadata, err := runtime.metadata.List(ctx, next.Path)
	if err != nil {
		return nil, err
	}
	snapshot := runtime.metadataSnapshot(next, 1, metadata)
	if err := runtime.repository.ReplaceLightMetadataForHomeSwitch(ctx, expected, snapshot); err != nil {
		return nil, err
	}
	runtime.notifyMetadataCommitted()
	return runtime.startWorker(ctx, next, true), nil
}

func (runtime *Runtime) refreshMetadata(
	ctx context.Context,
	home storelight.LightHomeIdentity,
) (bool, error) {
	started := time.Now()
	metadata, err := runtime.metadata.List(ctx, home.Path)
	fetched := time.Since(started)
	if err != nil {
		runtime.observe(RefreshObservation{Phase: "metadata", Duration: fetched, FetchDuration: fetched, Failed: true})
		return false, err
	}
	changed, err := runtime.reconcileMetadata(ctx, home, metadata)
	runtime.observe(RefreshObservation{
		Phase: "metadata", Duration: time.Since(started), FetchDuration: fetched,
		StoreDuration: time.Since(started) - fetched, Sessions: len(metadata.Threads), Failed: err != nil,
	})
	return changed, err
}

func (runtime *Runtime) observe(observation RefreshObservation) {
	if runtime.observeRefresh != nil {
		runtime.observeRefresh(observation)
	}
}

func (runtime *Runtime) reconcileMetadata(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	metadata appserver.ThreadList,
) (bool, error) {
	generation := int64(1)
	state, stateErr := runtime.repository.LightIndexState(ctx)
	switch {
	case stateErr == nil:
		if state.Home != home {
			return false, storelight.ErrLightHomeFence
		}
		generation = state.MetadataGeneration + 1
	case errors.Is(stateErr, storelight.ErrNotFound):
	default:
		return false, stateErr
	}
	changed, err := runtime.repository.ReconcileLightMetadata(
		ctx, runtime.metadataSnapshot(home, generation, metadata),
	)
	if err != nil {
		return false, err
	}
	if changed {
		runtime.notifyMetadataCommitted()
	}
	return changed, nil
}

func (runtime *Runtime) notifyRefreshFailed(err error) {
	if runtime.refreshFailed != nil {
		runtime.refreshFailed(err)
	}
}

func (runtime *Runtime) notifyMetadataCommitted() {
	if runtime.metadataCommitted != nil {
		runtime.metadataCommitted()
	}
}

func (runtime *Runtime) validStart(ctx context.Context, home storelight.LightHomeIdentity) bool {
	return runtime != nil && runtime.repository != nil && runtime.metadata != nil && ctx != nil &&
		home.Path != "" && home.DeviceID != "" && home.Inode > 0
}

func (runtime *Runtime) metadataSnapshot(
	home storelight.LightHomeIdentity,
	generation int64,
	metadata appserver.ThreadList,
) storelight.LightMetadataSnapshot {
	snapshot := storelight.LightMetadataSnapshot{
		Home: home, Generation: generation, ReadyAtMS: runtime.clock().UnixMilli(),
		Sessions: make([]storelight.LightSessionMetadata, 0, len(metadata.Threads)),
	}
	for _, thread := range metadata.Threads {
		var parent *string
		if thread.ParentID != "" {
			parent = new(thread.ParentID)
		}
		snapshot.Sessions = append(snapshot.Sessions, storelight.LightSessionMetadata{
			Origin: thread.Origin, ParentSessionID: parent,
			SessionID: thread.SessionID, ThreadName: thread.Name, CWD: thread.CWD,
			RolloutPath: thread.RolloutPath, CreatedAtMS: thread.CreatedAtMS,
			UpdatedAtMS: thread.UpdatedAtMS, RecencyAtMS: thread.RecencyAtMS,
		})
	}
	return snapshot
}

func (runtime *Runtime) startWorker(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	initialMetadataChanged bool,
) *Run {
	workerCtx, cancel := context.WithCancel(ctx)
	run := &Run{
		cancel: cancel, trigger: make(chan struct{}, 1), background: make(chan struct{}, 1), done: make(chan error, 1), finished: make(chan struct{}),
	}
	go func() {
		run.done <- runtime.run(workerCtx, home, initialMetadataChanged, run)
		close(run.done)
		close(run.finished)
	}()
	return run
}

func (runtime *Runtime) run(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	initialMetadataChanged bool,
	run *Run,
) error {
	if runtime.refreshInterval <= 0 {
		published, err := runtime.scanAll(ctx, home)
		if initialMetadataChanged && !published {
			runtime.notifyRefreshCommitted()
		}
		return err
	}
	ticker := time.NewTicker(runtime.refreshInterval)
	defer ticker.Stop()
	continuation := scanContinuation{}
	metadataChanged := initialMetadataChanged
	interactive := false
	var notices indexNoticeGate
	for {
		published, complete, err := runtime.scanBudgetedSlice(ctx, home, &continuation, interactive)
		notices.publish(runtime.clock(), published, metadataChanged, interactive, complete || err != nil, runtime.notifyRefreshCommitted)
		metadataChanged = false
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			runtime.notifyRefreshFailed(err)
			if fatalRefreshError(err) {
				return err
			}
			continuation.reset()
			complete = true
		}
		if complete {
			interactive = false
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-ticker.C:
				case <-run.background:
				case <-run.trigger:
					interactive = true
				}
				interactive = run.mergeRequests(interactive, ticker.C)
				changed, refreshErr := runtime.refreshMetadata(ctx, home)
				if refreshErr != nil {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					runtime.notifyRefreshFailed(refreshErr)
					if fatalRefreshError(refreshErr) {
						return refreshErr
					}
					continue
				}
				metadataChanged = changed
				continuation.reset()
				break
			}
			continue
		}
		if interactive {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			case <-run.background:
			case <-run.trigger:
			default:
				continue
			}
		} else {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			case <-run.background:
			case <-run.trigger:
				interactive = true
			case <-time.After(backgroundScanYield):
				continue
			}
		}
		interactive = run.mergeRequests(interactive, ticker.C)
		changed, refreshErr := runtime.refreshMetadata(ctx, home)
		if refreshErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			runtime.notifyRefreshFailed(refreshErr)
			if fatalRefreshError(refreshErr) {
				return refreshErr
			}
		} else {
			metadataChanged = changed
			// Metadata changes are published immediately, but a scan pass must
			// keep its cursor. An active thread can change on every slice; resetting
			// here permanently starves sessions later in the recency-ordered list.
			// The next completed pass loads the latest session snapshot.
		}
	}
}

func fatalRefreshError(err error) bool {
	return errors.Is(err, storelight.ErrLightHomeFence) || errors.Is(err, logsource.ErrHomeChanged) ||
		errors.Is(err, logsource.ErrInvalidHome) || errors.Is(err, logsource.ErrUnsafeHome)
}

func scanFailureState(err error) string {
	if errors.Is(err, errPageHistory) {
		return "deferred"
	}
	return "failed"
}

func recoverableSessionScanError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		fatalRefreshError(err) || errors.Is(err, storelight.ErrInvalidRepository) ||
		errors.Is(err, storelight.ErrInvalidRecord) || sqliteScanError(err) {
		return false
	}
	return errors.Is(err, errPageHistory) || errors.Is(err, storelight.ErrLightTokenConflict) ||
		errors.Is(err, logsource.ErrInvalidCompressedSource) ||
		errors.Is(err, storelight.ErrNotFound) ||
		errors.Is(err, logsource.ErrChangedDuringScan) ||
		errors.Is(err, logsource.ErrUnsafeSource) ||
		errors.Is(err, logsource.ErrUnsupportedFile) ||
		errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, fs.ErrPermission) ||
		errors.Is(err, errTokenScanLineTooLong)
}

func sqliteScanError(err error) bool {
	return errors.Is(err, storesqlite.ErrInvalidConfig) ||
		errors.Is(err, storesqlite.ErrInvalidPath) ||
		errors.Is(err, storesqlite.ErrQueueFull) ||
		errors.Is(err, storesqlite.ErrClosing) ||
		errors.Is(err, storesqlite.ErrClosed) ||
		errors.Is(err, storesqlite.ErrCanceled) ||
		errors.Is(err, storesqlite.ErrBusy) ||
		errors.Is(err, storesqlite.ErrOwnerLeaseBusy) ||
		errors.Is(err, storesqlite.ErrDiskFull) ||
		errors.Is(err, storesqlite.ErrReadOnly) ||
		errors.Is(err, storesqlite.ErrPermission) ||
		errors.Is(err, storesqlite.ErrIO) ||
		errors.Is(err, storesqlite.ErrCorrupt) ||
		errors.Is(err, storesqlite.ErrCallbackPanic)
}

// After a wakeup, coalesce pending automatic and manual signals before
// taking the metadata snapshot. A simultaneous manual request wins regardless
// of which ready channel select picked. Later requests remain queued.
func (run *Run) mergeRequests(interactive bool, ticks <-chan time.Time) bool {
	select {
	case <-ticks:
	default:
	}
	select {
	case <-run.background:
	default:
	}
	select {
	case <-run.trigger:
		return true
	default:
		return interactive
	}
}

func (run *Run) Cancel() {
	if run == nil || run.cancel == nil {
		return
	}
	run.once.Do(run.cancel)
}

// Trigger requests one coalesced metadata and rollout refresh. It returns false
// after a one-shot run finishes or a monitored run has stopped.
func (run *Run) Trigger() bool {
	return run.request(true)
}

// TriggerBackground refreshes metadata immediately without turning the rest
// of an automatic scan into an uninterrupted interactive catch-up.
func (run *Run) TriggerBackground() bool {
	return run.request(false)
}

func (run *Run) request(interactive bool) bool {
	if run == nil || run.finished == nil {
		return false
	}
	select {
	case <-run.finished:
		return false
	default:
	}
	queue := run.background
	if interactive {
		queue = run.trigger
	}
	select {
	case queue <- struct{}{}:
	default:
	}
	return true
}

func (run *Run) Wait(ctx context.Context) error {
	if run == nil || run.done == nil || ctx == nil {
		return errors.New("invalid lightweight index run")
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-run.done:
		return err
	}
}

func (runtime *Runtime) scanAll(
	ctx context.Context,
	home storelight.LightHomeIdentity,
) (bool, error) {
	if runtime.beforeTokenScan != nil {
		if err := runtime.beforeTokenScan(ctx); err != nil {
			return false, err
		}
	}
	discoverer, err := logsource.NewConfirmedDiscoverer(home.Path, home.DeviceID, home.Inode)
	if err != nil {
		return false, err
	}
	reader, err := logsource.NewConfirmedSnapshotReader(
		home.Path, home.DeviceID, home.Inode, DefaultTokenScanChunkBytes,
	)
	if err != nil {
		return false, err
	}
	sessions, err := runtime.repository.ListLightSessionScans(ctx)
	if err != nil {
		return false, err
	}
	runtime.indexParentPaths(sessions)
	published := false
	for _, current := range sessions {
		session := current.Session
		if err := ctx.Err(); err != nil {
			if published {
				runtime.notifyRefreshCommitted()
			}
			return published, err
		}
		if session.RolloutPath == nil {
			changed, err := runtime.repository.SetLightScanState(ctx, home, session, "deferred", runtime.clock().UnixMilli())
			published = published || changed
			if err != nil {
				return published, err
			}
			continue
		}
		sessionPublished, err := runtime.scanSession(ctx, home, current, discoverer, reader, nil, true)
		published = published || sessionPublished
		if err != nil {
			if recoverableSessionScanError(err) {
				changed, markErr := runtime.repository.SetLightScanState(ctx, home, session, scanFailureState(err), runtime.clock().UnixMilli())
				published = published || changed
				if markErr != nil {
					return published, markErr
				}
				continue
			}
			if published {
				runtime.notifyRefreshCommitted()
			}
			return published, err
		}
	}
	changed, err := runtime.repository.FinishLightScanPass(ctx, home, runtime.clock().UnixMilli())
	published = published || changed
	if err != nil {
		return published, err
	}
	if published {
		runtime.notifyRefreshCommitted()
	}
	return published, nil
}

// scanBudgetedSlice returns at a file or committed chunk boundary. The cursor
// stays in memory while checkpoints stay durable, so a long catch-up cannot
// delay the next 30-second metadata refresh.
func (runtime *Runtime) scanBudgetedSlice(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	continuation *scanContinuation,
	interactive bool,
) (published bool, complete bool, scanErr error) {
	started := time.Now()
	observation := RefreshObservation{Phase: "scan", Interactive: interactive}
	var budget *scanSliceBudget
	defer func() {
		observation.Duration = time.Since(started)
		observation.Complete = complete
		observation.Failed = scanErr != nil
		if budget != nil {
			observation.Unchanged = budget.unchanged
			observation.BytesRead = budget.bytesRead
			observation.Batches = budget.batches
			observation.ReadDuration = budget.readDuration
			observation.WriteDuration = budget.writeDuration
		}
		runtime.observe(observation)
	}()
	if runtime.beforeTokenScan != nil {
		if err := runtime.beforeTokenScan(ctx); err != nil {
			return false, false, err
		}
	}
	if !continuation.loaded {
		loadStarted := time.Now()
		sessions, err := runtime.repository.ListLightSessionScans(ctx)
		observation.StoreDuration = time.Since(loadStarted)
		if err != nil {
			return false, false, err
		}
		runtime.indexParentPaths(sessions)
		continuation.sessions = sessions
		continuation.loaded = true
	}
	discoverer, err := logsource.NewConfirmedDiscoverer(home.Path, home.DeviceID, home.Inode)
	if err != nil {
		return false, false, err
	}
	inspector, err := discoverer.OpenBatchInspector()
	if err != nil {
		return false, false, err
	}
	defer func() {
		if err := inspector.VerifyHome(); err != nil {
			scanErr = errors.Join(scanErr, err)
		}
		if err := inspector.Close(); err != nil {
			scanErr = errors.Join(scanErr, err)
		}
	}()
	reader, err := logsource.NewConfirmedSnapshotReader(
		home.Path, home.DeviceID, home.Inode, DefaultTokenScanChunkBytes,
	)
	if err != nil {
		return false, false, err
	}
	sliceBytes := runtime.scanSliceBytes
	sliceTime := backgroundScanSliceTime
	if interactive {
		sliceBytes = interactiveScanSliceBytes
		sliceTime = interactiveScanSliceTime
	}
	budget = &scanSliceBudget{remaining: sliceBytes, deadline: time.Now().Add(sliceTime)}
	for continuation.index < len(continuation.sessions) {
		if err := ctx.Err(); err != nil {
			return published, false, err
		}
		if budget.exhausted() {
			return published, false, nil
		}
		current := continuation.sessions[continuation.index]
		observation.Sessions++
		if current.Session.RolloutPath != nil {
			sessionPublished, scanErr := runtime.scanSession(
				ctx, home, current, inspector, reader, budget, true,
			)
			published = published || sessionPublished
			if errors.Is(scanErr, errScanSliceExhausted) {
				// The checkpoint is durable. Give the next session its turn even
				// when this rollout is large or keeps growing; revisit it on the
				// next pass with a fresh snapshot.
				continuation.index++
				continuation.deferred = true
				return published, false, nil
			}
			if scanErr != nil && !recoverableSessionScanError(scanErr) {
				return published, false, scanErr
			}
			if scanErr != nil {
				changed, err := runtime.repository.SetLightScanState(ctx, home, current.Session, scanFailureState(scanErr), runtime.clock().UnixMilli())
				published = published || changed
				if err != nil {
					return published, false, err
				}
			}
		} else {
			changed, err := runtime.repository.SetLightScanState(ctx, home, current.Session, "deferred", runtime.clock().UnixMilli())
			published = published || changed
			if err != nil {
				return published, false, err
			}
		}
		continuation.index++
	}
	deferred := continuation.deferred
	continuation.reset()
	if !deferred {
		changed, err := runtime.repository.FinishLightScanPass(ctx, home, runtime.clock().UnixMilli())
		published = published || changed
		if err != nil {
			return published, false, err
		}
	}
	return published, !deferred, nil
}

func (runtime *Runtime) scanSession(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	current storelight.LightSessionScanSnapshot,
	discoverer rolloutInspector,
	reader *logsource.SnapshotReader,
	budget *scanSliceBudget,
	useCached bool,
) (bool, error) {
	var lastErr error
	changedRetries := 0
	for attempt := 0; attempt < maxSessionScanAttempts; attempt++ {
		var cached *storelight.LightSessionScanSnapshot
		if attempt == 0 && useCached {
			cached = &current
		}
		published, err := runtime.scanSessionOnce(ctx, home, current.Session, discoverer, reader, cached, budget)
		if err == nil {
			return published, nil
		}
		lastErr = err
		if errors.Is(err, storelight.ErrLightTokenConflict) {
			continue
		}
		if errors.Is(err, logsource.ErrChangedDuringScan) && changedRetries < maxChangedDuringScanRetries {
			changedRetries++
			continue
		}
		return published, err
	}
	return false, lastErr
}

func (runtime *Runtime) scanSessionOnce(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	session storelight.LightSessionMetadata,
	discoverer rolloutInspector,
	reader *logsource.SnapshotReader,
	cached *storelight.LightSessionScanSnapshot,
	budget *scanSliceBudget,
) (bool, error) {
	if cached == nil {
		cached = &storelight.LightSessionScanSnapshot{Session: session}
		pending, err := runtime.repository.PendingLightTokenScan(ctx, session.SessionID)
		if err == nil {
			cached.Pending = &pending
		} else if !errors.Is(err, storelight.ErrNotFound) {
			return false, err
		}
		active, err := runtime.repository.ActiveLightTokenScan(ctx, session.SessionID)
		if err == nil {
			cached.Active = &active
		} else if !errors.Is(err, storelight.ErrNotFound) {
			return false, err
		}
	}
	if strings.HasSuffix(*session.RolloutPath, ".jsonl.zst") {
		return runtime.scanCompressedSession(ctx, home, session, discoverer, reader, cached, budget)
	}
	// Only a head inspected by this runtime can skip the pagination probe.
	if cached.Pending == nil && cached.Active != nil &&
		cached.Active.Identity.Path == *session.RolloutPath && cached.Active.ParserVersion == throughput.ScanVersion(session.SpawnedAtMS()) {
		same, err := runtime.unchangedRollout(ctx, discoverer, *cached.Active)
		if err != nil {
			return false, err
		}
		if same {
			if budget != nil {
				budget.unchanged++
			}
			if session.ScanState == "complete" {
				return false, nil
			}
			return runtime.repository.SetLightScanState(ctx, home, session, "complete", runtime.clock().UnixMilli())
		}
	}
	prior := cached.Pending
	if prior == nil {
		prior = cached.Active
	}
	var previous *logsource.Snapshot
	if prior != nil && prior.Identity.Path == *session.RolloutPath && !isPageScan(prior.Identity.SourceFileID) {
		v := snapshotFromStoredScan(*prior)
		previous = &v
	} else if h := runtime.pageHistory[session.SessionID]; h != nil && h.headSnapshot.Path == *session.RolloutPath {
		previous = &h.headSnapshot
	}
	physical, err := discoverer.Inspect(ctx, *session.RolloutPath, previous)
	if err != nil {
		return false, err
	}
	return runtime.scanRolloutView(ctx, home, session, discoverer, reader, reader, physical, cached, budget)
}

func (runtime *Runtime) scanSessionData(ctx context.Context, home storelight.LightHomeIdentity, session storelight.LightSessionMetadata, current logsource.Snapshot, reader tokenRangeReader, cached *storelight.LightSessionScanSnapshot, budget *scanSliceBudget) (bool, error) {
	if cached.Pending != nil {
		return runtime.scanExistingPending(ctx, home, session, *cached.Pending, current, reader, budget)
	}
	identity := identityFromSnapshot(home, current)
	if cached.Active != nil {
		active := *cached.Active
		decision := DecideRefresh(
			checkpointFromStoredScan(active), homeIdentity(active.Identity.Home), fileIdentity(identity), throughput.ScanVersion(session.SpawnedAtMS()),
		)
		switch decision.Kind {
		case RefreshReuse:
			state := "complete"
			if pageCoverageMissing(reader) {
				state = "deferred"
			}
			return runtime.repository.SetLightScanState(ctx, home, session, state, runtime.clock().UnixMilli())
		case RefreshAppend:
			if reader.Decoded() {
				break
			}
			startedAtMS := runtime.clock().UnixMilli()
			generation, err := runtime.repository.StartLightTokenAppend(
				ctx, session.SessionID, identity, throughput.ScanVersion(session.SpawnedAtMS()), startedAtMS,
			)
			if err != nil {
				return false, err
			}
			pending := active
			pending.Generation = generation
			pending.Identity = identity
			pending.State = "building"
			pending.Checkpoint.Complete = false
			pending.UpdatedAtMS = startedAtMS
			return runtime.scanPending(ctx, session, pending, current, reader, budget)
		case RefreshRebuild:
			// A truncated or replaced head of unknown lineage cannot supersede
			// independently confirmed suffix facts.
			if pageCoverageMissing(reader) && strings.HasPrefix(active.Identity.SourceFileID, storelight.PageGapSourcePrefix) {
				return false, errPageHistory
			}
		case RefreshDefer:
			return false, storelight.ErrLightHomeFence
		}
	}
	startedAtMS := runtime.clock().UnixMilli()
	generation, err := runtime.repository.StartLightTokenRebuild(
		ctx, session.SessionID, identity, throughput.ScanVersion(session.SpawnedAtMS()), startedAtMS,
	)
	if err != nil {
		return false, err
	}
	pending := storelight.LightTokenScan{
		SessionID:     session.SessionID,
		Generation:    generation,
		Identity:      identity,
		ParserVersion: throughput.ScanVersion(session.SpawnedAtMS()),
		Checkpoint:    storelight.LightTokenCheckpoint{CurrentModelSource: attribution.SourceMissing},
		State:         "building",
		UpdatedAtMS:   startedAtMS,
	}
	return runtime.scanPending(ctx, session, pending, current, reader, budget)
}

func (runtime *Runtime) scanExistingPending(
	ctx context.Context,
	home storelight.LightHomeIdentity,
	session storelight.LightSessionMetadata,
	pending storelight.LightTokenScan,
	current logsource.Snapshot, reader tokenRangeReader, budget *scanSliceBudget,
) (bool, error) {
	var err error
	identity := identityFromSnapshot(home, current)
	if reader.Decoded() {
		generation, err := runtime.repository.RestartLightTokenPendingRebuild(ctx, session.SessionID, pending.Identity, identity, throughput.ScanVersion(session.SpawnedAtMS()), runtime.clock().UnixMilli())
		if err != nil {
			return false, err
		}
		pending, err = runtime.repository.PendingLightTokenScan(ctx, session.SessionID)
		if err != nil || pending.Generation != generation {
			return false, errors.Join(storelight.ErrLightTokenConflict, err)
		}
		return runtime.scanPending(ctx, session, pending, current, reader, budget)
	}
	decision := DecideRefresh(
		checkpointFromStoredScan(pending), homeIdentity(pending.Identity.Home), fileIdentity(identity), throughput.ScanVersion(session.SpawnedAtMS()),
	)
	switch decision.Kind {
	case RefreshReuse:
		return runtime.scanPending(ctx, session, pending, current, reader, budget)
	case RefreshAppend:
		if pendingNeedsIdentityUpdate(pending, identity) {
			if err := runtime.repository.UpdateLightTokenPendingIdentity(
				ctx, session.SessionID, pending.Identity, identity, throughput.ScanVersion(session.SpawnedAtMS()), runtime.clock().UnixMilli(),
			); err != nil {
				return false, err
			}
			pending, err = runtime.repository.PendingLightTokenScan(ctx, session.SessionID)
			if err != nil {
				return false, errors.Join(storelight.ErrLightTokenConflict, err)
			}
		}
		return runtime.scanPending(ctx, session, pending, current, reader, budget)
	case RefreshDefer:
		return false, storelight.ErrLightHomeFence
	case RefreshRebuild:
		generation, err := runtime.repository.RestartLightTokenPendingRebuild(
			ctx, session.SessionID, pending.Identity, identity, throughput.ScanVersion(session.SpawnedAtMS()), runtime.clock().UnixMilli(),
		)
		if err != nil {
			return false, err
		}
		pending, err = runtime.repository.PendingLightTokenScan(ctx, session.SessionID)
		if err != nil || pending.Generation != generation {
			return false, errors.Join(storelight.ErrLightTokenConflict, err)
		}
		return runtime.scanPending(ctx, session, pending, current, reader, budget)
	default:
		return false, storelight.ErrLightTokenConflict
	}
}

func pendingNeedsIdentityUpdate(pending storelight.LightTokenScan, identity storelight.LightRolloutIdentity) bool {
	return identity.SizeBytes != pending.Identity.SizeBytes ||
		identity.MTimeNS != pending.Identity.MTimeNS ||
		identity.FingerprintSHA256 != pending.Identity.FingerprintSHA256
}

func (runtime *Runtime) scanPending(
	ctx context.Context,
	metadata storelight.LightSessionMetadata,
	pending storelight.LightTokenScan,
	snapshot logsource.Snapshot,
	reader tokenRangeReader,
	slice *scanSliceBudget,
) (bool, error) {
	var evidence ParentCounters
	if metadata.ParentSessionID != nil && pending.Checkpoint.InputTokens == 0 && pending.Checkpoint.OutputTokens == 0 {
		id := *metadata.ParentSessionID
		runtime.pathsMu.RLock()
		path := runtime.parentPaths[id]
		runtime.pathsMu.RUnlock()
		if path != "" {
			home := pending.Identity.Home
			d, err := logsource.NewConfirmedDiscoverer(home.Path, home.DeviceID, home.Inode)
			if err != nil {
				return false, err
			}
			source, err := logsource.NewConfirmedSnapshotReader(home.Path, home.DeviceID, home.Inode, DefaultTokenScanChunkBytes)
			if err != nil {
				return false, err
			}
			evidence, err = runtime.parentCache.Load(ctx, id, path, d, source)
			if err != nil {
				return false, err
			}
		}
	}
	batchBytes := runtime.scanBatchBytes
	minimumBudget := snapshot.Fingerprint.PrefixBytes + 1
	if batchBytes < minimumBudget {
		batchBytes = minimumBudget
	}
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		if slice != nil {
			if slice.exhausted() || slice.remaining < minimumBudget {
				return false, errScanSliceExhausted
			}
			if batchBytes > slice.remaining {
				batchBytes = slice.remaining
			}
		}
		startOffset := pending.Checkpoint.DurableOffset
		readStarted := time.Now()
		scanResult, readResult, err := scanSnapshotBatch(ctx, reader, snapshot, pending, batchBytes, metadata, evidence)
		if slice != nil {
			slice.readDuration += time.Since(readStarted)
			slice.bytesRead += readResult.BytesRead
		}
		if err != nil {
			return false, err
		}
		if slice != nil {
			slice.remaining -= readResult.BytesRead
		}
		checkpoint := storelight.LightTokenCheckpoint{
			DurableOffset: scanResult.DurableOffset,
			Complete:      readResult.EOF && scanResult.Complete,
			InputTokens:   scanResult.State.Aggregates.Input, CachedInputTokens: scanResult.State.Aggregates.CachedInput,
			OutputTokens: scanResult.State.Aggregates.Output, ReasoningTokens: scanResult.State.Aggregates.Reasoning,
			LastRawInputTokens:        presentCounterPointer(scanResult.State.LastRaw.Input),
			LastRawInputPresent:       scanResult.State.LastRaw.Input.Present,
			LastRawCachedInputTokens:  presentCounterPointer(scanResult.State.LastRaw.CachedInput),
			LastRawCachedInputPresent: scanResult.State.LastRaw.CachedInput.Present,
			LastRawOutputTokens:       presentCounterPointer(scanResult.State.LastRaw.Output),
			LastRawOutputPresent:      scanResult.State.LastRaw.Output.Present,
			LastRawReasoningTokens:    presentCounterPointer(scanResult.State.LastRaw.Reasoning),
			LastRawReasoningPresent:   scanResult.State.LastRaw.Reasoning.Present,
			CounterEpoch:              scanResult.State.CounterEpoch,
			CurrentModelKey:           scanResult.State.CurrentModelKey,
			CurrentModelSource:        scanResult.State.CurrentModelSource,
			PhysicalBytesRead:         pending.Checkpoint.PhysicalBytesRead + readResult.BytesRead,
			LinesSeen:                 pending.Checkpoint.LinesSeen + scanResult.LinesSeen,
			CandidateLines:            pending.Checkpoint.CandidateLines + scanResult.CandidateLines,
			JSONDecoded:               pending.Checkpoint.JSONDecoded + scanResult.JSONDecoded,
		}
		checkpoint.LatestEventAtMS = latestLightEventAt(pending.Checkpoint.LatestEventAtMS, scanResult)
		batch := storelight.LightTokenBatch{
			SessionID: pending.SessionID, Generation: pending.Generation, Checkpoint: checkpoint,
			DailyDeltas: dailyDeltasToStore(scanResult.DailyDeltas), Activate: checkpoint.Complete, HistoryGap: pageCoverageMissing(reader),
			TimedDeltas:      timedDeltasToStore(scanResult.TokenDeltas),
			InvocationDeltas: invocationDeltasToStore(scanResult.InvocationDeltas),
			TurnEvents:       scanResult.TurnEvents,
			UpdatedAtMS:      runtime.clock().UnixMilli(),
		}
		writeStarted := time.Now()
		err = runtime.repository.CommitLightTokenBatch(ctx, batch)
		if slice != nil {
			slice.writeDuration += time.Since(writeStarted)
			slice.batches++
		}
		if err != nil {
			return false, err
		}
		if checkpoint.Complete {
			if runtime.batchCommitted != nil {
				active, _ := runtime.repository.ActiveLightTokenScan(ctx, pending.SessionID)
				runtime.batchCommitted(active)
			}
			return true, nil
		}
		pending.Checkpoint = batch.Checkpoint
		pending.UpdatedAtMS = batch.UpdatedAtMS
		if runtime.batchCommitted != nil {
			runtime.batchCommitted(pending)
		}
		if readResult.EOF {
			return false, nil
		}
		if pending.Checkpoint.DurableOffset == startOffset {
			if batchBytes >= int64(DefaultTokenScanMaxLine)+snapshot.Fingerprint.PrefixBytes {
				return false, errTokenScanLineTooLong
			}
			batchBytes *= 2
			if limit := int64(DefaultTokenScanMaxLine) + snapshot.Fingerprint.PrefixBytes; batchBytes > limit {
				batchBytes = limit
			}
			if slice != nil && slice.remaining < batchBytes {
				// A single JSONL line can exceed the normal slice size. It must
				// either advance once or hit the scanner's explicit line limit.
				slice.remaining = batchBytes
			}
			continue
		}
		if slice.exhausted() {
			return false, errScanSliceExhausted
		}
	}
}

func (runtime *Runtime) notifyRefreshCommitted() {
	if runtime.refreshCommitted != nil {
		runtime.refreshCommitted()
	}
}

func scanSnapshotBatch(
	ctx context.Context,
	reader tokenRangeReader,
	snapshot logsource.Snapshot,
	pending storelight.LightTokenScan,
	budget int64, metadata storelight.LightSessionMetadata, evidence ParentCounters,
) (ScanResult, logsource.SnapshotReadResult, error) {
	seed := ScanState{
		DurableOffset:      pending.Checkpoint.DurableOffset,
		CurrentModelKey:    pending.Checkpoint.CurrentModelKey,
		CurrentModelSource: pending.Checkpoint.CurrentModelSource,
		LastRaw:            lastRawFromCheckpoint(pending.Checkpoint),
		CounterEpoch:       pending.Checkpoint.CounterEpoch,
		Aggregates: TokenTotals{
			Input: pending.Checkpoint.InputTokens, CachedInput: pending.Checkpoint.CachedInputTokens,
			Output: pending.Checkpoint.OutputTokens, Reasoning: pending.Checkpoint.ReasoningTokens,
		},
	}
	options := TokenScannerOptions{SpawnedAtMS: metadata.SpawnedAtMS(), ParentCounters: evidence}
	scanner := NewTokenScanner(options)
	if pages, ok := reader.(*pageReader); ok {
		scanner.usePages(pages)
	}
	session := scanner.newSession(seed)
	readResult, readErr := reader.ReadGrowingLimited(
		ctx, snapshot, pending.Checkpoint.DurableOffset, budget,
		func(chunk []byte, _ bool) error {
			return session.feed(ctx, chunk)
		},
	)
	scanResult := session.finish()
	if readErr == nil && scanResult.pageGap {
		readErr = errPageHistory
	}
	if readErr != nil {
		return scanResult, readResult, readErr
	}
	return scanResult, readResult, nil
}

func identityFromSnapshot(home storelight.LightHomeIdentity, snapshot logsource.Snapshot) storelight.LightRolloutIdentity {
	identity := storelight.LightRolloutIdentity{
		Path: snapshot.Path, SourceFileID: snapshot.SourceFileID, Home: home,
		DeviceID: snapshot.Fingerprint.DeviceID, Inode: snapshot.Fingerprint.Inode,
		SizeBytes: snapshot.Fingerprint.SizeBytes, MTimeNS: snapshot.Fingerprint.MTimeNS,
		PrefixBytes: snapshot.Fingerprint.PrefixBytes, PrefixSHA256: snapshot.Fingerprint.PrefixSHA256,
		FingerprintSHA256: snapshot.Fingerprint.Digest,
	}
	if snapshot.Comparison != nil {
		identity.Comparison = &storelight.LightPrefixComparison{
			PrefixBytes: snapshot.Comparison.PrefixBytes, PrefixSHA256: snapshot.Comparison.PrefixSHA256,
		}
	}
	return identity
}

func snapshotFromStoredScan(scan storelight.LightTokenScan) logsource.Snapshot {
	kind := logsource.SourceKindSession
	if strings.Contains(scan.Identity.Path, string(filepath.Separator)+"archived_sessions"+string(filepath.Separator)) {
		kind = logsource.SourceKindArchivedSession
	}
	return logsource.Snapshot{
		SourceFileID: scan.Identity.SourceFileID, Provider: logsource.ProviderCodex, Kind: kind, Path: scan.Identity.Path,
		Fingerprint: logsource.Fingerprint{
			DeviceID: scan.Identity.DeviceID, Inode: scan.Identity.Inode, SizeBytes: scan.Identity.SizeBytes,
			MTimeNS: scan.Identity.MTimeNS, PrefixBytes: scan.Identity.PrefixBytes,
			PrefixSHA256: scan.Identity.PrefixSHA256, Digest: scan.Identity.FingerprintSHA256,
		},
	}
}

func checkpointFromStoredScan(scan storelight.LightTokenScan) *ScanCheckpoint {
	return &ScanCheckpoint{
		Home: homeIdentity(scan.Identity.Home), File: fileIdentity(scan.Identity), ParserVersion: scan.ParserVersion,
		DurableOffset: scan.Checkpoint.DurableOffset, Complete: scan.Checkpoint.Complete,
		HighWater: TokenTotals{
			Input: scan.Checkpoint.InputTokens, CachedInput: scan.Checkpoint.CachedInputTokens,
			Output: scan.Checkpoint.OutputTokens, Reasoning: scan.Checkpoint.ReasoningTokens,
		},
	}
}

func lastRawFromCheckpoint(checkpoint storelight.LightTokenCheckpoint) TokenCounterSnapshot {
	return TokenCounterSnapshot{
		Input:       optionalCounterFromStored(checkpoint.LastRawInputPresent, checkpoint.LastRawInputTokens),
		CachedInput: optionalCounterFromStored(checkpoint.LastRawCachedInputPresent, checkpoint.LastRawCachedInputTokens),
		Output:      optionalCounterFromStored(checkpoint.LastRawOutputPresent, checkpoint.LastRawOutputTokens),
		Reasoning:   optionalCounterFromStored(checkpoint.LastRawReasoningPresent, checkpoint.LastRawReasoningTokens),
	}
}

func optionalCounterFromStored(present bool, value *int64) OptionalCounter {
	if !present || value == nil {
		return OptionalCounter{}
	}
	return OptionalCounter{Value: *value, Present: true}
}

func presentCounterPointer(value OptionalCounter) *int64 {
	if !value.Present {
		return nil
	}
	cloned := value.Value
	return &cloned
}

func homeIdentity(value storelight.LightHomeIdentity) HomeIdentity {
	return HomeIdentity{Path: value.Path, DeviceID: value.DeviceID, Inode: value.Inode}
}

func fileIdentity(value storelight.LightRolloutIdentity) RolloutFileIdentity {
	identity := RolloutFileIdentity{
		Path: value.Path, DeviceID: value.DeviceID, Inode: value.Inode, SizeBytes: value.SizeBytes,
		MTimeNS: value.MTimeNS, PrefixBytes: value.PrefixBytes, PrefixSHA256: value.PrefixSHA256,
	}
	if value.Comparison != nil {
		identity.Comparison = &PrefixComparison{
			PrefixBytes: value.Comparison.PrefixBytes, PrefixSHA256: value.Comparison.PrefixSHA256,
		}
	}
	return identity
}

func dailyDeltasToStore(values []DailyTokenDelta) []storelight.LightTokenDailyDelta {
	output := make([]storelight.LightTokenDailyDelta, 0, len(values))
	for _, value := range values {
		day, err := time.Parse("2006-01-02", value.Day)
		if err != nil {
			continue
		}
		output = append(output, storelight.LightTokenDailyDelta{
			DayStartMS: day.UTC().UnixMilli(), InputTokens: value.Tokens.Input,
			CachedInputTokens: value.Tokens.CachedInput, OutputTokens: value.Tokens.Output,
			ReasoningTokens: value.Tokens.Reasoning,
		})
	}
	return output
}

func timedDeltasToStore(values []TimedTokenDelta) []storelight.LightTokenTimedDelta {
	output := make([]storelight.LightTokenTimedDelta, 0, len(values))
	for _, value := range values {
		var prior *string
		if value.Prior != nil {
			wire, _ := json.Marshal(value.Prior)
			prior = new(string(wire))
		}
		output = append(output, storelight.LightTokenTimedDelta{PriorUsage: prior,
			InclusiveReasoning: value.InclusiveReasoning,
			SourceOffset:       value.SourceOffset, ObservedAtMS: value.ObservedAtMS,
			ModelKey: value.ModelKey, ModelSource: value.ModelSource,
			InputTokens: value.Tokens.Input, CachedInputTokens: value.Tokens.CachedInput,
			OutputTokens: value.Tokens.Output, ReasoningTokens: value.Tokens.Reasoning,
		})
	}
	return output
}

func invocationDeltasToStore(values []InvocationDelta) []storelight.LightInvocationDelta {
	output := make([]storelight.LightInvocationDelta, 0, len(values))
	for _, value := range values {
		output = append(output, storelight.LightInvocationDelta{
			SourceOffset: value.SourceOffset, Ordinal: value.Ordinal, ObservedAtMS: value.ObservedAtMS,
			Kind: string(value.Kind), Name: value.Name, Source: string(value.Source),
			Outcome: string(value.Outcome), DurationMS: cloneInt64(value.DurationMS),
		})
	}
	return output
}

func latestLightEventAt(previous *int64, result ScanResult) *int64 {
	var latest *int64
	if previous != nil {
		value := *previous
		latest = &value
	}
	for _, delta := range result.TokenDeltas {
		if latest == nil || delta.ObservedAtMS > *latest {
			value := delta.ObservedAtMS
			latest = &value
		}
	}
	for _, delta := range result.InvocationDeltas {
		if latest == nil || delta.ObservedAtMS > *latest {
			value := delta.ObservedAtMS
			latest = &value
		}
	}
	return latest
}
