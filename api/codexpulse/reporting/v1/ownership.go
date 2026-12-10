package reportingv1

import "math"

const RolloutPageBasis = "matched_rollout_page"

// CodexOwnership preserves the former disjoint counters and their stable identity.
// Owned contributions retain the original position, including a zero for a copied request.
type CodexOwnership struct {
	Basis     string `json:"basis"`
	Input     int64  `json:"input,string"`
	Cached    int64  `json:"cached,string"`
	Output    int64  `json:"output,string"`
	Reasoning int64  `json:"reasoning,string"`
	Inclusive bool   `json:"inclusive,omitempty"`
	Ordinal   int64  `json:"ordinal"`
}

func (p CodexOwnership) Total() int64 { return p.Input + p.Output + p.Reasoning }
func (p CodexOwnership) previous(c Contribution) Contribution {
	c.CodexOwnership = nil
	c.InputTokens, c.CachedTokens, c.OutputTokens, c.ReasoningTokens, c.TotalTokens = &p.Input, &p.Cached, &p.Output, &p.Reasoning, new(p.Total())
	c.CodexInclusiveOrdinal = nil
	if p.Inclusive {
		c.CodexInclusiveOrdinal = &p.Ordinal
	}
	return c
}
func ValidCodexOwnership(provider, session string, c Contribution) bool {
	p := c.CodexOwnership
	if provider != "codex" || p == nil || p.Ordinal < 0 || p.Ordinal > MaxSnapshotFacts || p.Input < 0 || p.Cached < 0 || p.Output < 0 || p.Reasoning < 0 || p.Input > math.MaxInt64-p.Output || p.Input+p.Output > math.MaxInt64-p.Reasoning || p.Inclusive && (p.Reasoning == 0 || p.Total() > math.MaxInt64-p.Reasoning) {
		return false
	}
	if c.ObservedAtMS == nil || c.InputTokens == nil || c.CachedTokens == nil || c.OutputTokens == nil || c.ReasoningTokens == nil || c.TotalTokens == nil || c.CacheWriteTokens != nil {
		return false
	}
	i, k, o, r, n := *c.InputTokens, *c.CachedTokens, *c.OutputTokens, *c.ReasoningTokens, *c.TotalTokens
	if i < 0 || k < 0 || o < 0 || r < 0 || i > p.Input || k > p.Cached || o > p.Output || r > p.Reasoning || n != i+o+r || n > p.Total() || n == p.Total() && (p.Basis != RolloutPageBasis || k == p.Cached) {
		return false
	}
	if p.Basis != "matched_parent_prefix" && p.Basis != "matched_parent_balance" && p.Basis != "first_request_only" && p.Basis != RolloutPageBasis || p.Basis == "matched_parent_prefix" && n != 0 || c.CodexInclusiveOrdinal != nil && (*c.CodexInclusiveOrdinal != p.Ordinal || r <= 0) {
		return false
	}
	return c.ID == ContributionID(provider, session, p.previous(c), p.Ordinal)
}
