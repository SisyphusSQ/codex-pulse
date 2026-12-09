package store

import (
	"context"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func TestCapacityEvidenceUsesPublishedIndexClaimsAndArbitration(t *testing.T) {
	r := lightIndexRepositoryFixture(t)
	repo := r.coreTestRepository.Repository
	ctx := t.Context()
	const base = int64(1_784_000_000_000)
	_, scope, generation := confirmSyntheticCodexAccount(t, repo, "capacity-account", base+1000)
	identity := lightRolloutFixture()
	g, err := r.StartLightTokenRebuild(ctx, "one", identity, "parser-v1", base+1500)
	if err != nil {
		t.Fatal(err)
	}
	model := "gpt-6.2-sol"
	batch := storelight.LightTokenBatch{SessionID: "one", Generation: g, UpdatedAtMS: base + 2000, Activate: true, Checkpoint: storelight.LightTokenCheckpoint{DurableOffset: identity.SizeBytes, Complete: true, InputTokens: 100, OutputTokens: 10, ReasoningTokens: 5}, TimedDeltas: []storelight.LightTokenTimedDelta{{SourceOffset: 4000, ObservedAtMS: base + 1700, ModelKey: &model, ModelSource: attribution.SourceModelCanonical}, {SourceOffset: 6000, ObservedAtMS: base + 1800, ModelKey: &model, ModelSource: attribution.SourceModelCanonical, InputTokens: 100, OutputTokens: 10, ReasoningTokens: 5}}}
	if err := r.CommitLightTokenBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if _, err := r.FinishLightScanPass(ctx, identity.Home, base+2100); err != nil {
		t.Fatal(err)
	}
	seedCapacityQuotaClaims(t, repo, scope, generation, base, 1700, 1900)
	source := ReportingSource{HomeID: "synthetic", Path: identity.Home.Path, DeviceID: identity.Home.DeviceID, Inode: identity.Home.Inode, StartAtMS: base + 1000, RecentAfterMS: base + 1000}
	out, err := repo.CapacityEvidence(ctx, "codex", scope, source, base+2200)
	if err != nil || out.Reason != "" || len(out.Facts) != 1 || *out.Facts[0].Usage.Total != 115 || len(out.Coverage) != 1 || !out.Coverage[0].Complete {
		t.Fatal(out, err)
	}
	obs := out.Observations["primary:codex"]
	if len(obs) != 2 || !obs[0].Trusted || !obs[1].Trusted || obs[0].ResetMS != obs[1].ResetMS {
		t.Fatal("raw reset drift bypassed arbitration", obs)
	}
	if err := repo.database.Write(ctx, func(ctx context.Context, db *gorm.DB) error {
		if err := db.Table("light_token_timed").Where("session_id=? AND generation=? AND source_offset=?", "one", g, 4000).Update("input_tokens", 1).Error; err != nil {
			return err
		}
		return db.Table("light_token_scans").Where("session_id=? AND generation=?", "one", g).Update("input_tokens", 101).Error
	}); err != nil {
		t.Fatal(err)
	}
	out, err = repo.CapacityEvidence(ctx, "codex", scope, source, base+2200)
	if err != nil || out.Reason != "" || len(out.Facts) != 1 || !out.Coverage[0].Complete || out.Coverage[0].FromMS != base+1700 {
		t.Fatal("cross-boundary anchor blocked subsequent complete intervals", out, err)
	}
	// 另一个长会话很晚才返回首笔增量，不得删除它之前的已确认消费。
	sessions, err := r.ListLightSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	two := identity
	two.Path, two.SourceFileID, two.Inode = lightTestPath("/confirmed-home/sessions/two.jsonl"), "codex:two", 5
	sessions = append(sessions, storelight.LightSessionMetadata{SessionID: "two", CWD: lightTestPath("/workspace"), RolloutPath: &two.Path, CreatedAtMS: 100, UpdatedAtMS: 200})
	if err := r.ReplaceLightMetadata(ctx, storelight.LightMetadataSnapshot{Home: identity.Home, Generation: 2, ReadyAtMS: base + 2100, Sessions: sessions}); err != nil {
		t.Fatal(err)
	}
	g2, err := r.StartLightTokenRebuild(ctx, "two", two, "parser-v1", base+2100)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.CommitLightTokenBatch(ctx, storelight.LightTokenBatch{SessionID: "two", Generation: g2, UpdatedAtMS: base + 2100, Activate: true, Checkpoint: storelight.LightTokenCheckpoint{DurableOffset: two.SizeBytes, Complete: true, InputTokens: 50}, TimedDeltas: []storelight.LightTokenTimedDelta{{SourceOffset: 4000, ObservedAtMS: base + 1850, ModelKey: &model, ModelSource: attribution.SourceModelCanonical, InputTokens: 50}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.FinishLightScanPass(ctx, identity.Home, base+2100); err != nil {
		t.Fatal(err)
	}
	out, err = repo.CapacityEvidence(ctx, "codex", scope, source, base+2200)
	if err != nil || len(out.Coverage) != 2 || out.Coverage[0].FromMS != base+1700 || out.Coverage[0].ThroughMS != base+1849 || out.Coverage[1].FromMS != base+1850 || len(out.Facts) != 1 || out.Facts[0].AtMS != base+1800 {
		t.Fatal("late ambiguous delta erased earlier history or crossed account boundary", out, err)
	}
	if err := repo.database.Write(ctx, func(ctx context.Context, db *gorm.DB) error {
		return db.Model(&quotaArbitrationEvidenceModel{}).Where("account_scope=?", scope).Updates(map[string]any{"disposition": "rejected", "reason": "invalid_structure"}).Error
	}); err != nil {
		t.Fatal(err)
	}
	out, err = repo.CapacityEvidence(ctx, "codex", scope, source, base+2200)
	if err != nil {
		t.Fatal(err)
	}
	for _, observations := range out.Observations {
		for _, o := range observations {
			if o.Trusted {
				t.Fatal("rejected source observation trusted")
			}
		}
	}
	source.Inode++
	out, err = repo.CapacityEvidence(ctx, "codex", scope, source, base+2200)
	if err != nil || out.Reason != "identity_unknown" {
		t.Fatal("foreign Home accepted", out, err)
	}
}

func seedCapacityQuotaClaims(t testing.TB, repo *Repository, scope string, generation, base int64, offsets ...int64) {
	t.Helper()
	ctx := t.Context()
	sourceID := QuotaSourceInstanceAppServer(scope)
	var revision int64
	for i, offset := range offsets {
		at := base + offset
		schedule, err := repo.UpsertSourceRefreshSchedule(ctx, SourceRefreshScheduleUpdate{SourceInstanceID: sourceID, SourceType: QuotaSourceTypeAppServerRateLimits, ScopeKey: scope, BindingGeneration: generation, ExpectedRevision: revision, NextDueAtMS: new(at - 10), Reason: RefreshReasonStartup, AtMS: at - 20})
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("capacity-claim-%d", i)
		claim, ok, err := repo.ClaimSourceRefresh(ctx, sourceID, schedule.Revision, id, RefreshTriggerScheduled, at-10, 30_000, generation)
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		record := appServerQuotaFetchRecordWithUsage(id, scope, generation, at, 20+float64(i)*5, 10+float64(i)*5)
		if err := repo.RecordQuotaFetch(ctx, record); err != nil {
			t.Fatal(err)
		}
		finished, err := repo.CompleteSourceRefresh(ctx, SourceRefreshCompletion{SourceInstanceID: sourceID, ClaimID: id, ExpectedRevision: claim.Revision, NextDueAtMS: new(at + 50), Reason: RefreshReasonNormalInterval, AtMS: at})
		if err != nil {
			t.Fatal(err)
		}
		revision = finished.Revision
	}
}

func BenchmarkCodexCapacityEvidence(b *testing.B) {
	const base = int64(1_784_422_800_000) // same start as the light-index fixture
	const sessions, events = 128, 480
	index := pricedSessionFixture(b, sessions, events)
	repo := index.coreTestRepository.Repository
	home := lightRolloutFixture().Home
	_, scope, generation := confirmSyntheticCodexAccount(b, repo, "capacity-benchmark", base-1000)
	seedCapacityQuotaClaims(b, repo, scope, generation, base, events-41, events-1)
	if _, err := index.FinishLightScanPass(b.Context(), home, base+events); err != nil {
		b.Fatal(err)
	}
	source := ReportingSource{HomeID: "benchmark", Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode, StartAtMS: base - 1000}
	for _, name := range []string{"Unchanged", "Cold"} {
		b.Run(name, func(b *testing.B) {
			check := func(repo *Repository, at int64) {
				evidence, err := repo.CapacityEvidence(b.Context(), "codex", scope, source, at)
				if err != nil || evidence.Reason != "" || len(evidence.Facts) != sessions*40 {
					b.Fatalf("capacity: reason=%q facts=%d err=%v", evidence.Reason, len(evidence.Facts), err)
				}
			}
			check(repo, base+events)
			b.ReportAllocs()
			for b.Loop() {
				current := repo
				if name == "Cold" {
					current = NewRepository(repo.database)
				}
				check(current, base+events+1)
			}
		})
	}
}
