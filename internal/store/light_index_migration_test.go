package store

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"

	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

func TestApplicationSchemaVersionIncludesLightUsageSummaryIndex(t *testing.T) {
	t.Parallel()

	if applicationSchemaVersion < applicationSchemaV44Version {
		t.Fatalf("applicationSchemaVersion = %d, want at least %d", applicationSchemaVersion, applicationSchemaV44Version)
	}
	database := openTestDatabase(t)
	seedApplicationSchemaV16(t, database)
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
		return "/tmp/application-v16-before-v21.db", nil
	}
	report, err := runner.run(t.Context())
	if err != nil {
		t.Fatalf("run(v16->v21) error = %v", err)
	}
	if report.FromVersion != 16 || report.TargetVersion != applicationSchemaVersion ||
		!equalInts(report.AppliedVersions, []int{17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50}) || backupVersions != [2]int{16, applicationSchemaVersion} {
		t.Fatalf("migration report = %#v backup=%v", report, backupVersions)
	}
	assertMigrationVersionAndHistory(t, database, applicationSchemaVersion, applicationSchemaVersion)
	if err := database.View(t.Context(), func(_ context.Context, connection *gorm.DB) error {
		for _, column := range lightModelMigrationColumns {
			if !connection.Migrator().HasColumn(column.model, column.column) {
				t.Errorf("v17 column %s.%s is missing", column.table, column.column)
			}
		}
		if !connection.Migrator().HasTable("light_invocation_events") {
			t.Error("v20 table light_invocation_events is missing")
		}
		for _, index := range []string{"idx_light_invocation_observed", "idx_light_invocation_kind_name"} {
			if !connection.Migrator().HasIndex("light_invocation_events", index) {
				t.Errorf("v20 index %q is missing", index)
			}
		}
		if !connection.Migrator().HasIndex(
			"light_token_timed",
			"idx_light_token_timed_usage_summary",
		) {
			t.Error("v21 index idx_light_token_timed_usage_summary is missing")
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect v17 schema: %v", err)
	}
}

func TestApplicationSchemaV16AddsLightIndexTables(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	seedApplicationSchemaV15(t, database)
	var backupVersions [2]int
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = applicationMigrations[:16]
	runner.verifyCurrent = verifyApplicationSchemaV16
	runner.spaceCheck = func(context.Context, string, int64) error { return nil }
	runner.backup = func(
		_ context.Context,
		fromVersion int,
		targetVersion int,
		_ func(storesqlite.BackupProgress),
	) (string, error) {
		backupVersions = [2]int{fromVersion, targetVersion}
		return "/tmp/application-v15-before-v16.db", nil
	}
	report, err := runner.run(t.Context())
	if err != nil {
		t.Fatalf("run(v15->v16) error = %v", err)
	}
	if report.FromVersion != 15 || report.TargetVersion != 16 ||
		!equalInts(report.AppliedVersions, []int{16}) || backupVersions != [2]int{15, 16} {
		t.Fatalf("migration report = %#v backup=%v", report, backupVersions)
	}
	assertMigrationVersionAndHistory(t, database, 16, 16)
	if err := database.View(t.Context(), func(_ context.Context, connection *gorm.DB) error {
		for _, table := range []string{"light_index_state", "light_sessions", "light_token_scans", "light_token_daily", "light_token_timed"} {
			if !connection.Migrator().HasTable(table) {
				t.Errorf("v16 table %q is missing", table)
			}
		}
		for _, index := range []string{"idx_light_sessions_updated", "idx_light_sessions_cwd", "idx_light_token_daily_day", "idx_light_token_timed_observed"} {
			if !connection.Migrator().HasIndex("light_sessions", index) &&
				!connection.Migrator().HasIndex("light_token_daily", index) &&
				!connection.Migrator().HasIndex("light_token_timed", index) {
				t.Errorf("v16 index %q is missing", index)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect v16 schema: %v", err)
	}
}

func TestApplicationSchemaV16MigrationRollsBackAtomically(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	seedApplicationSchemaV15(t, database)
	want := errors.New("injected v16 failure")
	catalog := append([]migrationDefinition(nil), applicationMigrations...)
	catalog = catalog[:16]
	catalog[15].apply = func(ctx context.Context, transaction *gorm.DB) error {
		if err := storeschema.EnsureObjects(ctx, transaction, storelight.SchemaObjects()); err != nil {
			return err
		}
		return want
	}
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = catalog
	runner.verifyCurrent = verifyApplicationSchemaV16
	runner.spaceCheck = func(context.Context, string, int64) error { return nil }
	runner.backup = func(context.Context, int, int, func(storesqlite.BackupProgress)) (string, error) {
		return "/tmp/application-v15-before-failed-v16.db", nil
	}
	if _, err := runner.run(t.Context()); !errors.Is(err, want) {
		t.Fatalf("run(failed v16) error = %v, want injected", err)
	}
	assertMigrationVersionAndHistory(t, database, 15, 15)
	if err := database.View(t.Context(), func(_ context.Context, connection *gorm.DB) error {
		for _, table := range []string{"light_index_state", "light_sessions", "light_token_scans", "light_token_daily", "light_token_timed"} {
			if connection.Migrator().HasTable(table) {
				t.Errorf("failed v16 migration left table %q behind", table)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect v16 rollback: %v", err)
	}
}

func seedApplicationSchemaV15(t *testing.T, database *storesqlite.Store) {
	t.Helper()
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = applicationMigrations[:15]
	runner.verifyCurrent = verifyApplicationSchemaV15
	if report, err := runner.run(t.Context()); err != nil || report.TargetVersion != 15 {
		t.Fatalf("seed application schema v15 = %#v, %v", report, err)
	}
	assertMigrationVersionAndHistory(t, database, 15, 15)
}

func TestApplicationSchemaV31AddsLightTokenCounterCheckpoints(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	v30Runner := applicationMigrationRunnerForTest(database)
	v30Runner.catalog = applicationMigrations[:applicationSchemaV30Version]
	v30Runner.verifyCurrent = func(context.Context, *gorm.DB) error { return nil }
	if report, err := v30Runner.run(t.Context()); err != nil || report.TargetVersion != 30 {
		t.Fatalf("seed application schema v30 = %#v, %v", report, err)
	}
	if err := database.Write(t.Context(), func(ctx context.Context, transaction *gorm.DB) error {
		if err := transaction.WithContext(ctx).Exec(`
			INSERT INTO light_index_state (
				state_id, home_path, home_device_id, home_inode, metadata_generation, token_scan_generation,
				token_scan_state, updated_at_ms
			) VALUES (1, '/confirmed-home', '1', 2, 1, 1, 'running', 1000)
		`).Error; err != nil {
			return err
		}
		if err := transaction.WithContext(ctx).Exec(`
			INSERT INTO light_sessions (
				session_id, cwd, rollout_path, created_at_ms, updated_at_ms, metadata_generation,
				active_token_generation, pending_token_generation, scan_state, row_updated_at_ms
			) VALUES (
				'pending-one', '/workspace', '/confirmed-home/sessions/one.jsonl', 100, 200, 1,
				1, 1, 'scanning', 1000
			)
		`).Error; err != nil {
			return err
		}
		return transaction.WithContext(ctx).Exec(`
			INSERT INTO light_token_scans (
				session_id, generation, rollout_path, source_file_id, home_path, home_device_id, home_inode,
				file_device_id, file_inode, file_size_bytes, file_mtime_ns, prefix_bytes, prefix_sha256,
				fingerprint_sha256, parser_version, durable_offset, complete, input_tokens, cached_input_tokens,
				output_tokens, reasoning_tokens, current_model_source, physical_bytes_read, lines_seen,
				candidate_lines, json_decoded, state, updated_at_ms
			) VALUES (
				'pending-one', 1, '/confirmed-home/sessions/one.jsonl', 'codex:test', '/confirmed-home', '1', 2,
				'3', 4, 8192, 100, 4096, 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
				'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
				'codex-token-model-invocation-v3', 4096, 0, 100, 20, 10, 2, 'missing', 4096, 10, 1, 1,
				'building', 1000
			)
		`).Error
	}); err != nil {
		t.Fatalf("seed v30 pending scan: %v", err)
	}

	var backupVersions [2]int
	runner := applicationMigrationRunnerForTest(database)
	runner.spaceCheck = func(context.Context, string, int64) error { return nil }
	runner.backup = func(
		_ context.Context, fromVersion int, targetVersion int, _ func(storesqlite.BackupProgress),
	) (string, error) {
		backupVersions = [2]int{fromVersion, targetVersion}
		return "/tmp/application-v30-before-v31.db", nil
	}
	report, err := runner.run(t.Context())
	if err != nil {
		t.Fatalf("run(v30->v31) error = %v", err)
	}
	if report.FromVersion != 30 || report.TargetVersion != applicationSchemaVersion ||
		!equalInts(report.AppliedVersions, []int{31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50}) || backupVersions != [2]int{30, applicationSchemaVersion} {
		t.Fatalf("migration report = %#v backup=%v", report, backupVersions)
	}
	assertMigrationVersionAndHistory(t, database, applicationSchemaVersion, applicationSchemaVersion)

	repository := storelight.NewRepository(database)
	pending, err := repository.PendingLightTokenScan(t.Context(), "pending-one")
	if err != nil {
		t.Fatalf("PendingLightTokenScan() error = %v", err)
	}
	if pending.State != "building" || pending.Checkpoint.DurableOffset != 4096 ||
		pending.Checkpoint.InputTokens != 100 || pending.Checkpoint.LastRawInputPresent ||
		pending.Checkpoint.LastRawInputTokens != nil || pending.Checkpoint.CounterEpoch != 0 ||
		pending.ParserVersion != "codex-token-model-invocation-v3" {
		t.Fatalf("migrated pending scan = %#v", pending)
	}
	if err := database.View(t.Context(), func(_ context.Context, connection *gorm.DB) error {
		for _, column := range lightTokenCounterCheckpointMigrationColumns {
			if !connection.Migrator().HasColumn(column.model, column.column) {
				t.Errorf("v31 column %s.%s is missing", column.table, column.column)
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect v31 schema: %v", err)
	}
}

func seedApplicationSchemaV16(t *testing.T, database *storesqlite.Store) {
	t.Helper()
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = applicationMigrations[:16]
	runner.verifyCurrent = verifyApplicationSchemaV16
	if report, err := runner.run(t.Context()); err != nil || report.TargetVersion != 16 {
		t.Fatalf("seed application schema v16 = %#v, %v", report, err)
	}
	assertMigrationVersionAndHistory(t, database, 16, 16)
}

func TestApplicationSchemaV40ToV41UpgradesLightTokenSummaryIndexAndAppendStage(t *testing.T) {
	t.Parallel()

	database := openTestDatabase(t)
	runner := applicationMigrationRunnerForTest(database)
	runner.catalog = applicationMigrations[:40]
	runner.verifyCurrent = func(context.Context, *gorm.DB) error { return nil }
	if report, err := runner.run(t.Context()); err != nil || report.TargetVersion != 40 {
		t.Fatalf("seed v40 = %#v, %v", report, err)
	}
	assertMigrationVersionAndHistory(t, database, 40, 40)

	var backupVersions [2]int
	upgrade := applicationMigrationRunnerForTest(database)
	upgrade.spaceCheck = func(context.Context, string, int64) error { return nil }
	upgrade.backup = func(_ context.Context, fromVersion, targetVersion int, _ func(storesqlite.BackupProgress)) (string, error) {
		backupVersions = [2]int{fromVersion, targetVersion}
		return "/tmp/application-v40-before-v41.db", nil
	}
	report, err := upgrade.run(t.Context())
	if err != nil {
		t.Fatalf("run(v40->v41) error = %v", err)
	}
	if report.FromVersion != 40 || report.TargetVersion != applicationSchemaVersion ||
		!equalInts(report.AppliedVersions, []int{41, 42, 43, 44, 45, 46, 47, 48, 49, 50}) || backupVersions != [2]int{40, applicationSchemaVersion} {
		t.Fatalf("v40->v41 report = %#v backup=%v", report, backupVersions)
	}
	assertMigrationVersionAndHistory(t, database, applicationSchemaVersion, applicationSchemaVersion)

	if err := database.View(t.Context(), func(_ context.Context, connection *gorm.DB) error {
		if connection.Migrator().HasIndex("light_token_timed", "idx_light_token_timed_observed") {
			t.Error("redundant index idx_light_token_timed_observed was not dropped in v41")
		}
		if !connection.Migrator().HasIndex("light_token_timed", "idx_light_token_timed_usage_summary") {
			t.Error("upgraded index idx_light_token_timed_usage_summary is missing")
		}
		if !connection.Migrator().HasTable("light_token_append_targets") {
			t.Error("v41 table light_token_append_targets is missing")
		}
		var indexSQL string
		if err := connection.Raw(
			`SELECT sql FROM sqlite_schema WHERE type = 'index' AND name = 'idx_light_token_timed_usage_summary'`,
		).Scan(&indexSQL).Error; err != nil {
			return err
		}
		normalized := storeschema.NormalizeSQL(indexSQL)
		if !strings.Contains(normalized, "model_key") || !strings.Contains(normalized, "model_source") {
			t.Errorf("idx_light_token_timed_usage_summary DDL = %q, want model_key and model_source", indexSQL)
		}
		return nil
	}); err != nil {
		t.Fatalf("inspect v41 schema: %v", err)
	}
}
