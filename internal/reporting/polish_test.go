package reporting

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestHTTP400_409_413IsolateSingleBatchWithoutHaltingOtherProvidersOrNonSessionQueue(t *testing.T) {
	for _, code := range []int{http.StatusBadRequest, http.StatusConflict, http.StatusRequestEntityTooLarge} {
		t.Run(fmt.Sprintf("status_%d", code), func(t *testing.T) {
			state, _ := testState(t)
			ctx := t.Context()

			var mu sync.Mutex
			var acceptedSessions []string
			var acceptedQuotas []string
			rejectPoison := atomic.Bool{}
			rejectPoison.Store(true)

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/api/v1/sync" {
					_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":false,"multi_provider_account_usage":false}}`)
					return
				}
				var batch reportingv1.Batch
				if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if rejectPoison.Load() {
					if len(batch.Quotas) > 0 && batch.Quotas[0].ID == "poison-quota" {
						w.WriteHeader(code)
						return
					}
					if len(batch.Sessions) > 0 && batch.Sessions[0].SessionID == "poison-session" {
						w.WriteHeader(code)
						return
					}
				}
				mu.Lock()
				for _, s := range batch.Sessions {
					acceptedSessions = append(acceptedSessions, s.Provider+":"+s.SessionID)
				}
				for _, q := range batch.Quotas {
					acceptedQuotas = append(acceptedQuotas, q.ID)
				}
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(map[string]any{
					"code": 200,
					"data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000},
				})
			}))
			defer server.Close()

			cfg := credentialSettings{
				ID: 1, Endpoint: server.URL,
				ClientID: "00000000-0000-0000-0000-000000000009", Credential: strings.Repeat("k", 43),
				Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready",
			}
			if err := state.saveSettings(ctx, cfg); err != nil {
				t.Fatal(err)
			}

			// 1. 队头放入一个非 session（SourceKey == ""）毒丸批次 + 一个正常非 session 批次。
			poisonQuota := reportingv1.Batch{
				Quotas: []reportingv1.QuotaObservation{{
					Provider: "codex", ID: "poison-quota", LocalScope: "scope-p", LimitID: "codex",
					WindowKind: "primary", WindowMinutes: new(int64(300)), ResetsAtMS: new(int64(18000000)),
					ObservedAtMS: 1000, UsedPercent: new(10.0), Validity: "accepted", Source: "app_server", HistoryOrigin: "pending_association",
				}},
			}
			healthyQuota := reportingv1.Batch{
				Quotas: []reportingv1.QuotaObservation{{
					Provider: "agy", ID: "healthy-quota", LocalScope: "scope-h", LimitID: "agy.gemini",
					WindowKind: "primary", WindowMinutes: new(int64(300)), ResetsAtMS: new(int64(18000000)),
					ObservedAtMS: 1000, UsedPercent: new(20.0), Validity: "accepted", Source: "agy_ls_rpc", HistoryOrigin: "pending_association",
				}},
			}
			if err := state.EnqueueFacts(ctx, cfg.partition(), poisonQuota); err != nil {
				t.Fatal(err)
			}
			if err := state.EnqueueFacts(ctx, cfg.partition(), healthyQuota); err != nil {
				t.Fatal(err)
			}

			// 2. 放入一个被拒的 codex session 毒丸批次 + 一个健康的 cursor session 批次。
			poisonSess := testSnapshot()
			poisonSess.SessionID = "poison-session"
			healthySess := testSnapshot()
			healthySess.Provider = "cursor"
			healthySess.SourceKind = "cursor_local"
			healthySess.SessionID = "healthy-cursor"
			healthySess.Contributions[0].ID = reportingv1.ContributionID("cursor", "healthy-cursor", healthySess.Contributions[0], 0)
			if err := state.Enqueue(ctx, cfg.partition(), "sweep-1", poisonSess); err != nil {
				t.Fatal(err)
			}
			if err := state.Enqueue(ctx, cfg.partition(), "sweep-1", healthySess); err != nil {
				t.Fatal(err)
			}

			runtime := &Runtime{state: state, source: &fakeSource{}, ctx: ctx, version: "test"}
			_, err := runtime.cycle(ctx, cfg)
			if err == nil {
				t.Fatal("expected deferred error when poison batches were rejected")
			}
			status, err := state.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if status.State == "protocol_rejected" {
				t.Fatalf("HTTP %d erroneously halted whole machine as protocol_rejected", code)
			}
			if status.State != "partial" {
				t.Fatalf("expected state=partial for isolated batch rejection, got %q", status.State)
			}
			mu.Lock()
			gotQuotas := append([]string(nil), acceptedQuotas...)
			gotSessions := append([]string(nil), acceptedSessions...)
			mu.Unlock()
			if !contains(gotQuotas, "healthy-quota") {
				t.Fatalf("non-session poison pill blocked healthy non-session batch: accepted=%v", gotQuotas)
			}
			if !contains(gotSessions, "cursor:healthy-cursor") {
				t.Fatalf("session poison pill blocked other provider session: accepted=%v", gotSessions)
			}

			// 3. 服务端恢复后调用 resetRetries（SyncNow 行为），被隔离的两条毒丸批次应立即可重发成功。
			rejectPoison.Store(false)
			if err := state.resetRetries(ctx, cfg.partition()); err != nil {
				t.Fatal(err)
			}
			if _, err := runtime.cycle(ctx, cfg); err != nil {
				t.Fatalf("recovery cycle failed: %v", err)
			}
			status, err = state.Status(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if status.PendingBatches != 0 {
				t.Fatalf("expected 0 pending batches after recovery, got %d", status.PendingBatches)
			}
		})
	}
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func TestEnqueueFactGroupsBatchPrefetchesAndSplitsConflictingBindings(t *testing.T) {
	state, _ := testState(t)
	ctx := t.Context()
	partition := "part-linear"

	groups := make([]FactsGroup, 0, 120)
	for i := range 120 {
		q := reportingv1.QuotaObservation{
			Provider: "codex", ID: fmt.Sprintf("q-%03d", i), LocalScope: "scope-a",
			AccountID: new("acc-1"), LimitID: "codex", WindowKind: "primary",
			WindowMinutes: new(int64(300)), ResetsAtMS: new(int64(18000000)),
			ObservedAtMS: int64(1000 + i), UsedPercent: new(float64(i % 100)),
			Validity: "accepted", Source: "app_server", HistoryOrigin: "confirmed",
		}
		groups = append(groups, FactsGroup{
			Key: reportingv1.Key("quota", "codex", q.ID),
			Batch: reportingv1.Batch{
				Bindings: []reportingv1.AccountBinding{{Provider: "codex", LocalScope: "scope-a", AccountID: "acc-1", ConfirmedAtMS: 500}},
				Quotas:   []reportingv1.QuotaObservation{q},
			},
		})
	}

	changed, err := state.EnqueueFactGroups(ctx, partition, groups)
	if err != nil || !changed {
		t.Fatalf("first EnqueueFactGroups failed: changed=%v err=%v", changed, err)
	}
	// 相同 120 组再次入队应全部命中批量预读 checkpoints，返回 changed=false。
	changed, err = state.EnqueueFactGroups(ctx, partition, groups)
	if err != nil || changed {
		t.Fatalf("idempotent EnqueueFactGroups should skip unchanged groups: changed=%v err=%v", changed, err)
	}

	// 同 (provider, local_scope) 出现不同 AccountID 的绑定冲突时，线性打包器应自动拆批而非生成非法批次。
	conflictGroups := []FactsGroup{
		{
			Key: reportingv1.Key("bind-conflict", "1"),
			Batch: reportingv1.Batch{
				Bindings: []reportingv1.AccountBinding{{Provider: "codex", LocalScope: "scope-x", AccountID: "acc-1", ConfirmedAtMS: 1000}},
			},
		},
		{
			Key: reportingv1.Key("bind-conflict", "2"),
			Batch: reportingv1.Batch{
				Bindings: []reportingv1.AccountBinding{{Provider: "codex", LocalScope: "scope-x", AccountID: "acc-2", ConfirmedAtMS: 2000}},
			},
		},
	}
	changed, err = state.EnqueueFactGroups(ctx, partition, conflictGroups)
	if err != nil || !changed {
		t.Fatalf("conflicting bindings split failed: changed=%v err=%v", changed, err)
	}
	// 确认所有已入队批次都严格通过 next() 校验。
	count := 0
	for {
		item, err := state.next(ctx, partition)
		if err != nil {
			break
		}
		if err := state.Ack(ctx, item, reportingv1.Receipt{Version: 1, BatchID: item.BatchID, ReceivedAtMS: 5000}); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if count < 3 {
		t.Fatalf("expected >= 3 valid batches (1 packed + 2 split), got %d", count)
	}
}

func TestRuntimeCachesSyncCapabilitiesAcrossConsecutiveCycles(t *testing.T) {
	state, _ := testState(t)
	ctx := t.Context()
	var syncCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/sync" {
			syncCalls.Add(1)
			_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":true,"multi_provider_account_usage":true}}`)
			return
		}
		var batch reportingv1.Batch
		_ = json.NewDecoder(req.Body).Decode(&batch)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()

	cfg := credentialSettings{
		ID: 1, Endpoint: server.URL, ClientID: "client-cap", Credential: strings.Repeat("a", 43),
		Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready",
	}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: &paidCreditProbeSource{}, ctx: ctx, version: "test"}
	for range 3 {
		if _, err := runtime.cycle(ctx, cfg); err != nil {
			t.Fatal(err)
		}
	}
	if got := syncCalls.Load(); got != 1 {
		t.Fatalf("expected /api/v1/sync cached across 3 cycles (1 call), got %d", got)
	}
	// 切换凭据后必须立即失效缓存并重新查询。
	cfg.Credential = strings.Repeat("b", 43)
	if _, err := runtime.cycle(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if got := syncCalls.Load(); got != 2 {
		t.Fatalf("credential change did not invalidate capability cache: calls=%d", got)
	}
}

type countingIdentitySource struct {
	calls      atomic.Int32
	identities []AccountIdentity
}

func (c *countingIdentitySource) ReportingAccountIdentities(context.Context) ([]AccountIdentity, error) {
	c.calls.Add(1)
	return c.identities, nil
}

func TestCycleCapturesIdentitiesOnceAndRememberIdentitiesSkipsUnchangedWrites(t *testing.T) {
	ctx := t.Context()
	state, statePath := testState(t)
	db, err := storesqlite.Open(ctx, storesqlite.Config{Path: filepath.Join(filepath.Dir(statePath), "facts.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close(context.Background()) })
	repository := store.NewRepository(db)
	if err := repository.EnsureApplicationSchema(ctx); err != nil {
		t.Fatal(err)
	}

	idSource := &countingIdentitySource{
		identities: []AccountIdentity{{
			Provider:      "codex",
			LocalScope:    "scope-1",
			AccountID:     "acc-1",
			Email:         new("user@example.com"),
			Plan:          new("pro"),
			ConfirmedAtMS: 1000,
			CollectedAtMS: 2000,
		}},
	}
	disabled := preferences.ProviderPreference{Intent: preferences.ProviderIntentDisabled}
	prefs := &testPreferences{snapshot: preferences.Snapshot{
		Providers: preferences.ProviderPreferences{Cursor: disabled, Grok: disabled, DSH: disabled, AGY: disabled},
	}}
	exporter := NewExporter(repository, prefs, state, idSource)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/sync" {
			_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":true,"multi_provider_account_usage":true}}`)
			return
		}
		var batch reportingv1.Batch
		_ = json.NewDecoder(req.Body).Decode(&batch)
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()

	cfg := credentialSettings{
		ID: 1, Endpoint: server.URL, ClientID: "client-id", Credential: strings.Repeat("d", 43),
		Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready",
	}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: exporter, ctx: ctx, version: "test"}
	_, _ = runtime.cycle(ctx, cfg)
	if got := idSource.calls.Load(); got != 1 {
		t.Fatalf("expected ReportingAccountIdentities called once per cycle, got %d", got)
	}

	// 验证 RememberIdentities 在数据未变化时不发起任何写 SQL。
	var writeSQL atomic.Int32
	err = state.db.View(ctx, func(_ context.Context, g *gorm.DB) error {
		return g.Callback().Create().Before("gorm:create").Register("test-count-id-writes", func(tx *gorm.DB) {
			if tx.Statement.Table == "reporting_account_identities" {
				writeSQL.Add(1)
			}
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := state.RememberIdentities(ctx, idSource.identities); err != nil {
		t.Fatal(err)
	}
	if got := writeSQL.Load(); got != 0 {
		t.Fatalf("RememberIdentities opened write transaction for unchanged identities: writes=%d", got)
	}
}

func TestEnqueueFactGroupsNearSizeLimitKeepsLatestMergedFacts(t *testing.T) {
	state, _ := testState(t)
	// Identical account keys in successive groups make the sum of their encoded
	// sizes exceed the wire limit while the final merged body still fits.
	groups := make([]FactsGroup, 640)
	address := strings.Repeat("a", 220) + "@example.invalid"
	for i := range groups {
		at := int64(i + 1)
		var batch reportingv1.Batch
		for j := range 32 {
			id := fmt.Sprintf("account-%02d-%s", j, strings.Repeat("z", 100))
			batch.Accounts = append(batch.Accounts, reportingv1.Account{Provider: "codex", ID: id, Email: &address, CollectedAtMS: at})
			batch.Bindings = append(batch.Bindings, reportingv1.AccountBinding{Provider: "codex", LocalScope: fmt.Sprintf("scope-%d", j), AccountID: id, ConfirmedAtMS: at})
		}
		groups[i] = FactsGroup{Key: reportingv1.Key("merge", fmt.Sprint(i)), Batch: batch}
	}
	changed, err := state.EnqueueFactGroups(t.Context(), "center", groups)
	if err != nil || !changed {
		t.Fatalf("enqueue = %v, %v", changed, err)
	}
	row, err := state.next(t.Context(), "center")
	if err != nil {
		t.Fatal(err)
	}
	var batch reportingv1.Batch
	if err = json.Unmarshal(row.Body, &batch); err != nil {
		t.Fatal(err)
	}
	if len(batch.Accounts) != 32 || len(batch.Bindings) != 32 {
		t.Fatalf("accounts %d bindings %d", len(batch.Accounts), len(batch.Bindings))
	}
	for i, account := range batch.Accounts {
		if account.CollectedAtMS != int64(len(groups)) || batch.Bindings[i].ConfirmedAtMS != int64(len(groups)) {
			t.Fatal("near-limit merge lost the newest observation")
		}
	}
}
