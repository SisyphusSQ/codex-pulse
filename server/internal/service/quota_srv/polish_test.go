package quota_srv

import (
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/access_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/quota_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/internal/service/reporting_srv"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

func TestQuotaSummaryBatchHeadersEliminatesNPlusOneAndReportsDistinctClients(t *testing.T) {
	engine := centerfixture.Engine(t)
	db := engine.DB(t.Context())
	access := access_srv.NewAccess(access_repo.NewAccess(engine))
	admin := centerfixture.Admin(t, access).Principal
	collectors := []access_dto.Principal{
		centerfixture.Collector(t, access, admin, "一号机"),
		centerfixture.Collector(t, access, admin, "二号机"),
		centerfixture.Collector(t, access, admin, "三号机"),
	}
	reporting := reporting_srv.NewReporting(reporting_repo.NewReporting(engine))
	s := NewQuota(quota_repo.NewQuota(engine))
	s.now = func() time.Time { return time.UnixMilli(quotaNow) }

	reset5h := quotaNow + 2*3600000
	pools := []string{"agy.gemini", "agy.argon", "agy.claude_gpt"}
	accounts := []string{reportingv1.Key("agy-account", "u1"), reportingv1.Key("agy-account", "u2")}

	for ci, col := range collectors {
		at := quotaNow - int64(3-ci)*60000
		var accs []reportingv1.Account
		var binds []reportingv1.AccountBinding
		var obs []reportingv1.QuotaObservation
		for _, acc := range accounts {
			localScope := reportingv1.Key("agy-scope", col.ID, acc)
			accs = append(accs, reportingv1.Account{Provider: "agy", ID: acc, Plan: new("Google AI Ultra"), CollectedAtMS: at})
			binds = append(binds, reportingv1.AccountBinding{Provider: "agy", LocalScope: localScope, AccountID: acc, ConfirmedAtMS: quotaNow - 3600000})
			for _, pool := range pools {
				obs = append(obs, reportingv1.QuotaObservation{
					Provider:        "agy",
					ID:              fmt.Sprintf("obs-%s-%s-%s", col.ID, acc, pool),
					AccountID:       new(acc),
					LocalScope:      localScope,
					LimitID:         pool,
					WindowKind:      "primary",
					WindowMinutes:   new(int64(300)),
					WindowStartAtMS: new(reset5h - 300*60000),
					ResetsAtMS:      new(reset5h),
					ObservedAtMS:    at,
					UsedPercent:     new(float64(20 + ci*10)),
					Validity:        "accepted",
					Source:          "agy_ls_rpc",
					HistoryOrigin:   "confirmed",
				})
			}
		}
		sendQuota(t, reporting, col, reportingv1.Batch{Accounts: accs, Bindings: binds, Quotas: obs})
	}

	var analyticalHeaderQueries atomic.Int64
	if err := db.Callback().Query().After("gorm:query").Register("test-count-quota-header-queries", func(tx *gorm.DB) {
		if !tx.DryRun && strings.Contains(tx.Statement.SQL.String(), "ROW_NUMBER() OVER") {
			analyticalHeaderQueries.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Callback().Query().Remove("test-count-quota-header-queries") }()

	resp, err := s.Current(t.Context(), admin, quota_dto.Query{Provider: "agy", View: "summary"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Windows) != 6 {
		t.Fatalf("expected 6 AGY windows, got %d", len(resp.Windows))
	}
	if got := analyticalHeaderQueries.Load(); got != 1 {
		t.Fatalf("expected 1 batched header analytical query across 6 windows, got %d", got)
	}
	for _, w := range resp.Windows {
		if len(w.Observations) != 0 {
			t.Fatalf("summary view should clear observations, got %d for %s", len(w.Observations), w.Key)
		}
		if w.DistinctClients != 3 {
			t.Fatalf("expected distinct_clients=3 for %s, got %d", w.Key, w.DistinctClients)
		}
	}
	t.Run("批查超出单次预算时仍返回各窗口", func(t *testing.T) {
		const hook = "test-quota-batch-budget"
		if err := db.Callback().Query().After("gorm:query").Register(hook, func(tx *gorm.DB) {
			if strings.Contains(tx.Statement.SQL.String(), "PARTITION BY provider,account_key,limit_id,window_kind,window_minutes,") {
				tx.AddError(utils.ErrRequestBudget)
			}
		}); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = db.Callback().Query().Remove(hook) }()
		before := analyticalHeaderQueries.Load()
		fallback, err := s.Current(t.Context(), admin, quota_dto.Query{Provider: "agy", View: "summary"})
		if err != nil || !reflect.DeepEqual(fallback, resp) {
			t.Fatalf("per-window fallback changed response: windows=%d, error=%v", len(fallback.Windows), err)
		}
		if got := analyticalHeaderQueries.Load() - before; got != int64(1+len(resp.Windows)) {
			t.Fatalf("expected one exhausted batch and %d window queries, got %d", len(resp.Windows), got)
		}
	})
}
