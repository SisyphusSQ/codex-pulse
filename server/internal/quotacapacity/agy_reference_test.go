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

func TestAGYHeliumLegacyPoolAndNewFacts(t *testing.T) {
	const at = int64(1797770000000)
	const pool = "agy.group:gemini"
	for _, pair := range [][2]string{{"MODEL_PLACEHOLDER_M556", "gemini-helium-high"}, {"gemini-helium-high", "MODEL_PLACEHOLDER_M556"}} {
		evidence := SourceEvidence{Models: []reportingv1.CapacityModel{{ID: pair[0], Name: "Gemini Helium (High)", PoolID: pool, PoolBasis: "official_group_description", PoolMembers: []string{pair[0]}, Windows: []reportingv1.CapacityModelWindow{{Kind: "primary", Minutes: 300}, {Kind: "secondary", Minutes: 10080}}}}, Facts: []Fact{{Model: pair[1], AtMS: at, Usage: Usage{Total: new(int64(100))}}}}
		inputs := AGYInputs("account", evidence, at)
		if len(inputs) != 2 {
			t.Fatal(len(inputs))
		}
		for _, in := range inputs {
			if in.Facts[0].Pool != pool || in.Targets[0] != "gemini-helium-high" {
				t.Fatal(in.Targets, in.Facts)
			}
			found := false
			for _, m := range in.Models {
				if m.ID == in.Targets[0] && m.API[0] != nil && *m.API[0] == 1500000 && m.Access == "confirmed" {
					found = true
				}
			}
			if !found {
				t.Fatal("no confirmed Helium rate")
			}
		}
	}
}

func TestAGYLegacyWindowAliases(t *testing.T) {
	const at = int64(1797770000000)
	const id = "gemini-helium-high"
	for _, pct := range []float64{20, 30} {
		models := []reportingv1.CapacityModel{
			{ID: "MODEL_PLACEHOLDER_M556", Observations: []reportingv1.CapacityModelObservation{{AtMS: at - 1000, UsedPercent: new(10.0)}, {AtMS: at, UsedPercent: new(20.0)}}},
			{ID: id, Observations: []reportingv1.CapacityModelObservation{{AtMS: at, UsedPercent: &pct}}},
		}
		in := AGYInputs("account", SourceEvidence{Models: models, Facts: []Fact{{Model: id, AtMS: at}}}, at)
		if len(in) != 1 || len(in[0].Observations) != 2 || len(in[0].Facts) != 1 || in[0].Facts[0].Pool != "agy.model:"+id || (in[0].Reason == "source_conflict") != (pct != 20) {
			t.Fatal(in)
		}
	}
}

func TestHeliumBaseDoesNotConfirmTier(t *testing.T) {
	const at = int64(1797770000000)
	models := []reportingv1.CapacityModel{}
	for i, id := range []string{"gemini-helium-high", "gemini-helium-low"} {
		models = append(models, reportingv1.CapacityModel{ID: id, Aliases: []string{[]string{"gemini-4-helium", "gemini-helium"}[i]}, PoolID: "agy.group:gemini", PoolBasis: "official_group_description", PoolMembers: []string{"gemini-4-helium"}, Windows: []reportingv1.CapacityModelWindow{{Kind: "primary", Minutes: 300}}})
	}
	in := AGYInputs("account", SourceEvidence{Models: models, Facts: []Fact{{Model: "gemini-4-helium", AtMS: at, Usage: Usage{Total: new(int64(1))}}}}, at)
	if len(in) != 1 || in[0].Facts[0].Model != "gemini-helium" || in[0].Facts[0].Pool != "agy.group:gemini" {
		t.Fatal(in)
	}
}
