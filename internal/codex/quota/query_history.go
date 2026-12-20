package quota

import (
	"slices"
	"sync"

	"github.com/SisyphusSQ/codex-pulse/internal/runtimeclock"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// 同一个事实版本下，曲线、仲裁解释和预测证据不随查询时刻改变。
// 只保留最近的绑定，Current 和 Pace 各自按需计算，互不阻塞。
type historyCache struct {
	mu                  sync.Mutex
	version, generation int64
	scope               string
	windows             preparedWindows
}

type windowKey struct {
	kind  store.QuotaWindowKind
	limit string
}

type preparedWindows map[windowKey]windowCalculations
type windowCalculations struct {
	current func() (currentDetails, error)
	pace    func() paceHistory
}
type currentDetails struct {
	name         *string
	explanations []CurrentExplanation
}

func (cache *historyCache) forSnapshot(snapshot store.QuotaCurrentSnapshot) preparedWindows {
	if snapshot.HistoryVersion == 0 {
		return nil
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.version == snapshot.HistoryVersion && cache.generation == snapshot.BindingGeneration && cache.scope == snapshot.AccountScope {
		return cache.windows
	}
	windows := make(preparedWindows, len(snapshot.Windows))
	for _, w := range snapshot.Windows {
		windows[windowKey{w.Current.WindowKind, w.Current.LimitID}] = windowCalculations{
			current: sync.OnceValues(func() (currentDetails, error) { return prepareCurrent(w) }),
			pace:    sync.OnceValue(func() paceHistory { return preparePace(w) }),
		}
	}
	if snapshot.HistoryVersion >= cache.version && snapshot.BindingGeneration >= cache.generation {
		cache.windows = windows
		cache.version, cache.generation, cache.scope = snapshot.HistoryVersion, snapshot.BindingGeneration, snapshot.AccountScope
	}
	return windows
}

func prepareCurrent(facts store.QuotaCurrentWindowSnapshot) (currentDetails, error) {
	name, err := currentLimitName(facts.Observations, facts.Current.ObservationID)
	if err != nil {
		return currentDetails{}, err
	}
	explanations, err := mapCurrentExplanations(facts, facts.Current.ObservationID)
	return currentDetails{name, explanations}, err
}

type paceHistory struct {
	current  []PacePoint
	previous *PaceCycle
	cycles   []PaceCycle
	band     []PaceHistoryBandPoint
	evidence []paceEvidencePoint
}

func preparePace(facts store.QuotaCurrentWindowSnapshot) paceHistory {
	current := facts.Current
	observations := paceObservationsAllowedByArbitration(facts.Observations, facts.Evidence)
	associated := paceObservationsAllowedByArbitration(facts.AssociatedHistoryObservations, facts.AssociatedHistoryEvidence)
	history := slices.Concat(observations, associated)
	scope := ""
	if facts.AssociatedHistoryScope != nil {
		scope = *facts.AssociatedHistoryScope
	}
	previous, cycles := historicalPaceCyclesWithHistory(current, history, scope)
	result := paceHistory{previous: previous, cycles: cycles, band: historyPaceBand(cycles)}
	if current.SelectedSource != nil && current.ResetsAtMS != nil {
		if cycle, ok := buildPaceCycle(current, history, *current.ResetsAtMS, *current.SelectedSource, scope); ok {
			result.current = cycle.Points
		}
		result.evidence = paceEvidence(current, observations, 0, runtimeclock.MaxTimestampMS)
	}
	return result
}

func cloneCycle(cycle PaceCycle) PaceCycle {
	cycle.Points = slices.Clone(cycle.Points)
	return cycle
}
