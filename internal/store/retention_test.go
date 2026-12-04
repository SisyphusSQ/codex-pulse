package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	storeretention "github.com/SisyphusSQ/codex-pulse/internal/store/retention"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestCleanupRetentionAppliesFixedWindowAndReferenceRules(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()

	seedRetentionModels(t, repository, retentionFixture{
		runtimeSamples: []appRuntimeSampleModel{
			retentionRuntimeSample(cutoff - 1),
			retentionRuntimeSample(cutoff),
			retentionRuntimeSample(cutoff + 1),
		},
		projects: []projectModel{{
			ProjectID: "long-lived", DisplayName: "Long lived", RootPath: "/synthetic",
			CreatedAtMS: 1, UpdatedAtMS: 1,
		}},
		sourceStates: []sourceStateModel{{
			SourceInstanceID: "source-a", SourceType: "quota", ScopeKey: "default",
			ConsecutiveFailures: 0, FreshnessState: string(SourceFreshnessCurrent), CursorVersion: 1,
			UpdatedAtMS: cutoff + 1,
		}},
		sourceAttempts: []sourceAttemptModel{
			{RequestID: "attempt-old", SourceInstanceID: "source-a", StartedAtMS: cutoff - 2, FinishedAtMS: cutoff - 1, Outcome: string(SourceAttemptSucceeded), AttemptCount: 1},
			{RequestID: "attempt-boundary", SourceInstanceID: "source-a", StartedAtMS: cutoff - 1, FinishedAtMS: cutoff, Outcome: string(SourceAttemptSucceeded), AttemptCount: 1},
			{RequestID: "attempt-recent", SourceInstanceID: "source-a", StartedAtMS: cutoff, FinishedAtMS: cutoff + 1, Outcome: string(SourceAttemptSucceeded), AttemptCount: 1},
		},
		jobs: []jobRunModel{
			retentionTerminalJob("job-old", cutoff-10, cutoff-1),
			retentionTerminalJob("job-boundary", cutoff-10, cutoff),
			retentionTerminalJob("job-recent", cutoff-10, cutoff+1),
			{JobID: "job-queued", JobType: "scan", RequestedBy: "test", Priority: 1, State: string(JobQueued), Phase: string(JobPhaseDiscover), CreatedAtMS: 1, UpdatedAtMS: cutoff - 1},
			{JobID: "job-running", JobType: "scan", RequestedBy: "test", Priority: 1, State: string(JobRunning), Phase: string(JobPhaseLive), CreatedAtMS: 1, StartedAtMS: pointerTo(int64(2)), UpdatedAtMS: cutoff - 1},
			{JobID: "job-interrupted", JobType: "scan", RequestedBy: "test", Priority: 1, State: string(JobInterrupted), Phase: string(JobPhaseHistoryBackfill), CreatedAtMS: 1, StartedAtMS: pointerTo(int64(2)), FinishedAtMS: pointerTo(cutoff - 1), UpdatedAtMS: cutoff - 1},
			retentionTerminalJob("job-active-health", cutoff-10, cutoff-1),
			retentionTerminalJob("job-recent-health", cutoff-10, cutoff-1),
			retentionTerminalJob("job-old-health", cutoff-10, cutoff-1),
			retentionTerminalJob("job-resume-parent", cutoff-10, cutoff-1),
			{JobID: "job-resume-child", JobType: "scan", RequestedBy: "test", Priority: 1, State: string(JobQueued), Phase: string(JobPhaseDiscover), ResumeOfJobID: pointerTo("job-resume-parent"), CreatedAtMS: cutoff, UpdatedAtMS: cutoff},
		},
		health: []healthEventModel{
			retentionHealthEvent("health-old", nil, cutoff-2, pointerTo(cutoff-1)),
			retentionHealthEvent("health-boundary", nil, cutoff-1, pointerTo(cutoff)),
			retentionHealthEvent("health-active", pointerTo("job-active-health"), cutoff-1, nil),
			retentionHealthEvent("health-recent-job", pointerTo("job-recent-health"), cutoff-1, pointerTo(cutoff)),
			retentionHealthEvent("health-old-job", pointerTo("job-old-health"), cutoff-2, pointerTo(cutoff-1)),
		},
	})

	var progress []storeretention.RetentionCleanupProgress
	report, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{
		Now: now, BatchSize: 100,
		Observe: func(update storeretention.RetentionCleanupProgress) {
			progress = append(progress, update)
		},
	})
	if err != nil {
		t.Fatalf("CleanupRetentionBatch() error = %v", err)
	}
	wantDeleted := storeretention.RetentionDeletedCounts{RuntimeSamples: 1, HealthEvents: 2, JobRuns: 2, SourceAttempts: 1}
	if report.CutoffMS != cutoff || report.Deleted != wantDeleted || report.More {
		t.Fatalf("CleanupRetentionBatch() = %#v, want cutoff=%d deleted=%#v more=false", report, cutoff, wantDeleted)
	}
	if len(progress) != 1 || progress[0].Batch != 1 || progress[0].Deleted != wantDeleted || progress[0].Total != wantDeleted || progress[0].More {
		t.Fatalf("CleanupRetentionBatch() progress = %#v, want one committed update", progress)
	}
	if got, want := retentionInt64Values(t, repository, &appRuntimeSampleModel{}, "captured_at_ms"), []int64{cutoff, cutoff + 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("runtime sample timestamps = %v, want %v", got, want)
	}

	if got, want := retentionIDs(t, repository, &healthEventModel{}, "event_id"), []string{"health-active", "health-boundary", "health-recent-job"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("health IDs = %v, want %v", got, want)
	}
	if got, want := retentionIDs(t, repository, &jobRunModel{}, "job_id"), []string{
		"job-active-health", "job-boundary", "job-interrupted", "job-queued", "job-recent", "job-recent-health", "job-resume-child", "job-resume-parent", "job-running",
	}; !reflect.DeepEqual(got, want) {
		t.Fatalf("job IDs = %v, want %v", got, want)
	}
	if got, want := retentionIDs(t, repository, &sourceAttemptModel{}, "request_id"), []string{"attempt-boundary", "attempt-recent"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("source attempt IDs = %v, want %v", got, want)
	}
	if got := retentionIDs(t, repository, &projectModel{}, "project_id"); !reflect.DeepEqual(got, []string{"long-lived"}) {
		t.Fatalf("long-lived project IDs = %v, want untouched", got)
	}
}

func TestCleanupRetentionBatchUsesOneBudgetAcrossRuntimeTables(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()
	seedRetentionModels(t, repository, retentionFixture{
		runtimeSamples: []appRuntimeSampleModel{retentionRuntimeSample(cutoff - 3), retentionRuntimeSample(cutoff - 2)},
		health: []healthEventModel{
			retentionHealthEvent("health-a", nil, cutoff-3, pointerTo(cutoff-2)),
			retentionHealthEvent("health-b", nil, cutoff-2, pointerTo(cutoff-1)),
		},
	})

	first, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{Now: now, BatchSize: 3})
	if err != nil {
		t.Fatalf("CleanupRetentionBatch() error = %v", err)
	}
	if first.Deleted.Total() != 3 || first.Deleted.RuntimeSamples != 2 || first.Deleted.HealthEvents != 1 || !first.More {
		t.Fatalf("first batch = %#v, want one shared three-row budget and more=true", first)
	}
	second, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{Now: now, BatchSize: 3})
	if err != nil {
		t.Fatalf("CleanupRetentionBatch(second) error = %v", err)
	}
	if second.Deleted != (storeretention.RetentionDeletedCounts{HealthEvents: 1}) || second.More {
		t.Fatalf("second batch = %#v, want final health event", second)
	}
}

func TestCleanupRetentionCancelsBetweenCommittedBatchesAndRetriesWithoutCursor(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()
	attempts := make([]sourceAttemptModel, 0, 5)
	for index := range 5 {
		attempts = append(attempts, sourceAttemptModel{
			RequestID: "attempt-" + string(rune('a'+index)), SourceInstanceID: "source-a",
			StartedAtMS: cutoff - 10 + int64(index), FinishedAtMS: cutoff - 5 + int64(index),
			Outcome: string(SourceAttemptSucceeded), AttemptCount: 1,
		})
	}
	seedRetentionModels(t, repository, retentionFixture{
		sourceStates: []sourceStateModel{{
			SourceInstanceID: "source-a", SourceType: "quota", ScopeKey: "default",
			FreshnessState: string(SourceFreshnessCurrent), CursorVersion: 1, UpdatedAtMS: cutoff,
		}},
		sourceAttempts: attempts,
	})

	ctx, cancel := context.WithCancel(context.Background())
	progress := make([]storeretention.RetentionCleanupProgress, 0, 1)
	report, err := storeretention.NewRepository(repository.database).CleanupRetention(ctx, storeretention.RetentionCleanupOptions{
		Now: now, BatchSize: 2,
		Observe: func(update storeretention.RetentionCleanupProgress) {
			progress = append(progress, update)
			cancel()
		},
	})
	if !errors.Is(err, storesqlite.ErrCanceled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("CleanupRetention() error = %v, want sqlite ErrCanceled and context.Canceled", err)
	}
	if report.Batches != 1 || report.Deleted.SourceAttempts != 2 || len(progress) != 1 || !progress[0].More {
		t.Fatalf("canceled report/progress = %#v / %#v, want one full committed batch", report, progress)
	}
	if got := retentionIDs(t, repository, &sourceAttemptModel{}, "request_id"); len(got) != 3 {
		t.Fatalf("remaining attempts after cancel = %v, want three", got)
	}

	retry, err := storeretention.NewRepository(repository.database).CleanupRetention(context.Background(), storeretention.RetentionCleanupOptions{Now: now, BatchSize: 2})
	if err != nil {
		t.Fatalf("CleanupRetention(retry) error = %v", err)
	}
	if retry.Batches != 2 || retry.Deleted.SourceAttempts != 3 {
		t.Fatalf("retry report = %#v, want two batches deleting remaining three", retry)
	}
	if got := retentionIDs(t, repository, &sourceAttemptModel{}, "request_id"); len(got) != 0 {
		t.Fatalf("remaining attempts after retry = %v, want none", got)
	}
}

func TestCleanupRetentionRecomputesEligibilityAcrossTerminalResumeLineage(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()
	parent := retentionTerminalJob("job-parent", cutoff-10, cutoff-3)
	child := retentionTerminalJob("job-child", cutoff-9, cutoff-2)
	child.ResumeOfJobID = pointerTo(parent.JobID)
	grandchild := retentionTerminalJob("job-grandchild", cutoff-8, cutoff-1)
	grandchild.ResumeOfJobID = pointerTo(child.JobID)
	seedRetentionModels(t, repository, retentionFixture{jobs: []jobRunModel{parent, child, grandchild}})

	report, err := storeretention.NewRepository(repository.database).CleanupRetention(context.Background(), storeretention.RetentionCleanupOptions{
		Now: now, BatchSize: 10,
	})
	if err != nil {
		t.Fatalf("CleanupRetention() error = %v", err)
	}
	if report.Batches != 3 || report.Deleted != (storeretention.RetentionDeletedCounts{JobRuns: 3}) {
		t.Fatalf("CleanupRetention() report = %#v, want three lineage batches", report)
	}
	if got := retentionIDs(t, repository, &jobRunModel{}, "job_id"); len(got) != 0 {
		t.Fatalf("remaining lineage jobs = %v, want none", got)
	}
}

func TestCleanupRetentionRollsBackFailedBatchAndCanRetry(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()
	seedRetentionModels(t, repository, retentionFixture{
		sourceStates: []sourceStateModel{{
			SourceInstanceID: "source-a", SourceType: "quota", ScopeKey: "default",
			FreshnessState: string(SourceFreshnessCurrent), CursorVersion: 1, UpdatedAtMS: cutoff,
		}},
		sourceAttempts: []sourceAttemptModel{{
			RequestID: "attempt-old", SourceInstanceID: "source-a", StartedAtMS: cutoff - 2,
			FinishedAtMS: cutoff - 1, Outcome: string(SourceAttemptSucceeded), AttemptCount: 1,
		}},
		jobs: []jobRunModel{retentionTerminalJob("job-old", cutoff-10, cutoff-1)},
		health: []healthEventModel{
			retentionHealthEvent("health-old-job", pointerTo("job-old"), cutoff-2, pointerTo(cutoff-1)),
		},
	})

	err := repository.database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		return transaction.WithContext(ctx).Exec(`
			CREATE TRIGGER fail_retention_job_delete
			BEFORE DELETE ON job_runs
			WHEN OLD.job_id = 'job-old'
			BEGIN SELECT RAISE(ABORT, 'injected retention failure'); END
		`).Error
	})
	if err != nil {
		t.Fatalf("create failure trigger: %v", err)
	}

	report, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{Now: now, BatchSize: 100})
	if err == nil {
		t.Fatal("CleanupRetentionBatch() error = nil, want injected failure")
	}
	if report.Deleted.Total() != 0 {
		t.Fatalf("failed report = %#v, want no committed deletions", report)
	}
	if got := retentionIDs(t, repository, &healthEventModel{}, "event_id"); !reflect.DeepEqual(got, []string{"health-old-job"}) {
		t.Fatalf("health IDs after rollback = %v", got)
	}
	if got := retentionIDs(t, repository, &jobRunModel{}, "job_id"); !reflect.DeepEqual(got, []string{"job-old"}) {
		t.Fatalf("job IDs after rollback = %v", got)
	}
	if got := retentionIDs(t, repository, &sourceAttemptModel{}, "request_id"); !reflect.DeepEqual(got, []string{"attempt-old"}) {
		t.Fatalf("attempt IDs after rollback = %v", got)
	}

	err = repository.database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		return transaction.WithContext(ctx).Exec("DROP TRIGGER fail_retention_job_delete").Error
	})
	if err != nil {
		t.Fatalf("drop failure trigger: %v", err)
	}
	retry, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{Now: now, BatchSize: 100})
	if err != nil {
		t.Fatalf("CleanupRetentionBatch(retry) error = %v", err)
	}
	if retry.Deleted != (storeretention.RetentionDeletedCounts{HealthEvents: 1, JobRuns: 1, SourceAttempts: 1}) {
		t.Fatalf("retry report = %#v", retry)
	}
}

func TestCleanupRetentionRejectsInvalidOptions(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	for _, batchSize := range []int{-1, storeretention.MaxRetentionBatchSize + 1} {
		if _, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{BatchSize: batchSize}); !errors.Is(err, storeretention.ErrInvalidRetentionOptions) {
			t.Fatalf("batch size %d error = %v, want storeretention.ErrInvalidRetentionOptions", batchSize, err)
		}
	}
	var nilRepository *storeretention.Repository
	if _, err := nilRepository.CleanupRetentionBatch(
		context.Background(),
		storeretention.RetentionCleanupOptions{},
	); !errors.Is(err, storeretention.ErrInvalidRepository) {
		t.Fatalf("nil repository error = %v, want storeretention.ErrInvalidRepository", err)
	}
}

type retentionFixture struct {
	runtimeSamples []appRuntimeSampleModel
	projects       []projectModel
	sourceStates   []sourceStateModel
	sourceAttempts []sourceAttemptModel
	jobs           []jobRunModel
	health         []healthEventModel
}

func seedRetentionModels(t testing.TB, repository *Repository, fixture retentionFixture) {
	t.Helper()
	err := repository.database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		for _, models := range []any{fixture.runtimeSamples, fixture.projects, fixture.sourceStates, fixture.sourceAttempts, fixture.jobs, fixture.health} {
			switch rows := models.(type) {
			case []appRuntimeSampleModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			case []projectModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			case []sourceStateModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			case []sourceAttemptModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			case []jobRunModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			case []healthEventModel:
				if len(rows) > 0 {
					if err := transaction.WithContext(ctx).Create(&rows).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed retention fixture: %v", err)
	}
}

func BenchmarkCleanupRetentionBatch1000(b *testing.B) {
	repository := openRuntimeRepository(b)
	now := time.UnixMilli(200_000_000).UTC()
	cutoff := now.Add(-storeretention.RetentionWindow).UnixMilli()
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		b.StopTimer()
		samples := make([]appRuntimeSampleModel, 1_000)
		base := cutoff - 1 - int64(iteration+1)*1_000
		for index := range samples {
			samples[index] = retentionRuntimeSample(base - int64(index))
		}
		seedRetentionModels(b, repository, retentionFixture{runtimeSamples: samples})
		b.StartTimer()
		report, err := storeretention.NewRepository(repository.database).CleanupRetentionBatch(context.Background(), storeretention.RetentionCleanupOptions{
			Now: now, BatchSize: 1_000,
		})
		if err != nil || report.Deleted.RuntimeSamples != 1_000 {
			b.Fatalf("CleanupRetentionBatch() = %#v, %v", report, err)
		}
	}
	b.ReportMetric(float64(1_000*b.N)/b.Elapsed().Seconds(), "rows/s")
}

func retentionTerminalJob(jobID string, createdAtMS, finishedAtMS int64) jobRunModel {
	startedAtMS := createdAtMS + 1
	return jobRunModel{
		JobID: jobID, JobType: "scan", RequestedBy: "test", Priority: 1,
		State: string(JobSucceeded), Phase: string(JobPhaseReconcile), CreatedAtMS: createdAtMS,
		StartedAtMS: &startedAtMS, FinishedAtMS: &finishedAtMS, UpdatedAtMS: finishedAtMS,
	}
}

func retentionRuntimeSample(capturedAtMS int64) appRuntimeSampleModel {
	return appRuntimeSampleModel{CapturedAtMS: capturedAtMS, GoroutineCount: 1}
}

func retentionHealthEvent(eventID string, jobID *string, lastSeenAtMS int64, resolvedAtMS *int64) healthEventModel {
	return healthEventModel{
		EventID: eventID, Fingerprint: SHA256DigestOf([]byte(eventID)).String(), Domain: string(HealthDomainJob),
		Severity: string(HealthError), Code: string(HealthCodeJobFailed), JobID: jobID,
		FirstSeenAtMS: lastSeenAtMS, LastSeenAtMS: lastSeenAtMS, ResolvedAtMS: resolvedAtMS,
		OccurrenceCount: 1, UpdatedAtMS: func() int64 {
			if resolvedAtMS != nil {
				return *resolvedAtMS
			}
			return lastSeenAtMS
		}(),
	}
}

func retentionIDs(t *testing.T, repository *Repository, model any, column string) []string {
	t.Helper()
	var identifiers []string
	err := repository.database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Model(model).Order(column).Pluck(column, &identifiers).Error
	})
	if err != nil {
		t.Fatalf("read %s IDs: %v", column, err)
	}
	return identifiers
}

func retentionInt64Values(t *testing.T, repository *Repository, model any, column string) []int64 {
	t.Helper()
	var values []int64
	err := repository.database.View(context.Background(), func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Model(model).Order(column).Pluck(column, &values).Error
	})
	if err != nil {
		t.Fatalf("read %s values: %v", column, err)
	}
	return values
}

func TestCleanupRetentionPrunesExpiredQuotaCyclesWhileProtectingActiveAndCurrent(t *testing.T) {
	t.Parallel()

	repository := openRuntimeRepository(t)
	ctx := context.Background()
	const baseMS = int64(1_784_000_000_000)
	const cycleStepMS = int64(6 * 60 * 60 * 1_000) // 6 hours apart (> 5h primary window)
	_, scope, generation := confirmSyntheticCodexAccount(t, repository, "acct-retention-quota", baseMS)

	// Seed 8 distinct primary & secondary cycles; cycles 1..7 have expired resets, cycle 8 is active.
	for cycle := 1; cycle <= 8; cycle++ {
		observedAtMS := baseMS + int64(cycle)*cycleStepMS
		record := appServerQuotaFetchRecordWithUsage(
			fmt.Sprintf("retention-cycle-%02d", cycle),
			scope,
			generation,
			observedAtMS,
			float64(cycle*10),
			float64(cycle*5),
		)
		// Ensure secondary window also advances to distinct resets across all 8 cycles.
		for index := range record.Observations {
			record.Observations[index].ResetsAtMS = observedAtMS + 5*60*60*1_000
		}
		repository.quotaNow = func() time.Time { return time.UnixMilli(observedAtMS) }
		if err := repository.RecordQuotaFetch(ctx, record); err != nil {
			t.Fatalf("RecordQuotaFetch(cycle %d) error = %v", cycle, err)
		}
	}

	// A second observation one second later is reset jitter within cycle 8.
	// It must not evict another historical cycle.
	jitterAt := baseMS + 8*cycleStepMS + 1000
	jitter := appServerQuotaFetchRecordWithUsage("retention-jitter", scope, generation, jitterAt, 81, 41)
	for i := range jitter.Observations {
		jitter.Observations[i].ResetsAtMS = jitterAt + 5*60*60*1000
	}
	repository.quotaNow = func() time.Time { return time.UnixMilli(jitterAt) }
	if err := repository.RecordQuotaFetch(ctx, jitter); err != nil {
		t.Fatal(err)
	}

	// Evaluate nowMS inside cycle 8 (cycles 1..7 expired, cycle 8 unexpired & active).
	nowMS := baseMS + 8*cycleStepMS + 60_000
	repository.quotaNow = func() time.Time { return time.UnixMilli(nowMS) }

	report, err := storeretention.NewRepository(repository.database).CleanupRetention(ctx, storeretention.RetentionCleanupOptions{
		Now:       time.UnixMilli(nowMS).UTC(),
		BatchSize: 2,
	})
	if err != nil {
		t.Fatalf("CleanupRetention() error = %v", err)
	}
	// 8 cycles x 2 window kinds = 16 observations; latest 6 cycles retained per window kind => 2 cycles x 2 = 4 pruned.
	if report.Deleted.QuotaArbitrationEvidence != 4 || report.Deleted.QuotaObservations != 4 {
		t.Fatalf(
			"deleted quota rows = evidence:%d observations:%d, want 4/4 (report=%#v)",
			report.Deleted.QuotaArbitrationEvidence, report.Deleted.QuotaObservations, report,
		)
	}
	remainingObs := retentionIDs(t, repository, &quotaObservationModel{}, "observation_id")
	remainingEvidence := retentionIDs(t, repository, &quotaArbitrationEvidenceModel{}, "observation_id")
	if len(remainingObs) != 14 || len(remainingEvidence) != 14 {
		t.Fatalf("remaining quota rows = obs:%d evidence:%d, want 14/14", len(remainingObs), len(remainingEvidence))
	}
	if !reflect.DeepEqual(remainingObs, remainingEvidence) {
		t.Fatalf("remaining observation and evidence IDs diverged: %v vs %v", remainingObs, remainingEvidence)
	}

	// Verify QuotaCurrentSnapshot and full VerifyQuotaProjection still succeed cleanly after pruning.
	snapshot, err := repository.QuotaCurrentSnapshot(ctx, QuotaAccountScopeDefault, nowMS)
	if err != nil {
		t.Fatalf("QuotaCurrentSnapshot() after pruning error = %v", err)
	}
	if len(snapshot.Windows) != 2 {
		t.Fatalf("snapshot windows after pruning = %d, want 2", len(snapshot.Windows))
	}
	for _, window := range snapshot.Windows {
		if len(window.Observations) != 7 || len(window.Evidence) != 7 {
			t.Fatalf("window %s retained obs/evidence = %d/%d, want 7/7", window.Current.WindowKind, len(window.Observations), len(window.Evidence))
		}
		if err := repository.VerifyQuotaProjection(ctx, scope, window.Current.WindowKind, window.Current.LimitID); err != nil {
			t.Fatalf("VerifyQuotaProjection(%s) error = %v", window.Current.WindowKind, err)
		}
	}

	// Even when cycle 8 later expires, quota_current still references it and must NEVER be deleted.
	farFuture := time.UnixMilli(nowMS + 30*24*60*60*1_000).UTC()
	second, err := storeretention.NewRepository(repository.database).CleanupRetention(ctx, storeretention.RetentionCleanupOptions{
		Now:       farFuture,
		BatchSize: 10,
	})
	if err != nil {
		t.Fatalf("CleanupRetention(farFuture) error = %v", err)
	}
	if second.Deleted.QuotaObservations != 0 || second.Deleted.QuotaArbitrationEvidence != 0 {
		t.Fatalf("second cleanup pruned retained/active cycles: %#v", second.Deleted)
	}
}
