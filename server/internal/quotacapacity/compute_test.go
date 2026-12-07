package quotacapacity

import (
	"strconv"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
)

func sample() Input {
	now := int64(40 * DayMS)
	in := Input{Provider: "codex", Account: "account", Pool: "codex", Window: "week", Scope: "observed_only", Rule: "plan-v1", PriceVersion: "price-v1", State: "fresh", EvaluatedAtMS: now, SnapshotAtMS: now, StartMS: now - DayMS, ResetMS: now + DayMS, RemainingPercent: new(60.0), PrecisionPP: 1}
	in.Models = []Model{{ID: "used", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(800_000)), nil, nil, nil}}, {ID: "one", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(1_000_000)), nil, nil, nil}}, {ID: "four", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(4_000_000)), nil, nil, nil}}, {ID: "twelve", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(12_000_000)), nil, nil, nil}}}
	for i := range 5 {
		at := now - int64(4-i)*10*60_000
		in.Observations = append(in.Observations, Observation{AtMS: at, StartMS: in.StartMS, ResetMS: in.ResetMS, UsedPercent: float64(i * 5), Epoch: "epoch", Rule: in.Rule, Trusted: true})
		if i > 0 {
			in.Facts = append(in.Facts, Fact{ID: strconv.Itoa(i), Model: "used", Pool: "codex", Epoch: "epoch", AtMS: at, AvailableAtMS: at, Usage: Usage{Input: new(int64(2_500_000)), CacheRead: new(int64(0)), Output: new(int64(0)), Reasoning: new(int64(0)), Total: new(int64(2_500_000))}})
		}
	}
	in.Coverage = []Coverage{{FromMS: now - DayMS, ThroughMS: now, AvailableAtMS: now - DayMS, Epoch: "epoch", Complete: true}}
	in.PriceAvailableAtMS = now - DayMS
	return in
}

func assertValue(t *testing.T, m Metric, want string) {
	t.Helper()
	if m.Value == nil || *m.Value != want {
		t.Fatalf("metric=%+v want %s", m, want)
	}
}

func TestFormulaExamples(t *testing.T) {
	in := sample()
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
	assertValue(t, r.Recent.APIMicros, "24000000")
	assertValue(t, r.Recent.FullTokens, "50000000")
	for i, want := range []string{"30000000", "24000000", "6000000", "2000000"} {
		assertValue(t, r.Models[i].Estimate.Tokens, want)
	}
}

func TestCatalogUsesCanonicalIdentityWithoutInferringAccess(t *testing.T) {
	if Canonical("codex", "OpenAI:GPT-5.6") != "gpt-5.6-sol" || Canonical("codex", "codex/GPT-6.2-SOL") != "gpt-6.2-sol" {
		t.Fatal("known aliases split")
	}
	models, _ := ReferenceModels("codex", 2_000_000_000_000)
	seen := map[string]bool{}
	for _, m := range models {
		if seen[m.ID] || m.Pool != "" || m.Support != "unknown" || m.Access != "unknown" {
			t.Fatal("catalog duplicated identity or inferred entitlement", m)
		}
		seen[m.ID] = true
	}
	confirmed := ConfirmObserved([]Model{{ID: "gpt-6.2-sol", Support: "unknown", Access: "unknown"}}, "codex", "codex", []Fact{{Model: "gpt-6.2-sol", Pool: "codex", AtMS: 2_000_000_000_000, Usage: Usage{Total: new(int64(0))}}}, 2_000_000_000_000)
	if confirmed[0].Access != "unknown" || confirmed[0].Pool != "" {
		t.Fatal("zero anchor falsely confirmed model access", confirmed)
	}
}

func TestUnknownPriceDoesNotHideTokenOrModel(t *testing.T) {
	in := sample()
	in.Models[0].API = Rates{}
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
	if r.Recent.APIMicros.Value != nil || len(r.Models) != 4 || r.Models[1].Estimate.Tokens.Value != nil {
		t.Fatal("partial priced subtotal leaked")
	}
}

func TestKnownLateFactsCannotTrainOnPublishedSubtotal(t *testing.T) {
	in := sample()
	late := []Fact{}
	for _, f := range in.Facts {
		f.ID += "-late"
		f.AvailableAtMS = in.EvaluatedAtMS + 1
		late = append(late, f)
	}
	in.Facts = append(in.Facts, late...)
	r, err := Compute(in)
	if err != nil || r.Recent.Tokens.Value != nil || r.Reason != "data_incomplete" {
		t.Fatal("known unpublished consumption was ignored", r.Recent, r.Reason, err)
	}
}

func TestDifferentRuleAndCycleStillBreaksObservationPair(t *testing.T) {
	in := sample()
	barrier := in.Observations[1]
	barrier.AtMS++
	barrier.Rule = "different-plan"
	barrier.ResetMS++
	in.Observations = append(in.Observations, barrier)
	r, err := Compute(in)
	if err != nil || r.Evidence.Intervals != 3 {
		t.Fatal("unretained rule/cycle was crossed", r.Evidence, err)
	}
}

func TestBacktestDoesNotConfirmAccessFromHeldOutConsumption(t *testing.T) {
	in := sample()
	in.Facts[len(in.Facts)-1].Model = "one"
	for i := range in.Models {
		in.Models[i].Support, in.Models[i].Access = "unknown", "unknown"
	}
	in.Models = ConfirmObserved(in.Models, in.Provider, in.Pool, in.Facts, in.EvaluatedAtMS)
	points, err := Backtest(in)
	if err != nil || len(points) != 1 || points[0].Model != "" {
		t.Fatal("held-out model consumption confirmed historical access", points, err)
	}
}

func TestIncompleteLateDuplicateAndReset(t *testing.T) {
	for _, scenario := range []string{"incomplete", "late", "epoch", "unknown_pool", "conflicting_duplicate", "reset"} {
		t.Run(scenario, func(t *testing.T) {
			in := sample()
			switch scenario {
			case "incomplete":
				in.Coverage[0].Complete = false
			case "late":
				in.Facts[0].AvailableAtMS = in.EvaluatedAtMS + 1
				in.Coverage[0].AvailableAtMS = in.EvaluatedAtMS + 1
			case "epoch":
				in.Facts[0].Epoch = "other"
			case "unknown_pool":
				in.Facts[0].Pool = ""
			case "conflicting_duplicate":
				f := in.Facts[0]
				f.Model = "other"
				in.Facts = append(in.Facts, f)
			case "reset":
				in.ResetMS = in.EvaluatedAtMS
			}
			r, err := Compute(in)
			if scenario == "conflicting_duplicate" {
				if err == nil {
					t.Fatal("accepted conflicting duplicate")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "incomplete" || scenario == "reset" || scenario == "late" {
				if r.Recent.Tokens.Value != nil {
					t.Fatal("unknown became capacity")
				}
			} else if r.Recent.Tokens.Value != nil {
				assertValue(t, r.Recent.Tokens, "30000000")
			}
		})
	}
	in := sample()
	in.Facts = append(in.Facts, in.Facts[0])
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
}

func TestNormalization(t *testing.T) {
	for _, p := range []string{"codex", "cursor", "grok", "agy"} {
		t.Run(p, func(t *testing.T) {
			u := Usage{Input: new(int64(100)), CacheRead: new(int64(20)), CacheWrite: new(int64(10)), Output: new(int64(30)), Reasoning: new(int64(5))}
			total := int64(140)
			if p == "codex" {
				total = 135
			}
			if p == "cursor" {
				total = 160
			}
			if p == "agy" {
				total = 130
			}
			u.Total = &total
			parts, ok := Normalize(p, u)
			if !ok {
				t.Fatal("valid source usage rejected")
			}
			if p == "agy" && parts[3] != 30 || p == "codex" && parts[3] != 35 {
				t.Fatal("reasoning counted incorrectly")
			}
		})
	}
}

func TestOfficialBalanceAndUnknownConstraint(t *testing.T) {
	in := sample()
	in.Budget = &Budget{Unit: "credits", Balance: "12"}
	in.Models[0].Official = &Rates{new(int64(2)), nil, nil, nil}
	in.Models[0].OfficialUnit = "credits"
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Models[0].Estimate.Tokens, "6000000")
	b := r
	b.Window = "short"
	b.Models[0].Estimate.Tokens = unknown("evidence_sparse")
	out := Assemble(in.EvaluatedAtMS, in.Scope, []Result{r, b})
	if out.Constraints[0].Tokens.Value != nil {
		t.Fatal("unknown necessary constraint hidden")
	}
	reversed := Assemble(in.EvaluatedAtMS, in.Scope, []Result{b, r})
	if reversed.Constraints[0].Tokens.Value != nil || reversed.Constraints[0].LimitingWindow != "" {
		t.Fatal("an unknown first constraint invented a limiting window", reversed.Constraints[0])
	}
}

func TestBacktestDoesNotSeeLateFacts(t *testing.T) {
	in := sample()
	for i := range in.Facts {
		in.Facts[i].AvailableAtMS = in.EvaluatedAtMS + 1
	}
	points, err := Backtest(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 0 {
		t.Fatal("backtest leaked future publication")
	}
}

func TestBacktestHoldsOutSubsequentConsumption(t *testing.T) {
	in := sample()
	points, err := Backtest(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || points[0].PredictedTokens != "2500000" || points[0].ActualTokens != "2500000" || points[0].AbsoluteError != "0" || points[1].Method != "model_calibration" || points[1].AbsoluteError != "0" {
		t.Fatalf("held-out result: %+v", points)
	}
	t.Logf("synthetic held-out results: %+v", points)
	in.PriceAvailableAtMS = in.EvaluatedAtMS + 1
	points, err = Backtest(in)
	if err != nil || len(points) != 0 {
		t.Fatal("future reference prices leaked", points, err)
	}
}

func TestBacktestRecordsPriceProxyErrorSeparately(t *testing.T) {
	in := sample()
	in.Facts[len(in.Facts)-1].Model = "one"
	points, err := Backtest(in)
	if err != nil || len(points) != 2 || points[1].Model != "one" || points[1].Method != "api_reference" || points[1].PredictedTokens != "2000000" || points[1].ActualTokens != "2500000" || points[1].AbsoluteError != "500000" {
		t.Fatal(points, err)
	}
	t.Logf("synthetic held-out proxy: %+v", points[1])
}

func TestZeroBudgetAndRuleChange(t *testing.T) {
	in := sample()
	in.RemainingPercent = new(0.0)
	complete, err := Compute(in)
	if err != nil || complete.State != "exhausted" || complete.Recent.Method != "confirmed_zero" {
		t.Fatal("confirmed zero was not exhausted", complete, err)
	}
	assertValue(t, complete.Recent.FullTokens, "50000000")
	in.Coverage = nil
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "0")
	assertValue(t, r.Models[0].Estimate.Tokens, "0")
	in = sample()
	in.Budget = &Budget{Unit: "credits", Balance: "12"}
	in.RemainingPercent = nil
	in.Models[0].Official = &Rates{new(int64(2)), nil, nil, nil}
	in.Models[0].OfficialUnit = "credits"
	r, err = Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Models[0].Estimate.Tokens, "6000000")
	in = sample()
	in.Observations[1].Rule = "changed"
	r, err = Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.Recent.Tokens.Value != nil {
		t.Fatal("calibration crossed a rule change")
	}
}

func TestCurrentFencesOverrideIncompleteEvidence(t *testing.T) {
	for _, test := range []string{"identity", "stale", "expired"} {
		t.Run(test, func(t *testing.T) {
			in := sample()
			in.Reason, in.RemainingPercent = "data_incomplete", new(0.0)
			switch test {
			case "identity":
				in.Account = ""
			case "stale":
				in.State = "stale"
			case "expired":
				in.ResetMS = in.EvaluatedAtMS
			}
			r, err := Compute(in)
			if err != nil || r.Recent.Tokens.Value != nil || r.Models[0].Estimate.Tokens.Value != nil {
				t.Fatal("invalid current scope became a confirmed zero", r, err)
			}
		})
	}
}

func TestUnexplainedQuotaDeclineCannotTrainOnZero(t *testing.T) {
	in := sample()
	in.Facts = in.Facts[3:]
	r, err := Compute(in)
	if err != nil || r.Recent.Tokens.Value != nil || r.Evidence.Intervals != 1 {
		t.Fatal("missing consumption trained a partial coefficient", r, err)
	}
}

func TestUnknownConsumptionDoesNotTrainProxyOnKnownSubtotal(t *testing.T) {
	in := sample()
	in.Facts[0].Usage.Input = nil
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
	if r.Evidence.Intervals != 3 {
		t.Fatal("incomplete interval was partially trained", r.Evidence)
	}
	assertValue(t, r.Models[1].Estimate.Tokens, "24000000")
}

func TestCodexCacheOnlyDeltasNormalizeWithinEachCompleteInterval(t *testing.T) {
	in := sample()
	in.Models[0].API[1] = new(int64(80_000))
	inputFacts := []Fact{}
	for i := range in.Facts {
		f := in.Facts[i]
		f.ID += "input"
		f.AtMS -= 1
		inputFacts = append(inputFacts, f)
		in.Facts[i].Usage.Input = new(int64(0))
		in.Facts[i].Usage.CacheRead = new(int64(2_500_000))
		in.Facts[i].Usage.Total = new(int64(0))
	}
	in.Facts = append(in.Facts, inputFacts...)
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
	assertValue(t, r.Recent.APIMicros, "2400000")
	if r.Evidence.Components[0] != "0.000000" {
		t.Fatal("cache delta was priced as uncached input", r.Evidence)
	}
}

func TestConflictingObservationCopiesDoNotChooseAnArbitraryBoundary(t *testing.T) {
	in := sample()
	conflict := in.Observations[0]
	conflict.UsedPercent = 1
	in.Observations = append(in.Observations, conflict, in.Observations[0])
	r, err := Compute(in)
	if err != nil || r.Evidence.Intervals != 3 {
		t.Fatal("conflicting historical boundary used", r.Evidence, err)
	}
	assertValue(t, r.Recent.Tokens, "30000000")
}

func TestPurchasedCreditsUseOfficialUnitsAndNeverSubscriptionCapacity(t *testing.T) {
	in := sample()
	in.Rule = "pro"
	for i := range in.Facts {
		in.Facts[i].Model = "gpt-6.2-sol"
		in.Facts[i].AtMS--
	}
	in.Models = []Model{{ID: "gpt-6.2-sol", Name: "GPT-6.2 Sol", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(2_000_000)), nil, nil, nil}}, {ID: "no-official-rate", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(1_000_000)), nil, nil, nil}}}
	credit := creditbalance.View{Snapshot: creditbalance.Snapshot{LimitID: "codex", State: "known", Balance: new("50"), Unlimited: new(false), ObservedAtMS: in.EvaluatedAtMS}, Freshness: "fresh"}
	input := CreditInput(in, credit, in.Models)
	result, err := Compute(input)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, result.Recent.Tokens, "1000000")
	assertValue(t, result.Recent.APIMicros, "2000000")
	assertValue(t, result.Models[0].Estimate.Tokens, "1000000")
	if result.Models[1].Estimate.Tokens.Value != nil || result.Recent.FullTokens.Value != nil {
		t.Fatal("invented unsupported rate or subscription capacity")
	}
	credit.Unlimited = new(true)
	result, err = Compute(CreditInput(in, credit, in.Models))
	if err != nil || result.Recent.Tokens.Value != nil {
		t.Fatal("unlimited became infinite tokens", err)
	}
}

func TestCreditsPriceMergedCacheDeltasWithoutRequiringUnusedInputRate(t *testing.T) {
	in := sample()
	in.Rule = "pro"
	cacheFacts := []Fact{}
	for i := range in.Facts {
		in.Facts[i].Model = "gpt-6.2-sol"
		in.Facts[i].AtMS--
		cache := in.Facts[i]
		cache.ID += "cache"
		cache.AtMS++
		cache.Usage.Input = new(int64(0))
		cache.Usage.CacheRead = new(int64(2_500_000))
		cache.Usage.Total = new(int64(0))
		cacheFacts = append(cacheFacts, cache)
	}
	in.Facts = append(in.Facts, cacheFacts...)
	in.Models = []Model{{ID: "gpt-6.2-sol", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{nil, new(int64(100_000)), nil, nil}}}
	credit := creditbalance.View{Snapshot: creditbalance.Snapshot{LimitID: "codex", State: "known", Balance: new("50"), Unlimited: new(false), ObservedAtMS: in.EvaluatedAtMS}, Freshness: "fresh"}
	r, err := Compute(CreditInput(in, credit, in.Models))
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "20000000")
	assertValue(t, r.Recent.APIMicros, "2000000")
	assertValue(t, r.Models[0].Estimate.Tokens, "20000000")
}

func TestObservedConsumptionCannotOverrideExplicitModelRestrictions(t *testing.T) {
	in := sample()
	in.Models[0].Access = "denied"
	in.Models[1].Support = "retired"
	in.Facts[1].Model = "one"
	models := ConfirmObserved(in.Models, in.Provider, in.Pool, in.Facts, in.EvaluatedAtMS)
	if models[0].Access != "denied" || models[1].Support != "retired" {
		t.Fatal("historical usage overrode explicit restrictions", models)
	}
}

func TestCreditsPreserveComponentDecayWithoutIndependentCacheCorrections(t *testing.T) {
	in := sample()
	in.Rule = "pro"
	in.Models = []Model{{ID: "gpt-6.2-sol", Pool: "codex", Support: "confirmed", Access: "confirmed", API: Rates{new(int64(2_000_000)), nil, nil, new(int64(10_000_000))}}}
	in.Coverage[0].FromMS = in.EvaluatedAtMS - 4*DayMS
	in.Facts = []Fact{
		{ID: "old-input", Model: "gpt-6.2-sol", Pool: "codex", Epoch: "epoch", AtMS: in.EvaluatedAtMS - 3*DayMS, Usage: Usage{Input: new(int64(1_000_000)), CacheRead: new(int64(0)), Output: new(int64(0)), Reasoning: new(int64(0)), Total: new(int64(1_000_000))}},
		{ID: "new-output", Model: "gpt-6.2-sol", Pool: "codex", Epoch: "epoch", AtMS: in.EvaluatedAtMS, Usage: Usage{Input: new(int64(0)), CacheRead: new(int64(0)), Output: new(int64(1_000_000)), Reasoning: new(int64(0)), Total: new(int64(1_000_000))}},
	}
	credit := creditbalance.View{Snapshot: creditbalance.Snapshot{LimitID: "codex", State: "known", Balance: new("275"), ObservedAtMS: in.EvaluatedAtMS}, Freshness: "fresh"}
	r, err := Compute(CreditInput(in, credit, in.Models))
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, r.Recent.Tokens, "1500000")
	assertValue(t, r.Recent.APIMicros, "11000000")
	assertValue(t, r.Models[0].Estimate.Tokens, "1500000")
}
