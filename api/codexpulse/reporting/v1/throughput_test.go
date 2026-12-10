package reportingv1

import (
	"errors"
	"testing"
)

func TestThroughputProtocolUnknownZeroBudgetsAndOutputReconciliation(t *testing.T) {
	valid := func() Batch {
		b := validBatch()
		b.Sessions[0].SourceKind = "light_index"
		c := &b.Sessions[0].Contributions[0]
		c.OutputTokens = new(int64(0))
		c.ID = ContributionID("codex", "session", *c, 0)
		b.Sessions[0].Throughput = &ThroughputCapsule{Version: 1, Basis: "closed_turn_lifetime_output", Measures: ThroughputMeasures{OutputTokens: new(int64(0)), ActiveDurationMS: new(int64(1000)), IncludedTurns: 1, CoverageKnown: true, Status: "complete", DurationSource: "duration_ms"}, TurnsTotal: 1}
		return b
	}
	if err := valid().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Batch){
		func(b *Batch) { b.Sessions[0].Throughput.Measures.OutputTokens = new(int64(1)) },
		func(b *Batch) { b.Sessions[0].Throughput.Measures.ActiveDurationMS = new(int64(0)) },
		func(b *Batch) { b.Sessions[0].Throughput.Measures.IncludedTurns = 50001 },
		func(b *Batch) { b.Sessions[0].Throughput.Measures.OpenTurns = 1 },
		func(b *Batch) { b.Sessions[0].Throughput.RecentTurns = make([]ThroughputTurn, 51) },
		func(b *Batch) { b.Sessions[0].HistoryStartAtMS = 1 },
		func(b *Batch) { b.Sessions[0].Provider = "cursor" },
		func(b *Batch) {
			b.Sessions[0].Throughput.Measures.Status = "partial"
			b.Sessions[0].Throughput.Measures.Reason = "incomplete_coverage"
		},
	} {
		b := valid()
		mutate(&b)
		if err := b.Validate(); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid throughput accepted", err)
		}
	}
	b := valid()
	s := &b.Sessions[0]
	s.CodexUsageVersion = 1
	c := &s.Contributions[0]
	c.CachedTokens, c.ReasoningTokens, c.TotalTokens = new(int64(0)), new(int64(5)), new(int64(5))
	c.CodexInclusiveOrdinal = new(int64(0))
	c.ID = ContributionID("codex", s.SessionID, *c, 0)
	s.Throughput.Measures.OutputTokens = new(int64(5))
	if err := b.Validate(); err != nil {
		t.Fatal("raw throughput includes the proven reasoning component", err)
	}
	s.Throughput.Measures.OutputTokens = new(int64(6))
	if !errors.Is(b.Validate(), ErrInvalid) {
		t.Fatal("throughput beyond raw model output was accepted")
	}
	b = valid()
	b.Sessions[0].Throughput.Version = 2
	if err := b.Validate(); !errors.Is(err, ErrVersion) {
		t.Fatal("future throughput version not rejected explicitly")
	}
	b = valid()
	b.Sessions[0].Throughput.Measures = ThroughputMeasures{Status: "unavailable", Reason: "index_pending"}
	b.Sessions[0].Throughput.TurnsTotal = 0
	if err := b.Validate(); err != nil {
		t.Fatal("pending unknown rejected", err)
	}
}

func TestThroughputAllowsAGYLocalStepMetadata(t *testing.T) {
	c := Contribution{ObservedAtMS: new(int64(1000)), OutputTokens: new(int64(500)), CostStatus: "unpriced"}
	c.ID = ContributionID("agy", "agy-session", c, 0)
	b := Batch{
		Version: Version,
		ID:      "00000000-0000-0000-0000-000000000003",
		Sessions: []SessionSnapshot{{
			Provider:      "agy",
			HomeID:        "home-agy",
			SessionID:     "agy-session",
			Revision:      1,
			CollectedAtMS: 2000,
			ProjectID:     "project-agy",
			SourceKind:    "agy_local",
			Contributions: []Contribution{c},
			Throughput: &ThroughputCapsule{
				Version: 1,
				Basis:   "closed_turn_lifetime_output",
				Measures: ThroughputMeasures{
					OutputTokens:     new(int64(500)),
					ActiveDurationMS: new(int64(2500)),
					IncludedTurns:    1,
					CoverageKnown:    true,
					Status:           "complete",
					DurationSource:   "step_metadata",
				},
				TurnsTotal: 1,
			},
		}},
	}
	if err := b.Validate(); err != nil {
		t.Fatalf("valid AGY throughput rejected: %v", err)
	}
	b.Sessions[0].SourceKind = "dsh_local"
	if !errors.Is(b.Validate(), ErrInvalid) {
		t.Fatal("mismatched AGY source_kind accepted for throughput")
	}
}
