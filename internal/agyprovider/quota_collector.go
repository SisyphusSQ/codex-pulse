package agyprovider

import (
	"context"
	"errors"
	"sync"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

const (
	// DefaultQuotaMinRefresh 是 AGY 本机 LS 配额自动刷新的默认最小间隔。
	DefaultQuotaMinRefresh        = 5 * time.Minute
	defaultAGYFailureRetryBackoff = 30 * time.Second
	defaultAGYMaxObsPerWindow     = 256
)

// QuotaStore 持久化 AGY 配额池快照、观测点及 agy.ls_rpc 来源健康。
type QuotaStore interface {
	ReplaceAGYQuotaSnapshots(context.Context, string, []store.AGYQuotaSnapshot) error
	AGYQuotaSnapshots(context.Context, string) ([]store.AGYQuotaSnapshot, error)
	AppendAGYQuotaObservation(context.Context, store.AGYQuotaObservation, int) error
	AGYQuotaObservations(context.Context, string, string, string) ([]store.AGYQuotaObservation, error)
	UpsertAGYSourceStatus(context.Context, store.CursorSourceStatus) error
}

// QuotaSourceStatusReader 是可选的单行来源健康读接口，供 QuotaCurrent/QuotaPace 避免加载完整轨迹快照。
type QuotaSourceStatusReader interface {
	AGYSourceStatus(ctx context.Context, sourceKey string) (store.CursorSourceStatus, bool, error)
}

// QuotaObservationBatchReader 是可选的按账号批量读取观测点接口，消除多窗口 N+1 SQLite 查询。
type QuotaObservationBatchReader interface {
	AGYQuotaObservationsByScope(ctx context.Context, accountScope string) ([]store.AGYQuotaObservation, error)
}

// QuotaCollectorConfig 控制在线配额刷新。CLI 仅供默认 Home 的 LS 不可用时使用。
type QuotaCollectorConfig struct {
	CLI            func() *CLIQuotaClient
	MinimumRefresh time.Duration
	RetryBackoff   time.Duration
	Now            func() time.Time
	Enabled        func() bool
	MaxPerWindow   int
}

// OnlineRefreshClass 供 providerrefresh 对 AGY 在线配额组件做统一归类。
type OnlineRefreshClass struct {
	Disabled  bool
	Attempted bool
	Remote    bool
	Err       error
}

// GlobalRefreshReport 汇总 AGY 本地轨迹与本机 LS 配额刷新结果。
type GlobalRefreshReport struct {
	Local struct {
		Attempted bool
		Err       error
	}
	Quota OnlineRefreshClass
}

// QuotaCollector 仅接收同一来源前后账号一致的配额快照。
type QuotaCollector struct {
	client *LSClient
	store  QuotaStore
	config QuotaCollectorConfig

	// fetchMu 串行化网络采集与落盘写操作；mu 仅保护内存状态快照，绝不在网络 I/O 期间持锁。
	fetchMu sync.Mutex
	mu      sync.Mutex

	lastAttempt       time.Time
	lastSuccess       time.Time
	lastErr           error
	lastAccountScope  string
	lastAccountEmail  string
	lastAccountPlan   string
	lastAccountSeenAt time.Time
	onObservation     func()
}

// SetObservationNotifier 在账号观测完成持久化后唤醒上报。失败与节流不产生新证据。
func (c *QuotaCollector) SetObservationNotifier(notify func()) {
	c.mu.Lock()
	c.onObservation = notify
	c.mu.Unlock()
}

func NewQuotaCollector(client *LSClient, storeRepo QuotaStore, config QuotaCollectorConfig) (*QuotaCollector, error) {
	if client == nil || storeRepo == nil || config.MinimumRefresh < 0 {
		return nil, ErrCollector
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	if config.MaxPerWindow <= 0 {
		config.MaxPerWindow = defaultAGYMaxObsPerWindow
	}
	if config.RetryBackoff <= 0 {
		config.RetryBackoff = defaultAGYFailureRetryBackoff
	}
	if config.MinimumRefresh > 0 && config.RetryBackoff > config.MinimumRefresh {
		config.RetryBackoff = config.MinimumRefresh
	}
	return &QuotaCollector{
		client: client,
		store:  storeRepo,
		config: config,
	}, nil
}

func (c *QuotaCollector) isEnabled() bool {
	if c == nil {
		return false
	}
	if c.config.Enabled == nil {
		return true
	}
	return c.config.Enabled()
}

func (c *QuotaCollector) RefreshIfDue(ctx context.Context, force bool) OnlineRefreshClass {
	if c == nil || ctx == nil {
		return OnlineRefreshClass{Err: ErrCollector}
	}
	if !c.isEnabled() {
		return OnlineRefreshClass{Disabled: true}
	}

	c.fetchMu.Lock()
	defer c.fetchMu.Unlock()

	if !c.isEnabled() {
		return OnlineRefreshClass{Disabled: true}
	}

	now := c.config.Now()
	c.mu.Lock()
	if !force && !c.lastAttempt.IsZero() {
		cooldown := c.config.MinimumRefresh
		if c.lastErr != nil && c.config.RetryBackoff < cooldown {
			cooldown = c.config.RetryBackoff
		}
		if now.Sub(c.lastAttempt) < cooldown {
			c.mu.Unlock()
			return OnlineRefreshClass{Attempted: false}
		}
	}
	c.mu.Unlock()

	result, lsIdentity, err := c.client.fetchWithIdentity(ctx, force)
	var windows []NormalizedQuotaWindow
	fallbackErr := err
	if err == nil {
		windows = NormalizeOfficialQuotaPools(result.QuotaSummary, result.Status.ClientModelConfigs, now.UnixMilli())
		if len(windows) == 0 {
			fallbackErr = ErrLSUnavailable
		}
	}
	cli := c.fallbackCLI(ctx, fallbackErr)
	if cli != nil {
		result, err = cli.FetchAccountAndQuota(ctx)
		if err == nil && lsIdentity != "" && lsIdentity != result.Status.AccountIdentity() {
			err = ErrAccountMismatch
		}
	}
	if ctx.Err() != nil {
		return OnlineRefreshClass{Attempted: true, Remote: true, Err: ctx.Err()}
	}
	now = c.config.Now()
	atMS := now.UnixMilli()
	if err != nil {
		c.recordFailure(ctx, now, atMS, err)
		return OnlineRefreshClass{Attempted: true, Remote: true, Err: err}
	}

	accountIdentity := result.Status.AccountIdentity()
	accountScope := agyAccountScopeDigest(accountIdentity)
	sourceType := "ls_rpc"
	if cli != nil {
		// CLI 没有套餐名和模型映射，只能沿用同账号的已知套餐，不能覆盖目录证据。
		sourceType = "cli_usage"
		result.PlanType = c.knownPlan(ctx, accountScope)
		windows = NormalizeOfficialQuotaPools(result.QuotaSummary, nil, atMS)
		if len(windows) == 0 {
			c.recordFailure(ctx, now, atMS, ErrLSUnavailable)
			return OnlineRefreshClass{Attempted: true, Remote: true, Err: ErrLSUnavailable}
		}
	}

	var planPtr *string
	if result.PlanType != "" {
		p := result.PlanType
		planPtr = &p
	}

	snapshots := make([]store.AGYQuotaSnapshot, 0, len(windows))
	for _, w := range windows {
		used := w.UsedPercent
		snapshots = append(snapshots, store.AGYQuotaSnapshot{
			AccountScope:  accountScope,
			Generation:    atMS,
			PlanType:      planPtr,
			LimitID:       w.LimitID,
			LimitName:     w.LimitName,
			WindowKind:    w.WindowKind,
			WindowMinutes: w.WindowMinutes,
			UsedPercent:   &used,
			ResetsAtMS:    cloneInt64Ptr(w.ResetsAtMS),
			DataAsOfMS:    atMS,
			UpdatedAtMS:   atMS,
		})
	}

	sourceState := "available"
	coverageState := "exact"
	if len(snapshots) == 0 {
		// 空窗口不得伪报 available/exact，显式暴露 partial/unknown。
		sourceState = "partial"
		coverageState = "unknown"
	}

	if err := providercontrol.WriteWithCommit(ctx, func() error {
		if catalog, ok := c.store.(interface {
			RecordAGYCapacityCatalog(context.Context, string, string, int64, []reportingv1.CapacityModel) error
		}); ok && cli == nil {
			models := capacityModels(result, atMS)
			if err := catalog.RecordAGYCapacityCatalog(ctx, accountScope, result.PlanType, atMS, models); err != nil {
				return err
			}
		}
		if len(snapshots) > 0 {
			if err := c.store.ReplaceAGYQuotaSnapshots(ctx, accountScope, snapshots); err != nil {
				return err
			}
			for _, w := range windows {
				obs := store.AGYQuotaObservation{
					AccountScope: accountScope,
					LimitID:      w.LimitID,
					WindowKind:   w.WindowKind,
					ObservedAtMS: atMS,
					UsedPercent:  w.UsedPercent,
					ResetsAtMS:   cloneInt64Ptr(w.ResetsAtMS),
				}
				if err := c.store.AppendAGYQuotaObservation(ctx, obs, c.config.MaxPerWindow); err != nil {
					return err
				}
			}
		}
		return c.store.UpsertAGYSourceStatus(ctx, store.CursorSourceStatus{
			Provider:        "agy",
			SourceKey:       SourceLSRPC,
			SourceType:      sourceType,
			State:           sourceState,
			CoverageState:   coverageState,
			CheckpointKind:  "snapshot",
			RowCount:        int64(len(snapshots)),
			LastAttemptAtMS: atMS,
			LastSuccessAtMS: &atMS,
			UpdatedAtMS:     atMS,
		})
	}); err != nil {
		if ctx.Err() == nil {
			c.recordFailure(ctx, now, atMS, err)
		}
		return OnlineRefreshClass{Attempted: true, Remote: true, Err: err}
	}

	c.mu.Lock()
	c.lastAttempt = now
	c.lastSuccess = now
	c.lastErr = nil
	c.lastAccountScope = accountScope
	c.lastAccountEmail = result.Status.Email
	c.lastAccountPlan = result.PlanType
	c.lastAccountSeenAt = now
	notify := c.onObservation
	c.mu.Unlock()

	if len(snapshots) > 0 && notify != nil {
		notify()
	}
	return OnlineRefreshClass{Attempted: true, Remote: true}
}

func (c *QuotaCollector) recordFailure(ctx context.Context, now time.Time, atMS int64, err error) {
	c.mu.Lock()
	if errors.Is(err, ErrCLISignedOut) || errors.Is(err, ErrAccountMismatch) {
		c.lastAccountScope, c.lastAccountEmail, c.lastAccountPlan = "", "", ""
	}
	c.lastAttempt = now
	c.lastErr = err
	var lastSuccessPtr *int64
	if !c.lastSuccess.IsZero() {
		ms := c.lastSuccess.UnixMilli()
		lastSuccessPtr = &ms
	}
	c.mu.Unlock()

	code := "read_failed"
	if errors.Is(err, ErrLSNotFound) {
		code = "missing"
	}
	_ = providercontrol.WriteWithCommit(ctx, func() error {
		return c.store.UpsertAGYSourceStatus(ctx, store.CursorSourceStatus{
			Provider:        "agy",
			SourceKey:       SourceLSRPC,
			SourceType:      "ls_rpc",
			State:           "unavailable",
			CoverageState:   "unknown",
			CheckpointKind:  "snapshot",
			LastAttemptAtMS: atMS,
			LastSuccessAtMS: lastSuccessPtr,
			FailureCode:     &code,
			UpdatedAtMS:     atMS,
		})
	})
}

func (c *QuotaCollector) runtimeStatus() (enabled bool, activeScope string, lastAttemptMS *int64, lastSuccessMS *int64, stale bool, failureCode *string) {
	if c == nil {
		return false, "", nil, nil, true, nil
	}
	enabled = c.isEnabled()
	c.mu.Lock()
	defer c.mu.Unlock()
	activeScope = c.lastAccountScope
	if !c.lastAttempt.IsZero() {
		ms := c.lastAttempt.UnixMilli()
		lastAttemptMS = &ms
	}
	if !c.lastSuccess.IsZero() {
		ms := c.lastSuccess.UnixMilli()
		lastSuccessMS = &ms
	}
	if !enabled || c.lastErr != nil {
		stale = true
	}
	if c.lastErr != nil {
		code := "read_failed"
		if errors.Is(c.lastErr, ErrLSNotFound) {
			code = "missing"
		}
		failureCode = &code
	}
	return enabled, activeScope, lastAttemptMS, lastSuccessMS, stale, failureCode
}

func agyAccountScopeDigest(identity string) string {
	return digestString("agy-account:" + identity)
}
