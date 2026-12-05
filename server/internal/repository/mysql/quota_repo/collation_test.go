package quota_repo

import (
	"context"
	"fmt"
	"testing"
	"uuid"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	gormv2 "github.com/SisyphusSQ/codex-pulse/server/internal/lib/gorm"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	quota_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/quota_dto"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
)

func TestScopeCollation(t *testing.T) {
	centerfixture.RollbackFixture(t, func(ctx context.Context, engine *gormv2.Engine) {
		quota, reporting := NewQuota(engine), reporting_repo.NewReporting(engine)
		client := uuid.New().String()
		accountKey := reportingv1.Key("codex", client)
		scopes := []string{"组A", "组A ", "组a", "组é", "组e\u0301", "组😀", "组😁"}
		seed := func(client, provider, scope string) {
			t.Helper()
			for i := range 3 {
				id := reportingv1.Key(client, provider, scope, fmt.Sprint(i))
				row := reporting_do.QuotaObservation{ID: id, Provider: provider, ClientID: client, LocalScope: scope, LimitID: provider, WindowKind: "primary", WindowMinutes: new(int64(300)), ObservedAtMS: int64(100 + i), Source: "app_server", HistoryOrigin: "pending_association", Validity: "accepted"}
				if err := engine.DB(ctx).Create(&row).Error; err != nil {
					t.Fatal(err)
				}
			}
			credit := reporting_do.ResetCredits{ID: reportingv1.Key(client, provider, scope), Provider: provider, ClientID: client, LocalScope: scope, Status: "accepted", DetailsStatus: "unavailable", ExpirySchedule: "[]"}
			if err := engine.DB(ctx).Create(&credit).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, scope := range scopes {
			seed(client, "codex", scope)
		}
		seed(uuid.New().String(), "codex", scopes[0])
		seed(client, "cursor", scopes[0])
		raw := quota_dto.Query{ClientID: client, Provider: "codex", RawHistory: true}
		windows, err := quota.Windows(ctx, raw)
		if err != nil || len(windows) != len(scopes) {
			t.Fatalf("raw scopes=%d, want %d: %v", len(windows), len(scopes), err)
		}
		for _, window := range windows {
			rows, err := quota.AllWindowObservations(ctx, window)
			if err != nil || len(rows) != 3 {
				t.Fatalf("scope %q rows=%d: %v", window.LocalScope, len(rows), err)
			}
			for _, row := range rows {
				if row.LocalScope != window.LocalScope {
					t.Fatalf("scope %q returned %q", window.LocalScope, row.LocalScope)
				}
			}
		}
		headers, err := quota.BatchHeaders(ctx, raw, 1000, 0)
		if err != nil || len(headers) != 2*len(scopes) {
			t.Fatalf("endpoints=%d, want %d: %v", len(headers), 2*len(scopes), err)
		}
		bind := func(scope string) {
			t.Helper()
			err := reporting.SaveBindings(ctx, []reporting_do.AccountBinding{{ID: reportingv1.Key(client, "codex", scope), ClientID: client, Provider: "codex", LocalScope: scope, AccountKey: accountKey}})
			if err != nil {
				t.Fatal(err)
			}
		}
		bind(scopes[0])
		observations, err := quota.Observations(ctx, quota_dto.Query{RawHistory: true, AccountKey: accountKey})
		if err != nil || len(observations) != 3 || observations[0].LocalScope != scopes[0] {
			t.Fatalf("bound observations=%v: %v", observations, err)
		}
		credits, err := quota.Credits(ctx, quota_dto.Query{AccountKey: accountKey}, 1000)
		if err != nil || len(credits) != 1 || credits[0].LocalScope != scopes[0] {
			t.Fatalf("bound credits=%v: %v", credits, err)
		}
		bind(scopes[1])
		plans := map[string]int{"plus": 1, "PLUS": 1, "plus ": 0}
		if engine.DB(ctx).Dialector.Name() == "mysql" {
			plans["plús"] = 1
		}
		for plan, want := range plans {
			account := reporting_do.Account{ID: accountKey, Provider: "codex", AccountID: client, Plan: &plan}
			if err := reporting.SaveAccounts(ctx, []reporting_do.Account{account}); err != nil {
				t.Fatal(err)
			}
			windows, err := quota.Windows(ctx, quota_dto.Query{AccountKey: accountKey})
			if err != nil || len(windows) != want || want == 1 && windows[0].LocalScope != "" {
				t.Fatalf("plan %q, account windows=%v: %v", plan, windows, err)
			}
		}
	})
}
