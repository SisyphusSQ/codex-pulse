package reporting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

type fakeSource struct {
	reads    atomic.Int32
	mismatch bool
}

func (f *fakeSource) Status(_ context.Context, provider string, _ int64) (reportingv1.DeviceStatus, error) {
	return reportingv1.DeviceStatus{Provider: provider, Status: "ready"}, nil
}
func (f *fakeSource) Partition(context.Context, string) (string, error) {
	return "private-home-key", nil
}
func (f *fakeSource) Page(_ context.Context, provider, after string, _ int64) (ExportPage, error) {
	f.reads.Add(1)
	if provider != "codex" {
		return ExportPage{}, store.ErrReportingSource
	}
	if after != "" {
		return ExportPage{Authority: true}, nil
	}
	snap := testSnapshot()
	if f.mismatch {
		snap.HomeID = "switched-home"
	}
	return ExportPage{Sessions: []reportingv1.SessionSnapshot{snap}, Next: snap.SessionID, Authority: true}, nil
}

func TestCompleteCodexSweepDoesNotDeleteUnlistedSessions(t *testing.T) {
	ctx := t.Context()
	state, _ := testState(t)
	cfg := credentialSettings{ID: 1, Endpoint: "https://center.invalid", ClientID: "collector", IntervalSeconds: 60}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	missing := testSnapshot()
	missing.SessionID = "unlisted"
	missing.Contributions = nil
	if err := state.Enqueue(ctx, cfg.partition(), "previous-sweep", missing); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: &fakeSource{}}
	if again, _, err := runtime.exportSessions(ctx, cfg, "codex", 3000, syncCapabilities{CodexSpawnUsage: true, CodexRoles: true}); err != nil || !again {
		t.Fatalf("failed to export the visible page: again=%v err=%v", again, err)
	}
	if again, _, err := runtime.exportSessions(ctx, cfg, "codex", 3001, syncCapabilities{CodexSpawnUsage: true, CodexRoles: true}); err != nil || again {
		t.Fatalf("failed to complete a sweep: again=%v err=%v", again, err)
	}
	status, err := state.Status(ctx)
	if err != nil || status.PendingBatches != 2 {
		t.Fatalf("sweep enqueued a tombstone: pending=%d err=%v", status.PendingBatches, err)
	}
}
func testPairResponse(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.CollectorPairResponse{ClientID: "00000000-0000-0000-0000-000000000001", Credential: strings.Repeat("c", 43), ProtocolVersion: 1}})
}
func waitStatus(t *testing.T, r *Runtime, want func(Status) bool) Status {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		out, err := r.Status(t.Context())
		if err == nil && want(out) {
			return out
		}
		time.Sleep(10 * time.Millisecond)
	}
	out, _ := r.Status(t.Context())
	t.Fatalf("reporting status: %+v", out)
	return Status{}
}

type paidCreditProbeSource struct{ fakeSource }

func (*paidCreditProbeSource) PaidCreditFacts(context.Context, int64) ([]FactsGroup, error) {
	return nil, nil
}

type legacyCenterSource struct{ paidCreditProbeSource }

func (*legacyCenterSource) Status(_ context.Context, provider string, _ int64) (reportingv1.DeviceStatus, error) {
	if provider == reportingv1.OpenCodeProvider || provider == "codex" {
		return reportingv1.DeviceStatus{Provider: provider, Status: "ready", CollectedAtMS: new(int64(2000))}, nil
	}
	return reportingv1.DeviceStatus{Provider: provider, Status: "disabled"}, nil
}

func (*legacyCenterSource) Partition(_ context.Context, provider string) (string, error) {
	if provider != "codex" {
		return "", store.ErrReportingProviderDisabled
	}
	return "private-home-key", nil
}

func TestLegacyCenterRetainsOpenCodeRetryAndStillUploadsCodex(t *testing.T) {
	ctx := t.Context()
	state, _ := testState(t)
	var sentCodex atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/sync" {
			_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":true}}`)
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			return
		}
		if batchProvider(batch) == reportingv1.OpenCodeProvider {
			t.Error("unsupported OpenCode batch was uploaded")
		}
		if batchProvider(batch) == "codex" {
			sentCodex.Store(true)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "collector", Credential: "synthetic", Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready"}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	openCode := testSnapshot()
	openCode.Provider = reportingv1.OpenCodeProvider
	openCode.SourceKind = reportingv1.OpenCodeSource
	openCode.SessionKind = "session"
	openCode.ProjectID = "unknown"
	openCode.Contributions = nil
	if err := state.Enqueue(ctx, cfg.partition(), "sweep", openCode); err != nil {
		t.Fatal(err)
	}
	item, err := state.next(ctx, cfg.partition())
	if err != nil {
		t.Fatal(err)
	}
	if err := state.deferBatch(ctx, item, ErrBatchRejected); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{ctx: ctx, state: state, source: &legacyCenterSource{}, version: "test"}
	if _, err := runtime.cycle(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	status, err := state.Status(ctx)
	if err != nil || status.State != "opencode_center_unsupported" || status.PendingBatches != 1 || !sentCodex.Load() {
		t.Fatalf("legacy status = %s, pending = %d, Codex sent = %t, err = %v", status.State, status.PendingBatches, sentCodex.Load(), err)
	}
}

func TestPaidCreditCapabilityFailureRetriesWithoutRejectingDeviceStatus(t *testing.T) {
	state, _ := testState(t)
	var unavailable atomic.Bool
	unavailable.Store(true)
	var sessionSent atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/sync" {
			if unavailable.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":true}}`)
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			return
		}
		if err := batch.Validate(); err != nil {
			t.Error("invalid batch", err)
			return
		}
		if len(batch.Sessions) > 0 {
			sessionSent.Store(true)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "collector", Credential: "synthetic", Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready"}
	if err := state.saveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	runtime := Start(state, &paidCreditProbeSource{})
	defer runtime.Close(context.Background())
	failed := waitStatus(t, runtime, func(s Status) bool { return s.State == "offline" || s.State == "protocol_rejected" })
	if failed.State != "offline" || failed.PendingBatches != 0 || !sessionSent.Load() {
		t.Fatalf("capability failure blocked valid session uploads: state=%s pending=%d sent=%v", failed.State, failed.PendingBatches, sessionSent.Load())
	}
	unavailable.Store(false)
	waitStatus(t, runtime, func(s Status) bool { return s.State == "ready" || s.State == "partial" })
}

func TestSyncNowExplicitlyRetriesProtocolRejectionWithoutChangingQueuedBody(t *testing.T) {
	state, _ := testState(t)
	var requests atomic.Int32
	var accept atomic.Bool
	var bodiesMu sync.Mutex
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		bodiesMu.Lock()
		bodies = append(bodies, string(body))
		bodiesMu.Unlock()
		requests.Add(1)
		if !accept.Load() {
			w.WriteHeader(http.StatusUpgradeRequired)
			return
		}
		var batch reportingv1.Batch
		if err := json.Unmarshal(body, &batch); err != nil {
			t.Error(err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "00000000-0000-0000-0000-000000000001", Credential: strings.Repeat("c", 43), Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "protocol_rejected"}
	if err := state.saveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := state.Enqueue(t.Context(), cfg.partition(), "sweep", testSnapshot()); err != nil {
		t.Fatal(err)
	}
	runtime := Start(state, &fakeSource{})
	defer runtime.Close(context.Background())
	for range 2 {
		if _, err := runtime.SyncNow(t.Context()); err != nil {
			t.Fatal("explicit retry stayed blocked", err)
		}
		waitStatus(t, runtime, func(s Status) bool { return s.State == "protocol_rejected" })
	}
	if requests.Load() != 2 {
		t.Fatal("protocol failure retried automatically", requests.Load())
	}
	accept.Store(true)
	if _, err := runtime.SyncNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, runtime, func(s Status) bool { return s.LastSuccessAtMS != nil && s.PendingBatches == 0 })
	bodiesMu.Lock()
	defer bodiesMu.Unlock()
	if len(bodies) < 3 || bodies[0] != bodies[1] || bodies[0] != bodies[2] {
		t.Fatal("explicit recovery rewrote queued data")
	}
	saved, err := state.settings(t.Context())
	if err != nil || saved.ClientID != cfg.ClientID || saved.Credential != cfg.Credential {
		t.Fatal("explicit recovery changed pairing", err)
	}
}
func TestOptionalSyncRetriesSameCommittedBatchAndStopsWithOwner(t *testing.T) {
	state, _ := testState(t)
	source := &fakeSource{}
	var mu sync.Mutex
	var bodies []string
	ids := map[string]bool{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/pair" {
			testPairResponse(w)
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			return
		}
		bytes, _ := json.Marshal(batch)
		mu.Lock()
		bodies = append(bodies, string(bytes))
		ids[batch.ID] = true
		first := len(bodies) == 1
		mu.Unlock()
		if first {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	runtime := Start(state, source)
	defer runtime.Close(context.Background())
	if _, err := runtime.Pair(t.Context(), PairRequest{Endpoint: server.URL, AllowHTTP: true, Code: "AAAA-BBBB-CCCC-DDDD"}); err != nil {
		t.Fatal(err)
	}
	if source.reads.Load() != 0 {
		t.Fatal("disabled reporter read sources")
	}
	if _, err := runtime.Configure(t.Context(), ConfigureRequest{Enabled: true, IntervalSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, runtime, func(s Status) bool { return s.LastSuccessAtMS != nil && s.PendingBatches == 0 })
	mu.Lock()
	if len(ids) != 2 || len(bodies) < 2 || bodies[0] != bodies[1] {
		t.Error("lost receipt duplicated facts or changed retry body")
	}
	mu.Unlock()
	if err := runtime.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-runtime.done:
	default:
		t.Fatal("worker survives owner")
	}
	if _, err := runtime.Configure(t.Context(), ConfigureRequest{Enabled: true, IntervalSeconds: 60}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("closed owner accepted work")
	}
}
func TestDisableCancelsInflightUploadWithoutDroppingQueue(t *testing.T) {
	state, _ := testState(t)
	source := &fakeSource{}
	started := make(chan struct{})
	released := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/pair" {
			testPairResponse(w)
			return
		}
		_, _ = io.Copy(io.Discard, req.Body)
		select {
		case <-started:
		default:
			close(started)
		}
		<-req.Context().Done()
		select {
		case <-released:
		default:
			close(released)
		}
	}))
	defer server.Close()
	runtime := Start(state, source)
	defer runtime.Close(context.Background())
	if _, err := runtime.Pair(t.Context(), PairRequest{Endpoint: server.URL, AllowHTTP: true, Code: "AAAA-BBBB-CCCC-DDDD"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Configure(t.Context(), ConfigureRequest{Enabled: true, IntervalSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("upload did not start")
	}
	out, err := runtime.Configure(t.Context(), ConfigureRequest{Enabled: false, IntervalSeconds: 60})
	if err != nil || out.Enabled || out.PendingBatches != 2 {
		t.Fatalf("disable: %+v %v", out, err)
	}
	select {
	case <-released:
	case <-time.After(5 * time.Second):
		t.Fatal("inflight request continued")
	}
}
func TestRevocationPausesAndHomeMismatchNeverUploads(t *testing.T) {
	for _, mismatch := range []bool{false, true} {
		t.Run(map[bool]string{false: "revoked", true: "Home fence"}[mismatch], func(t *testing.T) {
			state, _ := testState(t)
			source := &fakeSource{mismatch: mismatch}
			var uploads atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/api/v1/pair" {
					testPairResponse(w)
					return
				}
				if mismatch {
					var batch reportingv1.Batch
					if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
						w.WriteHeader(400)
						return
					}
					if len(batch.Sessions) > 0 {
						uploads.Add(1)
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
					return
				}
				uploads.Add(1)
				w.WriteHeader(http.StatusUnauthorized)
			}))
			defer server.Close()
			runtime := Start(state, source)
			defer runtime.Close(context.Background())
			_, err := runtime.Pair(t.Context(), PairRequest{Endpoint: server.URL, AllowHTTP: true, Code: "AAAA-BBBB-CCCC-DDDD"})
			if err != nil {
				t.Fatal(err)
			}
			_, err = runtime.Configure(t.Context(), ConfigureRequest{Enabled: true, IntervalSeconds: 60})
			if err != nil {
				t.Fatal(err)
			}
			want := "reconnect_required"
			if mismatch {
				want = "source_unavailable"
			}
			waitStatus(t, runtime, func(s Status) bool { return s.State == want })
			for range 3 {
				_, _ = runtime.SyncNow(t.Context())
			}
			if mismatch && uploads.Load() != 0 {
				t.Fatal("mixed Home uploaded")
			}
			if !mismatch && uploads.Load() != 1 {
				t.Fatal("unauthorized credential retried")
			}
		})
	}
}

func TestHistoryRangeCannotImplicitlyRemoveCenterHistory(t *testing.T) {
	state, _ := testState(t)
	source := &fakeSource{}
	runtime := Start(state, source)
	defer runtime.Close(context.Background())
	cfg := credentialSettings{ID: 1, Endpoint: "https://center.example", ClientID: "collector", IntervalSeconds: 60, State: "disabled"}
	if err := state.saveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := state.Enqueue(t.Context(), cfg.partition(), "first", testSnapshot()); err != nil {
		t.Fatal(err)
	}
	_, err := runtime.Configure(t.Context(), ConfigureRequest{IntervalSeconds: 60, HistoryStartAtMS: 1000, ClearPending: true})
	if !errors.Is(err, ErrSettings) {
		t.Fatal("history shrink accepted after first export")
	}
	if _, err := state.next(t.Context(), cfg.partition()); err != nil {
		t.Fatal("rejected range change deleted queue")
	}
}

func (f *fakeSource) FactsPartition(context.Context, string) (string, error) {
	return "quota-partition", nil
}
func (f *fakeSource) Facts(context.Context, string, string, int64) (ExportFactsPage, error) {
	return ExportFactsPage{Partition: "quota-partition", Done: true}, nil
}

type quotaSyncSource struct {
	fakeSource
	account atomic.Value
}

func (s *quotaSyncSource) Page(context.Context, string, string, int64) (ExportPage, error) {
	return ExportPage{}, store.ErrReportingSource
}
func (s *quotaSyncSource) FactsPartition(context.Context, string) (string, error) {
	return s.account.Load().(string), nil
}
func (s *quotaSyncSource) Facts(_ context.Context, provider, _ string, _ int64) (ExportFactsPage, error) {
	raw := s.account.Load().(string)
	page := ExportFactsPage{Partition: raw, Done: true}
	if provider != "codex" {
		return page, nil
	}
	q := reportingv1.QuotaObservation{Provider: provider, ID: "quota-" + raw, LocalScope: "scope-" + raw, AccountID: new(raw), LimitID: "codex", WindowKind: "primary", ObservedAtMS: 1000, UsedPercent: new(0.0), WindowMinutes: new(int64(300)), ResetsAtMS: new(int64(18000000)), Source: "app_server", Validity: "accepted", HistoryOrigin: "confirmed"}
	page.Groups = []FactsGroup{{Key: reportingv1.Key(raw), Batch: reportingv1.Batch{Accounts: []reportingv1.Account{{Provider: provider, ID: raw, CollectedAtMS: 1000}}, Bindings: []reportingv1.AccountBinding{{Provider: provider, LocalScope: q.LocalScope, AccountID: raw, ConfirmedAtMS: 1000}}, Quotas: []reportingv1.QuotaObservation{q}}}}
	return page, nil
}
func TestQuotaSyncLostReceiptKeepsAAfterAccountSwitchToB(t *testing.T) {
	state, _ := testState(t)
	source := &quotaSyncSource{}
	source.account.Store("raw-a")
	var mu sync.Mutex
	bodies := map[string][]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/v1/pair" {
			testPairResponse(w)
			return
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
			return
		}
		var batch reportingv1.Batch
		if err := json.Unmarshal(body, &batch); err != nil {
			t.Error(err)
			return
		}
		first := false
		if len(batch.Quotas) > 0 {
			raw := *batch.Quotas[0].AccountID
			mu.Lock()
			bodies[raw] = append(bodies[raw], string(body))
			first = raw == "raw-a" && len(bodies[raw]) == 1
			mu.Unlock()
		}
		if first {
			source.account.Store("raw-b")
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	runtime := Start(state, source)
	defer runtime.Close(context.Background())
	if _, err := runtime.Pair(t.Context(), PairRequest{Endpoint: server.URL, AllowHTTP: true, Code: "AAAA-BBBB-CCCC-DDDD"}); err != nil {
		t.Fatal(err)
	}
	if _, err := runtime.Configure(t.Context(), ConfigureRequest{Enabled: true, IntervalSeconds: 60}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, runtime, func(s Status) bool {
		mu.Lock()
		defer mu.Unlock()
		return len(bodies["raw-a"]) >= 2 && len(bodies["raw-b"]) >= 1 && s.PendingBatches == 0
	})
	mu.Lock()
	defer mu.Unlock()
	if bodies["raw-a"][0] != bodies["raw-a"][1] {
		t.Fatal("old A queue was rewritten after switch")
	}
}

type blockedSessionSource struct{ quotaSyncSource }

func (s *blockedSessionSource) Page(_ context.Context, provider, after string, _ int64) (ExportPage, error) {
	if provider == "codex" {
		return ExportPage{}, store.ErrReportingBudget
	}
	if provider == "cursor" && after == "" {
		snap := testSnapshot()
		snap.Provider = "cursor"
		snap.SessionID = "cursor-session"
		snap.Contributions[0].ID = reportingv1.ContributionID(snap.Provider, snap.SessionID, snap.Contributions[0], 0)
		return ExportPage{Sessions: []reportingv1.SessionSnapshot{snap}, Next: snap.SessionID}, nil
	}
	return ExportPage{}, store.ErrReportingSource
}
func (s *blockedSessionSource) CurrentFacts(ctx context.Context, provider string, start int64) (ExportFactsPage, error) {
	return s.Facts(ctx, provider, "", start)
}
func TestSessionFailureDoesNotBlockCurrentQuotaAndStatus(t *testing.T) {
	state, _ := testState(t)
	source := &blockedSessionSource{}
	source.account.Store("confirmed-current")
	var mu sync.Mutex
	var received []reportingv1.Batch
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		received = append(received, b)
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: b.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	runtime := &Runtime{state: state, source: source, ctx: t.Context(), version: "test"}
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: strings.Repeat("c", 43), AllowHTTP: true, Enabled: true, IntervalSeconds: 60}
	if again, err := runtime.cycle(t.Context(), cfg); !errors.Is(err, store.ErrReportingBudget) || again {
		t.Fatal("source budget failure must retain backoff", again, err)
	}
	mu.Lock()
	defer mu.Unlock()
	quota, status, otherProvider := false, false, false
	for _, b := range received {
		for _, snap := range b.Sessions {
			if snap.Provider == "cursor" {
				otherProvider = true
			}
		}
		if len(b.Quotas) > 0 && b.Quotas[0].AccountID != nil && *b.Quotas[0].AccountID == "confirmed-current" {
			quota = true
		}
		for _, st := range b.Status {
			if st.Provider == "codex" && st.SyncState == "source_budget_exceeded" && st.SyncCheckedAtMS != nil {
				status = true
			}
		}
	}
	if !quota || !status || !otherProvider || len(received[0].Quotas) == 0 {
		t.Fatal("latest quota/status starved behind session", quota, status)
	}
}

type partialTaskSource struct{ fakeSource }

func (s *partialTaskSource) Status(_ context.Context, provider string, _ int64) (reportingv1.DeviceStatus, error) {
	state := "ready"
	if provider != "codex" {
		state = "source_unavailable"
	}
	return reportingv1.DeviceStatus{Provider: provider, Status: state}, nil
}

func TestUnavailableProviderDoesNotDelayAvailableSessionCatchup(t *testing.T) {
	state, _ := testState(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var b reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: b.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: strings.Repeat("c", 43), AllowHTTP: true, Enabled: true, IntervalSeconds: 600}
	if err := state.saveSettings(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := state.startFullSync(t.Context(), cfg.partition()); err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{state: state, source: &partialTaskSource{}, ctx: t.Context(), version: "test"}
	again, err := runtime.cycle(t.Context(), cfg)
	if !again || !errors.Is(err, store.ErrReportingSource) {
		t.Fatal("available page must continue despite unavailable providers", again, err)
	}
	delay, retry := nextCycleDelay(cfg.IntervalSeconds, 5*time.Minute, again, err)
	if delay != time.Second || retry != time.Second {
		t.Fatal("available page inherited five-minute source backoff", delay, retry)
	}
	status, err := state.Status(t.Context())
	if err != nil || status.FullSyncState != "running" || status.PendingBatches != 0 || status.FullSyncExportedSessions != 1 {
		t.Fatal("partial task must retain warning after acknowledging available session", status, err)
	}
	again, err = runtime.cycle(t.Context(), cfg)
	if again || !errors.Is(err, store.ErrReportingSource) {
		t.Fatal("exhausted pages must not keep fast retrying", again, err)
	}
	delay, _ = nextCycleDelay(cfg.IntervalSeconds, 5*time.Minute, again, err)
	if delay != 5*time.Minute {
		t.Fatal("unavailable-only task lost backoff", delay)
	}
}

func TestCatchupKeepsTransportAndProtocolBackoff(t *testing.T) {
	for _, err := range []error{ErrTransport, ErrProtocol, ErrUnavailable, ErrQueueFull, store.ErrReportingBudget, context.DeadlineExceeded} {
		delay, retry := nextCycleDelay(600, 5*time.Minute, true, err)
		if delay != 5*time.Minute || retry != 5*time.Minute {
			t.Fatal("actual failure lost backoff", err, delay, retry)
		}
	}
}

func TestReportingStatusExcludesDisabledProviders(t *testing.T) {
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
	home := storelight.LightHomeIdentity{Path: t.TempDir(), DeviceID: "test-device", Inode: 1}
	light := storelight.NewRepository(db)
	if err := light.ReplaceLightMetadata(ctx, storelight.LightMetadataSnapshot{Home: home, Generation: 1, ReadyAtMS: 1000}); err != nil {
		t.Fatal(err)
	}
	if _, err := light.FinishLightScanPass(ctx, home, 2000); err != nil {
		t.Fatal(err)
	}
	disabled := preferences.ProviderPreference{Intent: preferences.ProviderIntentDisabled}
	prefs := &testPreferences{snapshot: preferences.Snapshot{
		CodexHome: &preferences.CodexHomePreferences{Source: preferences.ConfirmedSource{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode}},
		Providers: preferences.ProviderPreferences{Cursor: disabled, Grok: disabled, AGY: disabled},
	}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"code":200,"data":{"paid_credits":true}}`)
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer server.Close()
	exporter := NewExporter(repository, prefs, state)
	runtime := &Runtime{state: state, source: exporter, ctx: ctx, version: "test"}
	cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: strings.Repeat("c", 43), AllowHTTP: true, Enabled: true, IntervalSeconds: 60}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, overall, dshStatus string
		codex, dsh               preferences.ProviderIntent
	}{
		{"all disabled", "ready", "disabled", preferences.ProviderIntentDisabled, preferences.ProviderIntentDisabled},
		{"healthy Codex only", "ready", "disabled", preferences.ProviderIntentAuto, preferences.ProviderIntentDisabled},
		{"re-enabled DSH without a snapshot", "partial", "source_unavailable", preferences.ProviderIntentAuto, preferences.ProviderIntentEnabled},
		{"disabled DSH again", "ready", "disabled", preferences.ProviderIntentAuto, preferences.ProviderIntentDisabled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefs.snapshot.Providers.Codex.Intent = tc.codex
			prefs.snapshot.Providers.DSH.Intent = tc.dsh
			if _, err := runtime.cycle(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			status, err := runtime.Status(ctx)
			if err != nil || status.State != tc.overall || status.PendingBatches != 0 {
				t.Fatalf("reporting state = %q, pending = %d, err = %v", status.State, status.PendingBatches, err)
			}
			dsh, err := exporter.Status(ctx, "dsh", 0)
			if err != nil || dsh.Status != tc.dshStatus {
				t.Fatalf("DSH state = %q, err = %v", dsh.Status, err)
			}
		})
	}
}

type fullTaskSource struct {
	fakeSource
	unavailable bool
}

func (s *fullTaskSource) Page(ctx context.Context, provider, after string, start int64) (ExportPage, error) {
	if s.unavailable {
		return ExportPage{}, store.ErrReportingSource
	}
	return s.fakeSource.Page(ctx, provider, after, start)
}
func (s *fullTaskSource) Status(_ context.Context, provider string, _ int64) (reportingv1.DeviceStatus, error) {
	state := "ready"
	if provider != "codex" {
		state = "disabled"
	}
	return reportingv1.DeviceStatus{Provider: provider, Status: state}, nil
}
func TestFullTaskWaitsForAvailableSourceAndReportsCompletion(t *testing.T) {
	for _, unavailable := range []bool{true, false} {
		t.Run(fmt.Sprint(unavailable), func(t *testing.T) {
			state, _ := testState(t)
			source := &fullTaskSource{unavailable: unavailable}
			var completed bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				var b reportingv1.Batch
				if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
					w.WriteHeader(400)
					return
				}
				for _, st := range b.Status {
					if st.FullSyncState == "completed" {
						completed = true
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: b.ID, ReceivedAtMS: 3000}})
			}))
			defer server.Close()
			cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "client", Credential: strings.Repeat("c", 43), AllowHTTP: true, Enabled: true, IntervalSeconds: 60}
			if err := state.saveSettings(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
			if err := state.startFullSync(t.Context(), cfg.partition()); err != nil {
				t.Fatal(err)
			}
			runtime := &Runtime{state: state, source: source, ctx: t.Context(), version: "test"}
			for range 4 {
				again, err := runtime.cycle(t.Context(), cfg)
				if unavailable {
					if !errors.Is(err, store.ErrReportingSource) {
						t.Fatal("partial source did not retain task", err)
					}
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if !again {
					break
				}
			}
			status, err := state.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if unavailable && (status.FullSyncState != "running" || completed) {
				t.Fatal("incomplete task marked complete")
			}
			if !unavailable && (status.FullSyncState != "completed" || !completed) {
				t.Fatal("completion not delivered to center")
			}
		})
	}
}

func TestInitialExportWaitsOnlyForIdleAutomaticSync(t *testing.T) {
	for _, tc := range []string{"refreshed", "wake", "pending", "full", "timeout", "close"} {
		t.Run(tc, func(t *testing.T) {
			state, _ := testState(t)
			attempts := make(chan struct{}, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				select {
				case attempts <- struct{}{}:
				default:
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer server.Close()
			cfg := credentialSettings{ID: 1, Endpoint: server.URL, ClientID: "collector", Credential: "synthetic", AllowHTTP: true, Enabled: true, State: "ready", IntervalSeconds: 60}
			if err := state.saveSettings(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
			switch tc {
			case "pending":
				if err := state.Enqueue(t.Context(), cfg.partition(), "startup", testSnapshot()); err != nil {
					t.Fatal(err)
				}
			case "full":
				if err := state.startFullSync(t.Context(), cfg.partition()); err != nil {
					t.Fatal(err)
				}
			}
			ready := make(chan struct{})
			runtime := StartAfterRefresh(state, &fakeSource{}, "test", ready)
			defer runtime.Close(context.Background())
			maxWait := 3 * time.Second
			if tc == "timeout" {
				maxWait = 8 * time.Second
			}
			if tc == "close" {
				ctx, cancel := context.WithTimeout(t.Context(), maxWait)
				defer cancel()
				if err := runtime.Close(ctx); err != nil {
					t.Fatal(err)
				}
				return
			}
			if tc == "refreshed" || tc == "wake" {
				runtime.AGYQuotaUpdated()
				select {
				case <-attempts:
					t.Fatal("automatic export raced initial refresh")
				case <-time.After(100 * time.Millisecond):
				}
				if tc == "refreshed" {
					close(ready)
				} else if _, err := runtime.SyncNow(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-attempts:
			case <-time.After(maxWait):
				t.Fatal("reporting did not resume")
			}
		})
	}
}

func TestCodexRoleOutboxRetriesAfterCapabilityFailure(t *testing.T) {
	ctx := t.Context()
	state, _ := testState(t)
	var phase, received, compatible atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodGet {
			switch phase.Load() {
			case 0:
				w.WriteHeader(503)
			case 1:
				io.WriteString(w, `{"code":200,"data":{}}`)
			default:
				io.WriteString(w, `{"code":200,"data":{"codex_session_roles_v1":true}}`)
			}
			return
		}
		var batch reportingv1.Batch
		if err := json.NewDecoder(req.Body).Decode(&batch); err != nil {
			t.Error(err)
			return
		}
		for _, s := range batch.Sessions {
			if s.SessionRole == "exec" {
				received.Add(1)
			} else {
				compatible.Add(1)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"code": 200, "data": reportingv1.Receipt{Version: 1, BatchID: batch.ID, ReceivedAtMS: 3000}})
	}))
	defer srv.Close()
	cfg := credentialSettings{ID: 1, Endpoint: srv.URL, ClientID: "collector", Credential: "synthetic", Enabled: true, AllowHTTP: true, IntervalSeconds: 60, State: "ready"}
	if err := state.saveSettings(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	snap := testSnapshot()
	snap.SessionID = "pending"
	snap.SessionRole = "exec"
	snap.Contributions = nil
	if err := state.Enqueue(ctx, cfg.partition(), "prior", snap); err != nil {
		t.Fatal(err)
	}
	rt := &Runtime{ctx: ctx, state: state, source: &paidCreditProbeSource{}}
	for i, want := range []error{ErrTransport, nil, nil} {
		phase.Store(int32(i))
		rt.capsCheckedAt = time.Time{}
		_, err := rt.cycle(ctx, cfg)
		st, readErr := state.Status(ctx)
		if compatible.Load() != 1 {
			t.Errorf("phase=%d compatible batches sent=%d", i, compatible.Load())
		}
		if readErr != nil || !errors.Is(err, want) || st.State == "protocol_rejected" || i == 0 && st.State != "offline" || i == 1 && st.State != "partial" || i < 2 && (received.Load() != 0 || st.PendingBatches == 0) || i == 2 && received.Load() != 1 {
			t.Fatalf("phase=%d state=%s sent=%d pending=%d err=%v", i, st.State, received.Load(), st.PendingBatches, err)
		}
	}
}
