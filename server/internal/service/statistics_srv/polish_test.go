package statistics_srv

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/access_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/statistics_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/reporting_srv"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
)

func TestClientFilteredQueryPrunesOutOfRangeNonCodexPayloads(t *testing.T) {
	engine := centerfixture.Engine(t)
	db := engine.DB(t.Context())
	access := access_srv.NewAccess(access_repo.NewAccess(engine))
	admin := centerfixture.Admin(t, access).Principal
	client := centerfixture.Collector(t, access, admin, "mac-agy")
	reporting := reporting_srv.NewReporting(reporting_repo.NewReporting(engine))
	stats := NewStatistics(statistics_repo.NewStatistics(engine))

	makeAGY := func(sessionID string, tokens, at int64, role string) reportingv1.SessionSnapshot {
		c := centerfixture.Contribution(tokens, at)
		c.ID = reportingv1.ContributionID("agy", sessionID, c, 0)
		return reportingv1.SessionSnapshot{
			Provider:         "agy",
			HomeID:           "agy-home",
			SessionID:        sessionID,
			Revision:         1,
			CollectedAtMS:    at + 500,
			HistoryStartAtMS: at,
			Title:            "AGY " + sessionID,
			ProjectID:        "proj-agy",
			ProjectName:      "AGY Proj",
			SourceKind:       "agy_local",
			SessionKind:      "session",
			SessionRole:      role,
			Complete:         true,
			CreatedAtMS:      new(at),
			LastActiveAtMS:   new(at),
			Contributions:    []reportingv1.Contribution{c},
		}
	}

	centerfixture.SendSnapshot(t, reporting, client, makeAGY("in-range", 42, 1500, "main"))
	centerfixture.SendSnapshot(t, reporting, client, makeAGY("out-of-range", 999, 5000, "subagent"))

	// 破坏超出日期范围的 AGY 来源正文：如果机器过滤未通过 pulse_machine_usage_sources 剪枝，查询必然报错。
	outKey := reportingv1.Key("agy", "out-of-range")
	if err := db.Model(&reporting_do.SessionSource{}).Where("session_key = ?", outKey).Update("payload", "invalid json outside range").Error; err != nil {
		t.Fatal(err)
	}

	q := statisticsTestQuery(t, nil)
	q.ClientID = client.ID
	q.Provider = "agy"
	q.StartAtMS, q.EndAtMS = 1000, 2000

	summary, err := stats.Summary(t.Context(), admin, q)
	if err != nil {
		t.Fatalf("client-filtered non-codex summary failed to prune out-of-range payload: %v", err)
	}
	decimal(t, summary.Totals.TotalTokens, "42")
}

func TestAGYSessionRoleReadsFromCapsuleWithoutScanningPayloads(t *testing.T) {
	engine := centerfixture.Engine(t)
	db := engine.DB(t.Context())
	access := access_srv.NewAccess(access_repo.NewAccess(engine))
	admin := centerfixture.Admin(t, access).Principal
	client := centerfixture.Collector(t, access, admin, "mac-agy")
	reporting := reporting_srv.NewReporting(reporting_repo.NewReporting(engine))
	stats := NewStatistics(statistics_repo.NewStatistics(engine))

	c := centerfixture.Contribution(150, 1500)
	c.ID = reportingv1.ContributionID("agy", "agy-role-session", c, 0)
	snap := reportingv1.SessionSnapshot{
		Provider:         "agy",
		HomeID:           "agy-home",
		SessionID:        "agy-role-session",
		Revision:         1,
		CollectedAtMS:    2000,
		HistoryStartAtMS: 1500,
		Title:            "Swarm Worker",
		ProjectID:        "proj-agy",
		ProjectName:      "AGY Proj",
		SourceKind:       "agy_local",
		SessionKind:      "session",
		SessionRole:      "swarm_worker",
		Complete:         true,
		CreatedAtMS:      new(int64(1500)),
		LastActiveAtMS:   new(int64(1500)),
		Contributions:    []reportingv1.Contribution{c},
	}
	centerfixture.SendSnapshot(t, reporting, client, snap)

	var payloadScans atomic.Int64
	if err := db.Callback().Query().After("gorm:query").Register("test-no-agy-payload-scan", func(tx *gorm.DB) {
		switch tx.Statement.Table {
		case "pulse_session_canonical", "pulse_session_sources":
			if strings.Contains(tx.Statement.SQL.String(), "payload") {
				payloadScans.Add(1)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Callback().Query().Remove("test-no-agy-payload-scan") }()

	q := statisticsTestQuery(t, nil)
	q.Provider = "agy"
	sessions, err := stats.Sessions(t.Context(), admin, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions.Items) != 1 {
		t.Fatalf("expected 1 AGY session, got %d", len(sessions.Items))
	}
	if sessions.Items[0].SessionRole == nil || *sessions.Items[0].SessionRole != "swarm_worker" {
		t.Fatalf("expected session_role=swarm_worker from capsule, got %v", sessions.Items[0].SessionRole)
	}
	if payloadScans.Load() != 0 {
		t.Fatalf("AGY session role triggered %d payload scans instead of reading capsule", payloadScans.Load())
	}

	// 验证 pre-v11 遗留胶囊（session_role 为 NULL）仍能回退恢复 session_role。
	if err := db.Model(&reporting_do.SessionCapsule{}).Where("1 = 1").Update("session_role", nil).Error; err != nil {
		t.Fatal(err)
	}
	sessions, err = stats.Sessions(t.Context(), admin, q)
	if err != nil {
		t.Fatal(err)
	}
	if sessions.Items[0].SessionRole == nil || *sessions.Items[0].SessionRole != "swarm_worker" {
		t.Fatalf("legacy fallback failed to recover session_role: %v", sessions.Items[0].SessionRole)
	}
}

func TestStatisticsCacheAnnualDoesNotBlockLightCardAndColdErrorRetriesInFiveSeconds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := newStatisticsCache(ctx, 5*time.Second)

	annualStarted := make(chan struct{})
	annualRelease := make(chan struct{})
	annualKey := statisticsCacheKey{kind: "annual", provider: "codex"}
	usageKey := statisticsCacheKey{kind: "usage", provider: "codex"}

	go c.run(nil)
	t.Cleanup(func() {
		cancel()
		<-c.done
	})

	// 发起慢 annual 请求并等待它进入执行状态。
	annualDone := make(chan error, 1)
	go func() {
		_, _, err := c.get(ctx, annualKey, func(ctx context.Context) ([]byte, error) {
			close(annualStarted)
			select {
			case <-annualRelease:
				return []byte(`{"annual":true}`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		annualDone <- err
	}()
	select {
	case <-annualStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("annual worker did not start")
	}

	// 在 annual 阻塞期间，轻量 usage 卡片必须由其他 worker 并发完成而不被队头阻塞。
	usageCtx, usageCancel := context.WithTimeout(ctx, 2*time.Second)
	defer usageCancel()
	body, _, err := c.get(usageCtx, usageKey, func(context.Context) ([]byte, error) {
		return []byte(`{"usage":1}`), nil
	})
	if err != nil || string(body) != `{"usage":1}` {
		t.Fatalf("light card was blocked by annual: body=%q err=%v", string(body), err)
	}

	close(annualRelease)
	if err := <-annualDone; err != nil {
		t.Fatalf("annual failed: %v", err)
	}

	// 验证冷启动错误采用 5s 短退避，而不是 1–5 分钟 refreshInterval。
	c2 := newStatisticsCache(t.Context(), time.Second)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	c2.now = func() time.Time { return now }
	coldKey := statisticsCacheKey{kind: "annual", provider: "agy"}
	var attempts int
	c2.entries[coldKey] = &statisticsCacheEntry{
		kind:  "annual",
		ready: make(chan struct{}),
		used:  now,
		load: func(context.Context) ([]byte, error) {
			attempts++
			if attempts == 1 {
				return nil, errors.New("transient startup db timeout")
			}
			return []byte(`{"recovered":true}`), nil
		},
	}
	if !c2.refresh() || attempts != 1 {
		t.Fatalf("initial cold attempt failed to run: attempts=%d", attempts)
	}
	// 3 秒内不触发重试（防止雪崩）。
	now = now.Add(3 * time.Second)
	if c2.refresh() {
		t.Fatal("cold error retried before 5s backoff")
	}
	// 5 秒后立刻到期并恢复，无需等待 annual 的 5 分钟 refreshInterval。
	now = now.Add(2 * time.Second)
	if !c2.refresh() || attempts != 2 {
		t.Fatalf("cold error did not retry at 5s: attempts=%d", attempts)
	}
	gotBody, status, err := c2.get(t.Context(), coldKey, nil)
	if err != nil || string(gotBody) != `{"recovered":true}` || status == nil || status.State != "ready" {
		t.Fatalf("cold recovery state wrong: body=%q status=%+v err=%v", string(gotBody), status, err)
	}
}
