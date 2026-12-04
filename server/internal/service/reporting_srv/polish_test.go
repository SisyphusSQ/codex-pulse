package reporting_srv

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
)

func TestMultiMachineAccountMergePreservesEmailAndPlan(t *testing.T) {
	s, db, clients := reportingFixture(t)
	ctx := t.Context()

	// 机器一先上报完整的 Email 与 Plan。
	_, err := s.Accept(ctx, clients[0], reportingv1.Batch{
		Version: 1,
		ID:      uuid.New().String(),
		Accounts: []reportingv1.Account{{
			Provider:      "codex",
			ID:            "acc-shared",
			Email:         new("alice@example.com"),
			Plan:          new("pro"),
			CollectedAtMS: 2000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	// 机器二稍后发送 nil Email/Plan（甚至 UpdatedAtMS 更新），不得洗掉已有非空字段。
	_, err = s.Accept(ctx, clients[1], reportingv1.Batch{
		Version: 1,
		ID:      uuid.New().String(),
		Accounts: []reportingv1.Account{{
			Provider:      "codex",
			ID:            "acc-shared",
			Email:         nil,
			Plan:          nil,
			CollectedAtMS: 5000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	var row reporting_do.Account
	accountKey := reportingv1.Key("codex", "acc-shared")
	if err := db.Where("id = ?", accountKey).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Email == nil || *row.Email != "alice@example.com" {
		t.Fatalf("email wiped by nil report: %v", row.Email)
	}
	if row.Plan == nil || *row.Plan != "pro" {
		t.Fatalf("plan wiped by nil report: %v", row.Plan)
	}

	// 空字符串也不得覆盖已有字段。
	_, err = s.Accept(ctx, clients[2], reportingv1.Batch{
		Version: 1,
		ID:      uuid.New().String(),
		Accounts: []reportingv1.Account{{
			Provider:      "codex",
			ID:            "acc-shared",
			Email:         new("   "),
			Plan:          new(""),
			CollectedAtMS: 6000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	row = reporting_do.Account{}
	if err := db.Where("id = ?", accountKey).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Email == nil || *row.Email != "alice@example.com" || row.Plan == nil || *row.Plan != "pro" {
		t.Fatalf("whitespace/empty report overwrote account: email=%v plan=%v", row.Email, row.Plan)
	}

	// 当另一台机器携带更新的非空 Plan 时应正常更新 Plan 且继续保留 Email。
	_, err = s.Accept(ctx, clients[1], reportingv1.Batch{
		Version: 1,
		ID:      uuid.New().String(),
		Accounts: []reportingv1.Account{{
			Provider:      "codex",
			ID:            "acc-shared",
			Email:         nil,
			Plan:          new("team"),
			CollectedAtMS: 7000,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	row = reporting_do.Account{}
	if err := db.Where("id = ?", accountKey).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.Email == nil || *row.Email != "alice@example.com" || row.Plan == nil || *row.Plan != "team" {
		t.Fatalf("expected email preserved & plan updated, got email=%v plan=%v", row.Email, row.Plan)
	}
}

func TestBatchAccountQuotasCreditsAndPaidCreditsUpsert(t *testing.T) {
	s, db, clients := reportingFixture(t)
	ctx := t.Context()

	binding := reportingv1.AccountBinding{Provider: "codex", LocalScope: "scope-batch", AccountID: "acc-batch", ConfirmedAtMS: 1000}
	quotas := make([]reportingv1.QuotaObservation, 0, 12)
	credits := make([]reportingv1.ResetCredits, 0, 6)
	paid := make([]reportingv1.PaidCredit, 0, 4)
	for i := range 12 {
		quotas = append(quotas, reportingv1.QuotaObservation{
			Provider:      "codex",
			ID:            fmt.Sprintf("obs-%02d", i),
			LocalScope:    "scope-batch",
			AccountID:     new("acc-batch"),
			LimitID:       "codex",
			WindowKind:    "primary",
			WindowMinutes: new(int64(300)),
			ResetsAtMS:    new(int64(18000000)),
			ObservedAtMS:  int64(2000 + i*100),
			UsedPercent:   new(float64(i * 5)),
			Validity:      "accepted",
			Source:        "app_server",
			HistoryOrigin: "confirmed",
		})
	}
	for i := range 6 {
		credits = append(credits, reportingv1.ResetCredits{
			Provider:     "codex",
			ID:           fmt.Sprintf("rc-%02d", i),
			LocalScope:   "scope-batch",
			AccountID:    new("acc-batch"),
			ObservedAtMS: int64(2000 + i*100),
			Inventory:    new(int64(i)),
			Status:       "accepted",
		})
	}
	for i := range 4 {
		paid = append(paid, reportingv1.PaidCredit{
			ID:         fmt.Sprintf("pc-%02d", i),
			Provider:   "codex",
			AccountID:  new("acc-batch"),
			LocalScope: "scope-batch",
			Snapshot: creditbalance.Snapshot{
				LimitID:      "codex",
				State:        "known",
				Balance:      new(fmt.Sprintf("%d.5", 10-i)),
				HasCredits:   new(true),
				Unlimited:    new(false),
				ObservedAtMS: int64(3000 + i*100),
			},
		})
	}
	batch := reportingv1.Batch{
		Version:     1,
		ID:          uuid.New().String(),
		Accounts:    []reportingv1.Account{{Provider: "codex", ID: "acc-batch", Email: new("b@example.com"), Plan: new("plus"), CollectedAtMS: 1000}},
		Bindings:    []reportingv1.AccountBinding{binding},
		Quotas:      quotas,
		Credits:     credits,
		PaidCredits: paid,
	}
	if _, err := s.Accept(ctx, clients[0], batch); err != nil {
		t.Fatal(err)
	}
	var qCount, cCount, pCount int64
	_ = db.Model(&reporting_do.QuotaObservation{}).Count(&qCount).Error
	_ = db.Model(&reporting_do.ResetCredits{}).Count(&cCount).Error
	_ = db.Model(&reporting_do.PaidCredit{}).Count(&pCount).Error
	if qCount != 12 || cCount != 6 || pCount != 4 {
		t.Fatalf("unexpected row counts quotas=%d credits=%d paid=%d", qCount, cCount, pCount)
	}
	// 相同数据在新 Batch 中重发保持幂等。
	batch.ID = uuid.New().String()
	if _, err := s.Accept(ctx, clients[0], batch); err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
}

func TestIsSingleSessionOnlyBatchRejectsPaidCredits(t *testing.T) {
	snap := centerfixture.Snapshot()
	if !isSingleSessionOnlyBatch(reportingv1.Batch{Sessions: []reportingv1.SessionSnapshot{snap}}) {
		t.Fatal("single session batch rejected")
	}
	if isSingleSessionOnlyBatch(reportingv1.Batch{
		Sessions: []reportingv1.SessionSnapshot{snap},
		PaidCredits: []reportingv1.PaidCredit{{
			ID: "pc-1", Provider: "codex", LocalScope: "scope-a",
			Snapshot: creditbalance.Snapshot{LimitID: "codex", State: "unavailable", ObservedAtMS: 1000},
		}},
	}) {
		t.Fatal("batch with paid_credits should not be classified as single-session-only")
	}
}

func TestCollectRetiredVersionsReclaimsWithoutFullTableScan(t *testing.T) {
	s, db, clients := reportingFixture(t)
	ctx := t.Context()

	// 先发布大快照（产生 staged payload parts 与 generation v1），再发布更新版本（切代到 v2）。
	snap := centerfixture.Snapshot()
	for i := range 2500 {
		snap.Contributions = append(snap.Contributions, centerfixture.Contribution(1, int64(2000+i)))
	}
	sendLarge := func(rev int64) {
		snap.Revision = rev
		snap.CollectedAtMS = 3000 + rev*1000
		parts, err := reportingv1.SplitSnapshot(snap)
		if err != nil {
			t.Fatal(err)
		}
		for i, part := range parts {
			b := reportingv1.Batch{Version: 1, ID: uuid.New().String(), Sessions: []reportingv1.SessionSnapshot{part}}
			_, err := s.Accept(ctx, clients[0], b)
			if i < len(parts)-1 && err != nil {
				t.Fatal(err)
			}
		}
		if processed, err := s.ProcessPublication(ctx); !processed || err != nil {
			t.Fatalf("process publication rev=%d: processed=%v err=%v", rev, processed, err)
		}
	}
	sendLarge(1)
	snap.Contributions = append(snap.Contributions, centerfixture.Contribution(7, 99999))
	sendLarge(2)

	var retiredCount int64
	if err := db.Model(&reporting_do.RetiredVersion{}).Count(&retiredCount).Error; err != nil || retiredCount == 0 {
		t.Fatalf("expected retired records after generation switch, count=%d err=%v", retiredCount, err)
	}
	var beforeUsage, beforeParts int64
	_ = db.Model(&reporting_do.UsageVersion{}).Count(&beforeUsage).Error
	_ = db.Model(&reporting_do.PayloadPart{}).Count(&beforeParts).Error

	// 在调用 CollectRetiredVersions 前，将旧分片 created_at_ms 调早于 1 小时保护期。
	oldMS := time.Now().Add(-2 * time.Hour).UnixMilli()
	if err := db.Model(&reporting_do.PayloadPart{}).Where("1 = 1").Update("created_at_ms", oldMS).Error; err != nil {
		t.Fatal(err)
	}

	var fullUsageScans, fullPartScans atomic.Int64
	if err := db.Callback().Query().After("gorm:query").Register("test-no-full-gc-scan", func(tx *gorm.DB) {
		sql := tx.Statement.SQL.String()
		switch tx.Statement.Table {
		case "pulse_usage_versions":
			if !strings.Contains(sql, "generation") {
				fullUsageScans.Add(1)
			}
		case "pulse_payload_parts":
			if !strings.Contains(sql, "payload_key") {
				fullPartScans.Add(1)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Callback().Query().Remove("test-no-full-gc-scan") }()

	if err := s.repository.CollectRetiredVersions(ctx); err != nil {
		t.Fatal(err)
	}
	if fullUsageScans.Load() != 0 || fullPartScans.Load() != 0 {
		t.Fatalf("keyed GC performed full scans: usage=%d parts=%d", fullUsageScans.Load(), fullPartScans.Load())
	}

	var afterUsage, afterParts, afterRetired int64
	_ = db.Model(&reporting_do.UsageVersion{}).Count(&afterUsage).Error
	_ = db.Model(&reporting_do.PayloadPart{}).Count(&afterParts).Error
	_ = db.Model(&reporting_do.RetiredVersion{}).Count(&afterRetired).Error
	if afterUsage >= beforeUsage {
		t.Fatalf("retired usage_versions not reclaimed: before=%d after=%d", beforeUsage, afterUsage)
	}
	if afterParts >= beforeParts {
		t.Fatalf("retired payload_parts not reclaimed: before=%d after=%d", beforeParts, afterParts)
	}
	if afterRetired != 0 {
		t.Fatalf("retired queue should drain to 0, got %d", afterRetired)
	}
	// 最新版本仍可正常读取。
	meta, total := readSession(t, db)
	if meta.CanonicalRevision != 2 || total != 2607 {
		t.Fatalf("live session corrupted after keyed GC: rev=%d total=%d", meta.CanonicalRevision, total)
	}
}

func TestPublicationCleanupReclaimsOldFailedJobBodyAndChunksKeepingMetadata(t *testing.T) {
	s, db, _ := reportingFixture(t)
	now := time.Now()
	oldFailed := reporting_do.PublicationJob{
		ID: "failed-old", ClientID: "c1", SourceKey: "src-old", Revision: 1,
		State: "failed", FailureCode: "invalid_fact", Body: `{"large":"body"}`,
		CreatedAtMS: now.Add(-25 * time.Hour).UnixMilli(),
	}
	recentFailed := reporting_do.PublicationJob{
		ID: "failed-recent", ClientID: "c1", SourceKey: "src-recent", Revision: 1,
		State: "failed", FailureCode: "invalid_fact", Body: `{"keep":"recent"}`,
		CreatedAtMS: now.Add(-2 * time.Hour).UnixMilli(),
	}
	for _, job := range []reporting_do.PublicationJob{oldFailed, recentFailed} {
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			if err := db.Create(&reporting_do.SnapshotChunk{
				ClientID: job.ClientID, SourceKey: job.SourceKey, Revision: job.Revision,
				ChunkIndex: i, Payload: "{}", PayloadBytes: 2,
			}).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	if err := s.repository.CleanupPublication(t.Context()); err != nil {
		t.Fatal(err)
	}

	var oldRow, recentRow reporting_do.PublicationJob
	if err := db.Where("id = ?", "failed-old").Take(&oldRow).Error; err != nil {
		t.Fatal(err)
	}
	if oldRow.State != "failed" || oldRow.FailureCode != "invalid_fact" || oldRow.Body != "" {
		t.Fatalf("old failed job metadata or body wrong: %+v", oldRow)
	}
	var oldChunks, recentChunks int64
	_ = db.Model(&reporting_do.SnapshotChunk{}).Where("source_key = ?", "src-old").Count(&oldChunks).Error
	_ = db.Model(&reporting_do.SnapshotChunk{}).Where("source_key = ?", "src-recent").Count(&recentChunks).Error
	if oldChunks != 0 {
		t.Fatalf("old failed chunks should be deleted, got %d", oldChunks)
	}
	if err := db.Where("id = ?", "failed-recent").Take(&recentRow).Error; err != nil {
		t.Fatal(err)
	}
	if recentRow.Body == "" || recentChunks != 3 {
		t.Fatalf("recent failed job should remain untouched: body=%q chunks=%d", recentRow.Body, recentChunks)
	}
}

func TestFailedPublicationCleanupPreservesSameRevisionRetry(t *testing.T) {
	s, db, clients := reportingFixture(t)
	ctx, p := t.Context(), clients[0]
	snapshot := centerfixture.Snapshot()
	for i := range 2500 {
		snapshot.Contributions = append(snapshot.Contributions, centerfixture.Contribution(1, int64(2000+i)))
	}
	parts, err := reportingv1.SplitSnapshot(snapshot)
	if err != nil || len(parts) < 2 {
		t.Fatal("split snapshot", len(parts), err)
	}
	source := reportingv1.Key(p.ID, snapshot.Provider, snapshot.HomeID, snapshot.SessionID)
	old := time.Now().Add(-25 * time.Hour).UnixMilli()
	seedFailed := func() reportingv1.Batch {
		t.Helper()
		b := reportingv1.Batch{Version: 1, ID: uuid.New().String(), Sessions: []reportingv1.SessionSnapshot{parts[len(parts)-1]}}
		body, digest, err := jsonDigest(b)
		if err != nil {
			t.Fatal(err)
		}
		job := reporting_do.PublicationJob{ID: reportingv1.Key(p.ID, b.ID), ClientID: p.ID, BatchID: b.ID, Digest: digest, SourceKey: source, Revision: snapshot.Revision, State: "failed", Body: body, CreatedAtMS: old}
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
		return b
	}
	// 旧版按 250 片分批清理，中断时可留下已清掉部分分片、失败正文仍在的修订。
	s.now = func() time.Time { return time.UnixMilli(old - 1) }
	first := reportingv1.Batch{Version: 1, ID: uuid.New().String(), Sessions: []reportingv1.SessionSnapshot{parts[0]}}
	if _, err := s.Accept(ctx, p, first); err != nil {
		t.Fatal(err)
	}
	failed := seedFailed()
	s.now = time.Now
	var last reportingv1.Batch
	for i, part := range parts {
		last = reportingv1.Batch{Version: 1, ID: uuid.New().String(), Sessions: []reportingv1.SessionSnapshot{part}}
		_, err := s.Accept(ctx, p, last)
		if i == len(parts)-1 {
			if !errors.Is(err, ErrPublicationPending) {
				t.Fatalf("final retry chunk: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
		// 第一次在新分片尚未收齐时清理旧任务，之后继续执行 GC 检查空正文墓碑不会重领。
		if err := s.repository.CleanupPublication(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// 同修订的 pending 任务可以依赖比旧失败任务更早到达的分片。
	seedFailed()
	if err := db.Model(&reporting_do.SnapshotChunk{}).Where("source_key = ?", source).Update("received_at_ms", old-1).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.repository.CleanupPublication(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(ctx, p, failed); !errors.Is(err, ErrPublicationFailed) {
		t.Fatalf("old failed receipt: %v", err)
	}
	if published, err := s.ProcessPublication(ctx); err != nil || !published {
		t.Fatalf("publish retry: %v, %v", published, err)
	}
	for range 2 {
		if _, err := s.Accept(ctx, p, last); err != nil {
			t.Fatalf("new publication receipt: %v", err)
		}
	}
}
