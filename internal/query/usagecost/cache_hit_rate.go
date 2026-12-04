package usagecost

import (
	"github.com/SisyphusSQ/codex-pulse/internal/cachehitrate"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
)

// mapCacheHitRate 使用 Codex 会话总量；cached 已包含在 input 中。
func mapCacheHitRate(totals UsageTotals) (basequery.NumericValue, error) {
	input, cached := totals.InputTokens, totals.CachedInputTokens
	if input.Validate() != nil || cached.Validate() != nil ||
		input.Unit != basequery.NumericTokens || cached.Unit != basequery.NumericTokens {
		return basequery.UnknownNumeric(basequery.NumericBasisPoints, basequery.UnknownUnavailable)
	}
	if input.Value == nil {
		return basequery.UnknownNumeric(basequery.NumericBasisPoints, *input.UnknownReason)
	}
	if cached.Value != nil && *cached.Value > *input.Value {
		return basequery.UnknownNumeric(basequery.NumericBasisPoints, basequery.UnknownUnavailable)
	}
	if *input.Value == 0 {
		return basequery.UnknownNumeric(basequery.NumericBasisPoints, basequery.UnknownNotApplicable)
	}
	if cached.Value == nil {
		return basequery.UnknownNumeric(basequery.NumericBasisPoints, *cached.UnknownReason)
	}
	return basequery.KnownNumeric(*cachehitrate.BasisPoints(*input.Value, *cached.Value), basequery.NumericBasisPoints)
}

// ComputeCacheHitRatePercent returns the normalized cache hit rate percentage in [0, 100]
// (cached_input_tokens / input_tokens * 100, rounded to 0.01% via BasisPoints) for providers
// whose cached_input_tokens is a subset of input_tokens; returns nil when unknown, zero input,
// or inconsistent.
func ComputeCacheHitRatePercent(totals UsageTotals) *float64 {
	rate, err := mapCacheHitRate(totals)
	if err != nil || rate.Value == nil || rate.Unit != basequery.NumericBasisPoints {
		return nil
	}
	percent := float64(*rate.Value) / 100.0
	return &percent
}
