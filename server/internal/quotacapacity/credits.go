package quotacapacity

import (
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
)

// CodexCreditVersion 对应 https://learn.chatgpt.com/docs/pricing 的 Standard Token rates。
const CodexCreditVersion = "codex-credits-standard-2026-12-06"

// 单位是 microcredits / 百万 Token；这是单位缩放，不是 Credits/USD 汇率。
var codexCreditRates = map[string][3]int64{
	"gpt-6.2-astra": {200_000_000, 10_000_000, 1_000_000_000},
	"gpt-6.2-sol":   {50_000_000, 2_500_000, 250_000_000},
	"gpt-6.1-sol":   {50_000_000, 2_500_000, 250_000_000},
	"gpt-6.1-terra": {25_000_000, 1_250_000, 125_000_000},
	"gpt-6-astra":   {250_000_000, 25_000_000, 1_250_000_000},
	"gpt-6-sol":     {50_000_000, 5_000_000, 250_000_000},
	"gpt-6-luna":    {2_500_000, 250_000, 12_500_000},
	"gpt-5.6-sol":   {125_000_000, 12_500_000, 750_000_000},
	"gpt-5.6-terra": {50_000_000, 5_000_000, 300_000_000},
	"gpt-5.6-luna":  {5_000_000, 500_000, 30_000_000},
}

// CreditInput 将独立购买余额接到官方费率路径，只复用同账号近期结构，不挪用订阅预算。
func CreditInput(base Input, credit creditbalance.View, models []Model) Input {
	plan := strings.ToLower(base.Rule)
	base.Pool = "credits:" + credit.LimitID
	base.Window = base.Pool
	base.StartMS = 0
	base.ResetMS = 0
	base.Observations = nil
	base.RemainingPercent = nil
	base.SnapshotAtMS = credit.ObservedAtMS
	base.State = credit.Freshness
	base.Rule = CodexCreditVersion
	base.Budget = &Budget{Unit: "microcredits", UsagePool: "codex"}
	base.Models = make([]Model, 0, len(models))
	for _, m := range models {
		m.Pool = base.Pool
		m.Variant = "Standard"
		if r, ok := codexCreditRates[m.ID]; ok {
			m.Official = &Rates{new(r[0]), new(r[1]), nil, new(r[2])}
			m.OfficialUnit = "microcredits"
		}
		base.Models = append(base.Models, m)
	}
	base.Reason = ""
	if credit.Balance != nil {
		if b, ok := new(big.Rat).SetString(*credit.Balance); ok && b.Sign() >= 0 {
			base.Budget.Balance = new(big.Rat).Mul(b, ratio(1_000_000)).RatString()
		}
	}
	if base.Budget.Balance == "" {
		base.Reason = "budget_unknown"
	}
	if credit.Unlimited != nil && *credit.Unlimited {
		base.Reason = "budget_unlimited"
	}
	if credit.LimitID != "codex" {
		base.Reason = "official_rate_unknown"
	}
	if !slices.Contains([]string{"plus", "pro", "prolite", "pro5x", "pro20x"}, plan) {
		base.Reason = "official_rate_unknown"
	}
	return base
}

func habitPool(in Input) string {
	if in.Budget != nil && in.Budget.UsagePool != "" {
		return in.Budget.UsagePool
	}
	return in.Pool
}

func officialRecent(in Input, facts []Fact, models map[string]Model, totalParts [4]*big.Rat) Estimate {
	b, ok := new(big.Rat).SetString(in.Budget.Balance)
	if !ok || b.Sign() < 0 {
		return unavailable("budget_unknown")
	}
	if b.Sign() == 0 {
		return zeroEstimate()
	}
	tokens, official, api := new(big.Rat), new(big.Rat), new(big.Rat)
	apiKnown := true
	type key struct{ epoch, model string }
	type group struct {
		parts           [4]*big.Rat
		weighted        [4]*big.Rat
		weightedTokens  big.Rat
		cacheCorrection bool
	}
	groups := map[key]*group{}
	for _, f := range facts {
		if f.Pool == "" && f.AtMS >= in.EvaluatedAtMS-7*DayMS && covered(in.Coverage, f.AtMS, f.AtMS, f.Epoch, in.EvaluatedAtMS) {
			return unavailable("usage_structure_unknown")
		}
		if f.Pool != habitPool(in) || f.AtMS < in.EvaluatedAtMS-7*DayMS || !covered(in.Coverage, f.AtMS, f.AtMS, f.Epoch, in.EvaluatedAtMS) {
			continue
		}
		if f.AvailableAtMS > in.EvaluatedAtMS {
			return unavailable("data_incomplete")
		}
		p, ok := Normalize(in.Provider, f.Usage)
		if !ok {
			return unavailable("usage_structure_unknown")
		}
		k := key{f.Epoch, f.Model}
		g := groups[k]
		if g == nil {
			g = &group{parts: [4]*big.Rat{new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)}, weighted: [4]*big.Rat{new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)}}
			groups[k] = g
		}
		w := new(big.Rat).SetFloat64(math.Exp2(-float64(in.EvaluatedAtMS-f.AtMS) / float64(3*DayMS)))
		addWeighted(&g.weightedTokens, *f.Usage.Total, w)
		g.cacheCorrection = g.cacheCorrection || p[0] < 0
		for i, n := range p {
			g.parts[i].Add(g.parts[i], ratio(n))
			addWeighted(g.weighted[i], n, w)
		}
	}
	// cache 修正先在完整来源代次/模型内合并；衰减权重取真实 Token 消费时间，修正本身不新增 Token。
	for _, g := range groups {
		rawTokens := new(big.Rat)
		for _, part := range g.parts {
			if part.Sign() < 0 {
				return unavailable("usage_structure_unknown")
			}
			rawTokens.Add(rawTokens, part)
		}
		if rawTokens.Sign() == 0 {
			continue
		}
		w := new(big.Rat).Quo(&g.weightedTokens, rawTokens)
		for i, part := range g.parts {
			if g.cacheCorrection {
				part.Mul(part, w)
			} else {
				part.Set(g.weighted[i])
			}
			totalParts[i].Add(totalParts[i], part)
			tokens.Add(tokens, part)
		}
	}
	for k, g := range groups {
		parts := g.parts
		groupTokens := new(big.Rat)
		for _, part := range parts {
			groupTokens.Add(groupTokens, part)
		}
		if groupTokens.Sign() == 0 {
			continue
		}
		m, known := models[k.model]
		if !known || m.Official == nil || m.OfficialUnit != in.Budget.Unit {
			return unavailable("official_rate_unknown")
		}
		c, ok := cost(parts, *m.Official)
		if !ok {
			return unavailable("official_rate_unknown")
		}
		official.Add(official, c)
		c, ok = cost(parts, m.API)
		if !ok {
			apiKnown = false
		} else {
			api.Add(api, c)
		}
	}
	if tokens.Sign() == 0 {
		return unavailable("usage_structure_unknown")
	}
	if official.Sign() <= 0 {
		return unavailable("official_rate_unknown")
	}
	factor := new(big.Rat).Quo(b, official)
	out := Estimate{Method: "official_rate", Tokens: integer(new(big.Rat).Mul(tokens, factor), false), APIMicros: unknown("price_unknown"), FullTokens: unknown("official_balance"), FullAPIMicros: unknown("official_balance")}
	if apiKnown {
		out.APIMicros = integer(new(big.Rat).Mul(api, factor), true)
	}
	return out
}
