package sessionmerge

import (
	"reflect"
	"testing"
	"testing/quick"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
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
