package store

import (
	"reflect"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func TestCodexCapacityProjectionTracksActiveAppendAndPreservesDuplicateOrdinal(t *testing.T) {
	const base = int64(1_784_422_800_000)
	r := pricedSessionFixture(t, 1, 4)
	repo := r.coreTestRepository.Repository
	home := lightRolloutFixture().Home
	_, scope, generation := confirmSyntheticCodexAccount(t, repo, "capacity-append", base-100)
	seedCapacityQuotaClaims(t, repo, scope, generation, base, 1, 10)
	if _, err := r.FinishLightScanPass(t.Context(), home, base+15); err != nil {
		t.Fatal(err)
	}
	source := ReportingSource{HomeID: "test-append", Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode, StartAtMS: base - 90}
	read := func(at int64, want int) []string {
		t.Helper()
		got, err := repo.CapacityEvidence(t.Context(), "codex", scope, source, at)
		if err != nil || got.Reason != "" || len(got.Facts) != want {
			t.Fatalf("capacity: reason=%q facts=%d err=%v", got.Reason, len(got.Facts), err)
		}
		cold, err := NewRepository(repo.database).CapacityEvidence(t.Context(), "codex", scope, source, at)
		if err != nil || !reflect.DeepEqual(got, cold) {
			t.Fatalf("cached evidence differs from a fresh SQLite read: %v", err)
		}
		observations, err := repo.CodexWindowObservations(t.Context(), scope, source, at)
		if err != nil || !reflect.DeepEqual(observations, got.Observations) {
			t.Fatalf("window observations differ from proof: %v", err)
		}
		var ids []string
		for _, fact := range got.Facts {
			ids = append(ids, fact.ID)
		}
		return ids
	}
	read(base+20, 2)
	before := repo.codexCapacity.Load()
	source.StartAtMS++
	read(base+21, 2)
	if repo.codexCapacity.Load() != before {
		t.Fatal("moving the clock without crossing any input rebuilt the projection")
	}

	// Publish a late identical fact while retaining the same active generation.
	rollout := lightRolloutFixture()
	rollout.Path = lightTestPath("/confirmed-home/sessions/session-000.jsonl")
	rollout.SizeBytes += 100
	rollout.MTimeNS++
	rollout.FingerprintSHA256 = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	active, err := r.StartLightTokenAppend(t.Context(), "session-000", rollout, "parser-v2", base+22)
	if err != nil || active != 1 {
		t.Fatal(active, err)
	}
	const tokens int64 = 1_000_000
	if err := r.CommitLightTokenBatch(t.Context(), storelight.LightTokenBatch{
		SessionID: "session-000", Generation: active, UpdatedAtMS: base + 23, Activate: true,
		Checkpoint: storelight.LightTokenCheckpoint{Complete: true, DurableOffset: rollout.SizeBytes, InputTokens: 5 * tokens},
		TimedDeltas: []storelight.LightTokenTimedDelta{{
			SourceOffset: rollout.SizeBytes, ObservedAtMS: base + 3, InputTokens: tokens,
			ModelKey: new("gpt-5.4-mini"), ModelSource: attribution.SourceModelCanonical,
		}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.FinishLightScanPass(t.Context(), home, base+24); err != nil {
		t.Fatal(err)
	}
	ids := read(base+25, 3)
	want := reportingv1.ContributionID("codex", "session-000", reportingv1.Contribution{
		ObservedAtMS: new(base + 3), InputTokens: new(tokens), CachedTokens: new(int64(0)),
		OutputTokens: new(int64(0)), ReasoningTokens: new(int64(0)), TotalTokens: new(tokens),
	}, 1)
	if ids[2] != want {
		t.Fatalf("late duplicate ID %q; want ordinal-1 ID %q", ids[2], want)
	}
}
