package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

func TestAGYCapacityMigrationPreservesQuota(t *testing.T) {
	db := openTestDatabase(t)
	runner := applicationMigrationRunnerForTest(db)
	runner.catalog = applicationMigrations[:42]
	runner.verifyCurrent = func(context.Context, *gorm.DB) error { return nil }
	if _, err := runner.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := NewRepository(db)
	scope := reportingv1.Key("old-agy-account")
	if err := r.AppendAGYQuotaObservation(t.Context(), AGYQuotaObservation{AccountScope: scope, LimitID: "agy.gemini", WindowKind: "primary", ObservedAtMS: 100, UsedPercent: 20, ResetsAtMS: new(int64(1000))}, 256); err != nil {
		t.Fatal(err)
	}
	current := agyUpgradeRunner(db)
	if _, err := current.run(t.Context()); err != nil {
		t.Fatal(err)
	}
	rows, err := r.AGYQuotaObservations(t.Context(), scope, "agy.gemini", "primary")
	if err != nil || len(rows) != 1 || rows[0].UsedPercent != 20 {
		t.Fatal("upgrade changed existing quota", rows, err)
	}
	if err := r.RecordAGYCapacityCatalog(t.Context(), scope, "Ultra", 100, []reportingv1.CapacityModel{{ID: "gemini-4-neon", Name: "Gemini 4 Neon"}}); err != nil {
		t.Fatal(err)
	}
	catalogs, err := r.AGYCapacityCatalogs(t.Context(), 0, 100)
	if err != nil || len(catalogs) != 1 || catalogs[0].AccountScope != scope {
		t.Fatal(catalogs, err)
	}
}
