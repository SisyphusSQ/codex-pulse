package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

type syncProviders map[string]providercontrol.Snapshot

func (p syncProviders) ProviderState(name string) (providercontrol.Snapshot, error) {
	return p[name], nil
}
func (p syncProviders) EnabledProviders() []string { return nil }
func (p syncProviders) Generation() uint64         { return 1 }

func syncTestRepository(t *testing.T) (*store.Repository, *storesqlite.Store) {
	t.Helper()
	ctx := t.Context()
	root := filepath.Join(t.TempDir(), "private")
	if err := platformfs.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := storesqlite.Open(ctx, storesqlite.Config{Path: filepath.Join(root, "facts.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	repo := store.NewRepository(db)
	if err := repo.EnsureApplicationSchema(ctx); err != nil {
		t.Fatal(err)
	}

	return repo, db
}
func missingSyncProviders() syncProviders {
	states := syncProviders{}
	for _, name := range reportingv1.ProviderIDs() {
		states[name] = providercontrol.Snapshot{Provider: name, Intent: preferences.ProviderIntentAuto, Discovery: providercontrol.DiscoveryMissing, Effective: providercontrol.EffectiveUnavailable}
	}
	return states
}

func TestFullSyncMissingAndRecoveredSources(t *testing.T) {
	t.Setenv("OPENCODE_DB", "")
	ctx := t.Context()
	repo, db := syncTestRepository(t)
	state, _ := testState(t)
	prefs := &testPreferences{snapshot: preferences.Snapshot{Providers: preferences.DefaultProviderPreferences()}}
	p := missingSyncProviders()
	exporter := NewExporter(repo, prefs, state).WithProviderStates(p)
	check := func(name string, want participation) {
		t.Helper()
		got, err := exporter.participation(ctx)
		if err != nil || got[name] != want {
			t.Fatalf("%s: got %v want %v, err=%v", name, got[name], want, err)
		}
	}
	for _, name := range reportingv1.ProviderIDs() {
		original := p[name]
		check(name, absent)
		for _, discovery := range []providercontrol.DiscoveryState{providercontrol.DiscoveryInaccessible, providercontrol.DiscoveryInvalid, providercontrol.DiscoveryUnchecked} {
			changed := original
			changed.Discovery = discovery
			p[name] = changed
			check(name, unavailable)
		}
		changed := original
		changed.Intent = preferences.ProviderIntentEnabled
		p[name] = changed
		check(name, unavailable)
		p[name] = original
	}
	t.Setenv("OPENCODE_DB", filepath.Join(t.TempDir(), "missing.db"))
	check(reportingv1.OpenCodeProvider, unavailable)
	t.Setenv("OPENCODE_DB", ":memory:")
	check(reportingv1.OpenCodeProvider, absent)
	prefs.snapshot.Providers.Cursor.Intent = preferences.ProviderIntentDisabled
	p["cursor"] = providercontrol.Snapshot{Intent: preferences.ProviderIntentDisabled, Effective: providercontrol.EffectiveDisabled}
	missing := p["dsh"]
	inaccessible := missing
	inaccessible.Discovery = providercontrol.DiscoveryInaccessible
	p["dsh"] = inaccessible
	var heartbeats atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == "GET" {
			_, _ = w.Write([]byte(`{"code":200,"data":{"opencode_summary_v1":true}}`))
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		for _, st := range batch.Status {
			switch st.Provider {
			case "grok":
				heartbeats.Add(1)
				if st.Status != "source_unavailable" || st.SyncState != "ready" {
					t.Errorf("missing auto source = %+v", st)
				}
			case "cursor":
				if st.Status != "disabled" {
					t.Errorf("disabled = %+v", st)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: strings.Repeat("c", 43), AllowHTTP: true, Enabled: true, IntervalSeconds: 600}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := state.startFullSync(ctx, cfg.partition()); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: exporter, ctx: ctx, version: "test"}
	run := func(want string, wantErr error) Status {
		t.Helper()
		_, err := runtime.cycle(ctx, cfg)
		if !errors.Is(err, wantErr) {
			t.Fatalf("cycle: got %v, want %v", err, wantErr)
		}
		status, err := state.Status(ctx)
		if err != nil || status.FullSyncState != want || status.PendingBatches != 0 {
			t.Fatalf("full sync = %+v, err = %v", status, err)
		}
		return status
	}
	before := run("running", store.ErrReportingSource)
	for range 5 {
		run("running", store.ErrReportingSource)
	}
	if n := heartbeats.Load(); n != 1 {
		t.Fatalf("unchanged heartbeat count = %d", n)
	}
	if err := repo.ReplaceDSHSnapshot(ctx, store.DSHSnapshot{Generation: 1, CollectedAtMS: 5000}); err != nil {
		t.Fatal(err)
	}
	p["dsh"] = missing
	check("dsh", unavailable)
	var coverageReads atomic.Int32
	if err := db.View(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Callback().Row().After("gorm:row").Register("test:coverage", func(query *gorm.DB) {
			sql := strings.ToLower(query.Statement.SQL.String())
			if strings.Contains(sql, "min(") && strings.Contains(sql, "dsh_usage_events") {
				coverageReads.Add(1)
			}
		})
	}); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		run("running", store.ErrReportingSource)
	}
	if n := coverageReads.Load(); n != 1 {
		t.Fatalf("unchanged full sync coverage queries = %d, want 1", n)
	}
	p["dsh"] = providercontrol.Snapshot{Intent: preferences.ProviderIntentAuto, Discovery: providercontrol.DiscoveryAvailable, Effective: providercontrol.EffectiveEnabled}
	after := run("completed", nil)
	if *after.FullSyncStartedAtMS != *before.FullSyncStartedAtMS || after.FullSyncAcknowledgedBatches <= before.FullSyncAcknowledgedBatches {
		t.Fatal("did not resume original task")
	}
	run("completed", nil)
	n := heartbeats.Load()
	run("completed", nil)
	if n < 3 || heartbeats.Load() != n {
		t.Fatal("missing transition or repeated completion heartbeat")
	}
	if err := state.resetCursors(ctx, cfg.partition()); err != nil {
		t.Fatal(err)
	}
	run("completed", nil)
	if heartbeats.Load() != n+1 {
		t.Fatal("manual sync did not send heartbeat")
	}
}

func TestUnavailableQuotaProviderPreservesFullSyncWork(t *testing.T) {
	t.Setenv("OPENCODE_DB", "")
	ctx := t.Context()
	repo, _ := syncTestRepository(t)
	state, _ := testState(t)
	prefs := &testPreferences{snapshot: preferences.Snapshot{Providers: preferences.DefaultProviderPreferences()}}
	states := missingSyncProviders()
	exporter := NewExporter(repo, prefs, state).WithProviderStates(states)
	at := time.Now().UnixMilli() - 3000
	if err := repo.ReplaceAGYSnapshot(ctx, store.AGYSnapshot{Generation: 1, CollectedAtMS: at}); err != nil {
		t.Fatal(err)
	}
	var first, second atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"code":200,"data":{"multi_provider_account_usage":true,"opencode_summary_v1":true}}`))
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		for _, q := range batch.Quotas {
			if q.Provider != "agy" {
				continue
			}
			switch q.ObservedAtMS {
			case at:
				first.Add(1)
			case at + 1000:
				second.Add(1)
			default:
				t.Errorf("unexpected AGY observation at %d", q.ObservedAtMS)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: at + 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: "synthetic", Enabled: true, AllowHTTP: true, IntervalSeconds: 600}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := state.startFullSync(ctx, cfg.partition()); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: exporter, ctx: ctx, version: "test"}
	scope := reportingv1.Key("agy-account", "opaque-user-digest")
	appendSample := func(ts int64, used int64) {
		t.Helper()
		if err := repo.AppendAGYQuotaObservation(ctx, store.AGYQuotaObservation{AccountScope: scope, LimitID: "agy.gemini", WindowKind: "primary", ObservedAtMS: ts, UsedPercent: used, ResetsAtMS: new(at + 18000000)}, 256); err != nil {
			t.Fatal(err)
		}
	}
	appendSample(at, 30)
	if _, err := runtime.cycle(ctx, cfg); !errors.Is(err, store.ErrReportingSource) {
		t.Fatalf("unavailable: %v", err)
	}
	checkDue := func(done bool) {
		t.Helper()
		partition, err := exporter.FactsPartition(ctx, "agy")
		if err != nil {
			t.Fatal(err)
		}
		for k, id := range map[string]string{"quota:agy": partition, "export-schedule": "agy-account-usage"} {
			c, err := state.cursor(ctx, cfg.partition(), k, id)
			if err != nil || c.After != "" || (c.NextDueAtMS > 0) != done {
				t.Errorf("done=%v, cursor %s: next=%d, advanced=%v, err=%v", done, k, c.NextDueAtMS, c.After != "", err)
			}
		}
	}
	checkDue(false)
	if first.Load() != 0 || second.Load() != 0 {
		t.Error("unexpected quota while unavailable")
	}
	appendSample(at+1000, 35)
	states["agy"] = providercontrol.Snapshot{Intent: preferences.ProviderIntentAuto, Discovery: providercontrol.DiscoveryAvailable, Effective: providercontrol.EffectiveEnabled}
	for range 6 {
		again, err := runtime.cycle(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !again {
			break
		}
	}
	checkDue(true)
	st, err := state.Status(ctx)
	if err != nil || st.FullSyncState != "completed" || st.PendingBatches != 0 || first.Load() != 1 || second.Load() != 1 {
		t.Fatalf("recovery: %s, queued=%d first=%d second=%d err=%v", st.FullSyncState, st.PendingBatches, first.Load(), second.Load(), err)
	}
}

func TestStatusChangeDuringCoveragePreservesConnectionResult(t *testing.T) {
	t.Setenv("OPENCODE_DB", "")
	ctx := t.Context()
	repo, db := syncTestRepository(t)
	if err := repo.ReplaceDSHSnapshot(ctx, store.DSHSnapshot{Generation: 1, CollectedAtMS: 5000}); err != nil {
		t.Fatal(err)
	}
	states := missingSyncProviders()
	states["dsh"] = providercontrol.Snapshot{Intent: preferences.ProviderIntentAuto, Discovery: providercontrol.DiscoveryAvailable, Effective: providercontrol.EffectiveEnabled}
	prefs := &testPreferences{snapshot: preferences.Snapshot{Providers: preferences.DefaultProviderPreferences()}}
	// 第一次轻量状态可用，补查覆盖区间期间用户禁用该来源。
	if err := db.View(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Callback().Row().After("gorm:row").Register("test:disable_during_coverage", func(query *gorm.DB) {
			sql := strings.ToLower(query.Statement.SQL.String())
			if strings.Contains(sql, "min(") && strings.Contains(sql, "dsh_usage_events") {
				prefs.snapshot.Providers.DSH.Intent = preferences.ProviderIntentDisabled
			}
		})
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code  int
		want  error
		state string
	}{{200, nil, "ready"}, {401, ErrReconnect, "reconnect_required"}, {426, ErrProtocol, "protocol_rejected"}} {
		t.Run(tc.state, func(t *testing.T) {
			prefs.snapshot.Providers.DSH.Intent = preferences.ProviderIntentAuto
			state, _ := testState(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodGet {
					w.WriteHeader(tc.code)
					_, _ = w.Write([]byte(`{"code":200,"data":{"opencode_summary_v1":true}}`))
					return
				}
				var batch reportingv1.Batch
				if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 5000}})
			}))
			defer server.Close()
			cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: "synthetic", Enabled: true, AllowHTTP: true, IntervalSeconds: 600}
			if err := state.saveSettings(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			cursor, err := state.cursor(ctx, cfg.partition(), "status", "device")
			if err != nil {
				t.Fatal(err)
			}
			cursor.NextDueAtMS = time.Now().Add(time.Hour).UnixMilli()
			if err := state.saveCursor(ctx, cursor); err != nil {
				t.Fatal(err)
			}
			runtime := &Runtime{state: state, source: NewExporter(repo, prefs, state).WithProviderStates(states), ctx: ctx, version: "test", lastStatusKey: "prior"}
			again, err := runtime.cycle(ctx, cfg)
			got, readErr := state.Status(ctx)
			if readErr != nil || !errors.Is(err, tc.want) || got.State != tc.state || tc.want == nil && (!again || prefs.snapshot.Providers.DSH.Intent != preferences.ProviderIntentDisabled) {
				t.Fatalf("again=%v state=%s err=%v read=%v", again, got.State, err, readErr)
			}
		})
	}
}

func TestReportingHistoryUsesProviderIndex(t *testing.T) {
	state, _ := testState(t)
	err := state.db.View(t.Context(), func(_ context.Context, db *gorm.DB) error {
		var id, parent, unused int
		var plan string
		if err := db.Raw("EXPLAIN QUERY PLAN SELECT 1 FROM reporting_checkpoints WHERE provider=?", "grok").Row().Scan(&id, &parent, &unused, &plan); err != nil {
			return err
		}
		if !strings.Contains(plan, "SEARCH") || !strings.Contains(plan, "idx_reporting_checkpoints_provider") {
			t.Errorf("checkpoint access: %s", plan)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
