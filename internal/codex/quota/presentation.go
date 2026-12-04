package quota

import (
	"math"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

// WindowKey returns the canonical cross-client identifier "<window_kind>:<limit_id>"
// shared by CurrentWindow and QuotaDisplayPool.
func WindowKey(windowKind store.QuotaWindowKind, limitID string) string {
	return string(windowKind) + ":" + limitID
}

// ComputeWindowDisplayRemainingPercent computes the normalized remaining percentage in [0, 100].
// RemainingPercent takes precedence when finite; otherwise 100 - UsedPercent is used.
func ComputeWindowDisplayRemainingPercent(usedPercent, remainingPercent *float64) *float64 {
	if remainingPercent != nil && !math.IsNaN(*remainingPercent) && !math.IsInf(*remainingPercent, 0) {
		value := clampPercent(*remainingPercent)
		return &value
	}
	if usedPercent != nil && !math.IsNaN(*usedPercent) && !math.IsInf(*usedPercent, 0) {
		value := clampPercent(100 - *usedPercent)
		return &value
	}
	return nil
}

// ComputeWindowIsExpired reports whether a quota window has expired at evaluatedAtMS
// or is already marked expired_unknown.
func ComputeWindowIsExpired(
	freshness store.QuotaCurrentFreshness,
	resetsAtMS *int64,
	evaluatedAtMS int64,
) bool {
	if freshness == store.QuotaCurrentExpiredUnknown {
		return true
	}
	return evaluatedAtMS > 0 &&
		resetsAtMS != nil && *resetsAtMS > 0 &&
		*resetsAtMS <= evaluatedAtMS
}

// NormalizeCurrentWindow populates DisplayRemainingPercent and IsExpired on window.
func NormalizeCurrentWindow(window *CurrentWindow, evaluatedAtMS int64) {
	if window == nil {
		return
	}
	window.DisplayRemainingPercent = ComputeWindowDisplayRemainingPercent(
		window.UsedPercent,
		window.RemainingPercent,
	)
	window.IsExpired = ComputeWindowIsExpired(window.Freshness, window.ResetsAtMS, evaluatedAtMS)
}

func clampPercent(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}
