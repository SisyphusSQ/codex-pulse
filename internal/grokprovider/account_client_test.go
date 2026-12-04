package grokprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestAccountClientReadsUserSubscriptionProfile(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/user" || request.URL.Query().Get("include") != "subscription" {
			http.NotFound(writer, request)
			return
		}
		if request.Header.Get("Authorization") != "Bearer secret" || request.Header.Get("x-userid") != "user-1" {
			http.Error(writer, "unauthorized", http.StatusUnauthorized)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{
			"email": "person@example.com",
			"principalType": "User",
			"subscriptionTier": "GrokPro"
		}`))
	}))
	t.Cleanup(server.Close)
	client, err := NewAccountClient(AccountClientConfig{
		BaseURL: server.URL, HTTPClient: server.Client(),
		TokenSource: staticTokenSource{token: AccessToken{Token: "secret", UserID: "user-1"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	account, err := client.GetAccount(context.Background())
	if err != nil || account.Email != "person@example.com" || account.PrincipalType != "User" ||
		account.Subscription != "GrokPro" {
		t.Fatalf("account = %#v, %v", account, err)
	}
}

func TestAccountClientSingleflightAndTTLCache(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			select {
			case started <- struct{}{}:
			default:
			}
			<-gate
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"email":"cached@example.com","principalType":"User","subscriptionTier":"SuperGrok"}`))
	}))
	t.Cleanup(server.Close)

	var clockMu sync.Mutex
	clock := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	nowFn := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return clock
	}

	client, err := NewAccountClient(AccountClientConfig{
		BaseURL:     server.URL,
		HTTPClient:  server.Client(),
		TokenSource: staticTokenSource{token: AccessToken{Token: "secret", UserID: "user-1"}},
		CacheTTL:    60 * time.Second,
		Now:         nowFn,
	})
	if err != nil {
		t.Fatal(err)
	}

	// 并发调用合并为单次 HTTP 请求
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			acct, callErr := client.GetAccount(context.Background())
			if callErr != nil || acct.Email != "cached@example.com" {
				errs <- callErr
			}
		}()
	}
	<-started
	time.Sleep(20 * time.Millisecond)
	close(gate)
	wg.Wait()
	close(errs)
	for callErr := range errs {
		t.Fatalf("concurrent GetAccount error = %v", callErr)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("concurrent HTTP hits = %d, want 1", got)
	}

	// 60s 内再次调用命中缓存
	clockMu.Lock()
	clock = clock.Add(30 * time.Second)
	clockMu.Unlock()
	if _, err := client.GetAccount(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("cached HTTP hits = %d, want 1", got)
	}

	// 超过 60s 后刷新
	clockMu.Lock()
	clock = clock.Add(31 * time.Second)
	clockMu.Unlock()
	if _, err := client.GetAccount(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("post-TTL HTTP hits = %d, want 2", got)
	}
}

func TestAuthReaderDeterministicSelectionOnEqualExpiresAt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	payload := `{
		"z_scope": {"email": "z@example.com", "user_id": "u-z", "key": "k-z", "expires_at": "2026-12-10T00:00:00Z"},
		"a_scope": {"email": "a@example.com", "user_id": "u-a", "key": "k-a", "expires_at": "2026-12-10T00:00:00Z"},
		"m_scope": {"email": "m@example.com", "user_id": "u-m", "key": "k-m", "expires_at": "2026-12-10T00:00:00Z"}
	}`
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	reader, err := NewAuthReader(path, func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		snap, err := reader.ReadAccountSnapshot()
		if err != nil {
			t.Fatal(err)
		}
		if snap.Email != "a@example.com" {
			t.Fatalf("selected email = %q, want deterministic a@example.com", snap.Email)
		}
	}
}

func TestGrokCollectorZeroChangeSkipsWrite(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir := filepath.Join(home, "sessions", "project", "session-1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(dir, "summary.json"), map[string]any{
		"info": map[string]string{"id": "session-1"}, "created_at": "2026-10-28T00:00:00Z",
	})
	line := `{"method":"_x.ai/session/update","timestamp":1793116800,"params":{"sessionId":"session-1","update":{"sessionUpdate":"turn_completed","prompt_id":"prompt-A","usage":{"inputTokens":10,"outputTokens":1,"totalTokens":11}}}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "updates.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}

	var writes atomic.Int32
	writer := &countingGrokWriter{writes: &writes}
	clock := time.UnixMilli(2000)
	collector, err := NewCollector(writer, Config{
		SessionsRoot:   filepath.Join(home, "sessions"),
		MinimumRefresh: time.Second,
		Now:            func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	performed, err := collector.RefreshIfDue(context.Background())
	if err != nil || !performed || writes.Load() != 1 {
		t.Fatalf("first RefreshIfDue = (%v, %v), writes=%d, want (true, nil), 1", performed, err, writes.Load())
	}
	clock = clock.Add(2 * time.Second)
	performed, err = collector.RefreshIfDue(context.Background())
	if err != nil || performed || writes.Load() != 1 {
		t.Fatalf("zero-change RefreshIfDue = (%v, %v), writes=%d, want (false, nil), 1", performed, err, writes.Load())
	}
}

type countingGrokWriter struct {
	writes *atomic.Int32
}

func (w *countingGrokWriter) ReplaceGrokSnapshot(context.Context, store.GrokSnapshot) error {
	w.writes.Add(1)
	return nil
}
