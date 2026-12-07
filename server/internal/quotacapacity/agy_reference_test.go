package quotacapacity

import (
	"strconv"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

func TestAGYReferenceBudgetIsExplicitAndScoped(t *testing.T) {
	const at = int64(1796600000000)
	evidence := SourceEvidence{Rule: "ultra-5x", Reason: "data_incomplete", Models: []reportingv1.CapacityModel{}}
	for i, id := range []string{"gemini-4-carbon-high", "claude-opus-5-5-high"} {
		pool := "agy.group:" + strconv.Itoa(i)
		evidence.Models = append(evidence.Models, reportingv1.CapacityModel{ID: id, Name: id, PoolID: pool, PoolName: pool, PoolBasis: "official_group_description", PoolMembers: []string{id}, Windows: []reportingv1.CapacityModelWindow{{Kind: "primary", Minutes: 300, Observations: []reportingv1.CapacityModelObservation{{AtMS: at, UsedPercent: new(float64(20 + i*20))}}}, {Kind: "secondary", Minutes: 10080, Observations: []reportingv1.CapacityModelObservation{{AtMS: at, ResetMS: at + DayMS, UsedPercent: new(50.0)}}}}})
	}
	inputs := AGYInputs("account-a", evidence, at)
	if len(inputs) != 4 {
		t.Fatal(len(inputs))
	}
	for _, in := range inputs {
		r, err := Compute(in)
		if err != nil {
			t.Fatal(err)
		}
		m := r.Models[0]
		if m.Estimate.Method != "reference_budget" || m.Estimate.Basis == nil || m.Estimate.Basis.Source != "example_budget" || m.Samples != 0 || r.State != "reference" {
			t.Fatal(r)
		}
		if in.WindowMinutes == 300 {
			assertValue(t, m.Estimate.FullAPIMicros, "150000000")
			assertValue(t, m.Estimate.FullTokens, "37500000")
			if in.Pool == "agy.group:0" {
				assertValue(t, m.Estimate.Tokens, "30000000")
			} else {
				assertValue(t, m.Estimate.Tokens, "22500000")
			}
		} else {
			assertValue(t, m.Estimate.FullAPIMicros, "600000000")
			assertValue(t, m.Estimate.Tokens, "75000000")
		}
		in.Account = ""
		unknown, err := Compute(in)
		if err != nil || unknown.Models[0].Estimate.FullTokens.Value != nil {
			t.Fatal("unknown account received a reference capacity", unknown, err)
		}
		in.Account = "account-a"
		in.State = "stale"
		stale, err := Compute(in)
		if err != nil || stale.Models[0].Estimate.Tokens.Value != nil {
			t.Fatal("stale remaining quota reused", stale, err)
		}
		in.State = "fresh"
		in.Reason = "source_conflict"
		conflict, err := Compute(in)
		if err != nil || conflict.Models[0].Estimate.FullTokens.Value != nil {
			t.Fatal("source conflict hidden", conflict, err)
		}
	}
}

func TestAGYSmallSampleReferencePromotesToMeasurement(t *testing.T) {
	in := sample()
	in.Provider = "agy"
	in.ReferenceBudget = &ReferenceBudget{FullAPIMicros: 150000000, Version: "test-reference"}
	in.WindowMinutes = 10080
	in.Observations = in.Observations[:2]
	in.Facts = nil
	for i := range 5 {
		in.Facts = append(in.Facts, Fact{ID: strconv.Itoa(i), Model: "used", Pool: in.Pool, Epoch: "epoch", AtMS: in.Observations[1].AtMS, AvailableAtMS: in.EvaluatedAtMS, Usage: Usage{Input: new(int64(500000)), CacheRead: new(int64(0)), Output: new(int64(0)), Total: new(int64(500000))}})
	}
	r, err := Compute(in)
	if err != nil {
		t.Fatal(err)
	}
	if r.State != "reference" || r.Models[0].Estimate.Basis == nil || r.Models[0].Estimate.Basis.Source != "small_sample_ratio" {
		t.Fatal(r)
	}
	assertValue(t, r.Models[0].Estimate.FullTokens, "50000000")
	in = sample()
	in.Provider = "agy"
	in.ReferenceBudget = &ReferenceBudget{FullAPIMicros: 150000000, Version: "test-reference"}
	r, err = Compute(in)
	if err != nil || r.Models[0].Estimate.Method != "model_calibration" {
		t.Fatal("full evidence did not replace reference", r, err)
	}
}
