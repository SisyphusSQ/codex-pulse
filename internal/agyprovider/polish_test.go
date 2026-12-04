package agyprovider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestLSClientSingleflightAndOfflineNegativeCache(t *testing.T) {
	t.Parallel()

	var discoverCalls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once

	disc := &LSDiscoverer{
		DaemonDirs: []string{t.TempDir()},
		ListProcesses: func(context.Context) ([]osProcess, error) {
			discoverCalls.Add(1)
			once.Do(func() {
				close(started)
				<-release
			})
			return nil, nil
		},
	}

	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	var nowMu sync.Mutex
	client := NewLSClient(disc, newLoopbackHTTPClient(time.Second))
	client.now = func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}

	// 并发调用 ensureEndpoint 必须通过 singleflight 合并为 1 次进程探测
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = client.GetUserStatus(context.Background())
		}()
	}
	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()
	if got := discoverCalls.Load(); got != 1 {
		t.Fatalf("concurrent discover calls = %d, want 1", got)
	}

	// 30s 负缓存 TTL 内再次探测不得拉起进程
	nowMu.Lock()
	now = now.Add(15 * time.Second)
	nowMu.Unlock()
	if _, err := client.GetUserStatus(context.Background()); !errors.Is(err, ErrLSNotFound) {
		t.Fatalf("negative cached error = %v, want ErrLSNotFound", err)
	}
	if got := discoverCalls.Load(); got != 1 {
		t.Fatalf("discover calls within negative TTL = %d, want 1", got)
	}

	// 显式 forceRefresh=true 绕过负缓存
	_, _ = client.FetchAccountAndQuota(context.Background(), true)
	if got := discoverCalls.Load(); got != 2 {
		t.Fatalf("discover calls after forced bypass = %d, want 2", got)
	}

	// 超过 30s 负缓存 TTL 后再次自动探测恢复
	nowMu.Lock()
	now = now.Add(31 * time.Second)
	nowMu.Unlock()
	_, _ = client.GetUserStatus(context.Background())
	if got := discoverCalls.Load(); got != 3 {
		t.Fatalf("discover calls after negative TTL expiry = %d, want 3", got)
	}
}

func TestReadAccountSnapshotClearsOldPlanOnAccountSwitch(t *testing.T) {
	t.Parallel()

	var switched atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !switched.Load() {
			_, _ = w.Write([]byte(`{"userStatus":{"email":"pro@example.com","planStatus":{"planInfo":{"planName":"Google AI Pro"}}}}`))
			return
		}
		// 切号后新账号未返回 planName/tierName
		_, _ = w.Write([]byte(`{"userStatus":{"email":"plain@example.com"}}`))
	}))
	defer srv.Close()

	repo := openPulseRepo(t)
	lsClient := NewLSClient(nil, newLoopbackHTTPClient(time.Second))
	lsClient.endpoint = &LSEndpoint{BaseURL: srv.URL, CSRFToken: "tok"}
	qCollector, err := NewQuotaCollector(lsClient, repo, QuotaCollectorConfig{
		MinimumRefresh: 0,
		Enabled:        func() bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	localCollector, err := NewCollector(repo, Config{BaseRoot: t.TempDir(), MinimumRefresh: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewQueryService(localCollector, repo)
	if err != nil {
		t.Fatal(err)
	}
	service.BindQuota(qCollector, repo)

	first, err := service.ReadAccountSnapshot(context.Background())
	if err != nil || first.Email != "pro@example.com" || first.PlanType != "Google AI Pro" {
		t.Fatalf("first account = %+v, err=%v", first, err)
	}

	switched.Store(true)
	second, err := service.ReadAccountSnapshot(context.Background())
	if err != nil || second.Email != "plain@example.com" || second.PlanType != "" {
		t.Fatalf("second account leaked old plan: %+v, err=%v", second, err)
	}
}

type failingSnapshotReader struct {
	calls atomic.Int32
}

func (r *failingSnapshotReader) AGYSnapshot(context.Context) (store.AGYSnapshot, error) {
	r.calls.Add(1)
	return store.AGYSnapshot{}, errors.New("AGYSnapshot must not be called by QuotaCurrent/QuotaPace")
}

type batchQuotaStoreSpy struct {
	*store.Repository
	statusCalls atomic.Int32
	batchCalls  atomic.Int32
	singleCalls atomic.Int32
}

func (s *batchQuotaStoreSpy) AGYSourceStatus(ctx context.Context, sourceKey string) (store.CursorSourceStatus, bool, error) {
	s.statusCalls.Add(1)
	snap, err := s.Repository.AGYSnapshot(ctx)
	if err != nil {
		return store.CursorSourceStatus{}, false, nil
	}
	for _, src := range snap.Sources {
		if src.SourceKey == sourceKey {
			return src, true, nil
		}
	}
	return store.CursorSourceStatus{}, false, nil
}

func (s *batchQuotaStoreSpy) AGYQuotaObservationsByScope(ctx context.Context, accountScope string) ([]store.AGYQuotaObservation, error) {
	s.batchCalls.Add(1)
	snaps, err := s.Repository.AGYQuotaSnapshots(ctx, accountScope)
	if err != nil {
		return nil, err
	}
	var all []store.AGYQuotaObservation
	for _, snap := range snaps {
		rows, err := s.Repository.AGYQuotaObservations(ctx, accountScope, snap.LimitID, snap.WindowKind)
		if err != nil {
			return nil, err
		}
		all = append(all, rows...)
	}
	return all, nil
}

func (s *batchQuotaStoreSpy) AGYQuotaObservations(ctx context.Context, scope, limitID, kind string) ([]store.AGYQuotaObservation, error) {
	s.singleCalls.Add(1)
	return s.Repository.AGYQuotaObservations(ctx, scope, limitID, kind)
}

func TestQuotaCollectorEmptyWindowsBackoffCancelAndLightweightQuotaQuery(t *testing.T) {
	t.Parallel()

	repo := openPulseRepo(t)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	if err := repo.ReplaceAGYSnapshot(context.Background(), store.AGYSnapshot{
		Generation:    1,
		CollectedAtMS: now.UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	var failMode atomic.Bool
	var emptyMode atomic.Bool
	emptyMode.Store(true)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failMode.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == lsServicePath+lsMethodGetUserStatus {
			_, _ = w.Write([]byte(`{"userStatus":{"email":"empty@example.com","planStatus":{"planInfo":{"planName":"Google AI Pro"}}}}`))
			return
		}
		if emptyMode.Load() {
			_, _ = w.Write([]byte(`{"groups":[]}`))
			return
		}
		reset5h := now.Add(3 * time.Hour).Format(time.RFC3339)
		_, _ = w.Write([]byte(`{"groups":[{"displayName":"Gemini Models","buckets":[{"bucketId":"g5","window":"5h","remainingFraction":0.60,"resetTime":"` + reset5h + `"}]}]}`))
	}))
	defer srv.Close()

	lsClient := NewLSClient(nil, newLoopbackHTTPClient(time.Second))
	lsClient.endpoint = &LSEndpoint{BaseURL: srv.URL, CSRFToken: "tok"}

	clock := now
	qCollector, err := NewQuotaCollector(lsClient, repo, QuotaCollectorConfig{
		MinimumRefresh: 5 * time.Minute,
		RetryBackoff:   30 * time.Second,
		Now:            func() time.Time { return clock },
		Enabled:        func() bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 取消上下文不推进 lastAttempt
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if res := qCollector.RefreshIfDue(cancelledCtx, false); res.Err == nil {
		t.Fatalf("cancelled RefreshIfDue = %+v, want error", res)
	}
	// 立即发起正常请求不得被刚才的取消锁死
	if res := qCollector.RefreshIfDue(context.Background(), false); !res.Attempted || res.Err != nil {
		t.Fatalf("RefreshIfDue after cancelled ctx = %+v, want attempted success", res)
	}

	// 2. 空窗口必须落盘 partial/unknown，而非 available/exact
	snap, err := repo.AGYSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var lsStatus *store.CursorSourceStatus
	for i := range snap.Sources {
		if snap.Sources[i].SourceKey == SourceLSRPC {
			lsStatus = &snap.Sources[i]
		}
	}
	if lsStatus == nil || lsStatus.State != "partial" || lsStatus.CoverageState != "unknown" {
		t.Fatalf("empty-window agy.ls_rpc status = %+v, want partial/unknown", lsStatus)
	}

	// 3. 瞬时失败使用 30s 短退避而不是 5m 锁死
	failMode.Store(true)
	clock = clock.Add(5 * time.Minute)
	if res := qCollector.RefreshIfDue(context.Background(), false); res.Err == nil {
		t.Fatalf("transient failure RefreshIfDue = %+v, want error", res)
	}
	clock = clock.Add(15 * time.Second)
	if res := qCollector.RefreshIfDue(context.Background(), false); res.Attempted {
		t.Fatalf("within 30s retry backoff should skip: %+v", res)
	}
	failMode.Store(false)
	emptyMode.Store(false)
	clock = clock.Add(16 * time.Second) // 共 31s，远小于 5m
	if res := qCollector.RefreshIfDue(context.Background(), false); !res.Attempted || res.Err != nil {
		t.Fatalf("after 30s retry backoff should recover: %+v", res)
	}

	// 4. QuotaCurrent / QuotaPace 绝不调用 AGYSnapshot，并走单行状态 + 批量观测快路径
	spyReader := &failingSnapshotReader{}
	spyStore := &batchQuotaStoreSpy{Repository: repo}
	localCollector, err := NewCollector(repo, Config{BaseRoot: t.TempDir(), MinimumRefresh: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewQueryService(localCollector, spyReader)
	if err != nil {
		t.Fatal(err)
	}
	service.BindQuota(qCollector, spyStore)

	if _, err := service.QuotaCurrent(context.Background(), clock.UnixMilli()); err != nil {
		t.Fatalf("QuotaCurrent() error = %v", err)
	}
	if _, err := service.QuotaPace(context.Background(), clock.UnixMilli()); err != nil {
		t.Fatalf("QuotaPace() error = %v", err)
	}
	if spyReader.calls.Load() != 0 {
		t.Fatalf("AGYSnapshot called %d times during QuotaCurrent/QuotaPace, want 0", spyReader.calls.Load())
	}
	if spyStore.statusCalls.Load() != 2 || spyStore.batchCalls.Load() != 2 || spyStore.singleCalls.Load() != 0 {
		t.Fatalf("quota fast-path calls status=%d batch=%d single=%d, want 2/2/0",
			spyStore.statusCalls.Load(), spyStore.batchCalls.Load(), spyStore.singleCalls.Load())
	}
}

func TestTranscriptOverlongLineDrainsAndContinuesParsing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "transcript.jsonl")
	line1 := `{"step_index":0,"created_at":"2026-12-04T10:00:00Z","finished_generating_at":"2026-12-04T10:00:02Z","model":"gemini-3-pro","input_tokens":100,"cache_read_tokens":20,"output_tokens":50}`
	// 构造超过 maxTranscriptLineBytes (4 MiB) 的超长单行
	overlong := `{"step_index":1,"blob":"` + strings.Repeat("a", maxTranscriptLineBytes+1024) + `"}`
	line3 := `{"step_index":2,"created_at":"2026-12-04T10:01:00Z","finished_generating_at":"2026-12-04T10:01:03Z","model":"gemini-3-pro","input_tokens":200,"cache_read_tokens":40,"output_tokens":80}`
	if err := os.WriteFile(path, []byte(line1+"\n"+overlong+"\n"+line3+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	parsed, ok := parseTranscriptFallback(path, "11111111-1111-1111-1111-111111111111")
	if !ok {
		t.Fatal("parseTranscriptFallback() = false, want true")
	}
	if !parsed.Partial {
		t.Fatal("parsed.Partial = false, want true after skipping overlong line")
	}
	if len(parsed.Steps) != 2 || parsed.Steps[0].StepIndex != 0 || parsed.Steps[1].StepIndex != 2 {
		t.Fatalf("parsed steps = %+v, want step 0 and step 2 (not truncated after overlong line)", parsed.Steps)
	}
}

type countingAGYWriter struct {
	writes atomic.Int32
	last   store.AGYSnapshot
}

func (w *countingAGYWriter) ReplaceAGYSnapshot(_ context.Context, snap store.AGYSnapshot) error {
	w.writes.Add(1)
	w.last = snap
	return nil
}

func TestCollectorZeroChangeSkipsWriteSweepsCachesAndCountsExcludedTurns(t *testing.T) {
	t.Parallel()

	baseRoot := t.TempDir()
	prodDir := filepath.Join(baseRoot, "antigravity")
	cid := "22222222-2222-2222-2222-222222222222"
	logsDir := filepath.Join(prodDir, "brain", cid, ".system_generated", "logs")
	annDir := filepath.Join(prodDir, "annotations")
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(annDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// 第一步 2s (>=0.5s 纳入测速)，第二步 0.1s (<0.5s 必须计入 ExcludedTurns)
	transcript := `{"step_index":0,"created_at":"2026-12-04T10:00:00Z","finished_generating_at":"2026-12-04T10:00:02Z","model":"gemini-3-pro","input_tokens":100,"cache_read_tokens":10,"output_tokens":200}` + "\n" +
		`{"step_index":1,"created_at":"2026-12-04T10:00:10.000Z","finished_generating_at":"2026-12-04T10:00:10.100Z","model":"gemini-3-pro","input_tokens":50,"cache_read_tokens":5,"output_tokens":30}` + "\n"
	tpPath := filepath.Join(logsDir, "transcript.jsonl")
	annPath := filepath.Join(annDir, cid+".pbtxt")
	if err := os.WriteFile(tpPath, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(annPath, []byte(`title: "Test Session"`), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	writer := &countingAGYWriter{}
	collector, err := NewCollector(writer, Config{
		BaseRoot:       baseRoot,
		MinimumRefresh: 15 * time.Second,
		Now:            func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}

	performed1, err := collector.RefreshIfDue(context.Background())
	if err != nil || !performed1 || writer.writes.Load() != 1 {
		t.Fatalf("first RefreshIfDue = %v, %v, writes=%d", performed1, err, writer.writes.Load())
	}
	if len(writer.last.Sessions) != 1 || writer.last.Sessions[0].Throughput == nil {
		t.Fatalf("unexpected sessions: %+v", writer.last.Sessions)
	}
	measures := writer.last.Sessions[0].Throughput.Measures
	if measures.IncludedTurns != 1 || measures.ExcludedTurns != 1 || measures.Status != "partial" {
		t.Fatalf("throughput measures = %+v, want Included=1 Excluded=1 Status=partial", measures)
	}

	// 超过 15s 但无文件变更：必须直接返回 (false, nil)，零写盘
	now = now.Add(20 * time.Second)
	performed2, err := collector.RefreshIfDue(context.Background())
	if err != nil || performed2 || writer.writes.Load() != 1 {
		t.Fatalf("zero-change RefreshIfDue = %v, %v, writes=%d, want false, nil, writes=1",
			performed2, err, writer.writes.Load())
	}

	// 删除文件并推进 20s 后再次刷新：触发重写并 mark-and-sweep 驱逐缓存
	_ = os.Remove(tpPath)
	_ = os.Remove(annPath)
	now = now.Add(20 * time.Second)
	performed3, err := collector.RefreshIfDue(context.Background())
	if err != nil || !performed3 || writer.writes.Load() != 2 {
		t.Fatalf("after deletion RefreshIfDue = %v, %v, writes=%d", performed3, err, writer.writes.Load())
	}
	if len(collector.transcriptCache) != 0 || len(collector.annotationCache) != 0 {
		t.Fatalf("caches not swept: transcript=%d annotation=%d",
			len(collector.transcriptCache), len(collector.annotationCache))
	}
}
