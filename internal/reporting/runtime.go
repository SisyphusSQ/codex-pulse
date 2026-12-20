package reporting

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// Runtime has one serialized operation owner. Close cancels and joins its worker
// before closing reporting.db; no process or scheduler survives the owning App.
const syncCapabilitiesTTL = 5 * time.Minute

// operations 串行保护。只在完整一轮成功落盘后推进，重启时从全量校验恢复。
type codexSweep struct {
	partition, homeID string
	start             int64
	spawn             bool
	since, next       int64
}

type Runtime struct {
	codexSweep            codexSweep
	state                 *State
	source                Source
	ctx                   context.Context
	cancel                context.CancelFunc
	done                  chan struct{}
	shutdownDone          chan struct{}
	wake                  chan struct{}
	agyQuotaDirty         atomic.Bool
	initialRefreshPending atomic.Bool
	operations            sync.Mutex
	cycleMu               sync.Mutex
	cycleCancel           context.CancelFunc
	closeOnce             sync.Once
	closeErr              error
	version               string
	capsEndpoint          string
	capsCredential        string
	capsValue             syncCapabilities
	capsCheckedAt         time.Time
	lastStatusKey         string
}

func (r *Runtime) invalidateCapabilities() {
	r.capsEndpoint = ""
	r.capsCredential = ""
	r.capsCheckedAt = time.Time{}
}

func (r *Runtime) cachedSyncCapabilities(ctx context.Context, client *Client, cfg credentialSettings) (syncCapabilities, error) {
	if r.capsEndpoint == cfg.Endpoint && r.capsCredential == cfg.Credential && !r.capsCheckedAt.IsZero() && time.Since(r.capsCheckedAt) < syncCapabilitiesTTL {
		return r.capsValue, nil
	}
	caps, err := client.syncCapabilities(ctx, cfg.Credential)
	if err != nil {
		return syncCapabilities{}, err
	}
	r.capsEndpoint = cfg.Endpoint
	r.capsCredential = cfg.Credential
	r.capsValue = caps
	r.capsCheckedAt = time.Now()
	return caps, nil
}

func Start(state *State, source Source) *Runtime {
	return StartWithVersion(state, source, "development")
}
func StartWithVersion(state *State, source Source, version string) *Runtime {
	return StartAfterRefresh(state, source, version, nil)
}

// StartAfterRefresh lets the first automatic export see refreshed identities
// and usage. Pending uploads, full sync, explicit wakes and shutdown never wait.
func StartAfterRefresh(state *State, source Source, version string, ready <-chan struct{}) *Runtime {
	if version == "" {
		version = "development"
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runtime{version: version, state: state, source: source, ctx: ctx, cancel: cancel, done: make(chan struct{}), shutdownDone: make(chan struct{}), wake: make(chan struct{}, 1)}
	r.initialRefreshPending.Store(ready != nil)
	go r.run(ready)
	return r
}
func (r *Runtime) Status(ctx context.Context) (Status, error) {
	if r == nil || r.state == nil {
		return Status{State: "storage_unavailable", IntervalSeconds: DefaultIntervalSeconds}, nil
	}
	return r.state.Status(ctx)
}
func (r *Runtime) signal() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// AGYQuotaUpdated 只合并唤醒请求，配额采集不等待上报锁或网络。
func (r *Runtime) AGYQuotaUpdated() {
	r.agyQuotaDirty.Store(true)
	// 启动期间只记账，第一次 cycle 会消费。先写 dirty 再看等待标记，
	// 与 run 先清标记再消费的顺序配对，不丢失跨越启动边界的通知。
	if !r.initialRefreshPending.Load() {
		r.signal()
	}
}
func (r *Runtime) stopCycle() {
	r.cycleMu.Lock()
	if r.cycleCancel != nil {
		r.cycleCancel()
	}
	r.cycleMu.Unlock()
}
func (r *Runtime) Pair(ctx context.Context, request PairRequest) (Status, error) {
	if r == nil || r.state == nil {
		return Status{}, ErrUnavailable
	}
	r.stopCycle()
	r.operations.Lock()
	defer r.operations.Unlock()
	if r.ctx.Err() != nil {
		return Status{}, ErrUnavailable
	}
	client, err := NewClient(request.Endpoint, request.AllowHTTP)
	if err != nil {
		return Status{}, err
	}
	defer client.Close()
	paired, err := client.Pair(ctx, request.Code)
	if err != nil {
		return Status{}, err
	}
	cfg, err := r.state.settings(ctx)
	if err != nil {
		return Status{}, ErrUnavailable
	}
	cfg.Endpoint = client.endpoint
	cfg.ClientID = paired.ClientID
	cfg.Credential = paired.Credential
	cfg.AllowHTTP = request.AllowHTTP
	cfg.Enabled = false
	cfg.State = "disabled"
	cfg.LastAttemptAtMS = nil
	cfg.LastSuccessAtMS = nil
	if err := r.state.saveSettings(ctx, cfg); err != nil {
		return Status{}, ErrUnavailable
	}
	r.codexSweep = codexSweep{}
	r.invalidateCapabilities()
	return r.state.Status(ctx)
}
func (r *Runtime) Configure(ctx context.Context, request ConfigureRequest) (Status, error) {
	if r == nil || r.state == nil {
		return Status{}, ErrUnavailable
	}
	if request.IntervalSeconds < 15 || request.IntervalSeconds > 3600 || request.HistoryStartAtMS < 0 || request.HistoryStartAtMS > reportingv1.MaxTimestampMS {
		return Status{}, ErrSettings
	}
	r.stopCycle()
	r.operations.Lock()
	defer r.operations.Unlock()
	if r.ctx.Err() != nil {
		return Status{}, ErrUnavailable
	}
	cfg, err := r.state.settings(ctx)
	if err != nil {
		return Status{}, ErrUnavailable
	}
	if request.Enabled && (cfg.Credential == "" || cfg.Endpoint == "") {
		return Status{}, ErrReconnect
	}
	status, err := r.state.Status(ctx)
	if err != nil {
		return Status{}, ErrUnavailable
	}
	if request.HistoryStartAtMS != cfg.HistoryStartAtMS {
		present, err := r.state.hasExport(ctx, cfg.partition())
		if err != nil {
			return Status{}, ErrUnavailable
		}
		if present {
			return Status{}, ErrSettings
		}
	}
	if request.HistoryStartAtMS != cfg.HistoryStartAtMS && status.PendingBatches > 0 && !request.ClearPending {
		return Status{}, ErrPending
	}
	if request.ClearPending {
		r.codexSweep = codexSweep{}
		if err := r.state.clearPending(ctx, cfg.partition()); err != nil {
			return Status{}, ErrUnavailable
		}
	}
	if request.Enabled || request.HistoryStartAtMS != cfg.HistoryStartAtMS || request.ClearPending {
		if err := r.state.resetCursors(ctx, cfg.partition()); err != nil {
			return Status{}, ErrUnavailable
		}
	}
	cfg.Enabled = request.Enabled
	cfg.IntervalSeconds = request.IntervalSeconds
	cfg.HistoryStartAtMS = request.HistoryStartAtMS
	if !cfg.Enabled {
		cfg.State = "disabled"
	} else if cfg.State != "reconnect_required" && cfg.State != "protocol_rejected" {
		cfg.State = "ready"
	}
	if err := r.state.saveSettings(ctx, cfg); err != nil {
		return Status{}, ErrUnavailable
	}
	r.invalidateCapabilities()
	r.signal()
	return r.state.Status(ctx)
}
func (r *Runtime) SyncNow(ctx context.Context) (Status, error) {
	if r == nil || r.state == nil {
		return Status{}, ErrUnavailable
	}
	r.operations.Lock()
	defer r.operations.Unlock()
	if r.ctx.Err() != nil {
		return Status{}, ErrUnavailable
	}
	status, err := r.Status(ctx)
	if err != nil {
		return Status{}, ErrUnavailable
	}
	if !status.Enabled {
		return status, ErrSettings
	}
	if status.State == "reconnect_required" {
		return status, ErrReconnect
	}
	partition := credentialSettings{Endpoint: status.Endpoint, ClientID: status.ClientID}.partition()
	if err := r.state.resetCursors(ctx, partition); err != nil {
		return Status{}, ErrUnavailable
	}
	if err := r.state.resetRetries(ctx, partition); err != nil {
		return Status{}, ErrUnavailable
	}
	r.invalidateCapabilities()
	if status.State == "protocol_rejected" {
		// 用户显式重试允许修复后的导出器重新运行；自动调度仍暂停协议拒绝，
		// 已提交的队列正文和配对不变，中心再次拒绝时会重新进入暂停状态。
		cfg, err := r.state.settings(ctx)
		if err != nil {
			return Status{}, ErrUnavailable
		}
		cfg.State = "ready"
		if err := r.state.saveSettings(ctx, cfg); err != nil {
			return Status{}, ErrUnavailable
		}
		status.State = cfg.State
	}
	r.signal()
	return status, nil
}
func (r *Runtime) Close(ctx context.Context) error {
	if r == nil || r.state == nil {
		return nil
	}
	r.closeOnce.Do(func() {
		r.cancel()
		r.stopCycle()
		go func() {
			<-r.done
			r.operations.Lock()
			defer r.operations.Unlock()
			r.closeErr = r.state.Close(context.Background())
			close(r.shutdownDone)
		}()
	})
	select {
	case <-r.shutdownDone:
		return r.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (r *Runtime) run(ready <-chan struct{}) {
	defer close(r.done)
	delay := time.Duration(0)
	if ready != nil {
		if status, err := r.state.Status(r.ctx); err == nil && status.Enabled && status.PendingBatches == 0 && status.FullSyncState != "running" {
			// 一次性上限，慢来源或离线服务不会持续阻塞首轮同步。
			delay = 5 * time.Second
		}
	}
	retry := time.Second
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-r.wake:
		case <-ready:
		case <-timer.C:
		}
		if ready != nil {
			ready = nil
			r.initialRefreshPending.Store(false)
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		r.operations.Lock()
		cfg, err := r.state.settings(r.ctx)
		again := false
		if err == nil && cfg.Enabled && cfg.State != "reconnect_required" && cfg.State != "protocol_rejected" {
			ctx, cancel := context.WithTimeout(r.ctx, 60*time.Second)
			r.cycleMu.Lock()
			r.cycleCancel = cancel
			r.cycleMu.Unlock()
			again, err = r.cycle(ctx, cfg)
			cancel()
			r.cycleMu.Lock()
			r.cycleCancel = nil
			r.cycleMu.Unlock()
		}
		r.operations.Unlock()
		if r.ctx.Err() != nil {
			return
		}
		delay, retry = nextCycleDelay(cfg.IntervalSeconds, retry, again, err)
		timer.Reset(delay)
	}
}

func nextCycleDelay(interval int64, retry time.Duration, again bool, err error) (time.Duration, time.Duration) {
	if errors.Is(err, ErrBatchDeferred) || errors.Is(err, ErrBatchRejected) || errors.Is(err, ErrProcessing) || errors.Is(err, ErrPublicationFailed) {
		return min(5*time.Second, time.Duration(interval)*time.Second), time.Second
	}
	// 不可用来源仍保留错误和未完成状态，但不能拖慢其他来源已就绪的分页。
	// cycle 遇到传输、存储或协议等实际失败时会清除 again，继续沿用退避。
	if again && (err == nil || errors.Is(err, store.ErrReportingSource)) {
		return time.Second, time.Second
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		return retry, min(retry*2, 5*time.Minute)
	}
	delay := time.Duration(interval) * time.Second
	if delay <= 0 {
		delay = time.Duration(DefaultIntervalSeconds) * time.Second
	}
	return delay, time.Second
}
func finiteState(err error) string {
	switch {
	case errors.Is(err, ErrProcessing):
		return "processing"
	case errors.Is(err, ErrPublicationFailed):
		return "publication_failed"
	case errors.Is(err, ErrBatchDeferred), errors.Is(err, ErrBatchRejected):
		return "partial"
	case errors.Is(err, ErrReconnect):
		return "reconnect_required"
	case errors.Is(err, ErrProtocol):
		return "protocol_rejected"
	case errors.Is(err, ErrQueueFull):
		return "queue_full"
	case errors.Is(err, store.ErrReportingBudget):
		return "source_budget_exceeded"
	case errors.Is(err, ErrTransport), errors.Is(err, context.DeadlineExceeded):
		return "offline"
	case errors.Is(err, store.ErrReportingSource):
		return "source_unavailable"
	default:
		return "storage_unavailable"
	}
}

// cycle 将来源错误限定在该 Provider，最新额度不依赖 Session 和历史游标。
func (r *Runtime) cycle(ctx context.Context, cfg credentialSettings) (again bool, returnErr error) {
	// 新观测可能补齐过去一段时间的账号证据。先使这个任务到期，再读本轮身份。
	// 持久化到期状态保证历史分页或上传被打断后，下一轮仍可继续。
	if r.agyQuotaDirty.Swap(false) {
		if err := r.state.markAGYUsageDue(ctx, cfg.partition()); err != nil {
			r.agyQuotaDirty.Store(true)
			return false, ErrUnavailable
		}
	}
	now := time.Now().UnixMilli()
	cfg.LastAttemptAtMS = &now
	defer func() {
		if errors.Is(returnErr, context.Canceled) || r.ctx.Err() != nil {
			return
		}
		if returnErr != nil {
			if errors.Is(returnErr, ErrReconnect) || errors.Is(returnErr, ErrProtocol) {
				r.invalidateCapabilities()
			}
			cfg.State = finiteState(returnErr)
		}
		if err := r.state.saveSettings(r.ctx, cfg); err != nil {
			returnErr = ErrUnavailable
		}
	}()
	client, err := NewClient(cfg.Endpoint, cfg.AllowHTTP)
	if err != nil {
		return false, err
	}
	defer client.Close()
	var deferred error
	var caps syncCapabilities
	drain := func(limit int, priority ...int) error {
		started := time.Now()
		for range limit {
			if len(priority) == 0 && time.Since(started) >= 20*time.Second {
				deferred = ErrBatchDeferred
				break
			}
			item, err := r.state.nextCompatible(ctx, cfg.partition(), caps.OpenCodeSummary, priority...)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				break
			}
			if err != nil {
				return err
			}
			// Outbox bodies are generated JSON. An exact unescaped field name cannot match a title string.
			if !caps.CodexRolloutPages && bytes.Contains(item.Body, []byte(`"basis":"matched_rollout_page"`)) {
				return ErrProtocol
			}
			if !caps.CodexOwnership && bytes.Contains(item.Body, []byte(`"codex_ownership":`)) {
				return ErrProtocol
			}
			receipt, err := client.Upload(ctx, cfg.Credential, item)
			if err != nil {
				if errors.Is(err, ErrBatchRejected) || errors.Is(err, ErrProcessing) || errors.Is(err, ErrPublicationFailed) || (item.SourceKey != "" && errors.Is(err, ErrTransport)) {
					if e := r.state.deferBatch(ctx, item, err); e != nil {
						return e
					}
					if deferred == nil || errors.Is(err, ErrPublicationFailed) {
						deferred = err
					}
					continue
				}
				return err
			}
			if err := r.state.Ack(ctx, item, receipt); err != nil {
				return err
			}
			success := time.Now().UnixMilli()
			cfg.LastSuccessAtMS = &success
		}
		return nil
	}
	cfg.State = "ready"
	sourceErrors, err := r.state.pendingFailures(ctx, cfg.partition())
	if err != nil {
		return false, err
	}
	unavailableProviders := map[string]bool{}
	missing := false
	retryRequired := false
	record := func(provider string, err error) {
		if errors.Is(err, store.ErrReportingProviderDisabled) {
			return
		}
		if errors.Is(err, store.ErrReportingSource) {
			missing = true
		}
		if err != nil {
			retryRequired = retryRequired || !errors.Is(err, store.ErrReportingSource)
			sourceErrors[provider] = err
			if returnErr == nil {
				returnErr = err
			}
		}
	}
	providers := reportingv1.ProviderIDs()
	var participationByProvider map[string]participation
	var generation uint64
	exporter, _ := r.source.(*Exporter)
	if exporter != nil && exporter.providers != nil {
		generation = exporter.providers.Generation()
		participationByProvider, err = exporter.participation(ctx)
		if err != nil {
			return false, err
		}
	}
	// 轻量检查只判断状态，实际发送时才需要查询覆盖区间。
	readStatus := func(provider string, coverage bool) (reportingv1.DeviceStatus, error) {
		if participationByProvider[provider] == absent {
			return reportingv1.DeviceStatus{Provider: provider, Status: "source_unavailable"}, nil
		}
		if exporter != nil {
			return exporter.status(ctx, provider, cfg.HistoryStartAtMS, coverage)
		}
		return r.source.Status(ctx, provider, cfg.HistoryStartAtMS)
	}
	// 单轮 cycle 顶部统一同步一次账号身份，避免跨 Provider / 多分页重复读取与写事务。
	if capturer, ok := r.source.(interface{ CaptureIdentities(context.Context) error }); ok {
		if err := capturer.CaptureIdentities(ctx); err == nil {
			ctx = withIdentitiesCaptured(ctx)
		} else if !errors.Is(err, store.ErrReportingSource) && !errors.Is(err, store.ErrReportingProviderDisabled) {
			record("codex", err)
		}
	}
	var capsErr error
	_, hasPaidCredits := r.source.(interface {
		PaidCreditFacts(context.Context, int64) ([]FactsGroup, error)
	})
	agyUsage, hasAGYAccountUsage := r.source.(interface {
		ExportAGYAccountUsage(context.Context, string, int64) (bool, error)
	})
	if hasPaidCredits || hasAGYAccountUsage {
		caps, capsErr = r.cachedSyncCapabilities(ctx, client, cfg)
		if errors.Is(capsErr, ErrReconnect) || errors.Is(capsErr, ErrProtocol) {
			// 中心要求重新配对或拒绝协议，不能再用同一凭据上传或覆盖暂停原因。
			return false, capsErr
		}
		if capsErr != nil {
			// 能力查询的连接和鉴权错误属于中心连接，不能写进 Provider 的协议状态。
			returnErr = capsErr
		}
	}
	sessionProviders := providers
	openCodeUnsupported := false
	if !caps.OpenCodeSummary {
		if capsErr == nil && (hasPaidCredits || hasAGYAccountUsage) {
			delete(sourceErrors, reportingv1.OpenCodeProvider)
			openCodeStatus, err := readStatus(reportingv1.OpenCodeProvider, false)
			if err != nil {
				record(reportingv1.OpenCodeProvider, err)
			}
			openCodeUnsupported = openCodeStatus.Status != "disabled" && (openCodeStatus.CollectedAtMS != nil || participationByProvider[reportingv1.OpenCodeProvider] == unavailable)
		}
		sessionProviders = slices.DeleteFunc(slices.Clone(providers), func(provider string) bool {
			return provider == reportingv1.OpenCodeProvider
		})
	}
	for _, err := range sourceErrors {
		deferred = err
	}
	providers = slices.DeleteFunc(slices.Clone(providers), func(provider string) bool {
		return provider == reportingv1.OpenCodeProvider
	})
	if source, ok := r.source.(interface {
		PaidCreditFacts(context.Context, int64) ([]FactsGroup, error)
	}); ok && capsErr == nil && caps.PaidCredits && participationByProvider["codex"] == participating {
		groups, e := source.PaidCreditFacts(ctx, cfg.HistoryStartAtMS)
		if e == nil {
			_, e = r.state.EnqueueFactGroups(ctx, cfg.partition(), groups, -2)
		}
		record("codex", e)
	}
	if current, ok := r.source.(interface {
		CurrentFacts(context.Context, string, int64) (ExportFactsPage, error)
	}); ok {
		for _, provider := range providers {
			if participationByProvider[provider] != participating {
				continue
			}
			page, err := current.CurrentFacts(ctx, provider, cfg.HistoryStartAtMS)
			if errors.Is(err, store.ErrReportingProviderDisabled) {
				continue
			}
			if errors.Is(err, store.ErrReportingSource) {
				missing = true
				unavailableProviders[provider] = true
				continue
			}
			if err != nil {
				record(provider, err)
				continue
			}
			_, err = r.state.EnqueueFactGroups(ctx, cfg.partition(), page.Groups, -2)
			record(provider, err)
		}
	}
	if err := drain(32, -2); err != nil {
		return false, err
	}
	if usage, ok := r.source.(interface {
		ExportAccountUsage(context.Context, string, int64) (bool, error)
	}); ok && capsErr == nil && caps.CodexSpawnUsage && participationByProvider["codex"] == participating {
		more, err := r.periodicExport(ctx, cfg, now, "codex-account-usage", usage.ExportAccountUsage)
		again = again || more
		if !errors.Is(err, store.ErrReportingSource) {
			record("codex", err)
		}
	}
	if hasAGYAccountUsage && capsErr == nil && caps.MultiProviderAccountUsage && participationByProvider["agy"] == participating {
		more, err := r.periodicExport(ctx, cfg, now, "agy-account-usage", agyUsage.ExportAGYAccountUsage)
		again = again || more
		if !errors.Is(err, store.ErrReportingSource) {
			record("agy", err)
		}
	}
	if capsErr == nil && caps.AccountUsageWindowsV2 && caps.CodexSpawnUsage && participationByProvider["codex"] == participating {
		if usage, ok := r.source.(interface {
			ExportCodexWindowUsage(context.Context, string, int64) (bool, error)
		}); ok {
			more, err := r.periodicExport(ctx, cfg, now, "codex-window-history-v2", usage.ExportCodexWindowUsage)
			again = again || more
			if !errors.Is(err, store.ErrReportingSource) {
				record("codex", err)
			}
		}
	}
	if capsErr == nil && caps.CapacityEvidence {
		if exporter, ok := r.source.(interface {
			ExportCapacityEvidence(context.Context, string, string, int64) error
		}); ok {
			for _, provider := range []string{"codex", "agy"} {
				if participationByProvider[provider] != participating || provider == "codex" && !caps.CodexSpawnUsage {
					continue
				}
				_, err := r.periodicExport(ctx, cfg, now, "capacity:"+provider, func(ctx context.Context, partition string, start int64) (bool, error) {
					return false, exporter.ExportCapacityEvidence(ctx, partition, provider, start)
				})
				if !errors.Is(err, store.ErrReportingSource) {
					record(provider, err)
				}
			}
		}
	}
	for _, provider := range providers {
		if participationByProvider[provider] != participating {
			continue
		}
		more, unavailable, err := r.exportFacts(ctx, cfg, provider, now)
		again = again || more
		missing = missing || unavailable
		unavailableProviders[provider] = unavailableProviders[provider] || unavailable
		record(provider, err)
	}
	for _, provider := range sessionProviders {
		switch participationByProvider[provider] {
		case absent:
			continue
		case unavailable:
			missing = true
			unavailableProviders[provider] = true
			continue
		}
		if provider == reportingv1.OpenCodeProvider {
			facts, err := readStatus(provider, false)
			if err != nil {
				record(provider, err)
				continue
			}
			if facts.CollectedAtMS == nil || facts.Status == "disabled" {
				continue
			}
		}
		more, unavailable, err := r.exportSessions(ctx, cfg, provider, now, caps.CodexSpawnUsage)
		again = again || more
		missing = missing || unavailable
		unavailableProviders[provider] = unavailableProviders[provider] || unavailable
		record(provider, err)
	}
	if missing {
		cfg.State = "partial"
	}
	if openCodeUnsupported {
		cfg.State = "opencode_center_unsupported"
	}
	status, err := r.state.Status(ctx)
	if err != nil {
		return false, ErrUnavailable
	}
	cursor, err := r.state.cursor(ctx, cfg.partition(), "status", "device")
	if err != nil {
		return false, ErrUnavailable
	}
	// 是否阻塞全量任务每轮独立判断，不能因为省略重复心跳而提前完成。
	send := cursor.NextDueAtMS <= now || r.lastStatusKey == ""
	all := providers
	if caps.OpenCodeSummary {
		all = append(slices.Clone(providers), reportingv1.OpenCodeProvider)
	}
	statuses := make([]reportingv1.DeviceStatus, 0, len(all))
	keyParts := []string{cfg.partition(), status.FullSyncState}
	for _, provider := range all {
		facts, err := readStatus(provider, send)
		if err != nil {
			record(provider, err)
			facts = reportingv1.DeviceStatus{Provider: provider, Status: "source_unavailable"}
		}
		optional := participationByProvider[provider] == absent
		blocked := unavailableProviders[provider] && facts.Status != "disabled" ||
			facts.Status == "source_unavailable" && (provider != reportingv1.OpenCodeProvider || participationByProvider != nil)
		if blocked && !optional && status.FullSyncState == "running" {
			record(provider, store.ErrReportingSource)
		}
		facts.Provider = provider
		facts.Version = r.version
		facts.PendingBatches = status.PendingBatches
		facts.SyncState = "ready"
		if !optional && facts.Status != "disabled" && (unavailableProviders[provider] || facts.Status == "source_unavailable") {
			facts.SyncState = "source_unavailable"
		} else if provider == reportingv1.OpenCodeProvider && facts.Status == "partial" {
			facts.SyncState = "partial"
		}
		if err := sourceErrors[provider]; err != nil {
			facts.SyncState = finiteState(err)
		}
		facts.SyncCheckedAtMS = &now
		facts.FullSyncState = status.FullSyncState
		statuses = append(statuses, facts)
		keyParts = append(keyParts, provider, facts.Status, facts.SyncState)
	}
	key := reportingv1.Key(keyParts...)
	publish := send || r.lastStatusKey != key
	if publish && !send && exporter != nil {
		for i := range statuses {
			st := &statuses[i]
			if st.CollectedAtMS == nil {
				continue
			}
			full, err := readStatus(st.Provider, true)
			if err != nil {
				record(st.Provider, err)
				publish = false
				break
			}
			if full.Status != st.Status {
				// 两次读取不在同一快照。继续投递已入队事实，下轮重新收集状态。
				again, publish = true, false
				break
			}
			st.CollectedAtMS = full.CollectedAtMS
			st.CoverageStartMS, st.CoverageEndMS = full.CoverageStartMS, full.CoverageEndMS
		}
	}
	if publish {
		groups := []FactsGroup{{Key: reportingv1.Key("device-status"), Batch: reportingv1.Batch{Status: statuses[:len(providers)]}}}
		if caps.OpenCodeSummary {
			groups = append(groups, FactsGroup{Key: reportingv1.Key("device-status", reportingv1.OpenCodeProvider), Batch: reportingv1.Batch{Status: statuses[len(providers):]}})
		}
		if _, err := r.state.EnqueueFactGroups(ctx, cfg.partition(), groups, -2); err != nil {
			return false, err
		}
		cursor.NextDueAtMS = now + cfg.IntervalSeconds*1000
		if err := r.state.saveCursor(ctx, cursor); err != nil {
			return false, ErrUnavailable
		}
		r.lastStatusKey = key
	}
	if err := drain(32, -2); err != nil {
		return false, err
	}
	if err := drain(32); err != nil {
		return false, err
	}
	if deferred != nil {
		if errors.Is(deferred, ErrTransport) {
			return false, ErrBatchDeferred
		}
		return false, deferred
	}
	pending, err := r.state.Status(ctx)
	if err != nil {
		return false, ErrUnavailable
	}
	if pending.PendingBatches > 0 {
		_, eligible := r.state.nextCompatible(ctx, cfg.partition(), caps.OpenCodeSummary)
		again = again || eligible == nil
	}
	if exporter != nil && exporter.providers != nil && generation != exporter.providers.Generation() {
		again = true
	}
	if returnErr == nil && !again && !openCodeUnsupported && pending.PendingBatches == 0 {
		if err := r.state.finishFullSync(ctx, cfg.partition()); err != nil {
			return false, ErrUnavailable
		}
		if pending.FullSyncState == "running" {
			again = true
		}
	}
	return again && !retryRequired, returnErr
}

// A fast wake for another exporter does not restart a finished sweep. Manual
// sync and full sync reset these deadlines together with the existing cursors.
func (r *Runtime) periodicExport(ctx context.Context, cfg credentialSettings, now int64, job string, export func(context.Context, string, int64) (bool, error)) (bool, error) {
	cursor, err := r.state.cursor(ctx, cfg.partition(), "export-schedule", job)
	if err != nil {
		return false, ErrUnavailable
	}
	if cursor.NextDueAtMS > now {
		return false, nil
	}
	more, err := export(ctx, cfg.partition(), cfg.HistoryStartAtMS)
	if more || err != nil && !errors.Is(err, store.ErrReportingSource) {
		return more, err
	}
	cursor.NextDueAtMS = time.Now().UnixMilli() + cfg.IntervalSeconds*1000
	if saveErr := r.state.saveCursor(ctx, cursor); saveErr != nil {
		return false, ErrUnavailable
	}
	return false, err
}

func (r *Runtime) exportFacts(ctx context.Context, cfg credentialSettings, provider string, now int64) (bool, bool, error) {
	partition, err := r.source.FactsPartition(ctx, provider)
	if errors.Is(err, store.ErrReportingSource) {
		return false, !errors.Is(err, store.ErrReportingProviderDisabled), nil
	}
	if err != nil {
		return false, false, err
	}
	cursor, err := r.state.cursor(ctx, cfg.partition(), "quota:"+provider, partition)
	if err != nil {
		return false, false, ErrUnavailable
	}
	if cursor.NextDueAtMS > now {
		return false, false, nil
	}
	page, err := r.source.Facts(ctx, provider, cursor.After, cfg.HistoryStartAtMS)
	if errors.Is(err, store.ErrReportingSource) {
		return false, !errors.Is(err, store.ErrReportingProviderDisabled), nil
	}
	if err != nil {
		return false, false, err
	}
	if page.Partition != partition {
		return false, true, nil
	}
	changed, err := r.state.EnqueueFactGroups(ctx, cfg.partition(), page.Groups)
	if err != nil {
		return false, false, err
	}
	if page.Done {
		cursor.After = ""
		cursor.NextDueAtMS = now + cfg.IntervalSeconds*1000
	} else {
		if page.Next == "" || page.Next == cursor.After {
			return false, false, ErrProtocol
		}
		cursor.After = page.Next
		changed = true
	}
	if err := r.state.saveCursor(ctx, cursor); err != nil {
		return false, false, ErrUnavailable
	}
	return changed, false, nil
}
func (r *Runtime) exportSessions(ctx context.Context, cfg credentialSettings, provider string, now int64, spawnSupported bool) (again, missing bool, err error) {
	homeID, err := r.source.Partition(ctx, provider)
	if errors.Is(err, store.ErrReportingSource) {
		return false, !errors.Is(err, store.ErrReportingProviderDisabled), nil
	}
	if err != nil {
		return false, false, err
	}
	cursor, err := r.state.cursor(ctx, cfg.partition(), provider, homeID)
	if err != nil {
		return false, false, ErrUnavailable
	}
	if cursor.NextDueAtMS > now {
		return false, false, nil
	}
	var page ExportPage
	exporter, incremental := r.source.(*Exporter)
	incremental = incremental && provider == "codex"
	if incremental {
		s := &r.codexSweep
		if s.partition != cfg.partition() || s.homeID != homeID || s.start != cfg.HistoryStartAtMS || s.spawn != spawnSupported {
			*s = codexSweep{partition: cfg.partition(), homeID: homeID, start: cfg.HistoryStartAtMS, spawn: spawnSupported}
		}
		page, err = exporter.page(ctx, provider, cursor.After, cfg.HistoryStartAtMS, s)
		if err == nil && cursor.After == "" {
			s.next = page.codexNextRevision
		}
	} else {
		page, err = r.source.Page(ctx, provider, cursor.After, cfg.HistoryStartAtMS)
	}
	if errors.Is(err, store.ErrReportingSource) {
		return false, !errors.Is(err, store.ErrReportingProviderDisabled), nil
	}
	if err != nil {
		return false, false, err
	}
	cursor.Authority = cursor.Authority && page.Authority
	for _, snap := range page.Sessions {
		if !spawnSupported && (snap.CodexUsageVersion != 0 || snap.ParentSessionKey != "") {
			return false, false, ErrProtocol
		}
		if snap.HomeID != homeID {
			return false, false, store.ErrReportingSource
		}
		snap.HistoryStartAtMS = cfg.HistoryStartAtMS
		if err := r.state.Enqueue(ctx, cfg.partition(), cursor.Sweep, snap); err != nil {
			return false, false, err
		}
	}
	if len(page.Sessions) > 0 {
		if page.Next == "" || page.Next == cursor.After {
			return false, false, ErrProtocol
		}
		cursor.After = page.Next
		again = true
	} else {
		// Codex 的元数据列表可能遗漏会话，完整 Token 扫描不证明源文件被明确删除。
		if cursor.Authority && provider != "codex" {
			removed, err := r.state.removed(ctx, cfg.partition(), provider, homeID, cursor.Sweep)
			if err != nil {
				return false, false, err
			}
			for _, snap := range removed {
				snap.CollectedAtMS = now
				if err := r.state.Enqueue(ctx, cfg.partition(), cursor.Sweep, snap); err != nil {
					return false, false, err
				}
			}
			if len(removed) == 128 {
				return true, false, nil
			}
		}
		cursor.After = ""
		cursor.Sweep = uuid.NewString()
		cursor.Authority = true
		cursor.NextDueAtMS = now + cfg.IntervalSeconds*1000
	}
	if err := r.state.saveCursor(ctx, cursor); err != nil {
		return false, false, ErrUnavailable
	}
	if incremental && !again {
		r.codexSweep.since = r.codexSweep.next
		r.codexSweep.next = 0
	}
	return again, false, nil
}
