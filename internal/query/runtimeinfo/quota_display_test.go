package runtimeinfo

import (
	"testing"

	quotaquery "github.com/SisyphusSQ/codex-pulse/internal/codex/quota"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestNormalizeQuotaCurrentResponseAGYPoolsAndTightestWindow(t *testing.T) {
	t.Parallel()

	evaluatedAt := int64(10_000)
	futureReset := int64(20_000)
	pastReset := int64(5_000)
	rem5h := int64(10_000)
	mins5h := int64(300)
	minsWeek := int64(10_080)

	used90 := 90.0
	used40 := 40.0
	used60 := 60.0
	used100 := 100.0
	rem10 := 10.0
	rem60 := 60.0
	rem40 := 40.0
	rem0 := 0.0

	resp := QuotaCurrentResponse{
		Current: quotaquery.CurrentResponse{
			EvaluatedAtMS: evaluatedAt,
			Windows: []quotaquery.CurrentWindow{
				{
					WindowKind:       store.QuotaWindowSecondary,
					LimitID:          "agy.claude_gpt",
					UsedPercent:      &used40,
					RemainingPercent: &rem60,
					WindowMinutes:    &minsWeek,
					ResetsAtMS:       &futureReset,
					ResetRemainingMS: &rem5h,
					Freshness:        store.QuotaCurrentFresh,
				},
				{
					WindowKind:       store.QuotaWindowPrimary,
					LimitID:          "agy.claude_gpt",
					UsedPercent:      &used60,
					RemainingPercent: &rem40,
					WindowMinutes:    &mins5h,
					ResetsAtMS:       &futureReset,
					ResetRemainingMS: &rem5h,
					Freshness:        store.QuotaCurrentFresh,
				},
				{
					WindowKind:       store.QuotaWindowPrimary,
					LimitID:          "agy.gemini",
					UsedPercent:      &used100,
					RemainingPercent: &rem0,
					WindowMinutes:    &mins5h,
					ResetsAtMS:       &pastReset, // expired! must be excluded from tightest
					Freshness:        store.QuotaCurrentFresh,
				},
				{
					WindowKind:       store.QuotaWindowSecondary,
					LimitID:          "agy.gemini",
					UsedPercent:      &used90,
					RemainingPercent: &rem10,
					WindowMinutes:    &minsWeek,
					ResetsAtMS:       &futureReset,
					ResetRemainingMS: &rem5h,
					Freshness:        store.QuotaCurrentStale,
				},
				{
					WindowKind:    store.QuotaWindowPrimary,
					LimitID:       "agy.pool.custom_tier",
					WindowMinutes: &mins5h,
					Freshness:     store.QuotaCurrentNeverLoaded,
				},
			},
		},
	}

	NormalizeQuotaCurrentResponse(&resp)

	if len(resp.DisplayPools) != 3 {
		t.Fatalf("len(DisplayPools) = %d, want 3", len(resp.DisplayPools))
	}
	// AGY pool ordering: agy.gemini (0) < agy.claude_gpt (3) < agy.pool.custom_tier (4)
	if resp.DisplayPools[0].PoolKey != "agy.gemini" || resp.DisplayPools[0].Label != "Gemini" {
		t.Fatalf("pool[0] = %+v", resp.DisplayPools[0])
	}
	if len(resp.DisplayPools[0].WindowKeys) != 2 ||
		resp.DisplayPools[0].WindowKeys[0] != "primary:agy.gemini" ||
		resp.DisplayPools[0].WindowKeys[1] != "secondary:agy.gemini" {
		t.Fatalf("pool[0].WindowKeys = %v", resp.DisplayPools[0].WindowKeys)
	}
	if resp.DisplayPools[0].TightestWindowKey == nil || *resp.DisplayPools[0].TightestWindowKey != "secondary:agy.gemini" {
		t.Fatalf("pool[0].TightestWindowKey = %v, want secondary:agy.gemini (expired primary must be skipped)", resp.DisplayPools[0].TightestWindowKey)
	}
	if resp.DisplayPools[1].PoolKey != "agy.claude_gpt" || resp.DisplayPools[1].Label != "Claude & GPT" {
		t.Fatalf("pool[1] = %+v", resp.DisplayPools[1])
	}
	if resp.DisplayPools[1].TightestWindowKey == nil || *resp.DisplayPools[1].TightestWindowKey != "primary:agy.claude_gpt" {
		t.Fatalf("pool[1].TightestWindowKey = %v, want primary:agy.claude_gpt", resp.DisplayPools[1].TightestWindowKey)
	}
	if resp.DisplayPools[2].PoolKey != "agy.pool.custom_tier" || resp.DisplayPools[2].Label != "Custom Tier" {
		t.Fatalf("pool[2] = %+v", resp.DisplayPools[2])
	}
	if resp.DisplayPools[2].TightestWindowKey != nil {
		t.Fatalf("pool[2].TightestWindowKey = %v, want nil", *resp.DisplayPools[2].TightestWindowKey)
	}
	if resp.TightestWindowKey == nil || *resp.TightestWindowKey != "secondary:agy.gemini" {
		t.Fatalf("global TightestWindowKey = %v, want secondary:agy.gemini", resp.TightestWindowKey)
	}
	// Verify expired flag set on pastReset window
	if !resp.Current.Windows[2].IsExpired {
		t.Fatal("expired AGY window did not set IsExpired = true")
	}
}
