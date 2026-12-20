package sessionmerge

import (
	"reflect"
	"testing"
	"testing/quick"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
)

func TestHistoricalUsageSurvivesRevisionsAndReplay(t *testing.T) {
	check := func(accepted, revised, late uint32, partial bool) bool {
		const cutoff = 1000
		snapshot := reportingv1.SessionSnapshot{Provider: "codex", SessionID: "session", Complete: true}
		fact := func(value uint32, at int64) reportingv1.Contribution {
			c := reportingv1.Contribution{ObservedAtMS: &at, TotalTokens: new(int64(value))}
			c.ID = reportingv1.ContributionID(snapshot.Provider, snapshot.SessionID, c, 0)
			return c
		}
		old, recent := fact(accepted, cutoff-1), fact(accepted, cutoff)
		snapshot.Contributions = []reportingv1.Contribution{old, recent}
		incoming := snapshot
		incoming.Complete = !partial
		incoming.Contributions = []reportingv1.Contribution{fact(revised, cutoff-1), fact(revised, cutoff)}
		got := ProtectUsage(snapshot, incoming, cutoff)
		if len(got.Contributions) != 2 || !reflect.DeepEqual(got.Contributions[1], old) && !reflect.DeepEqual(got.Contributions[0], old) {
			return false
		}
		backfill := got
		backfill.Contributions = append(append([]reportingv1.Contribution(nil), got.Contributions...), fact(late, cutoff-2))
		got = ProtectUsage(got, backfill, cutoff)
		replayed := ProtectUsage(got, backfill, cutoff)
		return len(got.Contributions) == 3 && reflect.DeepEqual(got, replayed)
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNonCodexTombstoneKeepsConfirmedHistoricalFacts(t *testing.T) {
	const cutoff = 1000
	prior := reportingv1.SessionSnapshot{Provider: "opencode", Complete: true, Revision: 1,
		Contributions: []reportingv1.Contribution{
			{ID: "old", ObservedAtMS: new(int64(cutoff - 1))},
			{ID: "recent", ObservedAtMS: new(int64(cutoff))},
		},
	}
	tombstone := prior
	tombstone.Revision++
	tombstone.Deleted, tombstone.Contributions = true, nil
	got := ProtectUsage(prior, tombstone, cutoff)
	if got.Deleted || !got.Complete || len(got.Contributions) != 1 || got.Contributions[0].ID != "old" {
		t.Fatalf("wrong retained usage: %+v", got)
	}
	if second := ProtectUsage(prior, got, cutoff); !reflect.DeepEqual(got, second) {
		t.Fatalf("global publication changed retained source facts: %+v", second)
	}
}

func TestCodexFrozenReasoningCorrectionAndOldReplay(t *testing.T) {
	old := reportingv1.Contribution{ObservedAtMS: new(int64(100)), InputTokens: new(int64(10)), CachedTokens: new(int64(2)), OutputTokens: new(int64(7)), ReasoningTokens: new(int64(3)), TotalTokens: new(int64(20))}
	old.ID = reportingv1.ContributionID("codex", "session", old, 0)
	legacy := reportingv1.SessionSnapshot{Provider: "codex", SessionID: "session", Complete: true, Contributions: []reportingv1.Contribution{old}}
	fixed := old
	fixed.OutputTokens = new(int64(4))
	fixed.TotalTokens = new(int64(17))
	fixed.CodexInclusiveOrdinal = new(int64)
	current := legacy
	current.CodexUsageVersion = 1
	current.Contributions = []reportingv1.Contribution{fixed}
	for _, cut := range []int64{1, 101} {
		first := ProtectUsage(legacy, current, cut)
		replay := ProtectUsage(first, legacy, cut)
		if !reflect.DeepEqual(first, current) || !reflect.DeepEqual(replay, current) {
			t.Fatalf("correction lost at cutoff %d", cut)
		}
	}
}

func TestAGYRepricePreservesIdentityAcrossUpgradeAndRollback(t *testing.T) {
	check := func(count uint32, age int16) bool {
		const cutoff = 100000
		old := reportingv1.SessionSnapshot{Provider: "agy", SessionID: "session", Complete: true}
		c := reportingv1.Contribution{ObservedAtMS: new(int64(cutoff) + int64(age)), TotalTokens: new(int64(count)), CostStatus: "unpriced", Model: new("MODEL_PLACEHOLDER_M556")}
		c.ID = reportingv1.ContributionID("agy", "session", c, 0)
		old.Contributions = []reportingv1.Contribution{c}
		fresh := old
		c.Model, c.CostStatus, c.CostMicroUSD = new("gemini-helium-high"), "known", new(int64(42))
		fresh.Contributions = []reportingv1.Contribution{c}
		got := ProtectUsage(old, fresh, cutoff)
		replay := ProtectUsage(got, old, cutoff)
		return reflect.DeepEqual(got, fresh) && reflect.DeepEqual(replay, fresh) && old.Contributions[0].CostStatus == "unpriced" && c.ID == reportingv1.ContributionID("agy", "session", c, 0)
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
	old := reportingv1.SessionSnapshot{Provider: "agy", SessionID: "s", Complete: true, Contributions: []reportingv1.Contribution{{ID: "same", ObservedAtMS: new(int64(10)), Model: new("MODEL_PLACEHOLDER_M556"), CostStatus: "unpriced"}}}
	other := old
	other.Contributions = []reportingv1.Contribution{{ID: "same", ObservedAtMS: new(int64(10)), Model: new("gemini-4-hydrogen-high"), CostStatus: "known", CostMicroUSD: new(int64(1))}}
	if got := ProtectUsage(old, other, 20); !reflect.DeepEqual(got, old) {
		t.Fatal("cross-model price accepted")
	}
}

func TestAGYModelArbitrationAcrossClients(t *testing.T) {
	source := func(id, model string) reporting_dto.SourceSnapshot {
		c := reportingv1.Contribution{ID: "fact", Model: &model, CostStatus: "known", CostMicroUSD: new(int64(5))}
		if model == "MODEL_PLACEHOLDER_M556" || model == "MODEL_PLACEHOLDER_M530" || model == "MODEL_PLACEHOLDER_M532" {
			c.CostStatus, c.CostMicroUSD = "unpriced", nil
		}
		return reporting_dto.SourceSnapshot{ID: id, ClientID: id, Snapshot: reportingv1.SessionSnapshot{Provider: "agy", SessionID: "session", Complete: true, Contributions: []reportingv1.Contribution{c}}}
	}
	for _, tc := range []struct {
		a, b     string
		conflict bool
	}{
		{"MODEL_PLACEHOLDER_M556", "gemini-helium-high", false},
		{"MODEL_PLACEHOLDER_M556", "gemini-4-hydrogen-high", true},
		{"MODEL_PLACEHOLDER_M530", "gemini-helium-high", true},
		{"MODEL_PLACEHOLDER_M532", "gemini-4-neon", false},
		{"gemini-4-neon", "gemini-4-neon-high", false},
		{"gemini-4-neon-medium", "gemini-4-neon-high", true},
		{"gemini-helium-high", "gemini-4-hydrogen-high", true},
	} {
		a, b := source("old", tc.a), source("new", tc.b)
		for _, prior := range []reporting_dto.SourceSnapshot{a, b} {
			got := DecideSnapshot([]reporting_dto.SourceSnapshot{a, b}, &prior)
			if got.Conflict != tc.conflict || (tc.conflict && got.Source.ID != prior.ID) {
				t.Fatal(tc, got)
			}
			if !tc.conflict && got.Source.Snapshot.Contributions[0].CostStatus != "known" {
				t.Fatal(tc, got)
			}
		}
	}
}

func TestCodexRoleSurvivesLegacyAndEquivalentCopies(t *testing.T) {
	for _, role := range []string{"exec", "fork", "agent", "subagent"} {
		old := reporting_dto.SourceSnapshot{ID: "old", Snapshot: reportingv1.SessionSnapshot{Provider: "codex", SessionID: "s", Complete: true, CodexUsageVersion: 1}}
		tagged := old
		tagged.ID = "current"
		tagged.Snapshot.SessionRole = role
		if got := ProtectUsage(tagged.Snapshot, old.Snapshot, 0); got.SessionRole != role {
			t.Fatal(role, got.SessionRole)
		}
		if got := DecideSnapshot([]reporting_dto.SourceSnapshot{old, tagged}, &old); got.Conflict || got.Source.ID != tagged.ID {
			t.Fatal(role, got)
		}
	}
}
