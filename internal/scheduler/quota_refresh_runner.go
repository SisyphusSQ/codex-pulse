package scheduler

import (
	"context"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	adaptiveTimerMinRetryDelay = 250 * time.Millisecond
	adaptiveTimerMaxRetryDelay = 5 * time.Second
)

type QuotaRefreshRunner struct {
	coordinator   *QuotaRefreshCoordinator
	newCronRunner cronRunnerFactory

	runMu   sync.Mutex
	running bool
}

func NewQuotaRefreshRunner(coordinator *QuotaRefreshCoordinator) (*QuotaRefreshRunner, error) {
	if coordinator == nil {
		return nil, ErrInvalidQuotaRefreshCoordinator
	}
	return &QuotaRefreshRunner{
		coordinator:   coordinator,
		newCronRunner: newAdaptiveQuotaTimerFactory(coordinator, defaultMaxWakeInterval),
	}, nil
}

// Run performs durable recovery and one immediate due cycle, then waits on an
// adaptive timer derived from min(nextDueAtMS, activeClaimExpiresAtMS) plus a
// wakeup channel (avoiding 1Hz polling). The Store remains the due/claim truth.
func (runner *QuotaRefreshRunner) Run(ctx context.Context) error {
	if runner == nil || runner.coordinator == nil || runner.newCronRunner == nil || ctx == nil {
		return ErrInvalidQuotaRefreshCoordinator
	}
	runner.runMu.Lock()
	if runner.running {
		runner.runMu.Unlock()
		return ErrRunAlreadyActive
	}
	runner.running = true
	runner.runMu.Unlock()
	defer func() {
		runner.runMu.Lock()
		runner.running = false
		runner.runMu.Unlock()
	}()

	jobCtx, cancelJobs := context.WithCancel(ctx)
	defer cancelJobs()
	fatalErrors := make(chan error, 1)
	var fatalOnce sync.Once
	reportFatal := func(err error) {
		if err == nil {
			return
		}
		fatalOnce.Do(func() {
			cancelJobs()
			fatalErrors <- err
		})
	}
	job := cron.FuncJob(func() {
		defer func() {
			if recover() != nil {
				reportFatal(ErrSchedulerCronPanic)
			}
		}()
		if err := runner.coordinator.RunDueCycle(jobCtx); shouldStopQuotaRefreshRunner(err) {
			reportFatal(err)
		}
	})
	cronRunner, err := runner.newCronRunner(job)
	if err != nil {
		return err
	}
	if err := runner.coordinator.Initialize(jobCtx); shouldStopQuotaRefreshRunner(err) {
		return err
	}
	cronRunner.Start()
	var cause error
	select {
	case <-ctx.Done():
		cause = ctx.Err()
	case cause = <-fatalErrors:
	}
	<-cronRunner.Stop().Done()
	return cause
}

type adaptiveQuotaTimerRunner struct {
	coordinator *QuotaRefreshCoordinator
	job         cron.Job
	maxIdle     time.Duration

	mu       sync.Mutex
	started  bool
	stopCh   chan struct{}
	doneCh   chan struct{}
	stopOnce sync.Once
}

func newAdaptiveQuotaTimerFactory(coordinator *QuotaRefreshCoordinator, maxIdle time.Duration) cronRunnerFactory {
	return func(job cron.Job) (cronRunner, error) {
		if coordinator == nil || job == nil {
			return nil, ErrInvalidQuotaRefreshCoordinator
		}
		if maxIdle <= 0 {
			maxIdle = defaultMaxWakeInterval
		}
		return &adaptiveQuotaTimerRunner{
			coordinator: coordinator,
			job:         job,
			maxIdle:     maxIdle,
			stopCh:      make(chan struct{}),
			doneCh:      make(chan struct{}),
		}, nil
	}
}

func (r *adaptiveQuotaTimerRunner) Start() {
	r.mu.Lock()
	if r.started {
		r.mu.Unlock()
		return
	}
	r.started = true
	r.mu.Unlock()
	go r.loop()
}

func (r *adaptiveQuotaTimerRunner) Stop() context.Context {
	r.mu.Lock()
	started := r.started
	r.mu.Unlock()
	r.stopOnce.Do(func() {
		close(r.stopCh)
		if !started {
			close(r.doneCh)
		}
	})
	doneCtx, cancel := context.WithCancel(context.Background())
	go func() {
		<-r.doneCh
		cancel()
	}()
	return doneCtx
}

func (r *adaptiveQuotaTimerRunner) loop() {
	defer close(r.doneCh)
	wakeCh := r.coordinator.WakeChannel()
	consecutiveImmediate := 0
	for {
		select {
		case <-r.stopCh:
			return
		default:
		}
		delay, err := r.coordinator.NextWakeDelay(context.Background(), r.maxIdle)
		if err != nil {
			delay = adaptiveTimerMinRetryDelay
		}
		if delay <= 0 {
			if consecutiveImmediate > 0 {
				backoff := adaptiveTimerMinRetryDelay << min(consecutiveImmediate-1, 4)
				if backoff > adaptiveTimerMaxRetryDelay {
					backoff = adaptiveTimerMaxRetryDelay
				}
				delay = backoff
			} else {
				consecutiveImmediate++
				r.job.Run()
				continue
			}
		} else {
			consecutiveImmediate = 0
		}

		timer := time.NewTimer(delay)
		select {
		case <-r.stopCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		case <-wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			consecutiveImmediate = 0
			// 唤醒后立刻重新计算 NextWakeDelay；若已到期将在下一轮直接执行。
		case <-timer.C:
			r.job.Run()
		}
	}
}
