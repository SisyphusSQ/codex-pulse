package providerrefresh

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

const (
	defaultScheduledInterval = 5 * time.Minute
	defaultFlightTimeout     = 90 * time.Second
)

type CodexRefresher interface {
	RefreshProvider(context.Context, string) ProviderResult
}

type CursorRefresher interface {
	RefreshProvider(context.Context, string) ProviderResult
}

type GrokRefresher interface {
	RefreshProvider(context.Context, string) ProviderResult
}

type Config struct {
	Codex         CodexRefresher
	Cursor        CursorRefresher
	Grok          GrokRefresher
	DSH           GrokRefresher
	AGY           ProviderRefresher
	OpenCode      ProviderRefresher
	Controller    *providercontrol.Controller
	Invalidation  InvalidationNotifier
	Now           func() time.Time
	FlightTimeout time.Duration
}

type Orchestrator struct {
	adaptersMu    sync.RWMutex
	adapters      map[string]ProviderRefresher
	controller    *providercontrol.Controller
	invalidation  InvalidationNotifier
	now           func() time.Time
	flightTimeout time.Duration

	mu     sync.Mutex
	closed bool
	flight *refreshFlight
}

type refreshFlight struct {
	done        chan struct{}
	interactive bool
	cancel      context.CancelFunc
	waiters     int
	receipt     Receipt
	err         error
}

func New(config Config) (*Orchestrator, error) {
	if config.Cursor == nil || config.Grok == nil {
		return nil, core.ErrService
	}
	now := config.Now
	if now == nil {
		now = time.Now
	}
	flightTimeout := config.FlightTimeout
	if flightTimeout <= 0 {
		flightTimeout = defaultFlightTimeout
	}
	adapters := make(map[string]ProviderRefresher, len(providerOrder))
	if config.Codex != nil {
		adapters[agentprovider.Codex] = config.Codex
	}
	if config.Cursor != nil {
		adapters[agentprovider.Cursor] = config.Cursor
	}
	if config.Grok != nil {
		adapters[agentprovider.Grok] = config.Grok
	}
	if config.DSH != nil {
		adapters[agentprovider.DSH] = config.DSH
	}
	if config.AGY != nil {
		adapters[agentprovider.AGY] = config.AGY
	}
	if config.OpenCode != nil {
		adapters[agentprovider.OpenCode] = config.OpenCode
	}
	return &Orchestrator{
		adapters:      adapters,
		controller:    config.Controller,
		invalidation:  config.Invalidation,
		now:           now,
		flightTimeout: flightTimeout,
	}, nil
}

func (orchestrator *Orchestrator) BindCodex(refresher CodexRefresher) {
	if orchestrator == nil || refresher == nil {
		return
	}
	orchestrator.adaptersMu.Lock()
	defer orchestrator.adaptersMu.Unlock()
	orchestrator.adapters[agentprovider.Codex] = refresher
}

// Close 取消当前在途刷新任务并阻止后续创建新任务。
func (orchestrator *Orchestrator) Close() {
	if orchestrator == nil {
		return
	}
	orchestrator.mu.Lock()
	orchestrator.closed = true
	flight := orchestrator.flight
	orchestrator.mu.Unlock()
	if flight != nil && flight.cancel != nil {
		flight.cancel()
	}
}

func (orchestrator *Orchestrator) Refresh(ctx context.Context, trigger string) (Receipt, error) {
	if orchestrator == nil {
		return Receipt{}, core.ErrService
	}
	if ctx == nil {
		return Receipt{}, basequery.NewValidationFailure("context", nil)
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if !ValidTrigger(trigger) {
		return Receipt{}, basequery.NewValidationFailure("trigger", ErrInvalidTrigger)
	}
	interactive := InteractiveTrigger(trigger)

	for {
		orchestrator.mu.Lock()
		if orchestrator.closed {
			orchestrator.mu.Unlock()
			return Receipt{}, context.Canceled
		}
		if flight := orchestrator.flight; flight != nil {
			if flight.waiters == 0 {
				// An abandoned refresh is draining. Let its adapters exit before starting another.
				orchestrator.mu.Unlock()
				select {
				case <-ctx.Done():
					return Receipt{}, ctx.Err()
				case <-flight.done:
					continue
				}
			}
			needFollowUp := interactive && !flight.interactive
			flight.waiters++
			orchestrator.mu.Unlock()

			receipt, err, completed := orchestrator.waitFlight(ctx, flight)
			if !completed {
				return Receipt{}, err
			}
			if needFollowUp {
				if err := ctx.Err(); err != nil {
					return Receipt{}, err
				}
				continue
			}
			return receipt, err
		}

		// 使用独立于首位调用方的有界上下文执行 flight，仅在所有等待者均取消或服务关闭时取消，
		// 消除 Leader 取消传染给其他等待者的问题。
		flightCtx, flightCancel := context.WithTimeout(context.Background(), orchestrator.flightTimeout)
		flight := &refreshFlight{
			done:        make(chan struct{}),
			interactive: interactive,
			cancel:      flightCancel,
			waiters:     1,
		}
		orchestrator.flight = flight
		orchestrator.mu.Unlock()

		go orchestrator.runFlight(flightCtx, flight, trigger)

		receipt, err, completed := orchestrator.waitFlight(ctx, flight)
		if !completed {
			return Receipt{}, err
		}
		return receipt, err
	}
}

func (orchestrator *Orchestrator) runFlight(ctx context.Context, flight *refreshFlight, trigger string) {
	defer flight.cancel()
	receipt, err := orchestrator.execute(ctx, trigger)
	flight.receipt = receipt
	flight.err = err
	orchestrator.mu.Lock()
	if orchestrator.flight == flight {
		orchestrator.flight = nil
	}
	orchestrator.mu.Unlock()
	close(flight.done)
}

func (orchestrator *Orchestrator) waitFlight(ctx context.Context, flight *refreshFlight) (Receipt, error, bool) {
	select {
	case <-flight.done:
		return flight.receipt, flight.err, true
	case <-ctx.Done():
		orchestrator.detachWaiter(flight)
		return Receipt{}, ctx.Err(), false
	}
}

func (orchestrator *Orchestrator) detachWaiter(flight *refreshFlight) {
	orchestrator.mu.Lock()
	flight.waiters--
	shouldCancel := flight.waiters <= 0
	orchestrator.mu.Unlock()
	if shouldCancel && flight.cancel != nil {
		flight.cancel()
	}
}

func (orchestrator *Orchestrator) execute(ctx context.Context, trigger string) (Receipt, error) {
	providers := make([]ProviderResult, len(providerOrder))
	var wg sync.WaitGroup
	for index, provider := range providerOrder {
		wg.Add(1)
		go func(index int, provider string) {
			defer wg.Done()
			providers[index] = orchestrator.refreshOne(ctx, provider, trigger)
		}(index, provider)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	if orchestrator.controller == nil {
		orchestrator.notifyOnce(ctx, providers)
	}
	return Receipt{Trigger: trigger, Providers: providers}, nil
}

func (orchestrator *Orchestrator) refreshOne(ctx context.Context, provider, trigger string) ProviderResult {
	if ctx.Err() != nil {
		return cancelledProvider(provider)
	}
	if orchestrator.controller != nil {
		operation, err := orchestrator.controller.Begin(ctx, provider)
		if err != nil {
			if errors.Is(err, providercontrol.ErrDisabled) {
				return DisabledProvider(provider, ComponentsFor(provider)...)
			}
			return UnavailableProvider(provider, ComponentsFor(provider)...)
		}
		defer operation.Finish()
		result := orchestrator.refreshAdapter(operation.Context(), provider, trigger)
		if !providerRefreshed(result) {
			return result
		}
		finish, commitErr := operation.BeginCommit()
		if commitErr != nil {
			return DisabledProvider(provider, ComponentsFor(provider)...)
		}
		defer finish()
		orchestrator.notifyOnce(operation.Context(), []ProviderResult{result})
		return result
	}
	return orchestrator.refreshAdapter(ctx, provider, trigger)
}

func (orchestrator *Orchestrator) refreshAdapter(ctx context.Context, provider, trigger string) ProviderResult {
	orchestrator.adaptersMu.RLock()
	refresher := orchestrator.adapters[provider]
	orchestrator.adaptersMu.RUnlock()
	if refresher == nil {
		return UnavailableProvider(provider, ComponentsFor(provider)...)
	}
	return refresher.RefreshProvider(ctx, trigger)
}

func providerRefreshed(result ProviderResult) bool {
	for _, component := range result.Components {
		if component.Status == StatusRefreshed {
			return true
		}
	}
	return false
}

func (orchestrator *Orchestrator) notifyOnce(ctx context.Context, providers []ProviderResult) {
	if orchestrator.invalidation == nil || ctx.Err() != nil {
		return
	}
	seen := make(map[core.InvalidationDomain]struct{}, 2)
	var domains []core.InvalidationDomain
	for _, provider := range providers {
		for _, component := range provider.Components {
			if component.Status != StatusRefreshed {
				continue
			}
			// The Codex quota coordinator publishes after its durable commit.
			if provider.Provider == agentprovider.Codex &&
				(component.Component == ComponentCodexQuota || component.Component == ComponentCodexResetCredits) {
				continue
			}
			domain := domainFor(provider.Provider, component.Component)
			if _, exists := seen[domain]; exists {
				continue
			}
			seen[domain] = struct{}{}
			domains = append(domains, domain)
		}
	}
	for _, domain := range domains {
		_ = orchestrator.invalidation.Notify(ctx, domain)
	}
}

func domainFor(provider, component string) core.InvalidationDomain {
	switch {
	case provider == agentprovider.Codex && (component == ComponentCodexQuota || component == ComponentCodexResetCredits):
		return core.InvalidationQuotaCodex
	case provider == agentprovider.Cursor && (component == ComponentCursorDashboard || component == ComponentCursorGrokBot):
		return core.InvalidationQuotaCursor
	case provider == agentprovider.Grok && component == ComponentGrokBilling:
		return core.InvalidationQuotaGrok
	case provider == agentprovider.AGY && component == ComponentAGYQuota:
		return core.InvalidationQuotaAGY
	default:
		return core.InvalidationIndex
	}
}

func cancelledProvider(provider string) ProviderResult {
	components := ComponentsFor(provider)
	results := make([]ComponentResult, 0, len(components))
	for _, component := range components {
		results = append(results, ComponentResult{
			Component: component, Status: StatusFailed, ReasonCode: ReasonCancelled,
		})
	}
	return SummarizeProvider(provider, results)
}

func StartScheduledLoop(ctx context.Context, orchestrator *Orchestrator, interval time.Duration) {
	if orchestrator == nil || ctx == nil {
		return
	}
	if interval <= 0 {
		interval = defaultScheduledInterval
	}
	go func() {
		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				_, _ = orchestrator.Refresh(ctx, TriggerScheduled)
				timer.Reset(interval)
			}
		}
	}()
}
