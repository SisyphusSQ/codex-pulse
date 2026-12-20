package store

import (
	"context"
	"errors"
	"testing"

	"gorm.io/gorm"

	storeretention "github.com/SisyphusSQ/codex-pulse/internal/store/retention"
	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestApplicationSchemaV8ChecksumIsFrozen(t *testing.T) {
	const want = "2ef5f8215da2c73e984645f30085e6ef9fa4df68d30b6f03b7ee7f634d51c6c9"
	if got := applicationSchemaChecksum(8); got != want {
		t.Fatalf("applicationSchemaChecksum(8) = %q, want frozen %q", got, want)
	}
}

func TestApplicationMigrationUpgradesV7ThroughCurrentWithoutLosingSchedulerFacts(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	seedApplicationSchemaV7(t, database)
	repository := NewRepository(database)
	job := schedulerTargetJob("v7-preserved-job", JobPhaseLive, 10)
	if err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		return transaction.WithContext(ctx).Table("job_runs").Create(map[string]any{
			"job_id": job.JobID, "job_type": job.JobType, "requested_by": job.RequestedBy,
			"priority": job.Priority, "state": string(job.State), "phase": string(job.Phase),
			"created_at_ms": job.CreatedAtMS, "updated_at_ms": job.UpdatedAtMS,
		}).Error
	}); err != nil {
		t.Fatalf("seed v7 job run error = %v", err)
	}
	task := SchedulerTask{
		TaskID: "v7-preserved-task", DedupeKey: "v7:preserved",
		TargetKind: SchedulerTargetLiveScan, TargetID: job.JobID, HomeGeneration: 7,
		Lane: SchedulerLaneLive, ServiceClass: SchedulerServiceBackground,
		State: SchedulerTaskQueued, QueueOrderMS: 11, EnqueuedAtMS: 11, UpdatedAtMS: 11,
	}
	err := database.Write(context.Background(), func(ctx context.Context, transaction *gorm.DB) error {
		model := schedulerTaskModelFromDomain(task)
		return transaction.WithContext(ctx).Create(&model).Error
	})
	if err != nil {
		t.Fatalf("seed scheduler task: %v", err)
	}

	var backupVersions [2]int
	runner := applicationMigrationRunnerForTest(database)
	runner.spaceCheck = func(context.Context, string, int64) error { return nil }
	runner.backup = func(
		_ context.Context,
		fromVersion int,
		targetVersion int,
		_ func(storesqlite.BackupProgress),
	) (string, error) {
		backupVersions = [2]int{fromVersion, targetVersion}
		return "/tmp/application-v7-before-v31.db", nil
	}
	report, err := runner.run(context.Background())
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if report.FromVersion != 7 || report.TargetVersion != applicationSchemaVersion ||
		!equalInts(report.AppliedVersions, []int{8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50}) || backupVersions != [2]int{7, applicationSchemaVersion} {
		t.Fatalf("run() report = %#v backup=%v, want v7 to current schema", report, backupVersions)
	}
	assertMigrationVersionAndHistory(t, database, applicationSchemaVersion, int64(applicationSchemaVersion))
	stored, err := repository.SchedulerTask(context.Background(), task.TaskID)
	if err != nil || stored != task {
		t.Fatalf("SchedulerTask(preserved) = %#v, %v", stored, err)
	}
}

func TestApplicationMigrationRollsBackFailedV8Atomically(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	seedApplicationSchemaV7(t, database)
	want := errors.New("injected v8 failure")
	catalog := append([]migrationDefinition(nil), applicationMigrations...)
	catalog[7].apply = func(ctx context.Context, transaction *gorm.DB) error {
		if err := storeschema.EnsureObjects(ctx, transaction, lifecycleSchemaObjects[:1]); err != nil {
			return err
		}
		return want
	}
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = catalog
	runner.spaceCheck = func(context.Context, string, int64) error { return nil }
	runner.backup = func(context.Context, int, int, func(storesqlite.BackupProgress)) (string, error) {
		return "/tmp/application-v7-before-failed-v8.db", nil
	}
	if _, err := runner.run(context.Background()); !errors.Is(err, want) {
		t.Fatalf("run() error = %v, want injected failure", err)
	}
	assertMigrationVersionAndHistory(t, database, 7, 7)
	err := database.View(context.Background(), func(_ context.Context, connection *gorm.DB) error {
		if connection.Migrator().HasTable("scheduler_lifecycle") ||
			connection.Migrator().HasTable("scheduler_retry_states") {
			t.Fatal("failed v8 migration left lifecycle tables behind")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("inspect rollback: %v", err)
	}
}

func seedApplicationSchemaV7(t *testing.T, database *storesqlite.Store) {
	t.Helper()
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = applicationMigrations[:7]
	runner.verifyCurrent = verifyApplicationSchemaV7
	if report, err := runner.run(context.Background()); err != nil || report.TargetVersion != 7 {
		t.Fatalf("seed application schema v7 = %#v, %v", report, err)
	}
	assertMigrationVersionAndHistory(t, database, 7, 7)
}

func verifyApplicationSchemaV7(ctx context.Context, transaction *gorm.DB) error {
	for _, objects := range [][]storeschema.Object{
		migrationSchemaObjects, coreSchemaObjects, runtimeSchemaObjects, storeretention.SchemaObjects(),
		ingestSchemaObjects, attributionSchemaObjects, costSchemaObjects, bootstrapSchemaObjects,
		schedulerSchemaObjects,
	} {
		for _, object := range objects {
			exists, err := storeschema.VerifyObject(ctx, transaction, object)
			if err != nil {
				return err
			}
			if !exists {
				return storeschema.ErrContract
			}
		}
	}
	return nil
}

func TestCurrentApplicationSchemaIncludesV8LifecycleAndRetryFacts(t *testing.T) {
	t.Parallel()

	if applicationSchemaVersion < applicationSchemaV44Version {
		t.Fatalf("applicationSchemaVersion = %d, want at least %d", applicationSchemaVersion, applicationSchemaV44Version)
	}
	database := openTestDatabase(t)
	repository := NewRepository(database)
	if err := repository.EnsureApplicationSchema(context.Background()); err != nil {
		t.Fatalf("EnsureApplicationSchema() error = %v", err)
	}
	assertMigrationVersionAndHistory(t, database, applicationSchemaVersion, int64(applicationSchemaVersion))

	err := database.View(context.Background(), func(_ context.Context, connection *gorm.DB) error {
		for _, table := range []string{"scheduler_lifecycle", "scheduler_retry_states"} {
			if !connection.Migrator().HasTable(table) {
				t.Errorf("schema v8 table %q missing", table)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("inspect schema v8: %v", err)
	}
}
