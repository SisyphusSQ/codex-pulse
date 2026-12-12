package quotacapacity

import (
	"cmp"
	"math"
	"math/big"
	"slices"
)

type interval struct {
	facts      int64
	start, end int64
	q          float64
	parts      [4]int64
	price      *big.Rat
	model      string
}

type sums struct {
	facts         int64
	q, price      big.Rat
	parts         [4]*big.Rat
	count, span   int64
	pp            float64
	from, through int64
	priced        bool
}

func newSums() *sums {
	return &sums{parts: newParts(), priced: true}
}

func newParts() [4]*big.Rat {
	return [4]*big.Rat{new(big.Rat), new(big.Rat), new(big.Rat), new(big.Rat)}
}

func (s *sums) add(v interval, w *big.Rat) {
	s.facts += v.facts
	s.q.Add(&s.q, new(big.Rat).Mul(percent(v.q), w))
	for i, n := range v.parts {
		addWeighted(s.parts[i], n, w)
	}
	if v.price == nil {
		s.priced = false
	} else {
		s.price.Add(&s.price, new(big.Rat).Mul(v.price, w))
	}
	s.count++
	s.span += v.end - v.start
	s.pp += v.q
	if s.from == 0 || v.start < s.from {
		s.from = v.start
	}
	s.through = max(s.through, v.end)
}

func (s *sums) valid(precision float64) bool {
	// pair 只接纳非负且总量为正的完整区间。
	return s != nil && s.count >= 3 && s.span >= 30*60_000 && s.pp >= max(5, precision*5) && s.q.Sign() > 0
}

// Compute 返回同一账号、额度池、实际窗口及参考价格基准下的容量。
func Compute(in Input) (Result, error) {
	if !slices.Contains([]string{"codex", "cursor", "grok", "agy"}, in.Provider) || in.EvaluatedAtMS < 0 || math.IsNaN(in.PrecisionPP) || math.IsInf(in.PrecisionPP, 0) || in.PrecisionPP < 0 {
		return Result{}, ErrInput
	}
	if len(in.Facts) > MaxFacts || len(in.Observations) > MaxObservations || len(in.Coverage) > MaxObservations || len(in.Models) > 2048 {
		return Result{}, ErrBudget
	}
	in.Coverage = prepareCoverage(in.Coverage, in.EvaluatedAtMS)
	out := Result{Provider: in.Provider, Account: in.Account, Pool: in.Pool, Window: in.Window, Scope: in.Scope, Rule: in.Rule, PriceVersion: in.PriceVersion, EvaluatedAtMS: in.EvaluatedAtMS, SnapshotAtMS: in.SnapshotAtMS, StartMS: in.StartMS, ResetMS: in.ResetMS, State: "unavailable", BudgetUnit: "subscription_percent", Models: []Scenario{}, Evidence: Evidence{Components: []string{}, Models: []string{}}}
	out.PoolName, out.WindowMinutes = in.PoolName, in.WindowMinutes
	if in.Budget != nil {
		out.BudgetUnit = in.Budget.Unit
	}
	reason := in.Reason
	if in.RemainingPercent != nil && (math.IsNaN(*in.RemainingPercent) || math.IsInf(*in.RemainingPercent, 0) || *in.RemainingPercent < 0 || *in.RemainingPercent > 100) {
		return Result{}, ErrInput
	}
	switch {
	case in.Account == "":
		reason = "identity_unknown"
	case in.Pool == "":
		reason = "pool_unknown"
	case in.State != "fresh":
		reason = "evidence_stale"
	case in.StartMS > in.EvaluatedAtMS || (in.Budget == nil && (in.ResetMS <= in.EvaluatedAtMS || in.ResetMS <= in.StartMS)):
		reason = "window_expired"
	case in.RemainingPercent == nil && in.Budget == nil:
		reason = "budget_unknown"
	}
	models := map[string]Model{}
	for _, m := range in.Models {
		models[m.ID] = m
	}
	seen := map[string]int{}
	facts := make([]Fact, 0, len(in.Facts))
	for _, f := range in.Facts {
		if f.AtMS > in.EvaluatedAtMS {
			continue
		}
		if i, ok := seen[f.ID]; ok {
			if !sameFact(facts[i], f) {
				return Result{}, ErrInput
			}
			facts[i].AvailableAtMS = min(facts[i].AvailableAtMS, f.AvailableAtMS)
			continue
		}
		if f.ID == "" || f.AtMS < 0 {
			return Result{}, ErrInput
		}
		seen[f.ID] = len(facts)
		facts = append(facts, f)
	}
	for _, f := range facts {
		if f.AvailableAtMS > in.EvaluatedAtMS || f.Pool != habitPool(in) || f.AtMS < in.EvaluatedAtMS-7*DayMS || !covered(in.Coverage, f.AtMS, f.AtMS, f.Epoch, in.EvaluatedAtMS) {
			continue
		}
		out.Evidence.Models = append(out.Evidence.Models, f.Model)
	}
	slices.SortFunc(facts, func(a, b Fact) int { return cmp.Compare(a.AtMS, b.AtMS) })
	slices.Sort(out.Evidence.Models)
	out.Evidence.Models = slices.Compact(out.Evidence.Models)
	intervals, intervalReason := pair(in, facts, models)
	recent := newSums()
	single := map[string]*sums{}
	for _, v := range intervals {
		w := new(big.Rat).SetFloat64(math.Exp2(-float64(in.EvaluatedAtMS-v.end) / float64(3*DayMS)))
		if v.start >= in.EvaluatedAtMS-7*DayMS {
			recent.add(v, w)
		}
		if v.model != "" {
			s := single[v.model]
			if s == nil {
				s = newSums()
				single[v.model] = s
			}
			s.add(v, w)
		}
	}
	out.Evidence.Intervals, out.Evidence.SpanMS, out.Evidence.ConsumedPP, out.Evidence.FromMS, out.Evidence.ThroughMS = recent.count, recent.span, recent.pp, recent.from, recent.through
	if reason == "" && !recent.valid(in.PrecisionPP) {
		reason = cmp.Or(intervalReason, "evidence_sparse")
	}
	preliminary := in.Provider == "agy" && in.ReferenceBudget != nil && in.Reason == "" && (reason == "evidence_sparse" || reason == "data_incomplete") && recent.count > 0 && recent.facts >= 5 && recent.pp >= max(3, in.PrecisionPP*3) && recent.priced && recent.price.Cmp(big.NewRat(15, 100)) >= 0
	if preliminary {
		reason = ""
	}
	if reason == "" && in.RemainingPercent == nil {
		reason = "budget_unknown"
	}
	out.Reason = reason
	out.Recent = unavailable(reason)
	if reason == "" {
		out.State = "available"
		out.Recent = calibrated(recent, percent(*in.RemainingPercent))
		if preliminary {
			out.State = "reference"
			out.Recent.Method = "api_reference"
		}
		if *in.RemainingPercent == 0 {
			out.State = "exhausted"
			out.Recent.Method = "confirmed_zero"
			out.Recent.APIMicros = Metric{Value: new("0")}
		}
	} else if reason == "evidence_sparse" || reason == "data_incomplete" {
		if in.RemainingPercent != nil && *in.RemainingPercent == 0 {
			out.State = "exhausted"
			out.Reason = ""
			out.Recent = zeroEstimate()
		}
	}
	parts := recent.parts
	if in.Budget != nil {
		parts = newParts()
	}
	if in.Budget != nil && in.Reason == "" && in.State == "fresh" && in.Account != "" && in.Pool != "" && in.StartMS <= in.EvaluatedAtMS {
		out.Recent = officialRecent(in, facts, models, parts)
		out.Reason = out.Recent.Tokens.Reason
		if out.Recent.Tokens.Value != nil {
			out.State = "available"
			if out.Recent.Method == "confirmed_zero" {
				out.State = "exhausted"
			}
			reason = ""
		} else {
			reason = out.Reason
		}
	}
	for _, p := range parts {
		out.Evidence.Components = append(out.Evidence.Components, p.FloatString(6))
	}
	for _, m := range in.Models {
		if m.Support == "retired" || m.Access == "denied" || in.Targets != nil && !slices.Contains(in.Targets, m.ID) {
			continue
		}
		s := Scenario{ID: m.ID, Name: cmp.Or(m.Name, m.ID), Pool: m.Pool, Variant: m.Variant, Support: m.Support, Access: m.Access, Estimate: unavailable(reason)}
		switch {
		case m.Pool == "":
			s.Estimate = unavailable("pool_unknown")
		case m.Pool != in.Pool:
			continue
		case m.Support != "confirmed" && m.Support != "reference":
			s.Estimate = unavailable("model_support_unknown")
		case m.Support != "reference" && (m.Access != "confirmed" || m.AccessAtMS > in.EvaluatedAtMS):
			s.Estimate = unavailable("permission_unknown")
		case in.Reason != "" || in.State != "fresh" || in.Account == "" || in.StartMS > in.EvaluatedAtMS || (in.Budget == nil && (in.ResetMS <= in.EvaluatedAtMS || in.ResetMS <= in.StartMS)):
			s.Estimate = unavailable(reason)
		case in.Budget == nil && in.RemainingPercent != nil && single[m.ID].valid(in.PrecisionPP):
			s.Estimate = calibrated(single[m.ID], percent(*in.RemainingPercent))
			s.Estimate.Method = "model_calibration"
		case in.Budget == nil && in.Provider == "codex" && m.ID == astra63:
			s.Estimate = astraPolicyEstimate(in, m, models[astra62], single[astra62], reason)
		default:
			s.Estimate = modelEstimate(in, m, parts, recent, reason)
		}
		if in.Provider == "agy" && s.Estimate.Method == "api_reference" {
			source := "pool_calibration"
			if preliminary {
				source = "small_sample_ratio"
			}
			s.Estimate.Basis = &EstimateBasis{Source: source, Version: Version, TokenBasis: "observed_mix"}
			if s.Estimate.FullAPIMicros.Value != nil {
				s.Estimate.Basis.FullAPIMicros = *s.Estimate.FullAPIMicros.Value
			}
		}
		if s.Estimate.FullTokens.Value == nil && allowAGYReference(in, m) {
			s.Estimate = agyReferenceEstimate(in, m)
			out.State, out.Reason = "reference", ""
			if *in.RemainingPercent == 0 {
				out.State = "exhausted"
			}
		}

		if out.State == "exhausted" && (s.Estimate.Tokens.Reason == "data_incomplete" || s.Estimate.Tokens.Reason == "evidence_sparse") {
			s.Estimate.Tokens = Metric{Value: new("0")}
			s.Estimate.APIMicros = Metric{Value: new("0")}
			s.Estimate.Method = "confirmed_zero"
		}
		if single[m.ID] != nil {
			s.Samples = single[m.ID].count
		}
		if s.Estimate.FullAPIMicros.Value != nil && s.Estimate.Method != "policy_reference" {
			full, ok := new(big.Rat).SetString(*s.Estimate.FullAPIMicros.Value)
			if ok && full.Sign() > 0 {
				s.RatePPPerUSD = new(new(big.Rat).Quo(ratio(100_000_000), full).FloatString(4))
			}
		}
		out.Models = append(out.Models, s)
	}

	// 倍率只与同账号、同池、同窗口的首个实测模型比较。
	for _, id := range in.Targets {
		for _, m := range out.Models {
			if m.ID == id && m.Estimate.Method == "model_calibration" && m.RatePPPerUSD != nil {
				out.BaselineModel = id
				break
			}
		}
		if out.BaselineModel != "" {
			break
		}
	}
	if out.BaselineModel != "" {
		var baseline *big.Rat
		for _, m := range out.Models {
			if m.ID == out.BaselineModel {
				baseline, _ = new(big.Rat).SetString(*m.RatePPPerUSD)
			}
		}
		if baseline != nil && baseline.Sign() > 0 {
			for i := range out.Models {
				if r := out.Models[i].RatePPPerUSD; r != nil {
					rate, _ := new(big.Rat).SetString(*r)
					out.Models[i].Multiplier = new(new(big.Rat).Quo(rate, baseline).FloatString(2))
				}
			}
		}
	}
	return out, nil
}

func sameFact(a, b Fact) bool {
	if a.AtMS != b.AtMS || a.Pool != b.Pool || a.Model != b.Model || a.Epoch != b.Epoch {
		return false
	}
	for i, x := range []*int64{a.Usage.Input, a.Usage.CacheRead, a.Usage.CacheWrite, a.Usage.Output, a.Usage.Reasoning, a.Usage.Total} {
		y := []*int64{b.Usage.Input, b.Usage.CacheRead, b.Usage.CacheWrite, b.Usage.Output, b.Usage.Reasoning, b.Usage.Total}[i]
		if (x == nil) != (y == nil) || x != nil && *x != *y {
			return false
		}
	}
	return true
}

func covered(cs []Coverage, start, end int64, epoch string, at int64) bool {
	i, exact := slices.BinarySearchFunc(cs, Coverage{Epoch: epoch, FromMS: start}, coverageOrder)
	if !exact {
		i--
	}
	return i >= 0 && i < len(cs) && cs[i].Epoch == epoch && cs[i].FromMS <= start && cs[i].ThroughMS >= end
}

func coverageOrder(a, b Coverage) int {
	return cmp.Or(cmp.Compare(a.Epoch, b.Epoch), cmp.Compare(a.FromMS, b.FromMS))
}
func prepareCoverage(cs []Coverage, at int64) []Coverage {
	cs = slices.Clone(cs)
	cs = slices.DeleteFunc(cs, func(c Coverage) bool { return !c.Complete || c.AvailableAtMS > at || c.ThroughMS < c.FromMS })
	slices.SortFunc(cs, coverageOrder)
	out := []Coverage{}
	for _, c := range cs {
		n := len(out)
		if n > 0 && out[n-1].Epoch == c.Epoch && c.FromMS <= out[n-1].ThroughMS {
			out[n-1].ThroughMS = max(out[n-1].ThroughMS, c.ThroughMS)
		} else {
			out = append(out, c)
		}
	}
	return out
}

func matchesWindow(in Input, o Observation) bool {
	return in.Provider != "codex" || in.WindowMinutes <= 0 || o.ResetMS-o.StartMS == in.WindowMinutes*60_000
}

func pair(in Input, facts []Fact, models map[string]Model) ([]interval, string) {
	obs := slices.Clone(in.Observations)
	slices.SortFunc(obs, func(a, b Observation) int { return cmp.Compare(a.AtMS, b.AtMS) })
	for i := 0; i < len(obs); {
		j := i + 1
		for j < len(obs) && obs[j].AtMS == obs[i].AtMS {
			j++
		}
		conflict := false
		for _, o := range obs[i+1 : j] {
			if o.UsedPercent != obs[i].UsedPercent || o.Epoch != obs[i].Epoch || o.Rule != obs[i].Rule || o.ResetMS != obs[i].ResetMS || o.StartMS != obs[i].StartMS {
				conflict = true
			}
		}
		if conflict {
			for k := i; k < j; k++ {
				obs[k].Trusted = false
			}
		}
		i = j
	}
	cycles := []int64{}
	for i := len(obs) - 1; i >= 0; i-- {
		o := obs[i]
		if o.AtMS <= in.EvaluatedAtMS && o.AtMS >= in.EvaluatedAtMS-28*DayMS && o.Rule == in.Rule && matchesWindow(in, o) && !slices.Contains(cycles, o.ResetMS) && len(cycles) < 4 {
			cycles = append(cycles, o.ResetMS)
		}
	}
	result := []interval{}
	reason := ""
	var first *Observation
	cursor := 0
	for _, o := range obs {
		if o.AtMS > in.EvaluatedAtMS || o.AtMS < in.EvaluatedAtMS-28*DayMS {
			continue
		}
		if !slices.Contains(cycles, o.ResetMS) || !matchesWindow(in, o) {
			first = nil
			continue
		}
		if !o.Trusted || o.Epoch == "" || o.Rule == "" || o.Rule == "unknown" || o.Rule != in.Rule || o.AtMS < o.StartMS || o.AtMS >= o.ResetMS || math.IsNaN(o.UsedPercent) || math.IsInf(o.UsedPercent, 0) || o.UsedPercent < 0 || o.UsedPercent > 100 {
			first = nil
			continue
		}
		if first == nil || first.ResetMS != o.ResetMS || first.Epoch != o.Epoch || first.StartMS != o.StartMS || o.UsedPercent < first.UsedPercent {
			first = new(o)
			continue
		}
		if o.AtMS == first.AtMS {
			if o.UsedPercent != first.UsedPercent {
				first = nil
			}
			continue
		}
		if o.UsedPercent == first.UsedPercent {
			continue
		}
		v := interval{start: first.AtMS, end: o.AtMS, q: o.UsedPercent - first.UsedPercent, price: new(big.Rat)}
		valid := covered(in.Coverage, v.start, v.end, o.Epoch, in.EvaluatedAtMS)
		byModel := map[string][4]int64{}
		for cursor < len(facts) && facts[cursor].AtMS <= v.start {
			cursor++
		}
		for j := cursor; j < len(facts) && facts[j].AtMS <= v.end; j++ {
			f := facts[j]
			if f.Pool != "" && f.Pool != in.Pool {
				continue
			}
			p, ok := Normalize(in.Provider, f.Usage)
			if !ok || f.Pool == "" || f.Epoch != o.Epoch || f.AvailableAtMS > in.EvaluatedAtMS {
				valid = false
				continue
			}
			mp := byModel[f.Model]
			if p != [4]int64{} {
				v.facts++
			}
			valid = addParts(&v.parts, p) && valid
			valid = addParts(&mp, p) && valid
			byModel[f.Model] = mp
		}
		for id, p := range byModel {
			if p == [4]int64{} {
				delete(byModel, id)
				continue
			}
			for _, n := range p {
				if n < 0 {
					valid = false
				}
			}
			m, ok := models[id]
			fp := [4]*big.Rat{ratio(p[0]), ratio(p[1]), ratio(p[2]), ratio(p[3])}
			c, priced := cost(fp, m.API)
			if !ok || !priced {
				v.price = nil
			} else if v.price != nil {
				v.price.Add(v.price, c)
			}
		}
		if v.parts == [4]int64{} {
			valid = false
		}
		if valid {
			if len(byModel) == 1 {
				for id := range byModel {
					v.model = id
				}
			}
			result = append(result, v)
		} else {
			reason = "data_incomplete"
		}
		first = new(o)
	}
	return result, reason
}

func addParts(dst *[4]int64, src [4]int64) bool {
	for i, n := range src {
		if n > 0 && dst[i] > math.MaxInt64-n || n < 0 && dst[i] < math.MinInt64-n {
			return false
		}
		dst[i] += n
	}
	return true
}

func calibrated(s *sums, r *big.Rat) Estimate {
	t := new(big.Rat)
	for _, part := range s.parts {
		t.Add(t, part)
	}
	t.Quo(t, &s.q)
	out := Estimate{Tokens: integer(new(big.Rat).Mul(t, r), false), FullTokens: integer(t, false), APIMicros: unknown("price_unknown"), FullAPIMicros: unknown("price_unknown"), Method: "recent_calibration"}
	if s.priced {
		c := new(big.Rat).Quo(&s.price, &s.q)
		out.APIMicros = integer(new(big.Rat).Mul(c, r), true)
		out.FullAPIMicros = integer(c, true)
	}
	return out
}

func zeroEstimate() Estimate {
	z := Metric{Value: new("0")}
	return Estimate{Tokens: z, APIMicros: z, FullTokens: unknown("evidence_sparse"), FullAPIMicros: unknown("evidence_sparse"), Method: "confirmed_zero"}
}

func modelEstimate(in Input, m Model, parts [4]*big.Rat, recent *sums, reason string) Estimate {
	if in.Budget != nil {
		if balance, ok := new(big.Rat).SetString(in.Budget.Balance); ok && balance.Sign() == 0 {
			return zeroEstimate()
		}
	}
	if in.Budget != nil && (reason == "usage_structure_unknown" || reason == "data_incomplete") {
		return unavailable(reason)
	}
	if in.Budget == nil && in.RemainingPercent != nil && *in.RemainingPercent == 0 && reason != "" {
		return zeroEstimate()
	}
	total := new(big.Rat)
	for _, p := range parts {
		total.Add(total, p)
	}
	if total.Sign() == 0 {
		return unavailable("usage_structure_unknown")
	}
	p, priced := cost(parts, m.API)
	var capacity *big.Rat
	method := "api_reference"
	if in.Budget != nil && m.Official != nil && m.OfficialUnit == in.Budget.Unit {
		b, ok := new(big.Rat).SetString(in.Budget.Balance)
		if !ok || b.Sign() < 0 {
			return unavailable("budget_unknown")
		}
		rate, known := cost(parts, *m.Official)
		if !known || rate.Sign() <= 0 {
			return unavailable("official_rate_unknown")
		}
		capacity = new(big.Rat).Mul(new(big.Rat).Quo(b, rate), total)
		method = "official_rate"
	} else {
		if in.Budget != nil {
			return unavailable("official_rate_unknown")
		}
		if reason != "" {
			return unavailable(reason)
		}
		if !recent.priced || !priced || p.Sign() <= 0 {
			return unavailable("price_unknown")
		}
		budget := new(big.Rat).Quo(&recent.price, &recent.q)

		capacity = new(big.Rat).Mul(new(big.Rat).Quo(budget, p), total)
	}
	out := Estimate{Tokens: integer(capacity, false), APIMicros: unknown("price_unknown"), FullTokens: unknown("official_balance"), FullAPIMicros: unknown("official_balance"), Method: method}
	if priced {
		out.APIMicros = integer(new(big.Rat).Mul(new(big.Rat).Quo(capacity, total), p), true)
	}
	if in.Budget == nil && in.RemainingPercent != nil {
		out.FullTokens = out.Tokens
		out.FullAPIMicros = out.APIMicros
		r := percent(*in.RemainingPercent)
		out.Tokens = integer(new(big.Rat).Mul(capacity, r), false)
		if priced {
			out.APIMicros = integer(new(big.Rat).Mul(new(big.Rat).Mul(new(big.Rat).Quo(capacity, total), p), r), true)
		}
	}
	return out
}
