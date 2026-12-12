package pricing

import (
	"reflect"
	"testing"
)

func TestGPT62CatalogExtendsHistoryAndDSHUsesExactRates(t *testing.T) {
	t.Parallel()
	assertCatalogAddition(t, BuiltinOpenAI20261026(), BuiltinOpenAI20261117(), "openai-api-2026-11-17", 1_794_873_600_000, map[string][3]int64{
		"gpt-6.2-astra": {8_000_000, 400_000, 40_000_000},
		"gpt-6.2-sol":   {2_000_000, 100_000, 10_000_000},
	})
}

func TestGPT63CatalogExtendsHistoryAndDSHUsesExactRates(t *testing.T) {
	t.Parallel()
	const publishedAt = 1_796_947_200_000
	assertCatalogAddition(t, BuiltinOpenAI20261117(), BuiltinOpenAI20261211(), "openai-api-2026-12-11", publishedAt, map[string][3]int64{
		"gpt-6.3-astra": {8_000_000, 400_000, 40_000_000},
	})
	for _, id := range []string{"gpt-6.3", "gpt-6.3-astra-healthcare", "gpt-6.3-astra-2026-12-11"} {
		if _, known := DSHRateAt("openai-codex", id, publishedAt); known {
			t.Errorf("unverified variant %s inherited the base price", id)
		}
	}
}

func assertCatalogAddition(t *testing.T, previous, current CatalogVersion, version string, publishedAt int64, rates map[string][3]int64) {
	t.Helper()
	if current.PricingVersion != version || current.EffectiveFromMS != publishedAt ||
		current.VerifiedAtMS <= publishedAt || len(current.Models) != len(previous.Models)+len(rates) ||
		!reflect.DeepEqual(current.Models[:len(previous.Models)], previous.Models) {
		t.Fatalf("%s did not append the expected models to the immutable history", version)
	}
	for key, want := range rates {
		if _, ok := DSHRateAt("openai-codex", key, publishedAt-1); ok {
			t.Fatalf("%s priced before publication", key)
		}
		rate, ok := DSHRateAt("openai-codex", key, publishedAt)
		if !ok || rate.Version != current.PricingVersion || [3]int64{rate.InputMicros, rate.CachedMicros, rate.OutputMicros} != want {
			t.Fatalf("%s rate = %#v", key, rate)
		}
		if _, ok := DSHRateAt("openai-codex", key+"-fast", publishedAt); ok {
			t.Fatalf("invented alias for %s", key)
		}
	}
}
