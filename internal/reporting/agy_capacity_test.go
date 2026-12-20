package reporting

import (
	"encoding/json"
	"testing"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestAGYCapacityCatalogSurvivesStorageAndExportsConfirmedAccount(t *testing.T) {
	ctx := t.Context()
	r := openAGYReportingRepo(t)
	state, _ := testState(t)
	at := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC).UnixMilli()
	scope := reportingv1.Key("agy-capacity-account")
	plan := "Ultra"
	reset := at + 3600000
	// Empty but complete local usage is a valid fact set, never a capacity number.
	if err := r.ReplaceAGYSnapshot(ctx, store.AGYSnapshot{Generation: 1, CollectedAtMS: at, Sources: []store.CursorSourceStatus{{Provider: "agy", SourceKey: "agy.conversation_steps", SourceType: "sqlite", State: "available", CoverageState: "exact", CheckpointKind: "snapshot", LastAttemptAtMS: at, LastSuccessAtMS: &at, UpdatedAtMS: at}}}); err != nil {
		t.Fatal(err)
	}
	if err := r.ReplaceAGYQuotaSnapshots(ctx, scope, []store.AGYQuotaSnapshot{{AccountScope: scope, Generation: at, PlanType: &plan, LimitID: "agy.gemini", LimitName: "Gemini", WindowKind: "primary", WindowMinutes: 300, UsedPercent: new(int64(20)), ResetsAtMS: &reset, DataAsOfMS: at, UpdatedAtMS: at}}); err != nil {
		t.Fatal(err)
	}
	for _, point := range []int64{at - 600000, at} {
		if err := r.AppendAGYQuotaObservation(ctx, store.AGYQuotaObservation{AccountScope: scope, LimitID: "agy.gemini", WindowKind: "primary", ObservedAtMS: point, UsedPercent: 20, ResetsAtMS: &reset}, 256); err != nil {
			t.Fatal(err)
		}
		id := "gemini-helium-high"
		if point < at {
			id = "MODEL_PLACEHOLDER_M556"
		}
		if err := r.RecordAGYCapacityCatalog(ctx, scope, plan, point, []reportingv1.CapacityModel{{ID: id, Name: "Gemini Helium (High)", PoolID: "agy.group:gemini", PoolName: "Gemini", PoolBasis: "official_group_description", PoolMembers: []string{"gemini-helium-high", "MODEL_PLACEHOLDER_M556"}, Windows: []reportingv1.CapacityModelWindow{{Kind: "primary", Minutes: 300, Observations: []reportingv1.CapacityModelObservation{{AtMS: point, UsedPercent: new(20.0), ResetMS: reset}}}}, Observations: []reportingv1.CapacityModelObservation{{AtMS: point, UsedPercent: new(20.0), ResetMS: reset}}}}); err != nil {
			t.Fatal(err)
		}
	}
	prefs := &testPreferences{snapshot: preferences.Snapshot{Providers: preferences.DefaultProviderPreferences()}}
	exporter := NewExporter(r, prefs, state)
	exporter.now = func() time.Time { return time.UnixMilli(at) }
	if err := exporter.exportAGYCapacity(ctx, "test-center", 0); err != nil {
		t.Fatal(err)
	}
	item, err := state.next(ctx, "test-center")
	if err != nil {
		t.Fatal(err)
	}
	var batch reportingv1.Batch
	if err := json.Unmarshal(item.Body, &batch); err != nil {
		t.Fatal(err)
	}
	catalogFound, rangeFound := false, false
	for _, proof := range batch.CapacityEvidence {
		if !proof.Valid() || proof.Provider != "agy" || proof.AccountID != scope || len(proof.Models) != 1 || len(proof.Models[0].Observations) != 2 || len(proof.Models[0].Windows) != 1 || len(proof.Models[0].Windows[0].Observations) != 2 {
			t.Fatal(proof)
		}
		catalogFound = catalogFound || proof.FromMS == proof.ThroughMS
		rangeFound = rangeFound || proof.FromMS < proof.ThroughMS
		if proof.FactCount != 0 || proof.FactsDigest != reportingv1.CapacityFactsDigest(nil) {
			t.Fatal("empty usage fabricated facts")
		}
	}
	if !catalogFound || !rangeFound {
		t.Fatal("catalog and calibrated coverage must be independent")
	}
}
