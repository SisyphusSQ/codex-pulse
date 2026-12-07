package quotacapacity

import (
	"errors"
	"math/big"
)

var ErrInput = errors.New("quota capacity input is invalid")
var ErrBudget = errors.New("quota capacity query exceeds budget")

// Normalize 将各 Provider 的分量转换为互斥分量，推理包含关系遵循来源契约。
func Normalize(provider string, u Usage) ([4]int64, bool) {
	var p [4]int64
	if u.Input == nil || u.CacheRead == nil || u.Output == nil {
		return p, false
	}
	for _, n := range []*int64{u.Input, u.CacheRead, u.CacheWrite, u.Output, u.Reasoning, u.Total} {
		if n != nil && *n < 0 {
			return p, false
		}
	}
	p = [4]int64{*u.Input, *u.CacheRead, 0, *u.Output}
	switch provider {
	case "codex":
		if u.Reasoning == nil || *u.Reasoning < 0 || p[3] > int64(^uint64(0)>>1)-*u.Reasoning {
			return p, false
		}
		p[0] -= p[1]
		p[3] += *u.Reasoning
	case "agy":
		p[0] -= p[1]
	case "cursor":
		if u.CacheWrite == nil {
			return p, false
		}
		p[2] = *u.CacheWrite
	case "grok":
		if u.CacheWrite == nil {
			return p, false
		}
		p[0] -= p[1]
		p[2] = *u.CacheWrite
	default:
		return p, false
	}
	var total big.Int
	for i, n := range p {
		// Codex 的独立计数增量可能单次 cache > input，必须在区间/模型内合并后判定可分解性。
		if n < 0 && !(provider == "codex" && i == 0) {
			return p, false
		}
		total.Add(&total, big.NewInt(n))
	}
	if u.Total == nil || !total.IsInt64() || total.Int64() != *u.Total {
		return p, false
	}
	return p, true
}

func unknown(reason string) Metric { return Metric{Reason: reason} }
func unavailable(reason string) Estimate {
	return Estimate{Tokens: unknown(reason), APIMicros: unknown(reason), FullTokens: unknown(reason), FullAPIMicros: unknown(reason), Method: "none"}
}
func integer(value *big.Rat, round bool) Metric {
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(value.Num(), value.Denom(), r)
	if round && new(big.Int).Lsh(r, 1).Cmp(value.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	return Metric{Value: new(q.String())}
}
func ratio(n int64) *big.Rat     { return new(big.Rat).SetInt64(n) }
func percent(n float64) *big.Rat { return new(big.Rat).Quo(new(big.Rat).SetFloat64(n), ratio(100)) }
func addWeighted(sum *big.Rat, n int64, weight *big.Rat) {
	sum.Add(sum, new(big.Rat).Mul(ratio(n), weight))
}
func cost(parts [4]*big.Rat, rates Rates) (*big.Rat, bool) {
	out := new(big.Rat)
	for i, p := range parts {
		if p.Sign() == 0 {
			continue
		}
		if rates[i] == nil || *rates[i] < 0 {
			return nil, false
		}
		out.Add(out, new(big.Rat).Mul(p, ratio(*rates[i])))
	}
	return out.Quo(out, ratio(1_000_000)), true
}
