package lightindex

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/codex/appserver"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestRuntimePublishesMetadataBeforeBackgroundTokenScan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "2026", "rollout.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	content := tokenLine("2026-07-19T01:00:00Z", 100, 20, 10, 2) + "\n"
	if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}

	database, deepRepository, repository := openLightRuntimeRepository(t)
	name := "真实标题"
	path := canonicalRollout
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "one", Name: &name, CWD: "/workspace/project", RolloutPath: &path,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	releaseScan := make(chan struct{})
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, ScanBatchBytes: 8 << 10,
		Clock: func() time.Time { return time.UnixMilli(1_000) },
		BeforeTokenScan: func(ctx context.Context) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-releaseScan:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(ctx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	sessions, err := repository.ListLightSessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].ThreadName == nil || *sessions[0].ThreadName != name {
		t.Fatalf("metadata was not ready before Start returned: %#v, %v", sessions, err)
	}
	if _, err := repository.LightSessionTokenUsage(ctx, "one"); !errors.Is(err, storelight.ErrNotFound) {
		t.Fatalf("Token scan crossed blocking hook: %v", err)
	}
	close(releaseScan)
	if err := run.Wait(ctx); err != nil {
		t.Fatalf("Wait() error = %v", err)
	}
	usage, err := repository.LightSessionTokenUsage(ctx, "one")
	if err != nil || usage.InputTokens != 100 || usage.CachedInputTokens != 20 ||
		usage.OutputTokens != 10 || usage.ReasoningTokens != 2 || !usage.Complete {
		t.Fatalf("usage = %#v, %v", usage, err)
	}
	active, err := repository.ActiveLightTokenScan(ctx, "one")
	if err != nil || active.Checkpoint.JSONDecoded != 1 || active.Checkpoint.PhysicalBytesRead <= 0 {
		t.Fatalf("active scan = %#v, %v", active, err)
	}
	physicalBytes := active.Checkpoint.PhysicalBytesRead
	refresh, err := runtime.Start(ctx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatalf("Start(no-change refresh) error = %v", err)
	}
	if err := refresh.Wait(ctx); err != nil {
		t.Fatalf("Wait(no-change refresh) error = %v", err)
	}
	active, err = repository.ActiveLightTokenScan(ctx, "one")
	if err != nil || active.Checkpoint.PhysicalBytesRead != physicalBytes || active.Checkpoint.JSONDecoded != 1 {
		t.Fatalf("no-change refresh read content: %#v, %v", active, err)
	}
	assertLightRuntimeDidNotWriteDeepFacts(t, database)
}

func TestRuntimeRebuildsUnchangedRolloutAfterParserVersionBump(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "parser-bump.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		`{"timestamp":"2026-07-19T01:00:00Z","type":"turn_context","payload":{"model":"gpt-5.4-mini"}}`,
		tokenLine("2026-07-19T01:00:01Z", 100, 20, 10, 2),
	}, "\n") + "\n"
	if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}

	database, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "parser-bump", CWD: "/workspace", RolloutPath: &canonicalRollout,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	runtime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	home := storelight.LightHomeIdentity{Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode}
	first, err := runtime.Start(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	initial, err := repository.ActiveLightTokenScan(ctx, "parser-bump")
	if err != nil {
		t.Fatal(err)
	}

	if err := database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		if err := transaction.WithContext(ctx).Table("light_token_scans").
			Where("session_id = ? AND generation = ?", "parser-bump", initial.Generation).
			Updates(map[string]any{
				"parser_version": "codex-token-count-v1", "current_model_key": nil,
				"current_model_source": "missing",
			}).Error; err != nil {
			return err
		}
		return transaction.WithContext(ctx).Table("light_token_timed").
			Where("session_id = ? AND generation = ?", "parser-bump", initial.Generation).
			Updates(map[string]any{"model_key": nil, "model_source": "missing"}).Error
	}); err != nil {
		t.Fatal(err)
	}

	second, err := runtime.Start(ctx, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	active, err := repository.ActiveLightTokenScan(ctx, "parser-bump")
	if err != nil {
		t.Fatal(err)
	}
	if active.Generation <= initial.Generation || active.ParserVersion != TokenParserVersion ||
		active.Checkpoint.CurrentModelKey == nil || *active.Checkpoint.CurrentModelKey != "gpt-5.4-mini" {
		t.Fatalf("parser bump did not rebuild unchanged rollout: initial=%#v active=%#v", initial, active)
	}
}

func TestRuntimeCancellationLeavesMetadataReady(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	homePath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(homePath, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "one", CWD: "/workspace", CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	blocked := make(chan struct{})
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider,
		BeforeTokenScan: func(ctx context.Context) error {
			close(blocked)
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(ctx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	<-blocked
	run.Cancel()
	if err := run.Wait(ctx); err != context.Canceled {
		t.Fatalf("Wait() error = %v, want context.Canceled", err)
	}
	if sessions, err := repository.ListLightSessions(ctx); err != nil || len(sessions) != 1 {
		t.Fatalf("cancellation removed metadata: %#v, %v", sessions, err)
	}
}

func TestRuntimeHomeSwitchReplacesOnlyConfirmedOldHome(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	oldPath := t.TempDir()
	newPath := t.TempDir()
	for _, path := range []string{oldPath, newPath} {
		if err := os.MkdirAll(filepath.Join(path, "sessions"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	oldMetadata, err := logsource.NewHomeProbe().Probe(ctx, oldPath)
	if err != nil {
		t.Fatal(err)
	}
	newMetadata, err := logsource.NewHomeProbe().Probe(ctx, newPath)
	if err != nil {
		t.Fatal(err)
	}
	oldHome := storelight.LightHomeIdentity{Path: oldMetadata.Path, DeviceID: oldMetadata.DeviceID, Inode: oldMetadata.Inode}
	newHome := storelight.LightHomeIdentity{Path: newMetadata.Path, DeviceID: newMetadata.DeviceID, Inode: newMetadata.Inode}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(_ context.Context, home string) (appserver.ThreadList, error) {
		sessionID := "old"
		if home == newHome.Path {
			sessionID = "new"
		}
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: sessionID, CWD: "/workspace/" + sessionID, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	runtime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	oldRun, err := runtime.Start(ctx, oldHome)
	if err != nil {
		t.Fatal(err)
	}
	if err := oldRun.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	newRun, err := runtime.StartHomeSwitch(ctx, oldHome, newHome)
	if err != nil {
		t.Fatalf("StartHomeSwitch() error = %v", err)
	}
	if err := newRun.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := repository.LightIndexState(ctx)
	if err != nil || state.Home != newHome {
		t.Fatalf("LightIndexState() = %#v, %v", state, err)
	}
	sessions, err := repository.ListLightSessions(ctx)
	if err != nil || len(sessions) != 1 || sessions[0].SessionID != "new" {
		t.Fatalf("ListLightSessions() = %#v, %v", sessions, err)
	}
}

func TestRuntimeDeepIndexesOnlyRequestedSessionWithoutQuotaFacts(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "zstd"}[compressed], func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			homePath := t.TempDir()
			rollout := filepath.Join(homePath, "sessions", "deep.jsonl")
			if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
				t.Fatal(err)
			}
			content := strings.Join([]string{
				`{"timestamp":"2026-07-14T01:00:00Z","type":"session_meta","payload":{"id":"session-deep","timestamp":"2026-07-14T01:00:00Z","cwd":"/tmp/project","originator":"codex_cli_rs","cli_version":"0.142.3","source":"cli","model_provider":"openai"}}`,
				`{"timestamp":"2026-07-14T01:00:01Z","type":"event_msg","payload":{"type":"task_started","turn_id":"turn-deep","started_at":1783990801,"model_context_window":258000}}`,
				`{"timestamp":"2026-07-14T01:00:02Z","type":"turn_context","payload":{"turn_id":"turn-deep","cwd":"/tmp/project","model":"gpt-5","effort":"high"}}`,
				`{"timestamp":"2026-07-14T01:00:03Z","type":"event_msg","payload":{"type":"token_count","info":null,"rate_limits":{"limit_id":"codex","primary":{"used_percent":38,"window_minutes":300,"resets_at":1784008800},"plan_type":"pro"}}}`,
				`{"timestamp":"2026-07-14T01:00:04Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"turn-deep","completed_at":1783990804}}`,
			}, "\n") + "\n"
			data := []byte(content)
			if compressed {
				rollout += ".zst"
				encoder, err := zstd.NewWriter(nil)
				if err != nil {
					t.Fatal(err)
				}
				data = encoder.EncodeAll(data, nil)
				encoder.Close()
			}
			if err := os.WriteFile(rollout, data, 0o600); err != nil {
				t.Fatal(err)
			}
			homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
			if err != nil {
				t.Fatal(err)
			}
			path, err := filepath.EvalSymlinks(rollout)
			if err != nil {
				t.Fatal(err)
			}
			_, deepRepository, repository := openLightRuntimeRepository(t)
			provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
				return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
					SessionID: "session-deep", CWD: "/tmp/project", RolloutPath: &path,
					CreatedAtMS: 100, UpdatedAtMS: 200,
				}}}, nil
			})
			runtime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
			if err != nil {
				t.Fatal(err)
			}
			home := storelight.LightHomeIdentity{Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode}
			run, err := runtime.Start(ctx, home)
			if err != nil {
				t.Fatal(err)
			}
			if err := run.Wait(ctx); err != nil {
				t.Fatal(err)
			}
			result, err := runtime.DeepIndexSession(ctx, "session-deep")
			if err != nil || result.LoadedTurnCount != 1 || result.Reused {
				t.Fatalf("DeepIndexSession() = %#v, %v", result, err)
			}
			detail, err := deepRepository.SessionAnalytics(ctx, store.SessionAnalyticsDetailFilter{SessionID: "session-deep", TurnLimit: 20})
			if err != nil || detail.Mode != store.AnalyticsReadLightIndex || len(detail.Turns) != 1 || detail.Turns[0].TurnID == "" {
				t.Fatalf("SessionAnalytics() = %#v, %v", detail, err)
			}
			sessionID := "session-deep"
			observations, err := deepRepository.ListQuotaObservations(
				ctx,
				store.QuotaObservationFilter{SessionID: &sessionID, Limit: 10},
			)
			if err != nil || len(observations) != 0 {
				t.Fatalf("quota observations = %#v, %v", observations, err)
			}
			reused, err := runtime.DeepIndexSession(ctx, "session-deep")
			if err != nil || !reused.Reused {
				t.Fatalf("DeepIndexSession(reuse) = %#v, %v", reused, err)
			}
			if !compressed {
				encoder, err := zstd.NewWriter(nil)
				if err != nil {
					t.Fatal(err)
				}
				archive := encoder.EncodeAll([]byte(content), nil)
				encoder.Close()
				if err := os.WriteFile(path+".zst", archive, 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				path += ".zst"
				run, err := runtime.Start(ctx, home)
				if err != nil {
					t.Fatal(err)
				}
				if err := run.Wait(ctx); err != nil {
					t.Fatal(err)
				}
				again, err := runtime.DeepIndexSession(ctx, "session-deep")
				if err != nil || again.LoadedTurnCount != 1 {
					t.Fatal("plain to compressed conversion duplicated or lost turns", again, err)
				}
			}
		})
	}
}

func TestRuntimeResumesCommittedOffsetAfterCancellation(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "resume.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	content := ""
	for index := int64(1); index <= 120; index++ {
		content += tokenLine("2026-07-19T01:00:00Z", index*10, index, index*2, index) + "\n"
	}
	if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	path := canonicalRollout
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "resume", CWD: "/workspace", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	commits := 0
	firstRuntime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, ScanBatchBytes: 4_600,
		BatchCommitted: func(storelight.LightTokenScan) {
			commits++
			cancelFirst()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	firstRun, err := firstRuntime.Start(firstCtx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstRun.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(first) error = %v, want canceled", err)
	}
	pending, err := repository.PendingLightTokenScan(context.Background(), "resume")
	if err != nil || commits != 1 || pending.Checkpoint.DurableOffset <= 0 || pending.Checkpoint.DurableOffset >= pending.Identity.SizeBytes {
		t.Fatalf("pending after cancel = %#v commits=%d err=%v", pending, commits, err)
	}
	resumeOffset := pending.Checkpoint.DurableOffset

	secondRuntime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, ScanBatchBytes: 4_600,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondRun, err := secondRuntime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := secondRun.Wait(context.Background()); err != nil {
		t.Fatalf("Wait(resume) error = %v", err)
	}
	active, err := repository.ActiveLightTokenScan(context.Background(), "resume")
	if err != nil || active.Generation != pending.Generation || active.Checkpoint.DurableOffset != active.Identity.SizeBytes ||
		active.Checkpoint.InputTokens != 1_200 || active.Checkpoint.PhysicalBytesRead <= resumeOffset {
		t.Fatalf("active after resume = %#v, %v", active, err)
	}
}

func TestRuntimeResumesInPlaceAppendAfterCancellation(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "append-resume.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rollout, []byte(tokenLine("2026-07-19T01:00:00Z", 100, 0, 0, 0)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	path, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "append-resume", CWD: "/workspace", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	start := func(ctx context.Context, committed func(storelight.LightTokenScan)) *Run {
		t.Helper()
		runtime, err := NewRuntime(RuntimeConfig{
			Repository: repository, DeepRepository: deepRepository, Metadata: provider,
			ScanBatchBytes: 4_600, BatchCommitted: committed,
		})
		if err != nil {
			t.Fatal(err)
		}
		run, err := runtime.Start(ctx, storelight.LightHomeIdentity{
			Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode,
		})
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	if err := start(context.Background(), nil).Wait(context.Background()); err != nil {
		t.Fatalf("Wait(initial) error = %v", err)
	}
	file, err := os.OpenFile(rollout, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	var appended strings.Builder
	for index := int64(1); index <= 120; index++ {
		appended.WriteString(tokenLine("2026-07-19T01:00:00Z", 100+index*10, 0, 0, 0))
		appended.WriteByte('\n')
	}
	if _, err := file.WriteString(appended.String()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	appendCtx, cancelAppend := context.WithCancel(context.Background())
	defer cancelAppend()
	if err := start(appendCtx, func(storelight.LightTokenScan) { cancelAppend() }).Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(partial append) error = %v, want canceled", err)
	}
	pending, err := repository.PendingLightTokenScan(context.Background(), "append-resume")
	if err != nil || pending.Checkpoint.DurableOffset <= 0 || pending.Checkpoint.DurableOffset >= pending.Identity.SizeBytes {
		t.Fatalf("pending append = %#v, %v", pending, err)
	}
	active, err := repository.ActiveLightTokenScan(context.Background(), "append-resume")
	if err != nil || active.Generation != pending.Generation || active.Checkpoint.Complete || active.Identity.FingerprintSHA256 != pending.Identity.FingerprintSHA256 {
		t.Fatalf("active append = %#v, %v", active, err)
	}
	if err := start(context.Background(), nil).Wait(context.Background()); err != nil {
		t.Fatalf("Wait(resumed append) error = %v", err)
	}
	usage, err := repository.LightSessionTokenUsage(context.Background(), "append-resume")
	if err != nil || usage.InputTokens != 1_300 || !usage.Complete {
		t.Fatalf("resumed append usage = %#v, %v", usage, err)
	}
	if err := start(context.Background(), nil).Wait(context.Background()); err != nil {
		t.Fatalf("Wait(repeated refresh) error = %v", err)
	}
	usage, err = repository.LightSessionTokenUsage(context.Background(), "append-resume")
	if err != nil || usage.InputTokens != 1_300 {
		t.Fatalf("repeated refresh usage = %#v, %v", usage, err)
	}
}

func TestRuntimeCoalescesPublishedSessionsIntoOneRefreshNotification(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	sessionsDirectory := filepath.Join(homePath, "sessions")
	if err := os.MkdirAll(sessionsDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	threads := make([]appserver.ThreadMetadata, 0, 2)
	for index, sessionID := range []string{"coalesced-one", "coalesced-two"} {
		rollout := filepath.Join(sessionsDirectory, sessionID+".jsonl")
		if err := os.WriteFile(
			rollout,
			[]byte(tokenLine("2026-07-24T01:00:00Z", int64(10+index), 2, 1, 0)+"\n"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		canonicalRollout, err := filepath.EvalSymlinks(rollout)
		if err != nil {
			t.Fatal(err)
		}
		threads = append(threads, appserver.ThreadMetadata{
			SessionID: sessionID, CWD: "/workspace", RolloutPath: &canonicalRollout,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		})
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	var countsMu sync.Mutex
	batchCommits := 0
	refreshCommits := 0
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository,
		Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
			return appserver.ThreadList{Threads: threads}, nil
		}),
		BatchCommitted: func(storelight.LightTokenScan) {
			countsMu.Lock()
			batchCommits++
			countsMu.Unlock()
		},
		RefreshCommitted: func() {
			countsMu.Lock()
			refreshCommits++
			countsMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	countsMu.Lock()
	defer countsMu.Unlock()
	if batchCommits != 2 || refreshCommits != 1 {
		t.Fatalf("commit notifications = batches:%d refreshes:%d, want 2/1", batchCommits, refreshCommits)
	}
}

func TestRuntimePublishesMetadataOnlyRefreshNotification(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	for _, directory := range []string{"sessions", "archived_sessions"} {
		if err := os.Mkdir(filepath.Join(homePath, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	metadataCommits := 0
	refreshCommits := 0
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository,
		Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
			title := "只有元数据"
			return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
				SessionID: "metadata-only", Name: &title, CWD: "/workspace",
				CreatedAtMS: 100, UpdatedAtMS: 200,
			}}}, nil
		}),
		MetadataCommitted: func() { metadataCommits++ },
		RefreshCommitted:  func() { refreshCommits++ },
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if metadataCommits != 1 || refreshCommits != 1 {
		t.Fatalf(
			"metadata-only notifications = metadata:%d refreshes:%d, want 1/1",
			metadataCommits, refreshCommits,
		)
	}
}

func TestRuntimeMonitorRefreshesTitleAndAppendedTokensFromDurableOffset(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "dynamic.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	initialContent := strings.Repeat("x", 5_000) + "\n" +
		tokenLine("2026-07-19T01:00:00Z", 100, 20, 10, 2) + "\n"
	if err := os.WriteFile(rollout, []byte(initialContent), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}

	_, deepRepository, repository := openLightRuntimeRepository(t)
	var metadataMu sync.Mutex
	title := "初始标题"
	updatedAtMS := int64(200)
	rolloutPath := canonicalRollout
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		metadataMu.Lock()
		defer metadataMu.Unlock()
		currentTitle := title
		path := rolloutPath
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "dynamic", Name: &currentTitle, CWD: "/workspace", RolloutPath: &path,
			CreatedAtMS: 100, UpdatedAtMS: updatedAtMS,
		}}}, nil
	})
	metadataCommits := make(chan struct{}, 4)
	batchCommits := make(chan storelight.LightTokenScan, 4)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, RefreshInterval: time.Hour,
		MetadataCommitted: func() { metadataCommits <- struct{}{} },
		BatchCommitted:    func(scan storelight.LightTokenScan) { batchCommits <- scan },
	})
	if err != nil {
		t.Fatal(err)
	}
	runContext, cancelRun := context.WithCancel(context.Background())
	run, err := runtime.Start(runContext, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	waitLightRuntimeSignal(t, metadataCommits, "initial metadata commit")
	initialScan := waitLightRuntimeSignal(t, batchCommits, "initial token scan")
	initialState, err := repository.LightIndexState(context.Background())
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}

	metadataMu.Lock()
	title = "动态标题"
	updatedAtMS = 300
	metadataMu.Unlock()
	appendLine := tokenLine("2026-07-19T01:01:00Z", 130, 30, 15, 4) + "\n"
	file, err := os.OpenFile(rollout, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	if _, err := file.WriteString(appendLine); err != nil {
		_ = file.Close()
		cancelRun()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		cancelRun()
		t.Fatal(err)
	}
	if !run.Trigger() {
		cancelRun()
		t.Fatal("monitored run rejected refresh trigger")
	}
	waitLightRuntimeSignal(t, metadataCommits, "updated metadata commit")
	updatedScan := waitLightRuntimeSignal(t, batchCommits, "appended token scan")

	sessions, err := repository.ListLightSessions(context.Background())
	if err != nil || len(sessions) != 1 || sessions[0].ThreadName == nil || *sessions[0].ThreadName != "动态标题" {
		cancelRun()
		t.Fatalf("refreshed sessions = %#v, %v", sessions, err)
	}
	updatedState, err := repository.LightIndexState(context.Background())
	if err != nil || updatedState.MetadataGeneration != initialState.MetadataGeneration+1 {
		cancelRun()
		t.Fatalf("metadata state = %#v, %v", updatedState, err)
	}
	fileInfo, err := os.Stat(rollout)
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	physicalDelta := updatedScan.Checkpoint.PhysicalBytesRead - initialScan.Checkpoint.PhysicalBytesRead
	if updatedScan.Generation != initialScan.Generation ||
		updatedScan.Checkpoint.DurableOffset != fileInfo.Size() ||
		updatedScan.Checkpoint.InputTokens != 130 || updatedScan.Checkpoint.JSONDecoded != 2 ||
		physicalDelta <= int64(len(appendLine)) || physicalDelta >= int64(len(initialContent)) {
		cancelRun()
		t.Fatalf(
			"append refresh initial=%#v updated=%#v physical_delta=%d file_size=%d",
			initialScan, updatedScan, physicalDelta, fileInfo.Size(),
		)
	}
	archivedRollout := filepath.Join(homePath, "archived_sessions", "dynamic.jsonl")
	if err := os.MkdirAll(filepath.Dir(archivedRollout), 0o700); err != nil {
		cancelRun()
		t.Fatal(err)
	}
	if err := os.Rename(rollout, archivedRollout); err != nil {
		cancelRun()
		t.Fatal(err)
	}
	canonicalArchived, err := filepath.EvalSymlinks(archivedRollout)
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	metadataMu.Lock()
	rolloutPath = canonicalArchived
	updatedAtMS = 400
	metadataMu.Unlock()
	if !run.Trigger() {
		cancelRun()
		t.Fatal("monitored run rejected archived-path refresh trigger")
	}
	waitLightRuntimeSignal(t, metadataCommits, "archived metadata commit")
	archivedScan := waitLightRuntimeSignal(t, batchCommits, "archived rollout rebuild")
	if archivedScan.Generation != updatedScan.Generation+1 || archivedScan.Identity.Path != canonicalArchived ||
		archivedScan.Checkpoint.InputTokens != 130 || archivedScan.Checkpoint.DurableOffset != fileInfo.Size() {
		cancelRun()
		t.Fatalf("archived rollout scan = %#v, previous=%#v", archivedScan, updatedScan)
	}

	cancelRun()
	if err := run.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(cancel monitor) error = %v, want context.Canceled", err)
	}
}

func TestRuntimeMonitorAppendsShortRolloutUsingPreviousPrefixProof(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "short.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	initialContent := tokenLine("2026-07-19T01:00:00Z", 10, 2, 1, 0) + "\n"
	if err := os.WriteFile(rollout, []byte(initialContent), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		path := canonicalRollout
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "short", CWD: "/workspace", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	commits := make(chan storelight.LightTokenScan, 3)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, RefreshInterval: time.Hour,
		BatchCommitted: func(scan storelight.LightTokenScan) { commits <- scan },
	})
	if err != nil {
		t.Fatal(err)
	}
	runContext, cancelRun := context.WithCancel(context.Background())
	run, err := runtime.Start(runContext, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	initialScan := waitLightRuntimeSignal(t, commits, "initial short rollout scan")
	appendLine := tokenLine("2026-07-19T01:01:00Z", 20, 4, 2, 1) + "\n"
	file, err := os.OpenFile(rollout, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	if _, err := file.WriteString(appendLine); err != nil {
		_ = file.Close()
		cancelRun()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		cancelRun()
		t.Fatal(err)
	}
	if !run.Trigger() {
		cancelRun()
		t.Fatal("short rollout monitor rejected refresh trigger")
	}
	updatedScan := waitLightRuntimeSignal(t, commits, "short rollout append")
	if updatedScan.Generation != initialScan.Generation || updatedScan.Checkpoint.JSONDecoded != 2 ||
		updatedScan.Checkpoint.InputTokens != 20 || updatedScan.Checkpoint.DurableOffset != int64(len(initialContent)+len(appendLine)) ||
		updatedScan.Identity.PrefixBytes != int64(len(initialContent)+len(appendLine)) {
		cancelRun()
		t.Fatalf("short rollout initial=%#v updated=%#v", initialScan, updatedScan)
	}
	cancelRun()
	if err := run.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(cancel short monitor) error = %v, want context.Canceled", err)
	}
}

func TestRuntimeMonitorPeriodicRefreshRecoversAfterMetadataFailure(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	for _, directory := range []string{"sessions", "archived_sessions"} {
		if err := os.Mkdir(filepath.Join(homePath, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	transient := errors.New("transient metadata failure")
	var metadataMu sync.Mutex
	title := "初始标题"
	calls := 0
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		metadataMu.Lock()
		defer metadataMu.Unlock()
		calls++
		if calls == 2 {
			return appserver.ThreadList{}, transient
		}
		currentTitle := title
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "periodic", Name: &currentTitle, CWD: "/workspace",
			CreatedAtMS: 100, UpdatedAtMS: int64(calls) * 100,
		}}}, nil
	})
	metadataCommits := make(chan struct{}, 4)
	refreshFailures := make(chan error, 4)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, RefreshInterval: 10 * time.Millisecond,
		MetadataCommitted: func() {
			select {
			case metadataCommits <- struct{}{}:
			default:
			}
		},
		RefreshFailed: func(err error) {
			select {
			case refreshFailures <- err:
			default:
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runContext, cancelRun := context.WithCancel(context.Background())
	run, err := runtime.Start(runContext, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		cancelRun()
		t.Fatal(err)
	}
	waitLightRuntimeSignal(t, metadataCommits, "initial periodic metadata")
	metadataMu.Lock()
	title = "周期标题"
	metadataMu.Unlock()
	if failure := waitLightRuntimeSignal(t, refreshFailures, "transient refresh failure"); !errors.Is(failure, transient) {
		cancelRun()
		t.Fatalf("refresh failure = %v, want transient error", failure)
	}
	waitLightRuntimeSignal(t, metadataCommits, "recovered periodic metadata")
	sessions, err := repository.ListLightSessions(context.Background())
	if err != nil || len(sessions) != 1 || sessions[0].ThreadName == nil || *sessions[0].ThreadName != "周期标题" {
		cancelRun()
		t.Fatalf("periodic sessions = %#v, %v", sessions, err)
	}
	cancelRun()
	if err := run.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(cancel periodic monitor) error = %v, want context.Canceled", err)
	}
}

// 测试首次 App Server 元数据不可用时轻量索引仍启动，并可在后续触发中恢复。（风险复现用例）
func TestRuntimeStartRecoversAfterInitialMetadataFailure(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	for _, directory := range []string{"sessions", "archived_sessions"} {
		if err := os.Mkdir(filepath.Join(homePath, directory), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	unavailable := errors.New("Codex App Server unavailable")
	var metadataMu sync.Mutex
	calls := 0
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		metadataMu.Lock()
		defer metadataMu.Unlock()
		calls++
		if calls == 1 {
			return appserver.ThreadList{}, unavailable
		}
		title := "恢复后的标题"
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "recovered", Name: &title, CWD: "/workspace",
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	metadataCommits := make(chan struct{}, 1)
	refreshFailures := make(chan error, 1)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository:     repository,
		DeepRepository: deepRepository, Metadata: provider, RefreshInterval: time.Hour,
		MetadataCommitted: func() {
			select {
			case metadataCommits <- struct{}{}:
			default:
			}
		},
		RefreshFailed: func(err error) {
			select {
			case refreshFailures <- err:
			default:
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runContext, cancelRun := context.WithCancel(context.Background())
	run, err := runtime.Start(runContext, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		cancelRun()
		t.Fatalf("Start() error = %v", err)
	}
	if failure := waitLightRuntimeSignal(t, refreshFailures, "initial metadata failure"); !errors.Is(failure, unavailable) {
		cancelRun()
		t.Fatalf("refresh failure = %v, want %v", failure, unavailable)
	}
	if !run.Trigger() {
		cancelRun()
		t.Fatal("runtime rejected recovery trigger")
	}
	waitLightRuntimeSignal(t, metadataCommits, "recovered metadata")
	sessions, err := repository.ListLightSessions(context.Background())
	if err != nil || len(sessions) != 1 || sessions[0].ThreadName == nil ||
		*sessions[0].ThreadName != "恢复后的标题" {
		cancelRun()
		t.Fatalf("recovered sessions = %#v, %v", sessions, err)
	}
	cancelRun()
	if err := run.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(cancel recovered monitor) error = %v, want context.Canceled", err)
	}
}

func TestIndexNoticeGateKeepsBackgroundFreshAndFlushesFinalChange(t *testing.T) {
	var gate indexNoticeGate
	now := time.Unix(1_700_000_000, 0)
	notifications := 0
	notify := func() { notifications++ }
	gate.publish(now, true, false, false, false, notify)
	gate.publish(now.Add(5*time.Second), true, false, false, false, notify)
	if notifications != 1 {
		t.Fatalf("background slices emitted %d notifications before interval, want 1", notifications)
	}
	gate.publish(now.Add(30*time.Second), false, false, false, false, notify)
	if notifications != 2 {
		t.Fatalf("pending background change emitted %d notifications after interval, want 2", notifications)
	}
	gate.publish(now.Add(32*time.Second), true, false, false, false, notify)
	gate.publish(now.Add(33*time.Second), false, false, false, true, notify)
	if notifications != 3 {
		t.Fatalf("completed scan emitted %d notifications, want 3", notifications)
	}
	gate.publish(now.Add(34*time.Second), false, true, false, false, notify)
	gate.publish(now.Add(35*time.Second), true, false, true, false, notify)
	if notifications != 5 {
		t.Fatalf("metadata and interactive changes emitted %d notifications, want 5", notifications)
	}
}

func TestRuntimeContinuesPendingScanWhenFileGrows(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "pending-grow.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	content := ""
	for index := int64(1); index <= 80; index++ {
		content += tokenLine("2026-07-19T01:00:00Z", index*10, index, index*2, index) + "\n"
	}
	if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	path := canonicalRollout
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "pending-grow", CWD: "/workspace", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	firstCtx, cancelFirst := context.WithCancel(context.Background())
	firstRuntime, err := NewRuntime(RuntimeConfig{
		Repository: repository, DeepRepository: deepRepository, Metadata: provider, ScanBatchBytes: 4_600,
		BatchCommitted: func(storelight.LightTokenScan) { cancelFirst() },
	})
	if err != nil {
		t.Fatal(err)
	}
	firstRun, err := firstRuntime.Start(firstCtx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := firstRun.Wait(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("Wait(first) error = %v, want canceled", err)
	}
	pending, err := repository.PendingLightTokenScan(context.Background(), "pending-grow")
	if err != nil || pending.Checkpoint.DurableOffset <= 0 {
		t.Fatalf("pending after cancel = %#v, %v", pending, err)
	}
	appendLine := tokenLine("2026-07-20T01:00:00Z", 900, 90, 180, 90) + "\n"
	file, err := os.OpenFile(rollout, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(appendLine); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	secondRuntime, err := NewRuntime(RuntimeConfig{
		Repository: repository, DeepRepository: deepRepository, Metadata: provider, ScanBatchBytes: 8 << 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	secondRun, err := secondRuntime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := secondRun.Wait(context.Background()); err != nil {
		t.Fatalf("Wait(pending growth) error = %v", err)
	}
	active, err := repository.ActiveLightTokenScan(context.Background(), "pending-grow")
	if err != nil || active.Generation != pending.Generation || active.Checkpoint.InputTokens != 900 ||
		active.Checkpoint.CounterEpoch != 0 {
		t.Fatalf("active after pending growth = %#v, %v", active, err)
	}
	daily, err := repository.LightSessionTokenDaily(context.Background(), "pending-grow")
	if err != nil || len(daily) != 2 {
		t.Fatalf("daily after cross-day append = %#v, %v", daily, err)
	}
}

func TestRuntimeDoesNotStarveOlderSessionDuringChangingMetadata(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	bigPath := filepath.Join(homePath, "sessions", "newer.jsonl")
	olderPath := filepath.Join(homePath, "sessions", "older.jsonl")
	if err := os.MkdirAll(filepath.Dir(bigPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bigPath, []byte(strings.Repeat("noncandidate\n", 100_000)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(olderPath, []byte(tokenLine("2026-07-19T01:00:00Z", 100, 20, 10, 2)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bigPath, err := filepath.EvalSymlinks(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	olderPath, err = filepath.EvalSymlinks(olderPath)
	if err != nil {
		t.Fatal(err)
	}
	home, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	var revision int64
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		revision++
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{
			{SessionID: "newer", CWD: "/workspace", RolloutPath: &bigPath, CreatedAtMS: 100, UpdatedAtMS: 10_000 + revision},
			{SessionID: "older", CWD: "/workspace", RolloutPath: &olderPath, CreatedAtMS: 100, UpdatedAtMS: 200},
		}}, nil
	})
	olderCommitted := make(chan struct{}, 1)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository: repository, DeepRepository: deepRepository, Metadata: provider,
		RefreshInterval: time.Second, ScanBatchBytes: 8 << 10, ScanSliceBytes: 8 << 10,
		BatchCommitted: func(scan storelight.LightTokenScan) {
			if scan.SessionID == "older" && scan.State == "active" {
				select {
				case olderCommitted <- struct{}{}:
				default:
				}
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { run.Cancel(); _ = run.Wait(context.Background()) }()
	select {
	case <-olderCommitted:
	case <-time.After(3 * time.Second):
		sessions, readErr := repository.ListLightSessionScans(context.Background())
		for _, session := range sessions {
			t.Logf("session=%s state=%s active=%v pending=%v", session.Session.SessionID, session.Session.ScanState, session.Active != nil, session.Pending != nil)
		}
		t.Fatalf("older session was starved by a large newer rollout and changing metadata: %v", readErr)
	}
	usage, err := repository.LightSessionTokenUsage(context.Background(), "older")
	if err != nil || usage.InputTokens != 100 || !usage.Complete {
		t.Fatalf("older session usage = %#v, %v", usage, err)
	}
}

func TestRuntimeBudgetedScanYieldsForMetadataAndResumesCheckpoint(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "budgeted.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	var content strings.Builder
	for index := int64(1); index <= 80; index++ {
		content.WriteString(tokenLine("2026-07-19T01:00:00Z", index*10, index, index*2, index))
		content.WriteByte('\n')
	}
	if err := os.WriteFile(rollout, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	title := "原始标题"
	var titleMu sync.Mutex
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		titleMu.Lock()
		currentTitle := title
		titleMu.Unlock()
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "budgeted", Name: &currentTitle, CWD: "/workspace", RolloutPath: &canonicalRollout,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	batches := make(chan storelight.LightTokenScan, 128)
	metadataCommits := make(chan struct{}, 4)
	runtime, err := NewRuntime(RuntimeConfig{
		Repository: repository, DeepRepository: deepRepository, Metadata: provider,
		ScanBatchBytes: 4_600, ScanSliceBytes: 4_600, RefreshInterval: time.Hour,
		BatchCommitted: func(scan storelight.LightTokenScan) {
			select {
			case batches <- scan:
			default:
			}
		},
		MetadataCommitted: func() { metadataCommits <- struct{}{} },
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(ctx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = run.Wait(context.Background())
	}()
	waitLightRuntimeSignal(t, metadataCommits, "initial metadata")
	first := waitLightRuntimeSignal(t, batches, "first token slice")
	if first.Checkpoint.DurableOffset <= 0 || first.Checkpoint.DurableOffset >= first.Identity.SizeBytes || first.Checkpoint.Complete {
		t.Fatalf("first slice was not bounded: %#v", first)
	}
	titleMu.Lock()
	title = "更新标题"
	titleMu.Unlock()
	if !run.Trigger() {
		t.Fatal("run rejected metadata trigger")
	}
	waitLightRuntimeSignal(t, metadataCommits, "metadata during catch-up")
	deadline := time.After(8 * time.Second)
	for {
		active, activeErr := repository.ActiveLightTokenScan(context.Background(), "budgeted")
		if activeErr == nil {
			if active.Generation != first.Generation || active.Checkpoint.InputTokens != 800 ||
				active.Checkpoint.DurableOffset != active.Identity.SizeBytes {
				t.Fatalf("resumed scan = %#v", active)
			}
			break
		}
		if !errors.Is(activeErr, storelight.ErrNotFound) {
			t.Fatal(activeErr)
		}
		select {
		case <-deadline:
			t.Fatal("budgeted scan did not finish")
		case <-time.After(25 * time.Millisecond):
		}
	}
	sessions, err := repository.ListLightSessions(context.Background())
	if err != nil || len(sessions) != 1 || sessions[0].ThreadName == nil || *sessions[0].ThreadName != "更新标题" {
		t.Fatalf("metadata = %#v, %v", sessions, err)
	}
}

func TestRuntimeBudgetedScanCompletesLineLargerThanSlice(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "long-line.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSuffix(tokenLine("2026-07-19T01:00:00Z", 10, 1, 2, 1), "}") +
		`,"padding":"` + strings.Repeat("x", 8_000) + `"}` + "\n"
	if err := os.WriteFile(rollout, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(ctx, homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, _, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "long-line", CWD: "/workspace", RolloutPath: &canonicalRollout,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	runtime, err := NewRuntime(RuntimeConfig{
		Repository: repository, Metadata: provider, ScanSliceBytes: 4_600, RefreshInterval: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(ctx, storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = run.Wait(context.Background())
	}()
	deadline := time.After(5 * time.Second)
	for {
		active, activeErr := repository.ActiveLightTokenScan(context.Background(), "long-line")
		if activeErr == nil {
			if !active.Checkpoint.Complete || active.Checkpoint.InputTokens != 10 ||
				active.Checkpoint.DurableOffset != active.Identity.SizeBytes {
				t.Fatalf("large-line scan = %#v", active)
			}
			return
		}
		if !errors.Is(activeErr, storelight.ErrNotFound) {
			t.Fatal(activeErr)
		}
		select {
		case <-deadline:
			t.Fatal("large JSONL line did not finish within the scanner limit")
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func TestRuntimeResumesIncompleteJSONLTail(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "partial-tail.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	complete := tokenLine("2026-07-19T01:00:00Z", 40, 4, 8, 2) + "\n"
	partial := tokenLine("2026-07-19T01:00:01Z", 70, 7, 14, 3)
	if err := os.WriteFile(rollout, []byte(complete+partial), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	_, deepRepository, repository := openLightRuntimeRepository(t)
	path := canonicalRollout
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "partial-tail", CWD: "/workspace", RolloutPath: &path, CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	home := storelight.LightHomeIdentity{Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode}
	firstRuntime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	firstRun, err := firstRuntime.Start(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstRun.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	pending, err := repository.PendingLightTokenScan(context.Background(), "partial-tail")
	if err != nil || pending.Checkpoint.Complete || pending.Checkpoint.InputTokens != 40 {
		t.Fatalf("incomplete tail pending = %#v, %v", pending, err)
	}
	file, err := os.OpenFile(rollout, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("\n"); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	secondRuntime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	secondRun, err := secondRuntime.Start(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if err := secondRun.Wait(context.Background()); err != nil {
		t.Fatalf("Wait(completed tail) error = %v", err)
	}
	active, err := repository.ActiveLightTokenScan(context.Background(), "partial-tail")
	if err != nil || !active.Checkpoint.Complete || active.Checkpoint.InputTokens != 70 ||
		active.Generation != pending.Generation {
		t.Fatalf("active after tail completion = %#v, %v", active, err)
	}
}

func TestRuntimeParserV4RebuildKeepsOldActiveReadable(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	rollout := filepath.Join(homePath, "sessions", "parser-readable.jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
		t.Fatal(err)
	}
	content := tokenLine("2026-07-19T01:00:00Z", 100, 20, 10, 2) + "\n"
	if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalRollout, err := filepath.EvalSymlinks(rollout)
	if err != nil {
		t.Fatal(err)
	}
	database, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{{
			SessionID: "parser-readable", CWD: "/workspace", RolloutPath: &canonicalRollout,
			CreatedAtMS: 100, UpdatedAtMS: 200,
		}}}, nil
	})
	home := storelight.LightHomeIdentity{Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode}
	firstRuntime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	firstRun, err := firstRuntime.Start(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	if err := firstRun.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	initial, err := repository.ActiveLightTokenScan(context.Background(), "parser-readable")
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		return transaction.WithContext(ctx).Table("light_token_scans").
			Where("session_id = ? AND generation = ?", "parser-readable", initial.Generation).
			Update("parser_version", "codex-token-model-invocation-v3").Error
	}); err != nil {
		t.Fatal(err)
	}
	blocked := make(chan struct{})
	release := make(chan struct{})
	secondRuntime, err := NewRuntime(RuntimeConfig{
		Repository: repository, DeepRepository: deepRepository, Metadata: provider,
		BeforeTokenScan: func(ctx context.Context) error {
			close(blocked)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-release:
				return nil
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	secondRun, err := secondRuntime.Start(context.Background(), home)
	if err != nil {
		t.Fatal(err)
	}
	<-blocked
	usage, err := repository.LightSessionTokenUsage(context.Background(), "parser-readable")
	if err != nil || usage.Generation != initial.Generation || usage.InputTokens != 100 {
		close(release)
		t.Fatalf("old active not readable during rebuild: %#v, %v", usage, err)
	}
	close(release)
	if err := secondRun.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	active, err := repository.ActiveLightTokenScan(context.Background(), "parser-readable")
	if err != nil || active.Generation <= initial.Generation || active.ParserVersion != TokenParserVersion {
		t.Fatalf("parser v4 rebuild = %#v, initial=%#v, %v", active, initial, err)
	}
}

func TestRuntimeRecoverableSessionErrorDoesNotStarveLaterSessions(t *testing.T) {
	t.Parallel()

	homePath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(homePath, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	goodRollout := filepath.Join(homePath, "sessions", "good.jsonl")
	if err := os.WriteFile(goodRollout, []byte(tokenLine("2026-07-19T01:00:00Z", 15, 1, 2, 0)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	homeMetadata, err := logsource.NewHomeProbe().Probe(context.Background(), homePath)
	if err != nil {
		t.Fatal(err)
	}
	canonicalGood, err := filepath.EvalSymlinks(goodRollout)
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(homePath, "sessions", "missing.jsonl")
	_, deepRepository, repository := openLightRuntimeRepository(t)
	provider := metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
		return appserver.ThreadList{Threads: []appserver.ThreadMetadata{
			{SessionID: "zzz-missing", CWD: "/workspace", RolloutPath: &missing, CreatedAtMS: 100, UpdatedAtMS: 400},
			{SessionID: "aaa-good", CWD: "/workspace", RolloutPath: &canonicalGood, CreatedAtMS: 100, UpdatedAtMS: 200},
		}}, nil
	})
	runtime, err := NewRuntime(RuntimeConfig{Repository: repository, DeepRepository: deepRepository, Metadata: provider})
	if err != nil {
		t.Fatal(err)
	}
	run, err := runtime.Start(context.Background(), storelight.LightHomeIdentity{
		Path: homeMetadata.Path, DeviceID: homeMetadata.DeviceID, Inode: homeMetadata.Inode,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Wait(context.Background()); err != nil {
		t.Fatalf("Wait() error = %v, recoverable session should not fail the scan", err)
	}
	usage, err := repository.LightSessionTokenUsage(context.Background(), "aaa-good")
	if err != nil || usage.InputTokens != 15 {
		t.Fatalf("later session starved = %#v, %v", usage, err)
	}
}

func TestRecoverableSessionScanErrorClassification(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		storelight.ErrLightTokenConflict,
		storelight.ErrNotFound,
		logsource.ErrChangedDuringScan,
		logsource.ErrUnsafeSource,
		logsource.ErrUnsupportedFile,
		fs.ErrNotExist,
		fs.ErrPermission,
		errTokenScanLineTooLong,
	} {
		if !recoverableSessionScanError(err) {
			t.Fatalf("%v should be isolated to its session", err)
		}
	}
	for _, err := range []error{
		storelight.ErrLightHomeFence,
		storelight.ErrInvalidRepository,
		storelight.ErrInvalidRecord,
		storesqlite.ErrBusy,
		storesqlite.ErrCorrupt,
		errors.Join(storesqlite.ErrPermission, fs.ErrPermission),
		context.Canceled,
		errors.New("unexpected runtime failure"),
	} {
		if recoverableSessionScanError(err) {
			t.Fatalf("%v must abort the scan", err)
		}
	}
}

func waitLightRuntimeSignal[T any](t *testing.T, values <-chan T, name string) T {
	t.Helper()
	select {
	case value := <-values:
		return value
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for %s", name)
		var zero T
		return zero
	}
}

type metadataProviderFunc func(context.Context, string) (appserver.ThreadList, error)

func (provider metadataProviderFunc) List(ctx context.Context, home string) (appserver.ThreadList, error) {
	return provider(ctx, home)
}

func openLightRuntimeRepository(
	t *testing.T,
) (*storesqlite.Store, *store.Repository, *storelight.Repository) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "private")
	if err := platformfs.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := storesqlite.Open(context.Background(), storesqlite.Config{Path: filepath.Join(directory, "light.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	repository := store.NewRepository(database)
	if _, err := repository.MigrateApplicationSchema(context.Background()); err != nil {
		t.Fatal(err)
	}
	return database, repository, storelight.NewRepository(database)
}

func assertLightRuntimeDidNotWriteDeepFacts(t *testing.T, database *storesqlite.Store) {
	t.Helper()
	if err := database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		for _, table := range []string{"source_generation_batches", "quota_observation_receipts"} {
			var count int64
			if err := connection.WithContext(ctx).Table(table).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				t.Errorf("%s rows = %d, want 0", table, count)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type flakyChangedInspector struct {
	rolloutInspector
	failBeforeOK    int
	inspectAttempts int
}

func (inspector *flakyChangedInspector) Inspect(
	ctx context.Context,
	path string,
	previous *logsource.Snapshot,
) (logsource.Snapshot, error) {
	inspector.inspectAttempts++
	if inspector.inspectAttempts <= inspector.failBeforeOK {
		return logsource.Snapshot{}, logsource.ErrChangedDuringScan
	}
	return inspector.rolloutInspector.Inspect(ctx, path, previous)
}

func TestScanSessionRetriesTransientErrChangedDuringScan(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	setup := func(t *testing.T) (storelight.LightHomeIdentity, *Runtime, storelight.LightSessionScanSnapshot, rolloutInspector, *logsource.SnapshotReader) {
		t.Helper()
		homePath := t.TempDir()
		for _, directory := range []string{"sessions", "archived_sessions"} {
			if err := os.Mkdir(filepath.Join(homePath, directory), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		homeMeta, err := logsource.NewHomeProbe().Probe(ctx, homePath)
		if err != nil {
			t.Fatal(err)
		}
		rollout := filepath.Join(homeMeta.Path, "sessions", "2026", "flaky.jsonl")
		if err := os.MkdirAll(filepath.Dir(rollout), 0o700); err != nil {
			t.Fatal(err)
		}
		content := tokenLine("2026-07-19T01:00:00Z", 50, 10, 5, 1) + "\n"
		if err := os.WriteFile(rollout, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		home := storelight.LightHomeIdentity{Path: homeMeta.Path, DeviceID: homeMeta.DeviceID, Inode: homeMeta.Inode}
		_, deepRepo, lightRepo := openLightRuntimeRepository(t)
		rolloutPath := rollout
		if err := lightRepo.ReplaceLightMetadata(ctx, storelight.LightMetadataSnapshot{
			Home: home, Generation: 1, ReadyAtMS: 200,
			Sessions: []storelight.LightSessionMetadata{{
				SessionID: "flaky-session", RolloutPath: &rolloutPath, CreatedAtMS: 100, UpdatedAtMS: 100,
			}},
		}); err != nil {
			t.Fatal(err)
		}
		runtime, err := NewRuntime(RuntimeConfig{
			Repository: lightRepo, DeepRepository: deepRepo,
			Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) {
				return appserver.ThreadList{}, nil
			}),
		})
		if err != nil {
			t.Fatal(err)
		}
		scans, err := lightRepo.ListLightSessionScans(ctx)
		if err != nil || len(scans) != 1 {
			t.Fatalf("ListLightSessionScans() = %#v, %v", scans, err)
		}
		discoverer, err := logsource.NewConfirmedDiscoverer(home.Path, home.DeviceID, home.Inode)
		if err != nil {
			t.Fatal(err)
		}
		inspector, err := discoverer.OpenBatchInspector()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = inspector.Close() })
		reader, err := logsource.NewConfirmedSnapshotReader(home.Path, home.DeviceID, home.Inode, DefaultTokenScanChunkBytes)
		if err != nil {
			t.Fatal(err)
		}
		return home, runtime, scans[0], inspector, reader
	}

	t.Run("recovers within 2 retries", func(t *testing.T) {
		t.Parallel()
		home, runtime, snapshot, delegate, reader := setup(t)
		flaky := &flakyChangedInspector{rolloutInspector: delegate, failBeforeOK: maxChangedDuringScanRetries}
		published, err := runtime.scanSession(ctx, home, snapshot, flaky, reader, nil, true)
		if err != nil || !published {
			t.Fatalf("scanSession(2 transient changes) = published:%t err:%v, want published:true err:nil", published, err)
		}
		if flaky.inspectAttempts != maxChangedDuringScanRetries+1 {
			t.Fatalf("inspect attempts = %d, want %d", flaky.inspectAttempts, maxChangedDuringScanRetries+1)
		}
	})

	t.Run("stops retrying after max retries exceeded", func(t *testing.T) {
		t.Parallel()
		home, runtime, snapshot, delegate, reader := setup(t)
		flaky := &flakyChangedInspector{rolloutInspector: delegate, failBeforeOK: maxChangedDuringScanRetries + 1}
		_, err := runtime.scanSession(ctx, home, snapshot, flaky, reader, nil, true)
		if !errors.Is(err, logsource.ErrChangedDuringScan) {
			t.Fatalf("scanSession(3 changes) error = %v, want ErrChangedDuringScan", err)
		}
		if flaky.inspectAttempts != maxChangedDuringScanRetries+1 {
			t.Fatalf("inspect attempts = %d, want %d", flaky.inspectAttempts, maxChangedDuringScanRetries+1)
		}
	})
}

func TestAutomaticTriggerKeepsBackgroundBudget(t *testing.T) {
	home := t.TempDir()
	info, err := logsource.NewHomeProbe().Probe(t.Context(), home)
	if err != nil {
		t.Fatal(err)
	}
	_, deep, repo := openLightRuntimeRepository(t)
	scans := make(chan bool, 4)
	r, err := NewRuntime(RuntimeConfig{
		Repository: repo, DeepRepository: deep, RefreshInterval: time.Hour,
		Metadata: metadataProviderFunc(func(context.Context, string) (appserver.ThreadList, error) { return appserver.ThreadList{}, nil }),
		ObserveRefresh: func(o RefreshObservation) {
			if o.Phase == "scan" && o.Complete {
				scans <- o.Interactive
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.Start(t.Context(), storelight.LightHomeIdentity{Path: info.Path, DeviceID: info.DeviceID, Inode: info.Inode})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { run.Cancel(); _ = run.Wait(context.Background()) }()
	if waitLightRuntimeSignal(t, scans, "startup") {
		t.Fatal("startup used interactive scan")
	}
	if !run.TriggerBackground() || waitLightRuntimeSignal(t, scans, "background") {
		t.Fatal("automatic refresh used interactive scan")
	}
	if !run.Trigger() || !waitLightRuntimeSignal(t, scans, "manual") {
		t.Fatal("manual refresh lost interactive scan")
	}
}

func TestManualTriggerCoalescesWithPendingAutomaticRefresh(t *testing.T) {
	run := &Run{trigger: make(chan struct{}, 1), background: make(chan struct{}, 1), finished: make(chan struct{})}
	ticks := make(chan time.Time, 1)
	for _, manualFirst := range []bool{false, true} {
		if manualFirst {
			run.Trigger()
		}
		run.TriggerBackground()
		ticks <- time.Now()
		run.Trigger()
		if !run.mergeRequests(false, ticks) {
			t.Fatal("manual request was downgraded")
		}
		select {
		case <-run.background:
			t.Fatal("duplicate background refresh")
		case <-run.trigger:
			t.Fatal("duplicate manual refresh")
		case <-ticks:
			t.Fatal("duplicate periodic refresh")
		default:
		}
	}
}
