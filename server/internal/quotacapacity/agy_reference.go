package quotacapacity

import (
	"math/big"
	"slices"
	"strconv"
)

func allowAGYReference(in Input, m Model) bool {
	return in.Provider == "agy" && in.ReferenceBudget != nil && in.ReferenceBudget.FullAPIMicros > 0 && in.Account != "" && in.Pool != "" && in.Rule != "" && in.Rule != "unknown" && in.Budget == nil && in.State == "fresh" && in.SnapshotAtMS <= in.EvaluatedAtMS && in.StartMS <= in.EvaluatedAtMS && (in.ResetMS == 0 || in.ResetMS > in.EvaluatedAtMS) && in.RemainingPercent != nil && slices.Contains([]string{"", "data_incomplete", "evidence_sparse"}, in.Reason) && m.Pool == in.Pool && (m.Support == "reference" || m.Support == "confirmed" && m.Access == "confirmed") && m.API[0] != nil && *m.API[0] > 0
}

func agyReferenceEstimate(in Input, m Model) Estimate {
	full := new(big.Rat).Mul(ratio(in.ReferenceBudget.FullAPIMicros), ratio(1_000_000))
	full.Quo(full, ratio(*m.API[0]))
	remaining := percent(*in.RemainingPercent)
	return Estimate{FullTokens: integer(full, false), Tokens: integer(new(big.Rat).Mul(full, remaining), false), FullAPIMicros: Metric{Value: new(strconv.FormatInt(in.ReferenceBudget.FullAPIMicros, 10))}, APIMicros: integer(new(big.Rat).Mul(ratio(in.ReferenceBudget.FullAPIMicros), remaining), true), Method: "reference_budget", Basis: &EstimateBasis{Source: "example_budget", Version: in.ReferenceBudget.Version, TokenBasis: "uncached_input", FullAPIMicros: strconv.FormatInt(in.ReferenceBudget.FullAPIMicros, 10), InputMicrosPerMillion: new(strconv.FormatInt(*m.API[0], 10))}}
}
