package providerquery

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// SnapshotCache 封装多 Provider 查询服务的共享快照缓存、并发去重加载、操作门禁与命名异步刷新队列。
type SnapshotCache[S any] struct {
	provider        string
	disabled        bool
	readSnapshot    func(context.Context) (S, error)
	bootstrap       func(context.Context) error
	snapshotMu      sync.RWMutex
	snapshotLoadMu  sync.Mutex
	snapshotCache   *S
	snapshotEpoch   uint64
	refreshMu       sync.Mutex
	refreshingLanes map[string]bool
	onRefresh       func()
	beginner        providercontrol.Beginner
}

// NewSnapshotCache 创建指定 Provider 的快照缓存管理器。
func NewSnapshotCache[S any](
	provider string,
	readSnapshot func(context.Context) (S, error),
	bootstrap func(context.Context) error,
) *SnapshotCache[S] {
	return &SnapshotCache[S]{
		provider:        provider,
		readSnapshot:    readSnapshot,
		bootstrap:       bootstrap,
		refreshingLanes: make(map[string]bool),
	}
}

// SetDisabled 标记服务是否处于禁用态。
func (c *SnapshotCache[S]) SetDisabled(disabled bool) {
	if c == nil {
		return
	}
	c.disabled = disabled
}

// Disabled 返回当前服务是否处于禁用态。
func (c *SnapshotCache[S]) Disabled() bool {
	return c != nil && c.disabled
}

// BindBeginner 绑定 Provider 生命周期操作门禁。
func (c *SnapshotCache[S]) BindBeginner(beginner providercontrol.Beginner) {
	if c == nil {
		return
	}
	c.beginner = beginner
}

// SetRefreshNotifier 注册后台刷新完成后的轻量化失效通知回调。
func (c *SnapshotCache[S]) SetRefreshNotifier(notifier func()) {
	if c == nil {
		return
	}
	c.refreshMu.Lock()
	c.onRefresh = notifier
	c.refreshMu.Unlock()
}

// NotifyRefresh 触发已注册的刷新失效回调。
func (c *SnapshotCache[S]) NotifyRefresh() {
	if c == nil {
		return
	}
	c.refreshMu.Lock()
	notifier := c.onRefresh
	c.refreshMu.Unlock()
	if notifier != nil {
		notifier()
	}
}

// WithOperation 在 Provider 操作门禁与可选超时控制下执行回调函数。
func (c *SnapshotCache[S]) WithOperation(
	ctx context.Context,
	timeout time.Duration,
	fn func(context.Context) error,
) error {
	if c == nil {
		return basequery.NewUnavailableFailure(nil)
	}
	if c.disabled {
		return basequery.NewUnavailableFailure(nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if c.beginner == nil {
		if timeout > 0 {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
		return fn(ctx)
	}
	operation, err := c.beginner.Begin(ctx, c.provider)
	if err != nil {
		return err
	}
	defer operation.Finish()
	opCtx := operation.Context()
	if timeout > 0 {
		var cancel context.CancelFunc
		opCtx, cancel = context.WithTimeout(opCtx, timeout)
		defer cancel()
	}
	return fn(opCtx)
}

// Peek 仅读取内存缓存中的快照，不访问 SQLite，也不触发任何刷新。
func (c *SnapshotCache[S]) Peek() (S, bool) {
	var zero S
	if c == nil {
		return zero, false
	}
	c.snapshotMu.RLock()
	defer c.snapshotMu.RUnlock()
	if c.snapshotCache == nil {
		return zero, false
	}
	return *c.snapshotCache, true
}

// Load 读取内存缓存；未命中时串行从底层读取，遇到 store.ErrNotFound 时触发首次 bootstrap 采集。
func (c *SnapshotCache[S]) Load(ctx context.Context) (S, error) {
	var zero S
	if c == nil || c.readSnapshot == nil {
		return zero, basequery.NewUnavailableFailure(nil)
	}
	if c.disabled {
		return zero, basequery.NewUnavailableFailure(nil)
	}
	c.snapshotMu.RLock()
	if c.snapshotCache != nil {
		snap := *c.snapshotCache
		c.snapshotMu.RUnlock()
		return snap, nil
	}
	c.snapshotMu.RUnlock()

	c.snapshotLoadMu.Lock()
	defer c.snapshotLoadMu.Unlock()
	c.snapshotMu.RLock()
	if c.snapshotCache != nil {
		snap := *c.snapshotCache
		c.snapshotMu.RUnlock()
		return snap, nil
	}
	epoch := c.snapshotEpoch
	c.snapshotMu.RUnlock()

	snap, err := c.readSnapshot(ctx)
	if errors.Is(err, store.ErrNotFound) && c.bootstrap != nil {
		refreshErr := c.WithOperation(ctx, 0, c.bootstrap)
		if refreshErr != nil {
			return zero, refreshErr
		}
		snap, err = c.readSnapshot(ctx)
	}
	if err != nil {
		return zero, err
	}
	c.snapshotMu.Lock()
	if c.snapshotEpoch == epoch {
		copied := snap
		c.snapshotCache = &copied
	}
	c.snapshotMu.Unlock()
	return snap, nil
}

// Seed 将指定快照直接写入内存缓存并递增代际计数（常用于确定性单测初始化）。
func (c *SnapshotCache[S]) Seed(snapshot S) {
	if c == nil {
		return
	}
	c.snapshotMu.Lock()
	copied := snapshot
	c.snapshotCache = &copied
	c.snapshotEpoch++
	c.snapshotMu.Unlock()
}

// Invalidate 清空内存快照缓存并递增代际计数，阻止飞行中的旧读回填脏数据。
func (c *SnapshotCache[S]) Invalidate() {
	if c == nil {
		return
	}
	c.snapshotMu.Lock()
	c.snapshotCache = nil
	c.snapshotEpoch++
	c.snapshotMu.Unlock()
}

// SetRefreshing 显式设置指定刷新通道的占用状态（主要用于禁止测试中的后台刷新与清理竞态）。
func (c *SnapshotCache[S]) SetRefreshing(lane string, active bool) {
	if c == nil {
		return
	}
	c.refreshMu.Lock()
	c.refreshingLanes[lane] = active
	c.refreshMu.Unlock()
}

// IsRefreshing 返回指定刷新通道当前是否有后台刷新正在执行（主要用于单测验证）。
func (c *SnapshotCache[S]) IsRefreshing(lane string) bool {
	if c == nil {
		return false
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	return c.refreshingLanes[lane]
}

// ScheduleRefresh 按命名通道以 single-flight 方式异步执行后台刷新；
// 仅当刷新实际提交了变更且无错误时，失效缓存并触发刷新通知。
func (c *SnapshotCache[S]) ScheduleRefresh(
	lane string,
	timeout time.Duration,
	fn func(context.Context) (bool, error),
) {
	if c == nil || fn == nil {
		return
	}
	c.refreshMu.Lock()
	if c.refreshingLanes[lane] {
		c.refreshMu.Unlock()
		return
	}
	c.refreshingLanes[lane] = true
	c.refreshMu.Unlock()

	go func() {
		performed := false
		err := c.WithOperation(context.Background(), timeout, func(opCtx context.Context) error {
			var refreshErr error
			performed, refreshErr = fn(opCtx)
			return refreshErr
		})
		c.refreshMu.Lock()
		c.refreshingLanes[lane] = false
		notifier := c.onRefresh
		c.refreshMu.Unlock()
		if performed && err == nil {
			c.Invalidate()
			if notifier != nil {
				notifier()
			}
		}
	}()
}
