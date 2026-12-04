package quota

import (
	"math"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestNormalizeCurrentWindowComputesRemainingAndExpiry(t *testing.T) {
	t.Parallel()

	t.Run("prefers remaining percent and clamps bounds", func(t *testing.T) {
		used := 30.0
		remaining := 120.5
		reset := int64(2_000)
		w := CurrentWindow{
			WindowKind:       store.QuotaWindowPrimary,
			LimitID:          "codex",
			UsedPercent:      &used,
			RemainingPercent: &remaining,
			ResetsAtMS:       &reset,
			Freshness:        store.QuotaCurrentFresh,
		}
		NormalizeCurrentWindow(&w, 1_000)
		if w.DisplayRemainingPercent == nil || *w.DisplayRemainingPercent != 100 {
			t.Fatalf("DisplayRemainingPercent = %v, want 100", w.DisplayRemainingPercent)
		}
		if w.IsExpired {
			t.Fatal("IsExpired = true, want false")
		}
	})

	t.Run("falls back to 100 minus used percent", func(t *testing.T) {
		used := 62.5
		reset := int64(1_000)
		w := CurrentWindow{
			WindowKind:  store.QuotaWindowPrimary,
			LimitID:     "cursor.models",
			UsedPercent: &used,
			ResetsAtMS:  &reset,
			Freshness:   store.QuotaCurrentFresh,
		}
		NormalizeCurrentWindow(&w, 1_000)
		if w.DisplayRemainingPercent == nil || *w.DisplayRemainingPercent != 37.5 {
			t.Fatalf("DisplayRemainingPercent = %v, want 37.5", w.DisplayRemainingPercent)
		}
		if !w.IsExpired {
			t.Fatal("IsExpired = false, want true when resets_at_ms <= evaluated_at_ms")
		}
	})

	t.Run("expired_unknown marks expired even when evaluatedAtMS is zero", func(t *testing.T) {
		nan := math.NaN()
		w := CurrentWindow{
			WindowKind:       store.QuotaWindowSecondary,
			LimitID:          "agy.gemini",
			RemainingPercent: &nan,
			Freshness:        store.QuotaCurrentExpiredUnknown,
		}
		NormalizeCurrentWindow(&w, 0)
		if w.DisplayRemainingPercent != nil {
			t.Fatalf("DisplayRemainingPercent = %v, want nil for NaN", *w.DisplayRemainingPercent)
		}
		if !w.IsExpired {
			t.Fatal("IsExpired = false, want true for expired_unknown")
		}
	})
}
