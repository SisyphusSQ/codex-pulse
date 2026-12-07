package quotacapacity

import (
	"math/big"
	"slices"
)

// Assemble 只在同一账号、同一额度池和模型的实际适用窗口中取最紧限制。
func Assemble(at int64, scope string, windows []Result) Response {
	out := Response{Version: Version, EvaluatedAtMS: at, Scope: scope, Windows: windows, Constraints: []Constraint{}}
	type key struct{ account, pool, model, variant string }
	indices := map[key]int{}
	for _, w := range windows {
		for _, m := range w.Models {
			k := key{w.Account, w.Pool, m.ID, m.Variant}
			i, ok := indices[k]
			if !ok {
				i = len(out.Constraints)
				indices[k] = i
				window := ""
				if m.Estimate.Tokens.Value != nil {
					window = w.Window
				}
				out.Constraints = append(out.Constraints, Constraint{Pool: w.Pool, Model: m.ID, Variant: m.Variant, Tokens: m.Estimate.Tokens, LimitingWindow: window})
				continue
			}
			c := &out.Constraints[i]
			if c.Tokens.Value == nil {
				continue
			}
			if m.Estimate.Tokens.Value == nil {
				c.Tokens = unknown("constraint_unknown")
				c.LimitingWindow = ""
				continue
			}
			a, _ := new(big.Int).SetString(*c.Tokens.Value, 10)
			b, _ := new(big.Int).SetString(*m.Estimate.Tokens.Value, 10)
			if a != nil && b != nil && b.Cmp(a) < 0 {
				c.Tokens = m.Estimate.Tokens
				c.LimitingWindow = w.Window
			}
		}
	}
	return out
}

type BacktestPoint struct {
	AtMS                          int64
	Model, Method                 string
	PredictedTokens, ActualTokens string
	AbsoluteError                 string
}

// Backtest 逐个留出后续完整消费区间；不将未耗尽周期当作实际总容量。
func Backtest(in Input) ([]BacktestPoint, error) {
	in.Coverage = prepareCoverage(in.Coverage, in.EvaluatedAtMS)
	obs := slices.Clone(in.Observations)
	slices.SortFunc(obs, func(a, b Observation) int {
		if a.AtMS < b.AtMS {
			return -1
		}
		if a.AtMS > b.AtMS {
			return 1
		}
		return 0
	})
	out := []BacktestPoint{}
	for i := 1; i < len(obs); i++ {
		a, b := obs[i-1], obs[i]
		if !a.Trusted || !b.Trusted || a.Epoch != b.Epoch || a.ResetMS != b.ResetMS || a.StartMS != b.StartMS || b.UsedPercent <= a.UsedPercent || a.Rule != in.Rule || b.Rule != in.Rule {
			continue
		}
		past := in
		if in.PriceAvailableAtMS <= 0 || in.PriceAvailableAtMS > a.AtMS {
			continue
		}
		past.EvaluatedAtMS = a.AtMS
		past.SnapshotAtMS = a.AtMS
		past.StartMS = a.StartMS
		past.ResetMS = a.ResetMS
		past.RemainingPercent = new(100 - a.UsedPercent)
		r, err := Compute(past)
		if err != nil {
			return nil, err
		}
		if r.Recent.FullTokens.Value == nil {
			continue
		}
		actual := new(big.Int)
		model := ""
		mixed := false
		seen := map[string]bool{}
		valid := covered(in.Coverage, a.AtMS, b.AtMS, a.Epoch, in.EvaluatedAtMS)
		for _, f := range in.Facts {
			if f.AtMS <= a.AtMS || f.AtMS > b.AtMS || f.Pool != "" && f.Pool != in.Pool {
				continue
			}
			if seen[f.ID] {
				continue
			}
			seen[f.ID] = true
			p, ok := Normalize(in.Provider, f.Usage)
			if !ok || f.Pool == "" || f.Epoch != a.Epoch || f.AvailableAtMS > in.EvaluatedAtMS {
				valid = false
				break
			}
			if model == "" {
				model = f.Model
			} else if model != f.Model {
				mixed = true
			}
			if f.Model == "" {
				mixed = true
			}
			for _, n := range p {
				actual.Add(actual, big.NewInt(n))
			}
		}
		if !valid || actual.Sign() == 0 {
			continue
		}
		appendPoint := func(id string, estimate Estimate) {
			if estimate.FullTokens.Value == nil {
				return
			}
			full, ok := new(big.Rat).SetString(*estimate.FullTokens.Value)
			if !ok {
				return
			}
			prediction := integer(new(big.Rat).Mul(full, percent(b.UsedPercent-a.UsedPercent)), false)
			p, _ := new(big.Int).SetString(*prediction.Value, 10)
			error := new(big.Int).Abs(new(big.Int).Sub(p, actual))
			out = append(out, BacktestPoint{AtMS: a.AtMS, Model: id, Method: estimate.Method, PredictedTokens: *prediction.Value, ActualTokens: actual.String(), AbsoluteError: error.String()})
		}
		appendPoint("", r.Recent)
		if !mixed && model != "" {
			for _, scenario := range r.Models {
				if scenario.ID == model {
					appendPoint(model, scenario.Estimate)
				}
			}
		}
	}
	return out, nil
}
