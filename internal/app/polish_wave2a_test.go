package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/agyprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/apisubscriptions"
	"github.com/SisyphusSQ/codex-pulse/internal/core"
	"github.com/SisyphusSQ/codex-pulse/internal/grokprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/providerrefresh"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestControlRuntimeGrokAccountSnapshotRespectsGrokQuotaEnabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefStore, err := preferences.NewFileStore(filepath.Join(t.TempDir(), "private", "preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	online := preferences.DefaultOnlinePreferences()
	online.GrokQuotaEnabled = false
	snap, err := preferences.NewCurrentSnapshot(nil, online)
	if err != nil {
		t.Fatal(err)
	}
	if err := prefStore.InitializePreferences(ctx, snap); err != nil {
		t.Fatal(err)
	}
	controller, err := providercontrol.NewController(prefStore, isolatedAvailableProbes())
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := startApplicationControlRuntime(ctx, ApplicationControlRuntimeConfig{
		Preferences:  prefStore,
		Controller:   controller,
		EventTimeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close(context.Background()) })

	var profileCalls atomic.Int32
	runtime.grokAccountReader = func() (grokprovider.AccountSnapshot, error) {
		return grokprovider.AccountSnapshot{Email: "local@example.com"}, nil
	}
	runtime.grokProfileReader = func(context.Context) (grokprovider.AccountSnapshot, error) {
		profileCalls.Add(1)
		return grokprovider.AccountSnapshot{Email: "remote@example.com", Subscription: "SuperGrok"}, nil
	}

	got, err := runtime.AccountSnapshot(ctx, core.AccountSnapshotQuery{
		Scope: agentprovider.Scope{Provider: agentprovider.Grok},
	})
	if err != nil {
		t.Fatalf("AccountSnapshot(grok) error = %v", err)
	}
	if profileCalls.Load() != 0 {
		t.Fatalf("grokProfileReader called %d times when GrokQuotaEnabled=false, want 0", profileCalls.Load())
	}
	if got.Account == nil || got.Account.Email == nil || *got.Account.Email != "local@example.com" {
		t.Fatalf("AccountSnapshot(grok) = %#v, want local email only", got)
	}
}

func TestControlRuntimeUsesSharedAGYAccountReaderAndWaitsForRefreshLoopOnClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prefStore, err := preferences.NewFileStore(filepath.Join(t.TempDir(), "private", "preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := preferences.NewCurrentSnapshot(nil, preferences.DefaultOnlinePreferences())
	if err != nil {
		t.Fatal(err)
	}
	if err := prefStore.InitializePreferences(ctx, snap); err != nil {
		t.Fatal(err)
	}
	controller, err := providercontrol.NewController(prefStore, isolatedAvailableProbes())
	if err != nil {
		t.Fatal(err)
	}

	var sharedCalls atomic.Int32
	runtime, err := startApplicationControlRuntime(ctx, ApplicationControlRuntimeConfig{
		Preferences:  prefStore,
		Controller:   controller,
		EventTimeout: time.Second,
		AGYAccountReader: func(context.Context) (agyprovider.AccountSnapshot, error) {
			sharedCalls.Add(1)
			return agyprovider.AccountSnapshot{Email: "agy@example.com", PlanType: "pro"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	acct, err := runtime.AccountSnapshot(ctx, core.AccountSnapshotQuery{
		Scope: agentprovider.Scope{Provider: agentprovider.AGY},
	})
	if err != nil {
		t.Fatalf("AccountSnapshot(agy) error = %v", err)
	}
	if sharedCalls.Load() != 1 || acct.Account == nil || acct.Account.Email == nil || *acct.Account.Email != "agy@example.com" {
		t.Fatalf("AGY shared reader calls=%d, acct=%#v", sharedCalls.Load(), acct)
	}

	// 启动 providerRefreshLoop 并验证 Close 会等待后台循环退出
	loopStarted := make(chan struct{})
	loopReleased := make(chan struct{})
	var startOnce sync.Once
	noopRefresher := func(provider string) providerrefresh.ProviderRefresher {
		return wave2aFuncRefresher(func(_ context.Context, _ string) providerrefresh.ProviderResult {
			return providerrefresh.ProviderResult{Provider: provider}
		})
	}
	orch, err := providerrefresh.New(providerrefresh.Config{
		Controller: controller,
		Cursor:     noopRefresher(agentprovider.Cursor),
		Grok:       noopRefresher(agentprovider.Grok),
		DSH:        noopRefresher(agentprovider.DSH),
		AGY: wave2aFuncRefresher(func(callCtx context.Context, _ string) providerrefresh.ProviderResult {
			startOnce.Do(func() { close(loopStarted) })
			<-callCtx.Done()
			close(loopReleased)
			return providerrefresh.ProviderResult{Provider: agentprovider.AGY}
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	runtime.SetGlobalRefresh(orch)
	select {
	case <-loopStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("provider refresh loop did not start")
	}

	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := runtime.Close(closeCtx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	select {
	case <-loopReleased:
	default:
		t.Fatal("Close() returned before runProviderRefreshLoop exited")
	}
}

func TestAGYQuotaStoreAdapterReadsSingleRowAndBatchObservations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := storesqlite.Open(ctx, storesqlite.Config{Path: filepath.Join(dir, "facts.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	repo := store.NewRepository(db)
	if err := repo.EnsureApplicationSchema(ctx); err != nil {
		t.Fatal(err)
	}
	const scope = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	nowMS := int64(1_700_000_000_000)
	used := int64(25)
	reset := nowMS + 3_600_000
	if err := repo.ReplaceAGYQuotaSnapshots(ctx, scope, []store.AGYQuotaSnapshot{{
		AccountScope: scope, Generation: nowMS, LimitID: "agy.gemini", LimitName: "Gemini",
		WindowKind: "primary", WindowMinutes: 300, UsedPercent: &used, ResetsAtMS: &reset,
		DataAsOfMS: nowMS, UpdatedAtMS: nowMS,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := repo.AppendAGYQuotaObservation(ctx, store.AGYQuotaObservation{
		AccountScope: scope, LimitID: "agy.gemini", WindowKind: "primary",
		ObservedAtMS: nowMS, UsedPercent: used, ResetsAtMS: &reset,
	}, 16); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertAGYSourceStatus(ctx, store.CursorSourceStatus{
		Provider: "agy", SourceKey: agyprovider.SourceLSRPC, SourceType: "ls_rpc",
		State: "available", CoverageState: "exact", CheckpointKind: "snapshot",
		RowCount: 1, LastAttemptAtMS: nowMS, LastSuccessAtMS: &nowMS, UpdatedAtMS: nowMS,
	}); err != nil {
		t.Fatal(err)
	}

	adapter := newAGYQuotaStoreAdapter(repo, db)
	status, found, err := adapter.AGYSourceStatus(ctx, agyprovider.SourceLSRPC)
	if err != nil || !found || status.State != "available" || status.CoverageState != "exact" {
		t.Fatalf("AGYSourceStatus() = (%+v, %v, %v)", status, found, err)
	}
	obs, err := adapter.AGYQuotaObservationsByScope(ctx, scope)
	if err != nil || len(obs) != 1 || obs[0].UsedPercent != 25 {
		t.Fatalf("AGYQuotaObservationsByScope() = (%+v, %v)", obs, err)
	}
}

type fakeSamplingSource struct {
	calls atomic.Int32
	ch    chan struct{}
}

func (f *fakeSamplingSource) Current(context.Context, int64) (apisubscriptions.CurrentSnapshot, error) {
	f.calls.Add(1)
	select {
	case f.ch <- struct{}{}:
	default:
	}
	return apisubscriptions.CurrentSnapshot{}, nil
}

type wave2aFuncRefresher func(context.Context, string) providerrefresh.ProviderResult

func (fn wave2aFuncRefresher) RefreshProvider(ctx context.Context, trigger string) providerrefresh.ProviderResult {
	return fn(ctx, trigger)
}

type wave2aRecordingInvalidationNotifier struct {
	mu      sync.Mutex
	domains []core.InvalidationDomain
}

func (n *wave2aRecordingInvalidationNotifier) Notify(_ context.Context, domain core.InvalidationDomain) error {
	n.mu.Lock()
	n.domains = append(n.domains, domain)
	n.mu.Unlock()
	return nil
}

func TestAPICredentialHotReloadWakesSamplerAndNotifiesInvalidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	credStore, err := apisubscriptions.OpenSQLiteCredentialStore(ctx, apisubscriptions.SQLiteCredentialStoreConfig{
		Store: storesqlite.Config{Path: filepath.Join(dir, "credentials.db")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = credStore.Close(context.Background()) })

	src := &fakeSamplingSource{ch: make(chan struct{}, 8)}
	sampler, err := startAPISubscriptionSamplingRuntime(ctx, apiSubscriptionSamplingRuntimeConfig{
		Source:   src,
		Interval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sampler.Close(context.Background()) })

	// 等待启动时的首轮采样
	select {
	case <-src.ch:
	case <-time.After(time.Second):
		t.Fatal("initial sampling did not fire")
	}

	recorder := &wave2aRecordingInvalidationNotifier{}
	credStore.SetOnChange(func(string) {
		sampler.Trigger()
		notifyQueryInvalidation(recorder, context.Background(), core.InvalidationSettings)
		notifyQueryInvalidation(recorder, context.Background(), core.InvalidationQuota)
	})

	if err := credStore.Save(ctx, apisubscriptions.ServiceDeepSeek, []byte("sk-hot-reload")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-src.ch:
	case <-time.After(time.Second):
		t.Fatal("sampler did not wake immediately after credential Save")
	}
	if src.calls.Load() < 2 {
		t.Fatalf("sampling calls = %d, want >= 2", src.calls.Load())
	}
	recorder.mu.Lock()
	gotDomains := append([]core.InvalidationDomain(nil), recorder.domains...)
	recorder.mu.Unlock()
	if len(gotDomains) != 2 || gotDomains[0] != core.InvalidationSettings || gotDomains[1] != core.InvalidationQuota {
		t.Fatalf("invalidations = %v, want [settings quota]", gotDomains)
	}
}
