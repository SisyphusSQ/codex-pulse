package reportingv1

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestCapacityEvidenceTrustBoundaryAndStableSet(t *testing.T) {
	e := CapacityEvidence{Provider: "codex", AccountID: "account", LocalScope: "scope", PoolID: "codex", Rule: "plus", SourceEpoch: "source-epoch", HomeID: "home", FromMS: 100, ThroughMS: 200, CollectedAtMS: 200, FactCount: 2, FactsDigest: CapacityFactsDigest([]string{"one", "two"})}
	if !e.Valid() || e.FactsDigest != CapacityFactsDigest([]string{"two", "one", "one"}) {
		t.Fatal("unstable set")
	}
	for _, change := range []func(*CapacityEvidence){
		func(v *CapacityEvidence) { v.Provider = "dsh" },
		func(v *CapacityEvidence) { v.LocalScope = "default" },
		func(v *CapacityEvidence) { v.SourceEpoch = "" },
		func(v *CapacityEvidence) { v.HomeID = "" },
		func(v *CapacityEvidence) { v.ThroughMS = v.CollectedAtMS + 1 },
		func(v *CapacityEvidence) { v.FactCount = MaxSnapshotFacts + 1 },
		func(v *CapacityEvidence) { v.FactsDigest = strings.Repeat("z", 64) },
	} {
		bad := e
		change(&bad)
		if bad.Valid() {
			t.Fatal("invalid proof accepted", bad)
		}
	}
	b := Batch{Version: 1, ID: "00000000-0000-0000-0000-000000000001", CapacityEvidence: []CapacityEvidence{e}}
	if err := b.Validate(); err != nil {
		t.Fatal(err)
	}
	old := Batch{Version: 1, ID: b.ID, Status: []DeviceStatus{{Provider: "codex"}}}
	data, err := json.Marshal(old)
	if err != nil || strings.Contains(string(data), "capacity_evidence") {
		t.Fatal("new empty field changed legacy body", string(data), err)
	}
	u := AccountTokenUsage{Provider: "codex", AccountID: "account", LocalScope: "scope", WindowStartAtMS: 0, ResetsAtMS: 300 * 60000, CollectedAtMS: 100}
	if u.Valid() {
		t.Fatal("legacy sender silently gained short-window capability")
	}
	u.Version = 2
	if !u.Valid() {
		t.Fatal("negotiated actual short window rejected")
	}
}

func TestCapacityModelCatalogCannotClaimAnotherProviderOrPool(t *testing.T) {
	proof := CapacityEvidence{Provider: "agy", AccountID: "account", LocalScope: "scope", PoolID: "agy.account", Rule: "Ultra", HomeID: "home", SourceEpoch: "epoch", FromMS: 100, ThroughMS: 200, CollectedAtMS: 200, FactsDigest: CapacityFactsDigest(nil), Models: []CapacityModel{{ID: "gemini-4-neon", Name: "Gemini 4 Neon", Observations: []CapacityModelObservation{{AtMS: 150, UsedPercent: new(30.0), ResetMS: 300}}}}}
	if !proof.Valid() {
		t.Fatal("valid current model catalog rejected")
	}
	proof.Provider = "codex"
	if proof.Valid() {
		t.Fatal("AGY catalog crossed provider boundary")
	}
	proof.Provider = "agy"
	proof.PoolID = "agy.gemini"
	if proof.Valid() {
		t.Fatal("catalog asserted unproven shared pool")
	}
}

func TestCapacityGroupMetadataRejectsAmbiguousPoolMembersAndWindows(t *testing.T) {
	makeProof := func() CapacityEvidence {
		return CapacityEvidence{Provider: "agy", AccountID: "account", LocalScope: "scope", PoolID: "agy.account", Rule: "Ultra", HomeID: "home", SourceEpoch: "epoch", FromMS: 200, ThroughMS: 200, CollectedAtMS: 200, FactsDigest: CapacityFactsDigest(nil), Models: []CapacityModel{{ID: "model", Name: "Model", PoolID: "agy.group:one", PoolName: "One", PoolBasis: "official_group_description", Aliases: []string{"MODEL_ALIAS"}, PoolMembers: []string{"model", "family"}, Windows: []CapacityModelWindow{{Kind: "primary", Minutes: 300, Observations: []CapacityModelObservation{{AtMS: 200, ResetMS: 0, UsedPercent: new(0.0)}}}}}}}
	}
	if !makeProof().Valid() {
		t.Fatal("valid explicit groups rejected")
	}
	for _, change := range []func(*CapacityEvidence){
		func(p *CapacityEvidence) { p.Models[0].PoolBasis = "name_guess" },
		func(p *CapacityEvidence) { p.Models[0].Windows[0].Minutes = 10080 },
		func(p *CapacityEvidence) { p.Models[0].Windows = append(p.Models[0].Windows, p.Models[0].Windows[0]) },
		func(p *CapacityEvidence) {
			p.Models = append([]CapacityModel{{ID: "family", Name: "Unmapped family"}}, p.Models...)
		},
		func(p *CapacityEvidence) {
			m := p.Models[0]
			m.ID = "other"
			m.Aliases = nil
			m.PoolID = "agy.group:two"
			p.Models = append(p.Models, m)
		},
	} {
		p := makeProof()
		change(&p)
		if p.Valid() {
			t.Fatal("invalid group metadata accepted")
		}
	}
}
