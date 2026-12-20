package statistics_srv

import (
	"context"
	"encoding/json/v2"
	"net/url"
	"sync"
	"time"

	"go.uber.org/fx"

	"github.com/SisyphusSQ/codex-pulse/server/config"
	"github.com/SisyphusSQ/codex-pulse/server/internal/lib/log"
	statistics_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/statistics_dto"
	statistics_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/statistics_vo"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

const (
	statisticsRefresh        = time.Minute
	statisticsColdErrorRetry = 5 * time.Second
	statisticsIdle           = 5 * time.Minute
	statisticsCacheEntries   = 32
	statisticsCacheBytes     = 64 << 20
	statisticsCacheWorkers   = 3
)

// 以下结构只保存进程内缓存的私有执行状态；不作为跨层模型或持久化数据。
type statisticsCacheKey struct {
	kind, zone, provider, codexRole, model, session, client, project, search, annualDay string
	start, end                                                                          int64
}
type statisticsCacheResult struct {
	body []byte
	err  error
}
type overviewLoader func(context.Context) map[string]statisticsCacheResult

type statisticsCacheEntry struct {
	pair                      overviewLoader
	kind                      string
	load                      func(context.Context) ([]byte, error)
	body                      []byte
	ready                     chan struct{}
	running                   bool
	err                       error
	computed, attempted, used time.Time
}
type statisticsCache struct {
	mu           sync.Mutex
	entries      map[statisticsCacheKey]*statisticsCacheEntry
	bytes        int
	heavyRunning int
	ctx          context.Context
	wake         chan struct{}
	done         chan struct{}
	now          func() time.Time
	timeout      time.Duration
}

func newStatisticsCache(ctx context.Context, timeout time.Duration) *statisticsCache {
	return &statisticsCache{entries: make(map[statisticsCacheKey]*statisticsCacheEntry), ctx: ctx, wake: make(chan struct{}, statisticsCacheWorkers), done: make(chan struct{}), now: time.Now, timeout: timeout}
}

// StartCache 由 Fx 托管，后台使用受控并发 worker 刷新，annual 慢查询不阻塞轻量卡片；请求取消不会中断共享刷新。
func StartCache(lifecycle fx.Lifecycle, cfg config.Config, s *Statistics) {
	ctx, cancel := context.WithCancel(context.Background())
	c := newStatisticsCache(ctx, cfg.ContextTimeout)
	s.cache = c
	lifecycle.Append(fx.Hook{OnStart: func(context.Context) error {
		go c.run(s)
		return nil
	}, OnStop: func(ctx context.Context) error {
		cancel()
		select {
		case <-c.done:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
}

func (c *statisticsCache) key(kind string, q statistics_dto.StatisticsQuery) statisticsCacheKey {
	k := statisticsCacheKey{kind: kind, zone: q.TimeZone, provider: q.Provider, codexRole: q.CodexRole, model: q.Model, session: q.SessionKey, client: q.ClientID, project: q.ProjectID, search: q.Search, start: q.StartAtMS, end: q.EndAtMS}
	if kind == "summary" {
		k.annualDay = c.now().In(q.Location).Format(time.DateOnly)
	}
	return k
}

func projectionLoader[T any](q statistics_dto.StatisticsQuery, load func(context.Context, statistics_dto.StatisticsQuery) (T, error)) func(context.Context) ([]byte, error) {
	return func(ctx context.Context) ([]byte, error) {
		v, err := load(ctx, q)
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	}
}

func cachedProjection[T any](ctx context.Context, c *statisticsCache, kind string, q statistics_dto.StatisticsQuery, load func(context.Context, statistics_dto.StatisticsQuery) (T, error), pair ...overviewLoader) (out T, status *statistics_vo.StatisticsCache, err error) {
	if err = ctx.Err(); err != nil {
		return
	}
	body, status, err := c.get(ctx, c.key(kind, q), projectionLoader(q, load), pair...)
	if err != nil {
		return out, status, err
	}
	err = json.Unmarshal(body, &out)
	return
}

func (c *statisticsCache) get(ctx context.Context, key statisticsCacheKey, load func(context.Context) ([]byte, error), pair ...overviewLoader) ([]byte, *statistics_vo.StatisticsCache, error) {
	c.mu.Lock()
	if err := c.ctx.Err(); err != nil {
		c.mu.Unlock()
		return nil, nil, err
	}
	e := c.entries[key]
	if e == nil {
		if len(c.entries) >= statisticsCacheEntries && !c.evict(nil) {
			c.mu.Unlock()
			return nil, nil, utils.ErrRequestBudget
		}
		e = &statisticsCacheEntry{kind: key.kind, load: load, ready: make(chan struct{})}
		c.entries[key] = e
	}
	if e.pair == nil && len(pair) != 0 {
		e.pair = pair[0]
	}
	e.used = c.now()
	if e.body != nil {
		body, status := e.body, c.status(e)
		c.mu.Unlock()
		c.signal()
		return body, status, nil
	}
	if e.ready == nil {
		if e.err != nil && !e.running && c.now().Sub(e.attempted) >= e.retryInterval() {
			e.ready = make(chan struct{})
		} else {
			err := e.err
			c.mu.Unlock()
			c.signal()
			return nil, nil, err
		}
	}
	ready := e.ready
	c.mu.Unlock()
	c.signal()
	select {
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	case <-c.ctx.Done():
		return nil, nil, c.ctx.Err()
	case <-ready:
	}
	c.mu.Lock()
	body, err := e.body, e.err
	var status *statistics_vo.StatisticsCache
	if body != nil {
		status = c.status(e)
	}
	c.mu.Unlock()
	return body, status, err
}

func (e *statisticsCacheEntry) refreshInterval() time.Duration {
	if e.kind == "annual" {
		return 5 * time.Minute
	}
	return statisticsRefresh
}

func (e *statisticsCacheEntry) retryInterval() time.Duration {
	if e.body == nil && e.err != nil {
		return statisticsColdErrorRetry
	}
	return e.refreshInterval()
}

func (c *statisticsCache) status(e *statisticsCacheEntry) *statistics_vo.StatisticsCache {
	age := max(int64(0), c.now().Sub(e.computed).Milliseconds())
	state := "ready"
	if e.running {
		state = "refreshing"
	} else if e.err != nil {
		state = "refresh_failed"
	}
	interval := e.refreshInterval()
	return &statistics_vo.StatisticsCache{ComputedAtMS: e.computed.UnixMilli(), RefreshAfterMS: interval.Milliseconds(), AgeMS: age, Stale: age > (2 * interval).Milliseconds(), State: state}
}

func (c *statisticsCache) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// evict 只移除已完成条目；冷查询等待者始终能收到 ready 的关闭通知。
func (c *statisticsCache) evict(skip *statisticsCacheEntry) bool {
	var oldest *statisticsCacheEntry
	var key statisticsCacheKey
	for k, e := range c.entries {
		if e == skip || e.running || e.ready != nil {
			continue
		}
		if oldest == nil || e.used.Before(oldest.used) {
			oldest = e
			key = k
		}
	}
	if oldest == nil {
		return false
	}
	c.bytes -= len(oldest.body)
	delete(c.entries, key)
	return true
}

func (c *statisticsCache) refresh() bool {
	c.mu.Lock()
	now := c.now()
	var chosen *statisticsCacheEntry
	var chosenKey statisticsCacheKey
	for key, e := range c.entries {
		if !e.due(now) {
			continue
		}
		// 限制 annual 重型扫描并发为 1，确保其余 worker 始终服务轻量卡片。
		if e.kind == "annual" && c.heavyRunning >= 1 {
			continue
		}
		if chosen == nil || cacheEntryHigherPriority(e, chosen) {
			chosen = e
			chosenKey = key
		}
	}
	if chosen == nil {
		c.mu.Unlock()
		return false
	}
	batch := []*statisticsCacheEntry{chosen}
	peerKey := chosenKey
	if chosenKey.kind == "usage" {
		peerKey.kind = "current"
	} else {
		peerKey.kind = "usage"
	}
	if peer := c.entries[peerKey]; chosen.pair != nil && peer != nil && peer.pair != nil && peer.due(now) {
		batch = append(batch, peer)
	}
	for _, e := range batch {
		e.running, e.attempted = true, now
		if e.body == nil && e.ready == nil {
			e.ready = make(chan struct{})
		}
	}
	heavy := chosen.kind == "annual"
	if heavy {
		c.heavyRunning++
	}
	moreDue := false
	for _, e := range c.entries {
		if !e.due(now) {
			continue
		}
		if e.kind == "annual" && c.heavyRunning >= 1 {
			continue
		}
		moreDue = true
		break
	}
	c.mu.Unlock()
	if moreDue {
		c.signal()
	}
	ctx, cancel := context.WithTimeout(c.ctx, c.timeout)
	var results map[string]statisticsCacheResult
	if len(batch) == 2 {
		results = chosen.pair(ctx)
	} else {
		body, err := chosen.load(ctx)
		results = map[string]statisticsCacheResult{chosen.kind: {body: body, err: err}}
	}
	cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	if heavy {
		c.heavyRunning--
	}
	for _, e := range batch {
		result := results[e.kind]
		c.finish(e, result.body, result.err, now)
	}
	return true
}

func cacheEntryHigherPriority(a, b *statisticsCacheEntry) bool {
	aCold, bCold := a.attempted.IsZero(), b.attempted.IsZero()
	if aCold != bCold {
		return aCold
	}
	aHeavy, bHeavy := a.kind == "annual", b.kind == "annual"
	if aHeavy != bHeavy {
		return !aHeavy
	}
	return a.attempted.Before(b.attempted)
}

func (e *statisticsCacheEntry) due(now time.Time) bool {
	return !e.running && (e.ready != nil || now.Sub(e.used) <= statisticsIdle) && (e.attempted.IsZero() || now.Sub(e.attempted) >= e.retryInterval())
}

// finish 在锁内独立更新结果；任一卡失败仍保留自己的上一份成功快照。
func (c *statisticsCache) finish(e *statisticsCacheEntry, body []byte, err error, now time.Time) {
	if err == nil && len(body) > statisticsCacheBytes {
		err = utils.ErrRequestBudget
	}
	if err == nil {
		for c.bytes-len(e.body)+len(body) > statisticsCacheBytes {
			if !c.evict(e) {
				err = utils.ErrRequestBudget
				break
			}
		}
	}
	if err == nil {
		c.bytes += len(body) - len(e.body)
		e.body = body
		e.computed = now
	}
	e.err = err
	e.running = false
	if e.ready != nil {
		close(e.ready)
		e.ready = nil
	}
	if err != nil && c.ctx.Err() == nil && log.Logger != nil {
		log.Logger.Errorf("statistics cache refresh failed: %T", err)
	}
}

func (c *statisticsCache) warm(s *Statistics) {
	if s == nil {
		return
	}
	now := c.now()
	zone, _ := time.LoadLocation("Asia/Shanghai")
	local := now.In(zone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
	q, err := ParseStatisticsQuery(url.Values{"start_date": {start.Format(time.DateOnly)}, "end_date_exclusive": {start.AddDate(0, 0, 1).Format(time.DateOnly)}}, now)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// 年度与来源快照只在访问后刷新，避免空闲时反复扫描历史。
	for kind, load := range map[string]func(context.Context) ([]byte, error){"usage": projectionLoader(q, s.usage), "current": projectionLoader(q, s.current)} {
		key := c.key(kind, q)
		if e := c.entries[key]; e != nil {
			// 默认首屏即使无人浏览也保持后台刷新，避免下次打开读到超过两分钟的旧值。
			e.used = now
			continue
		}
		if len(c.entries) >= statisticsCacheEntries && !c.evict(nil) {
			continue
		}
		c.entries[key] = &statisticsCacheEntry{kind: kind, load: load, pair: s.overviewLoader(q), ready: make(chan struct{}), used: now}
	}
}

func (c *statisticsCache) run(s *Statistics) {
	defer close(c.done)
	c.warm(s)
	var workers sync.WaitGroup
	for range statisticsCacheWorkers {
		workers.Go(func() {
			for {
				for c.ctx.Err() == nil && c.refresh() {
				}
				select {
				case <-c.ctx.Done():
					return
				case <-c.wake:
				}
			}
		})
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	c.signal()
	for {
		select {
		case <-c.ctx.Done():
			workers.Wait()
			return
		case <-ticker.C:
			c.warm(s)
			c.signal()
		}
	}
}
