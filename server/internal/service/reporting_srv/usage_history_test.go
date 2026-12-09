package reporting_srv

import (
	"encoding/json/v2"
	"errors"
	"testing"
	"time"
	"uuid"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
	statistics_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/statistics_dto"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/access_repo"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/statistics_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/statistics_srv"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func TestReportingProtectsHistoryAndAcceptsRecentCorrectionAndLateBackfill(t *testing.T) {
	reporting, db, clients := reportingFixture(t)
	now := time.Date(2026, time.December, 9, 10, 0, 0, 0, time.UTC)
	reporting.now = func() time.Time { return now }
	old := centerfixture.Contribution(100, now.AddDate(0, 0, -10).UnixMilli())
	recent := centerfixture.Contribution(25, now.AddDate(0, 0, -7).UnixMilli())
	snapshot := centerfixture.Snapshot()
	snapshot.CollectedAtMS = now.UnixMilli()
	snapshot.Contributions = []reportingv1.Contribution{old, recent}
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)

	// 部分扫描丢了最近贡献，否则这条路径会影响单机明细。
	snapshot.Complete = false
	snapshot.Revision++
	snapshot.Contributions = nil
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	if _, total := readSession(t, db); total != 125 {
		t.Fatalf("partial snapshot changed accepted usage: %d", total)
	}

	// 完整修订可以纠正 7 天边界上的贡献，不能用新 ID 改写更早的事实。
	snapshot.Complete = true
	snapshot.Revision++
	corrected := centerfixture.Contribution(30, *recent.ObservedAtMS)
	snapshot.Contributions = []reportingv1.Contribution{centerfixture.Contribution(999, *old.ObservedAtMS), corrected}
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	if _, total := readSession(t, db); total != 130 {
		t.Fatalf("wrong protected history or recent correction: %d", total)
	}

	// 保留既有历史 ID 的快照可以补回一条更早事实，跨设备重放只记一次。
	late := centerfixture.Contribution(50, now.AddDate(0, 0, -15).UnixMilli())
	snapshot.Revision++
	snapshot.Contributions = []reportingv1.Contribution{late, old, corrected}
	centerfixture.SendSnapshot(t, reporting, clients[0], snapshot)
	centerfixture.SendSnapshot(t, reporting, clients[1], snapshot)
	if _, total := readSession(t, db); total != 180 {
		t.Fatalf("backfill was lost or duplicate was counted: %d", total)
	}

	legacy := snapshot
	legacy.Revision++
	legacy.Deleted = true
	legacy.Contributions = nil
	for _, client := range clients[:2] {
		centerfixture.SendSnapshot(t, reporting, client, legacy)
	}
	if meta, total := readSession(t, db); meta.Deleted || total != 180 {
		t.Fatalf("legacy tombstone hid accepted usage: %d", total)
	}
}

func TestCodexArchiveRecoveryChangesOnlyVerifiedTargetAndReplaysSafely(t *testing.T) {
	engine := centerfixture.Engine(t)
	repo := reporting_repo.NewReporting(engine)
	reporting := NewReporting(repo)
	stats := statistics_srv.NewStatistics(statistics_repo.NewStatistics(engine))
	access := access_srv.NewAccess(access_repo.NewAccess(engine))
	admin := centerfixture.Admin(t, access).Principal
	collector := centerfixture.Collector(t, access, admin, "synthetic")
	db := engine.DB(t.Context())
	now := time.Now().UTC().Truncate(time.Hour)
	reporting.now = func() time.Time { return now }
	factAt := now.AddDate(0, 0, -10)

	legacyDelete := func(sessionID string, tokens int64) (reporting_dto.ArchiveRecoveryTarget, reportingv1.SessionSnapshot) {
		t.Helper()
		snap := centerfixture.Snapshot()
		snap.SessionID = sessionID
		snap.CollectedAtMS = factAt.UnixMilli()
		fact := centerfixture.Contribution(tokens, factAt.UnixMilli())
		fact.ID = reportingv1.ContributionID(snap.Provider, snap.SessionID, fact, 0)
		snap.Contributions = []reportingv1.Contribution{fact}
		centerfixture.SendSnapshot(t, reporting, collector, snap)
		key := reportingv1.Key(snap.Provider, snap.SessionID)
		id := reportingv1.Key(collector.ID, snap.Provider, snap.HomeID, snap.SessionID)
		snap.Revision++
		snap.CollectedAtMS = now.UnixMilli()
		snap.Deleted, snap.Contributions = true, nil
		digest, err := sourceDigest(snap)
		if err != nil {
			t.Fatal(err)
		}
		payload, err := json.Marshal(snap)
		if err != nil {
			t.Fatal(err)
		}
		// 构造旧中心已将来源和会话隐藏、发布指针及用量行仍在的状态。
		if err := db.Model(&reporting_do.SessionSource{}).Where("id = ?", id).
			Updates(map[string]any{"revision": snap.Revision, "digest": digest, "payload": string(payload)}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Model(&reporting_do.Session{}).Where("id = ?", key).Update("deleted", true).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Where("session_key = ?", key).Delete(&reporting_do.MachineUsageSource{}).Error; err != nil {
			t.Fatal(err)
		}
		return reporting_dto.ArchiveRecoveryTarget{SessionKey: key, SourceID: id, Revision: snap.Revision, Digest: digest}, snap
	}
	target, tombstone := legacyDelete("session", 100)
	unrelated, _ := legacyDelete("unrelated", 400)
	annual := func(clientID string) string {
		t.Helper()
		result, err := stats.Annual(t.Context(), admin, statistics_dto.StatisticsQuery{Location: time.UTC, ClientID: clientID})
		if err != nil || result.HeatmapTotals.TotalTokens == nil {
			t.Fatalf("annual: %v %v", result.HeatmapTotals, err)
		}
		return *result.HeatmapTotals.TotalTokens
	}
	if before := annual(""); before != "0" {
		t.Fatalf("pre-recovery annual total = %s", before)
	}
	stale := target
	stale.Revision++
	if _, err := reporting.RecoverCodexArchive(t.Context(), []reporting_dto.ArchiveRecoveryTarget{stale}, time.UTC, true); !errors.Is(err, utils.ErrConflict) {
		t.Fatalf("changed revision did not stop recovery: %v", err)
	}
	manifest := []reporting_dto.ArchiveRecoveryTarget{target}
	preview, err := reporting.RecoverCodexArchive(t.Context(), manifest, time.UTC, false)
	if err != nil || preview.Eligible != 1 || preview.Restored != 0 || preview.Facts != 1 ||
		preview.TokensByDay[factAt.Format(time.DateOnly)] != "100" || annual("") != "0" {
		t.Fatalf("preview: %+v %v", preview, err)
	}
	applied, err := reporting.RecoverCodexArchive(t.Context(), manifest, time.UTC, true)
	if err != nil || applied.Restored != 1 || applied.TotalTokens != preview.TotalTokens ||
		annual("") != "100" || annual(collector.ID) != "100" {
		t.Fatalf("recovery: %+v %v", applied, err)
	}
	tombstoneBatch := reportingv1.Batch{Version: 1, ID: uuid.New().String(), Sessions: []reportingv1.SessionSnapshot{tombstone}}
	if _, err := reporting.Accept(t.Context(), collector, tombstoneBatch); err != nil || annual("") != "100" {
		t.Fatalf("old batch replayed the deletion: %v", err)
	}
	again, err := reporting.RecoverCodexArchive(t.Context(), manifest, time.UTC, true)
	if err != nil || again.AlreadyActive != 1 || again.Restored != 0 || again.TotalTokens != "0" {
		t.Fatalf("second recovery: %+v %v", again, err)
	}
	other, err := repo.Session(t.Context(), unrelated.SessionKey)
	if err != nil || !other.Deleted {
		t.Fatal("recovery touched a session outside the verified manifest", err)
	}
}
