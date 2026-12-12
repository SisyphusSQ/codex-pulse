package quotacapacity

import (
	"slices"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

func TestDirectModelCalibrationAndExhaustedFullCapacity(t *testing.T) {
	in := sample()
	in.Targets = []string{"used", "one"}
	result, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	own := result.Models[0]
	if own.Estimate.Method != "model_calibration" || own.Samples != 4 || own.RatePPPerUSD == nil || *own.RatePPPerUSD != "2.5000" || own.Multiplier == nil || *own.Multiplier != "1.00" {
		t.Fatal(own)
	}
	// A different pool-wide price mix must not recalculate an already measured model's capacity.
	in.Models[1].API = Rates{new(int64(99_000_000)), nil, nil, nil}
	in.RemainingPercent = new(0.0)
	result, err = Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	assertValue(t, result.Models[0].Estimate.FullTokens, "50000000")
	assertValue(t, result.Models[0].Estimate.Tokens, "0")
	assertValue(t, result.Models[1].Estimate.FullAPIMicros, "40000000")
	assertValue(t, result.Models[1].Estimate.Tokens, "0")
}

func TestForecastTargetsExcludeHistoricalCatalogEvenWhenObserved(t *testing.T) {
	in := sample()
	models, version := ReferenceModels("codex", 2_000_000_000_000)
	in.EvaluatedAtMS = 2_000_000_000_000
	in.Models = ConfirmObserved(ReferencePool(models, "codex", "codex"), "codex", "codex", []Fact{{Model: "gpt-5.6-sol", Pool: "codex", AtMS: in.EvaluatedAtMS, Usage: Usage{Total: new(int64(1))}}}, in.EvaluatedAtMS)
	in.Targets = ForecastTargets("codex")
	in.PriceVersion = version
	out, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(out.Models))
	for _, m := range out.Models {
		ids = append(ids, m.ID)
	}
	if len(ids) != len(in.Targets) || !slices.Contains(ids, "gpt-6.3-astra") || slices.Contains(ids, "gpt-5.6-sol") {
		t.Fatal("forecast targets diverged from the supported series", ids)
	}
	for _, provider := range []string{"cursor", "grok", "agy"} {
		if len(ForecastTargets(provider)) != 0 {
			t.Fatal(provider)
		}
	}
}

func TestAGYModelQuotaRejectsMixedConsumptionAndUsesOnlyCurrentCatalog(t *testing.T) {
	in := sample()
	id := "gemini-4-carbon"
	ev := SourceEvidence{Coverage: in.Coverage, Rules: map[string]string{"epoch": in.Rule}, Facts: in.Facts, Models: []reportingv1.CapacityModel{{ID: id, Name: "Gemini 4 Carbon"}}}
	for i := range ev.Facts {
		ev.Facts[i].Model = id
		ev.Facts[i].Usage.Output = new(int64(0))
	}
	for _, o := range in.Observations {
		ev.Models[0].Observations = append(ev.Models[0].Observations, reportingv1.CapacityModelObservation{AtMS: o.AtMS, UsedPercent: new(o.UsedPercent), ResetMS: o.ResetMS})
	}
	inputs := AGYInputs("account", ev, in.EvaluatedAtMS)
	if len(inputs) != 1 || len(inputs[0].Targets) != 1 {
		t.Fatal(inputs)
	}
	out, err := Compute(inputs[0])
	if err != nil || out.Models[0].Estimate.Method != "model_calibration" {
		t.Fatal(out, err)
	}
	assertValue(t, out.Models[0].Estimate.FullTokens, "50000000")
	for i := range ev.Facts {
		ev.Facts[i].Model = "gemini-4-neon"
	}
	out, err = Compute(AGYInputs("account", ev, in.EvaluatedAtMS)[0])
	if err != nil || out.Models[0].Estimate.FullTokens.Value != nil {
		t.Fatal("unmapped consumption trained another model", out, err)
	}
}

func TestConfirmedZeroRemainingSurvivesIncompleteHistory(t *testing.T) {
	in := sample()
	in.RemainingPercent = new(0.0)
	in.Coverage = nil
	in.Reason = "data_incomplete"
	result, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range result.Models {
		assertValue(t, m.Estimate.Tokens, "0")
		assertValue(t, m.Estimate.APIMicros, "0")
		if m.Estimate.FullTokens.Value != nil {
			t.Fatal("zero remaining fabricated a full capacity")
		}
	}
}
