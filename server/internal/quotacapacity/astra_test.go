package quotacapacity

import (
	"slices"
	"strconv"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
)

// 每段 10 分钟、消耗 5 个百分点、使用 250 万未缓存输入。
func astraInput(plan string, history ...string) Input {
	now := astraPolicyStartMS + 3*DayMS
	minutes := int64(300)
	if plan == "pro" || plan == "prolite" || plan == "pro5x" || plan == "pro20x" {
		minutes = 10080
	}
	in := Input{
		Provider: "codex", Account: "account", Pool: "codex", Rule: plan, State: "fresh",
		EvaluatedAtMS: now, SnapshotAtMS: now, PriceAvailableAtMS: now - DayMS,
		WindowMinutes: minutes, StartMS: now - (minutes-60)*60_000, ResetMS: now + 60*60_000,
		RemainingPercent: new(60.0), PrecisionPP: 1, Targets: ForecastTargets("codex"),
		Coverage: []Coverage{{FromMS: now - DayMS, ThroughMS: now, Epoch: "epoch", Complete: true, AvailableAtMS: now - DayMS}},
	}
	for i := 0; i <= len(history); i++ {
		at := now - int64(len(history)-i)*10*60_000
		in.Observations = append(in.Observations, Observation{AtMS: at, StartMS: in.StartMS, ResetMS: in.ResetMS, UsedPercent: float64(i * 5), Epoch: "epoch", Rule: plan, Trusted: true})
		if i > 0 {
			in.Facts = append(in.Facts, Fact{
				ID: strconv.Itoa(i), Pool: "codex", Epoch: "epoch", Model: history[i-1], AtMS: at, AvailableAtMS: at,
				Usage: Usage{Input: new(int64(2_500_000)), CacheRead: new(int64(0)), Output: new(int64(0)), Reasoning: new(int64(0)), Total: new(int64(2_500_000))},
			})
		}
	}
	models, version := ReferenceModels("codex", now)
	in.Models = ConfirmObserved(ReferencePool(models, "codex", "codex"), "codex", "codex", in.Facts, now)
	in.PriceVersion = version
	return in
}

func astraResult(t *testing.T, in Input) (Result, Scenario) {
	t.Helper()
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(r.Models, func(s Scenario) bool { return s.ID == astra63 })
	if i < 0 {
		t.Fatal("missing Astra 6.3 scenario")
	}
	return r, r.Models[i]
}

func TestAstraStandardPolicyIsAnIndependentScenario(t *testing.T) {
	for _, plan := range []string{"plus", "pro", "prolite", "pro5x", "pro20x", "business"} {
		t.Run(plan, func(t *testing.T) {
			in := astraInput(plan, astra62, astra62, astra62, astra62)
			r, m := astraResult(t, in)
			assertValue(t, r.Recent.FullTokens, "50000000")
			assertValue(t, r.Recent.APIMicros, "240000000")
			assertValue(t, m.Estimate.FullTokens, "150000000")
			assertValue(t, m.Estimate.Tokens, "90000000")
			assertValue(t, m.Estimate.FullAPIMicros, "1200000000")
			assertValue(t, m.Estimate.APIMicros, "720000000")
			b := m.Estimate.Basis
			if m.Estimate.Method != "policy_reference" || b == nil || b.Source != "codex_astra_standard" ||
				b.Version == "" || b.SourceURL == "" || b.TokenBasis != "assumed_standard" || b.UsageFactor != "3" ||
				b.BaselineModel != astra62 || b.BaselineSamples != 4 {
				t.Fatalf("missing policy assumptions: %+v", b)
			}
			if m.Samples != 0 || m.Access != "unknown" || m.Variant != "" || m.Multiplier != nil || m.RatePPPerUSD != nil || r.BaselineModel != astra62 {
				t.Fatal("policy inferred eligibility, speed or measurements", m, r.BaselineModel)
			}
		})
	}
}

func TestAstraScaleOnceAndRoundLast(t *testing.T) {
	in := astraInput("plus", astra62, astra62, astra62)
	for _, tokens := range []int64{1, 13, 2_500_001, 1_000_000_000} {
		for i := range in.Facts {
			in.Facts[i].Usage.Input, in.Facts[i].Usage.Total = new(tokens), new(tokens)
		}
		for _, remaining := range []int64{0, 1, 33, 80, 100} {
			in.RemainingPercent = new(float64(remaining))
			r, m := astraResult(t, in)
			assertValue(t, r.Recent.FullTokens, strconv.FormatInt(tokens*20, 10))
			assertValue(t, m.Estimate.FullTokens, strconv.FormatInt(tokens*60, 10))
			assertValue(t, m.Estimate.Tokens, strconv.FormatInt(tokens*60*remaining/100, 10))
			assertValue(t, m.Estimate.APIMicros, strconv.FormatInt((tokens*60*8*remaining+50)/100, 10))
			if remaining == 0 && r.State != "exhausted" {
				t.Fatal(r.State)
			}
		}
	}
}

func TestAstraConditionalProjectionIsNotAnUnqualifiedConstraint(t *testing.T) {
	in := astraInput("plus", astra62, astra62, astra62)
	in.Targets = []string{astra63}
	in.Window = "5h"
	r, _ := astraResult(t, in)
	out := Assemble(in.EvaluatedAtMS, in.Scope, []Result{r})
	if len(out.Constraints) != 1 || out.Constraints[0].Tokens.Reason != "constraint_unknown" || out.Constraints[0].LimitingWindow != "" {
		t.Fatal(out.Constraints)
	}
	in.RemainingPercent = new(0.0)
	r, _ = astraResult(t, in)
	out = Assemble(in.EvaluatedAtMS, in.Scope, []Result{r})
	assertValue(t, out.Constraints[0].Tokens, "0")
}

func TestAstraConfirmedExhaustionWinsOverConditionalWindow(t *testing.T) {
	in := astraInput("plus", astra62, astra62, astra62)
	in.Targets = []string{astra63}
	in.Window = "week"
	in.WindowMinutes = 10080
	in.StartMS = in.ResetMS - in.WindowMinutes*60_000
	for i := range in.Observations {
		in.Observations[i].StartMS = in.StartMS
	}
	week, _ := astraResult(t, in)
	short := astraInput("plus", astra63, astra63, astra63)
	short.Targets = in.Targets
	short.Window = "5h"
	for _, remaining := range []float64{0, 0.000001} {
		short.RemainingPercent = new(remaining)
		fiveHours, model := astraResult(t, short)
		assertValue(t, model.Estimate.Tokens, "0")
		for _, order := range [][]Result{{fiveHours, week}, {week, fiveHours}} {
			c := Assemble(in.EvaluatedAtMS, in.Scope, order).Constraints[0]
			if remaining == 0 {
				if c.Tokens.Value == nil || *c.Tokens.Value != "0" || c.LimitingWindow != "5h" {
					t.Errorf("confirmed 5h exhaustion lost: %+v", c)
				}
			} else if c.Tokens.Value != nil || c.LimitingWindow != "" {
				t.Errorf("rounded estimate treated as confirmed exhaustion: %+v", c)
			}
		}
	}
}

func TestAstraPrefersOwnMeasurementAndPreservesBaselineOrder(t *testing.T) {
	in := astraInput("plus", astra62, astra62, astra62, astra63, astra63, astra63)
	r, m := astraResult(t, in)
	if m.Estimate.Method != "model_calibration" || m.Estimate.Basis != nil || m.Samples != 3 || r.BaselineModel != astra62 || m.Multiplier == nil || *m.Multiplier != "1.00" {
		t.Fatal(m, r.BaselineModel)
	}
	assertValue(t, m.Estimate.FullTokens, "50000000")
	assertValue(t, m.Estimate.Tokens, "30000000")
	assertValue(t, m.Estimate.FullAPIMicros, "400000000")
}

func TestAstraPolicyUsesOnlyPureBaselineComponentsAndTargetRates(t *testing.T) {
	in := astraInput("plus", astra62, astra62, astra62, astra63)
	// 6.3 仅一段纯输出，不能进入 6.2 输入样本，也不足以校准自身。
	in.Facts[3].Usage.Input, in.Facts[3].Usage.Output = new(int64(0)), new(int64(2_500_000))
	i := slices.IndexFunc(in.Models, func(m Model) bool { return m.ID == astra63 })
	in.Models[i].API[0] = new(int64(2_000_000))
	_, m := astraResult(t, in)
	if m.Estimate.Method != "policy_reference" || m.Samples != 1 || m.Estimate.Basis == nil || m.Estimate.Basis.BaselineSamples != 3 {
		t.Fatal(m)
	}
	assertValue(t, m.Estimate.FullAPIMicros, "300000000")
	in.Models[i].API[0] = nil
	_, m = astraResult(t, in)
	assertValue(t, m.Estimate.FullTokens, "150000000")
	if m.Estimate.FullAPIMicros.Value != nil || m.Estimate.FullAPIMicros.Reason != "price_unknown" {
		t.Fatal("unpriced component priced from another model", m)
	}
	in.RemainingPercent = new(0.0)
	_, m = astraResult(t, in)
	assertValue(t, m.Estimate.APIMicros, "0")
}

func TestAstraPolicyRejectsUncertainEvidenceAndEqualPriceFallback(t *testing.T) {
	for _, plan := range []string{"enterprise", "edu", "team", "pro_trial", "unknown"} {
		_, m := astraResult(t, astraInput(plan, astra62, astra62, astra62))
		if m.Estimate.FullTokens.Value != nil || m.Estimate.Tokens.Reason != "evidence_sparse" {
			t.Fatal(plan, m)
		}
	}
	for name, mutate := range map[string]func(*Input){
		"different rule":   func(in *Input) { in.Observations[0].Rule = "pro" },
		"different window": func(in *Input) { in.WindowMinutes = 10080 },
		"different pool":   func(in *Input) { in.Facts[0].Pool = "other" },
		"late fact":        func(in *Input) { in.Facts[0].AvailableAtMS = in.EvaluatedAtMS + 1 },
		"stale":            func(in *Input) { in.State = "stale" },
		"conflict":         func(in *Input) { in.Reason = "source_conflict" },
		"unknown account":  func(in *Input) { in.Account = "" },
		"future snapshot":  func(in *Input) { in.SnapshotAtMS++ },
		"unconfirmed baseline": func(in *Input) {
			for i := range in.Models {
				if in.Models[i].ID == astra62 {
					in.Models[i].Access = "unknown"
				}
			}
		},
		"fast baseline": func(in *Input) {
			for i := range in.Models {
				if in.Models[i].ID == astra62 {
					in.Models[i].Variant = "Fast"
				}
			}
		},
		"mixed interval": func(in *Input) {
			extra := in.Facts[0]
			extra.ID, extra.Model = "other", "gpt-6.2-sol"
			in.Facts = append(in.Facts, extra)
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := astraInput("plus", astra62, astra62, astra62)
			mutate(&in)
			_, m := astraResult(t, in)
			if m.Estimate.Method != "none" || m.Estimate.Tokens.Value != nil || m.Estimate.FullTokens.Value != nil || m.Estimate.Basis != nil {
				t.Fatal("unsupported policy or generic API fallback", m)
			}
		})
	}
	in := astraInput("plus", astra62, astra62, astra63, astra63)
	in.RemainingPercent = new(0.0)
	_, m := astraResult(t, in)
	assertValue(t, m.Estimate.Tokens, "0")
	assertValue(t, m.Estimate.APIMicros, "0")
	if m.Estimate.Method != "confirmed_zero" || m.Estimate.FullTokens.Value != nil {
		t.Fatal(m)
	}
}

func TestAstraPurchasedCreditsUseIndependentStandardRates(t *testing.T) {
	for _, tc := range []struct {
		input, cached, output, reasoning int64
		want                             string
	}{
		{1, 0, 0, 0, "5000000"},
		{1, 1, 0, 0, "100000000"},
		{0, 0, 1, 1, "1000000"},
	} {
		in := astraInput("plus", astra62, astra62, astra62, astra63)
		for i := range in.Facts {
			in.Facts[i].Usage = Usage{Input: &tc.input, CacheRead: &tc.cached, Output: &tc.output, Reasoning: &tc.reasoning, Total: new(tc.input + tc.output + tc.reasoning)}
		}
		credit := creditbalance.View{LimitID: "codex", Balance: new("1000"), Freshness: "fresh", ObservedAtMS: in.EvaluatedAtMS}
		r, m := astraResult(t, CreditInput(in, credit, in.Models))
		if r.Rule != CodexCreditVersion || r.WindowMinutes != 0 || m.Estimate.Method != "official_rate" || m.Estimate.Basis != nil || m.Estimate.FullTokens.Value != nil || m.Variant != "Standard" {
			t.Fatal(m, r.Rule)
		}
		assertValue(t, m.Estimate.Tokens, tc.want)
		assertValue(t, r.Recent.Tokens, tc.want)
	}
}

func TestAstraBacktestHoldsOutTargetAndLateCoverage(t *testing.T) {
	// 全段确认过 6.3 权限，但历史预测时只有参考目录，首笔消费在留出段。
	in := astraInput("plus", astra62, astra62, astra62, astra63)
	last := &in.Facts[3]
	last.Usage.Input, last.Usage.Total = new(int64(7_500_000)), new(int64(7_500_000))
	points, err := Backtest(in)
	if err != nil || len(points) != 2 || points[0].PredictedTokens != "2500000" || points[1].Method != "policy_reference" || points[1].Model != astra63 || points[1].PredictedTokens != "7500000" || points[1].AbsoluteError != "0" {
		t.Fatal(points, err)
	}
	// 单有价格目录和留出段消费，不能补出此前不存在的同池参考身份。
	withoutReference := in
	catalog, _ := ReferenceModels(in.Provider, in.EvaluatedAtMS)
	withoutReference.Models = ConfirmObserved(catalog, in.Provider, in.Pool, in.Facts, in.EvaluatedAtMS)
	points, err = Backtest(withoutReference)
	if err != nil || len(points) != 1 || points[0].Model != "" {
		t.Fatal("held-out usage invented a reference scenario", points, err)
	}
	// 第三段的证明直到留出段结束才补齐，不能与前两段合并后提前用于预测。
	late := in.Coverage[0]
	late.FromMS, late.AvailableAtMS = in.Observations[2].AtMS, in.EvaluatedAtMS
	in.Coverage[0].ThroughMS = late.FromMS
	in.Coverage = append(in.Coverage, late)
	points, err = Backtest(in)
	if err != nil || len(points) != 0 {
		t.Fatal("future coverage trained an earlier prediction", points, err)
	}
}

func TestAstraBacktestSkipsUnfinishedOrDifferentWindows(t *testing.T) {
	for _, future := range []bool{true, false} {
		in := astraInput("plus", astra62, astra62, astra62, astra63)
		if future {
			// A proof that extends past the evaluation time cannot make a future endpoint known.
			in.Observations[4].AtMS++
			in.Coverage[0].ThroughMS++
		} else {
			// Keep a valid training history, then append a pair from a different kind of window.
			a := in.Observations[3]
			a.AtMS++
			a.StartMS = a.ResetMS - 7*DayMS
			in.Observations[4].StartMS = a.StartMS
			in.Observations = append(in.Observations, a)
		}
		if points, err := Backtest(in); err != nil || len(points) != 0 {
			t.Errorf("ineligible holdout future=%t: %+v %v", future, points, err)
		}
	}
}
