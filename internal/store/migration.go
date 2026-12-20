package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	storeretention "github.com/SisyphusSQ/codex-pulse/internal/store/retention"
	storeschema "github.com/SisyphusSQ/codex-pulse/internal/store/schema"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

const (
	applicationSchemaV1Version  = 1
	applicationSchemaV2Version  = 2
	applicationSchemaV3Version  = 3
	applicationSchemaV4Version  = 4
	applicationSchemaV5Version  = 5
	applicationSchemaV6Version  = 6
	applicationSchemaV7Version  = 7
	applicationSchemaV8Version  = 8
	applicationSchemaV9Version  = 9
	applicationSchemaV10Version = 10
	applicationSchemaV11Version = 11
	applicationSchemaV12Version = 12
	applicationSchemaV13Version = 13
	applicationSchemaV14Version = 14
	applicationSchemaV15Version = 15
	applicationSchemaV16Version = 16
	applicationSchemaV17Version = 17
	applicationSchemaV18Version = 18
	applicationSchemaV19Version = 19
	applicationSchemaV20Version = 20
	applicationSchemaV21Version = 21
	applicationSchemaV22Version = 22
	applicationSchemaV23Version = 23
	applicationSchemaV24Version = 24
	applicationSchemaV25Version = 25
	applicationSchemaV26Version = 26
	applicationSchemaV27Version = 27
	applicationSchemaV28Version = 28
	applicationSchemaV29Version = 29
	applicationSchemaV30Version = 30
	applicationSchemaV31Version = 31
	applicationSchemaV32Version = 32
	applicationSchemaV33Version = 33
	applicationSchemaV34Version = 34
	applicationSchemaV35Version = 35
	applicationSchemaV36Version = 36
	applicationSchemaV37Version = 37
	applicationSchemaV38Version = 38
	applicationSchemaV39Version = 39
	applicationSchemaV40Version = 40
	applicationSchemaV41Version = 41
	applicationSchemaV42Version = 42
	applicationSchemaV43Version = 43
	applicationSchemaV44Version = 44
	applicationSchemaV45Version = 45
	applicationSchemaV46Version = 46
	applicationSchemaV47Version = 47
	applicationSchemaV48Version = 48
	applicationSchemaV49Version = 49
	applicationSchemaV50Version = 50
	applicationSchemaVersion    = applicationSchemaV50Version
)

// ApplicationSchemaVersion 返回当前二进制支持的 schema，不访问数据库。
func ApplicationSchemaVersion() int { return applicationSchemaVersion }

var (
	// ErrMigrationContract 表示本地 migration history、checksum 或版本状态不自洽。
	ErrMigrationContract = errors.New("migration contract mismatch")
	// ErrMigrationNewer 表示数据库版本高于当前二进制可理解的 catalog。
	ErrMigrationNewer = errors.New("database schema is newer than this application")
)

type schemaMigrationModel struct {
	Version     int    `gorm:"column:version;primaryKey"`
	Name        string `gorm:"column:name"`
	Checksum    string `gorm:"column:checksum"`
	AppliedAtMS int64  `gorm:"column:applied_at_ms"`
}

func (schemaMigrationModel) TableName() string { return "schema_migrations" }

var migrationSchemaObjects = []storeschema.Object{
	{
		ObjectType: "table",
		Name:       "schema_migrations",
		Statement: `CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY CHECK (version > 0),
			name TEXT NOT NULL CHECK (length(name) > 0),
			checksum TEXT NOT NULL CHECK (length(checksum) = 64 AND checksum NOT GLOB '*[^0-9a-f]*'),
			applied_at_ms INTEGER NOT NULL CHECK (applied_at_ms >= 0)
		) STRICT`,
	},
}

type migrationDefinition struct {
	version  int
	name     string
	checksum string
	apply    func(context.Context, *gorm.DB) error
}

var applicationMigrations = []migrationDefinition{
	{
		version: applicationSchemaV1Version,
		name:    "initial-application-schema",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := ensureApplicationSchemaV1(ctx, transaction); err != nil {
				return err
			}
			return storeschema.EnsureObjects(ctx, transaction, runtimeSchemaObjects)
		},
	},
	{
		version: applicationSchemaV2Version,
		name:    "retention-query-indexes",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, storeretention.SchemaObjects())
		},
	},
	{
		version: applicationSchemaV3Version,
		name:    "incremental-ingest-checkpoints",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := rebuildTurnTablesForV3(ctx, transaction); err != nil {
				return err
			}
			return storeschema.EnsureObjects(ctx, transaction, ingestSchemaObjects)
		},
	},
	{
		version: applicationSchemaV4Version,
		name:    "session-project-model-attribution",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := storeschema.EnsureObjects(ctx, transaction, attributionSchemaObjects); err != nil {
				return err
			}
			_, err := recomputeAttributionsInTransaction(ctx, transaction, nil)
			return err
		},
	},
	{
		version: applicationSchemaV5Version,
		name:    "pricing-cost-daily-rollup",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, costSchemaObjects)
		},
	},
	{
		version: applicationSchemaV6Version,
		name:    "bootstrap-plan-and-job-facts",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, bootstrapSchemaObjects)
		},
	},
	{
		version: applicationSchemaV7Version,
		name:    "live-backfill-scheduler",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, schedulerSchemaObjects)
		},
	},
	{
		version: applicationSchemaV8Version,
		name:    "scheduler-lifecycle-and-retry",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, lifecycleSchemaObjects)
		},
	},
	{
		version: applicationSchemaV9Version,
		name:    "local-jsonl-quota-observations",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, quotaSchemaObjects)
		},
	},
	{
		version: applicationSchemaV10Version,
		name:    "online-source-failure-metrics",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return addSourceFailureColumns(ctx, transaction, len(sourceFailureMigrationColumns))
		},
	},
	{
		version: applicationSchemaV11Version,
		name:    "quota-window-arbitration-projection",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := storeschema.EnsureObjects(ctx, transaction, quotaProjectionSchemaObjects); err != nil {
				return err
			}
			return rebuildQuotaProjectionDuringMigration(ctx, transaction)
		},
	},
	{
		version: applicationSchemaV12Version,
		name:    "reset-credits-and-quota-scheduling",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, quotaScheduleSchemaObjects)
		},
	},
	{
		version: applicationSchemaV13Version,
		name:    "app-runtime-metrics",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := addMetricsMigrationColumns(ctx, transaction); err != nil {
				return err
			}
			if err := backfillInterruptedResumeConsumption(ctx, transaction); err != nil {
				return err
			}
			return storeschema.EnsureObjects(ctx, transaction, metricsSchemaObjects)
		},
	},
	{
		version: applicationSchemaV14Version,
		name:    "health-evaluator-events",
		apply:   rebuildHealthEventsForV14,
	},
	{
		version: applicationSchemaV15Version,
		name:    "quota-projection-performance-index",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, quotaPerformanceSchemaObjects)
		},
	},
	{
		version: applicationSchemaV16Version,
		name:    "lightweight-session-token-index",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, storelight.SchemaObjects())
		},
	},
	{
		version: applicationSchemaV17Version,
		name:    "lightweight-model-attribution",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return addMigrationColumns(ctx, transaction, "light model", lightModelMigrationColumns)
		},
	},
	{
		version: applicationSchemaV18Version,
		name:    "project-identity-rule-v2",
		apply:   migrateProjectIdentityRuleV2,
	},
	{
		version: applicationSchemaV19Version,
		name:    "quota-limit-display-name",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return addMigrationColumns(ctx, transaction, "quota limit name", quotaLimitNameMigrationColumns)
		},
	},
	{
		version: applicationSchemaV20Version,
		name:    "lightweight-tool-skill-invocations",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, storelight.InvocationSchemaObjects())
		},
	},
	{
		version: applicationSchemaV21Version,
		name:    "lightweight-token-usage-summary-index",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, storelight.UsageSummarySchemaObjects())
		},
	},
	{
		version: applicationSchemaV22Version,
		name:    "cursor-provider-snapshots",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, cursorProviderSchemaObjects)
		},
	},
	{
		version: applicationSchemaV23Version,
		name:    "cursor-dashboard-snapshots",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			if err := migrateCursorProviderSourcesForV23(ctx, transaction); err != nil {
				return err
			}
			return storeschema.EnsureObjects(ctx, transaction, cursorDashboardV23SchemaObjects)
		},
	},
	{
		version: applicationSchemaV24Version,
		name:    "cursor-dashboard-billing-summary",
		apply:   migrateCursorDashboardBillingForV24,
	},
	{
		version: applicationSchemaV25Version,
		name:    "cursor-session-presentation-metadata",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return addMigrationColumns(ctx, transaction, "cursor session metadata", cursorSessionMetadataMigrationColumns)
		},
	},
	{
		version: applicationSchemaV26Version,
		name:    "cursor-dashboard-quota-history",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, cursorDashboardQuotaV26SchemaObjects)
		},
	},
	{
		version: applicationSchemaV27Version,
		name:    "grok-independent-provider",
		apply:   migrateGrokProviderForV27,
	},
	{
		version: applicationSchemaV28Version,
		name:    "api-subscription-balance-history",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, apiSubscriptionSchemaObjects)
		},
	},
	{
		version: applicationSchemaV29Version,
		name:    "api-subscription-quota-history",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, apiSubscriptionQuotaSchemaObjects)
		},
	},
	{
		version: applicationSchemaV30Version,
		name:    "cursor-dashboard-grok-bot-quota",
		apply:   migrateCursorDashboardGrokBotQuotaForV30,
	},
	{
		version: applicationSchemaV31Version,
		name:    "lightweight-token-counter-epochs",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return addMigrationColumns(ctx, transaction, "light token counter checkpoint", lightTokenCounterCheckpointMigrationColumns)
		},
	},
	{
		version: applicationSchemaV32Version,
		name:    codexAccountBindingMigrationName,
		apply:   migrateCodexAccountBindingForV32,
	},
	{
		version: applicationSchemaV33Version,
		name:    codexSubscriptionAccountsMigrationName,
		apply:   migrateCodexSubscriptionAccountsForV33,
	},
	{
		version: applicationSchemaV34Version,
		name:    quotaHistoryAssociationMigrationName,
		apply:   migrateQuotaHistoryAssociationForV34,
	},
	{
		version: applicationSchemaV35Version,
		name:    "lightweight-session-throughput",
		apply: func(ctx context.Context, transaction *gorm.DB) error {
			return storeschema.EnsureObjects(ctx, transaction, storelight.ThroughputSchemaObjects())
		},
	},
	{version: applicationSchemaV36Version, name: "dsh-local-facts", apply: migrateDSHForV36},
	{version: applicationSchemaV37Version, name: "dsh-session-titles", apply: migrateDSHTitlesForV37},
	{version: applicationSchemaV38Version, name: "quota-refresh-server-fence", apply: migrateQuotaRefreshFenceForV38},
	{version: applicationSchemaV39Version, name: "codex-paid-credits", apply: func(ctx context.Context, transaction *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, transaction, paidCreditSchemaObjects)
	}},
	{version: applicationSchemaV40Version, name: "agy-local-facts", apply: migrateAGYForV40},
	{version: applicationSchemaV41Version, name: "light-token-index-and-append-stage", apply: migrateLightIndexForV41},
	{version: applicationSchemaV42Version, name: "dsh-missing-usage-requests", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, dshMissingUsageObjects)
	}},
	{version: applicationSchemaV43Version, name: "agy-capacity-catalog", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, agyCapacityObjects)
	}},
	{version: applicationSchemaV44Version, name: "opencode-local-usage", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, openCodeSchemaObjects)
	}},

	{version: applicationSchemaV45Version, name: "codex-spawn-lineage", apply: func(ctx context.Context, tx *gorm.DB) error {
		if err := tx.WithContext(ctx).Exec(storelight.AddParentColumn).Error; err != nil {
			return err
		}
		if err := tx.WithContext(ctx).Exec(storelight.AddInclusiveColumn).Error; err != nil {
			return err
		}
		return storeschema.EnsureObjects(ctx, tx, storelight.SpawnIndexes())
	}},
	{version: applicationSchemaV46Version, name: "codex-owned-usage", apply: func(ctx context.Context, tx *gorm.DB) error {
		return tx.WithContext(ctx).Exec(storelight.AddPriorColumn).Error
	}},
	{version: applicationSchemaV47Version, name: "quota-revisions-and-reporting-indexes", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, quotaRevisionObjects)
	}},
	{version: applicationSchemaV48Version, name: "opencode-unknown-usage-index", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, openCodeUnknownUsageObjects)
	}},
	{version: applicationSchemaV49Version, name: "incremental-codex-export", apply: func(ctx context.Context, tx *gorm.DB) error {
		return storeschema.EnsureObjects(ctx, tx, incrementalExportObjects)
	}},
	{version: applicationSchemaV50Version, name: "codex-session-origin", apply: func(ctx context.Context, tx *gorm.DB) error {
		if err := tx.WithContext(ctx).Exec(storelight.AddOriginColumn).Error; err != nil {
			return err
		}
		return storeschema.EnsureObjects(ctx, tx, originObjects)
	}},
}

func init() {
	for index := range applicationMigrations {
		applicationMigrations[index].checksum = applicationSchemaChecksum(applicationMigrations[index].version)
	}
}

type columnMigration struct {
	model      any
	field      string
	table      string
	column     string
	definition string
	rawDDL     bool
}

func addMigrationColumns(
	ctx context.Context,
	transaction *gorm.DB,
	label string,
	columns []columnMigration,
) error {
	if transaction == nil {
		return fmt.Errorf("%w: invalid %s migration database", ErrMigrationContract, label)
	}
	database := transaction.WithContext(ctx)
	for _, column := range columns {
		if database.Migrator().HasColumn(column.model, column.column) {
			continue
		}
		var err error
		if column.rawDDL {
			statement := "ALTER TABLE " + column.table + " ADD COLUMN `" + column.column + "` " + column.definition
			err = database.Exec(statement).Error
		} else {
			err = database.Migrator().AddColumn(column.model, column.field)
		}
		if err != nil {
			return fmt.Errorf("%w: add %s.%s: %v", ErrMigrationContract, column.table, column.column, err)
		}
	}
	return nil
}

func verifyMigrationColumns(transaction *gorm.DB, columnGroups ...[]columnMigration) error {
	for _, columns := range columnGroups {
		for _, column := range columns {
			if !transaction.Migrator().HasColumn(column.model, column.column) {
				return fmt.Errorf("%w: missing column %s.%s", storeschema.ErrContract, column.table, column.column)
			}
		}
	}
	return nil
}

var sourceFailureMigrationColumns = []columnMigration{
	{
		model: &sourceStateModel{}, field: "LastFailureCode", table: "source_state", column: "last_failure_code",
		definition: "TEXT CHECK nullable allowlisted source failure code",
	},
	{
		model: &sourceAttemptModel{}, field: "FailureCode", table: "source_attempts", column: "failure_code",
		definition: "TEXT CHECK nullable allowlisted source failure code",
	},
	{
		model: &sourceAttemptModel{}, field: "AttemptCount", table: "source_attempts", column: "attempt_count",
		definition: "INTEGER NOT NULL DEFAULT 1 CHECK 0..3",
	},
	{
		model: &sourceAttemptModel{}, field: "ResponseBytes", table: "source_attempts", column: "response_bytes",
		definition: "INTEGER NOT NULL DEFAULT 0 CHECK >=0",
	},
	{
		model: &sourceAttemptModel{}, field: "RetryAtMS", table: "source_attempts", column: "retry_at_ms",
		definition: "INTEGER CHECK nullable or >= finished_at_ms",
	},
}

func addSourceFailureColumns(ctx context.Context, transaction *gorm.DB, limit int) error {
	if limit < 0 || limit > len(sourceFailureMigrationColumns) {
		return fmt.Errorf("%w: invalid source failure migration boundary", ErrMigrationContract)
	}
	return addMigrationColumns(ctx, transaction, "source failure", sourceFailureMigrationColumns[:limit])
}

func verifySourceFailureColumns(transaction *gorm.DB) error {
	return verifyMigrationColumns(transaction, sourceFailureMigrationColumns)
}

var metricsMigrationColumns = []columnMigration{{
	model: &jobRunModel{}, field: "ResumeConsumedByJobID", table: "job_runs",
	column:     "resume_consumed_by_job_id",
	definition: "TEXT CHECK nullable or interrupted parent consumed by one distinct job ID",
}}

func addMetricsMigrationColumns(ctx context.Context, transaction *gorm.DB) error {
	return addMigrationColumns(ctx, transaction, "metrics", metricsMigrationColumns)
}

func backfillInterruptedResumeConsumption(ctx context.Context, transaction *gorm.DB) error {
	resumedJobID := transaction.Session(&gorm.Session{NewDB: true}).Table("job_runs AS resumed_jobs").
		Select("MIN(resumed_jobs.job_id)").Where("resumed_jobs.resume_of_job_id = job_runs.job_id")
	resumedJobReference := transaction.Session(&gorm.Session{NewDB: true}).Table("job_runs AS resumed_jobs").
		Select("1").Where("resumed_jobs.resume_of_job_id = job_runs.job_id")
	result := transaction.WithContext(ctx).Model(&jobRunModel{}).
		Where("state = ? AND resume_consumed_by_job_id IS NULL AND EXISTS (?)", JobInterrupted, resumedJobReference).
		UpdateColumn("resume_consumed_by_job_id", resumedJobID)
	if result.Error != nil {
		return fmt.Errorf("%w: backfill interrupted resume consumption: %v", ErrMigrationContract, result.Error)
	}
	return nil
}

func verifyMetricsMigrationColumns(transaction *gorm.DB) error {
	return verifyMigrationColumns(transaction, metricsMigrationColumns)
}

var lightModelMigrationColumns = []columnMigration{
	{
		model: &lightTokenScanMigrationModel{}, field: "CurrentModelKey", table: "light_token_scans",
		column: "current_model_key", definition: "TEXT nullable normalized model key up to 128 characters",
	},
	{
		model: &lightTokenScanMigrationModel{}, field: "CurrentModelSource", table: "light_token_scans",
		column: "current_model_source", definition: "TEXT NOT NULL default missing allowlisted model attribution source",
	},
	{
		model: &lightTokenTimedMigrationModel{}, field: "ModelKey", table: "light_token_timed",
		column: "model_key", definition: "TEXT nullable normalized model key up to 128 characters",
	},
	{
		model: &lightTokenTimedMigrationModel{}, field: "ModelSource", table: "light_token_timed",
		column: "model_source", definition: "TEXT NOT NULL default missing allowlisted model attribution source",
	},
}

func verifyLightModelAttributionColumns(transaction *gorm.DB) error {
	return verifyMigrationColumns(transaction, lightModelMigrationColumns)
}

var lightTokenCounterCheckpointMigrationColumns = []columnMigration{
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawInputTokens", table: "light_token_scans",
		column: "last_raw_input_tokens", definition: "INTEGER nullable last observed raw input counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawInputPresent", table: "light_token_scans",
		column: "last_raw_input_present", definition: "INTEGER NOT NULL default 0 presence flag for last raw input counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawCachedInputTokens", table: "light_token_scans",
		column: "last_raw_cached_input_tokens", definition: "INTEGER nullable last observed raw cached input counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawCachedInputPresent", table: "light_token_scans",
		column: "last_raw_cached_input_present", definition: "INTEGER NOT NULL default 0 presence flag for last raw cached input counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawOutputTokens", table: "light_token_scans",
		column: "last_raw_output_tokens", definition: "INTEGER nullable last observed raw output counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawOutputPresent", table: "light_token_scans",
		column: "last_raw_output_present", definition: "INTEGER NOT NULL default 0 presence flag for last raw output counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawReasoningTokens", table: "light_token_scans",
		column: "last_raw_reasoning_tokens", definition: "INTEGER nullable last observed raw reasoning counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "LastRawReasoningPresent", table: "light_token_scans",
		column: "last_raw_reasoning_present", definition: "INTEGER NOT NULL default 0 presence flag for last raw reasoning counter",
	},
	{
		model: &lightTokenCounterCheckpointMigrationModel{}, field: "CounterEpoch", table: "light_token_scans",
		column: "counter_epoch", definition: "INTEGER NOT NULL default 0 session counter epoch",
	},
}

var quotaLimitNameMigrationColumns = []columnMigration{{
	model: &quotaObservationModel{}, field: "LimitName", table: "quota_observations",
	column: "limit_name", definition: "TEXT nullable display name between 1 and 512 characters",
}}

// MigrationReport 描述本次启动观察到并应用的版本事实。
type MigrationReport struct {
	FromVersion     int
	TargetVersion   int
	AppliedVersions []int
	BackupPath      string
}

type migrationRunner struct {
	repository    *Repository
	catalog       []migrationDefinition
	now           func() time.Time
	verifyCurrent func(context.Context, *gorm.DB) error
	spaceCheck    func(context.Context, string, int64) error
	backup        func(context.Context, int, int, func(storesqlite.BackupProgress)) (string, error)
	observe       func(MigrationProgress)
}

// MigrateApplicationSchema 校验 append-only history，并原子应用全部 pending migration。
// 它是启动期 bootstrap 契约：调用方必须在 Open 后、Store 暴露给任何 runtime
// reader/writer 之前执行。运行期维护不得直接调用；未来若需要在线 migration，必须先由
// 上层建立可证明的排空与独占协议。
func (repository *Repository) MigrateApplicationSchema(ctx context.Context) (MigrationReport, error) {
	now := time.Now
	if repository != nil && repository.quotaNow != nil {
		now = repository.quotaNow
	}
	runner := migrationRunner{
		repository:    repository,
		catalog:       applicationMigrationCatalog(),
		now:           now,
		verifyCurrent: applicationMigrationVerifier(),
		spaceCheck:    ensureMigrationBackupSpace,
		backup: func(
			ctx context.Context,
			_ int,
			targetVersion int,
			observe func(storesqlite.BackupProgress),
		) (string, error) {
			return defaultMigrationBackup(ctx, repository.database, targetVersion, now(), observe)
		},
	}
	return runner.run(ctx)
}

func (runner migrationRunner) run(ctx context.Context) (MigrationReport, error) {
	if runner.repository == nil || runner.repository.database == nil {
		return MigrationReport{}, ErrInvalidRepository
	}
	targetVersion, err := validateMigrationCatalog(runner.catalog)
	if err != nil {
		return MigrationReport{}, migrationFailure(
			MigrationStageCatalog, MigrationCodeCatalogInvalid, MigrationReport{}, 0, err,
		)
	}
	if runner.now == nil {
		runner.now = time.Now
	}
	report := MigrationReport{TargetVersion: targetVersion}
	runner.emit(MigrationProgress{Stage: MigrationStageInspect, TargetVersion: targetVersion})
	preflight, hasUserSchema, err := runner.preflight(ctx, targetVersion)
	report.FromVersion = preflight.version
	if err != nil {
		return report, migrationFailure(
			MigrationStageInspect, migrationInspectCode(err), report, 0, err,
		)
	}
	if preflight.version < targetVersion && hasUserSchema {
		requiredBytes, err := migrationBackupRequiredBytes(runner.repository.database.Config().Path)
		if err != nil {
			return report, migrationFailure(
				MigrationStageSpace, MigrationCodeSpaceCheckFailed, report, 0, err,
			)
		}
		runner.emit(MigrationProgress{
			Stage: MigrationStageSpace, CurrentVersion: report.FromVersion, TargetVersion: targetVersion,
		})
		if runner.spaceCheck == nil {
			err := fmt.Errorf("%w: required backup has no space checker", ErrMigrationContract)
			return report, migrationFailure(
				MigrationStageSpace, MigrationCodeSpaceCheckFailed, report, 0, err,
			)
		}
		if err := runner.spaceCheck(ctx, runner.repository.database.Config().Path, requiredBytes); err != nil {
			return report, migrationFailure(
				MigrationStageSpace, migrationSpaceCode(err), report, 0, err,
			)
		}
		if runner.backup == nil {
			err := fmt.Errorf("%w: required backup has no hook", ErrMigrationContract)
			return report, migrationFailure(
				MigrationStageBackup, MigrationCodeBackupFailed, report, 0, err,
			)
		}
		runner.emit(MigrationProgress{
			Stage: MigrationStageBackup, CurrentVersion: report.FromVersion, TargetVersion: targetVersion,
		})
		backupPath, err := runner.backup(
			ctx, preflight.version, targetVersion,
			func(progress storesqlite.BackupProgress) {
				runner.emit(MigrationProgress{
					Stage: MigrationStageBackup, CurrentVersion: report.FromVersion,
					TargetVersion: targetVersion, CopiedPages: progress.CopiedPages,
					RemainingPages: progress.RemainingPages, TotalPages: progress.TotalPages,
				})
			},
		)
		if err != nil {
			return report, migrationFailure(
				MigrationStageBackup, MigrationCodeBackupFailed, report, 0, err,
			)
		}
		if backupPath == "" {
			err := fmt.Errorf("%w: backup hook returned an empty path", ErrMigrationContract)
			return report, migrationFailure(
				MigrationStageBackup, MigrationCodeBackupFailed, report, 0, err,
			)
		}
		report.BackupPath = backupPath
	}
	var pendingApplied []int
	failedStage := MigrationStageInspect
	failedVersion := 0
	err = runner.repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		state, err := inspectMigrationState(ctx, transaction)
		if err != nil {
			return err
		}
		report.FromVersion = state.version
		if err := validateMigrationState(state, runner.catalog, targetVersion); err != nil {
			return err
		}
		if state.version == targetVersion {
			if runner.verifyCurrent != nil {
				failedStage = MigrationStageVerify
				runner.emit(MigrationProgress{
					Stage: MigrationStageVerify, CurrentVersion: state.version, TargetVersion: targetVersion,
				})
				return runner.verifyCurrent(ctx, transaction)
			}
			return nil
		}

		failedStage = MigrationStageApply
		if err := storeschema.EnsureObjects(ctx, transaction, migrationSchemaObjects); err != nil {
			return fmt.Errorf("%w: create migration ledger: %v", ErrMigrationContract, err)
		}
		appliedAtMS := runner.now().UnixMilli()
		migrationContext := context.WithValue(ctx, quotaMigrationEvaluationTimeKey{}, appliedAtMS)
		for _, migration := range runner.catalog[state.version:] {
			failedStage = MigrationStageApply
			failedVersion = migration.version
			runner.emit(MigrationProgress{
				Stage: MigrationStageApply, CurrentVersion: state.version,
				TargetVersion: targetVersion, Version: migration.version,
			})
			if err := migration.apply(migrationContext, transaction); err != nil {
				return fmt.Errorf("apply migration %d %q: %w", migration.version, migration.name, err)
			}
			history := schemaMigrationModel{
				Version: migration.version, Name: migration.name, Checksum: migration.checksum,
				AppliedAtMS: appliedAtMS,
			}
			if err := transaction.WithContext(ctx).Create(&history).Error; err != nil {
				return fmt.Errorf("%w: append version %d: %v", ErrMigrationContract, migration.version, err)
			}
			pendingApplied = append(pendingApplied, migration.version)
		}
		// user_version 不支持参数绑定；targetVersion 来自已验证的进程内 catalog。
		if err := transaction.WithContext(ctx).
			Exec("PRAGMA user_version = " + strconv.Itoa(targetVersion)).Error; err != nil {
			return fmt.Errorf("%w: advance user_version: %v", ErrMigrationContract, err)
		}
		if runner.verifyCurrent != nil {
			failedStage = MigrationStageVerify
			failedVersion = 0
			runner.emit(MigrationProgress{
				Stage: MigrationStageVerify, CurrentVersion: targetVersion, TargetVersion: targetVersion,
			})
			return runner.verifyCurrent(ctx, transaction)
		}
		return nil
	})
	if err != nil {
		code := MigrationCodeApplyFailed
		if failedStage == MigrationStageInspect {
			code = migrationInspectCode(err)
		} else if failedStage == MigrationStageVerify {
			code = MigrationCodeVerifyFailed
		}
		return report, migrationFailure(failedStage, code, report, failedVersion, err)
	}
	report.AppliedVersions = append(report.AppliedVersions, pendingApplied...)
	runner.emit(MigrationProgress{
		Stage: MigrationStageComplete, CurrentVersion: targetVersion, TargetVersion: targetVersion,
	})
	return report, nil
}

func (runner migrationRunner) emit(progress MigrationProgress) {
	if runner.observe != nil {
		runner.observe(progress)
	}
}

func migrationInspectCode(err error) string {
	if errors.Is(err, ErrMigrationNewer) {
		return MigrationCodeNewerSchema
	}
	if errors.Is(err, ErrMigrationContract) {
		return MigrationCodeHistoryDrift
	}
	return MigrationCodeInspectFailed
}

func migrationSpaceCode(err error) string {
	if errors.Is(err, storesqlite.ErrDiskFull) {
		return MigrationCodeInsufficientSpace
	}
	return MigrationCodeSpaceCheckFailed
}

func (runner migrationRunner) preflight(
	ctx context.Context,
	targetVersion int,
) (migrationState, bool, error) {
	var state migrationState
	var hasUserSchema bool
	err := runner.repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		var err error
		state, err = inspectMigrationState(ctx, connection)
		if err != nil {
			return err
		}
		if err := validateMigrationState(state, runner.catalog, targetVersion); err != nil {
			return err
		}
		tables, err := connection.WithContext(ctx).Migrator().GetTables()
		if err != nil {
			return fmt.Errorf("%w: list existing tables: %v", ErrMigrationContract, err)
		}
		for _, table := range tables {
			if table != (schemaMigrationModel{}).TableName() && !strings.HasPrefix(table, "sqlite_") {
				hasUserSchema = true
				break
			}
		}
		return nil
	})
	return state, hasUserSchema, err
}

type migrationState struct {
	version      int
	ledgerExists bool
	history      []schemaMigrationModel
}

func inspectMigrationState(ctx context.Context, transaction *gorm.DB) (migrationState, error) {
	var state migrationState
	if err := transaction.WithContext(ctx).Raw(`PRAGMA user_version`).Row().Scan(&state.version); err != nil {
		return migrationState{}, fmt.Errorf("%w: read user_version: %v", ErrMigrationContract, err)
	}
	state.ledgerExists = transaction.Migrator().HasTable(&schemaMigrationModel{})
	if !state.ledgerExists {
		return state, nil
	}
	validLedger, err := storeschema.VerifyObject(ctx, transaction, migrationSchemaObjects[0])
	if err != nil || !validLedger {
		return migrationState{}, fmt.Errorf("%w: invalid migration ledger: %v", ErrMigrationContract, err)
	}
	if err := transaction.WithContext(ctx).Order("version").Find(&state.history).Error; err != nil {
		return migrationState{}, fmt.Errorf("%w: read migration history: %v", ErrMigrationContract, err)
	}
	return state, nil
}

func validateMigrationCatalog(catalog []migrationDefinition) (int, error) {
	if len(catalog) == 0 {
		return 0, fmt.Errorf("%w: migration catalog is empty", ErrMigrationContract)
	}
	for index, migration := range catalog {
		expectedVersion := index + 1
		if migration.version != expectedVersion {
			return 0, fmt.Errorf(
				"%w: catalog version %d, want %d", ErrMigrationContract, migration.version, expectedVersion,
			)
		}
		if migration.name == "" || migration.apply == nil || !validMigrationChecksum(migration.checksum) {
			return 0, fmt.Errorf("%w: invalid descriptor at version %d", ErrMigrationContract, migration.version)
		}
	}
	return catalog[len(catalog)-1].version, nil
}

func validMigrationChecksum(checksum string) bool {
	if len(checksum) != sha256.Size*2 {
		return false
	}
	for _, character := range checksum {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return false
		}
	}
	return true
}

func validateMigrationState(
	state migrationState,
	catalog []migrationDefinition,
	targetVersion int,
) error {
	if state.version > targetVersion {
		return fmt.Errorf("%w: database=%d catalog=%d", ErrMigrationNewer, state.version, targetVersion)
	}
	if !state.ledgerExists {
		if state.version != 0 {
			return fmt.Errorf("%w: user_version=%d without ledger", ErrMigrationContract, state.version)
		}
		return nil
	}
	for _, history := range state.history {
		if history.Version > targetVersion {
			return fmt.Errorf(
				"%w: history version=%d catalog=%d",
				ErrMigrationNewer, history.Version, targetVersion,
			)
		}
	}
	if len(state.history) != state.version {
		return fmt.Errorf(
			"%w: user_version=%d history_count=%d",
			ErrMigrationContract, state.version, len(state.history),
		)
	}
	for index, history := range state.history {
		expectedVersion := index + 1
		if history.Version != expectedVersion || expectedVersion > len(catalog) {
			return fmt.Errorf("%w: non-contiguous history at version %d", ErrMigrationContract, history.Version)
		}
		expected := catalog[index]
		if history.Name != expected.name || history.Checksum != expected.checksum {
			return fmt.Errorf("%w: history drift at version %d", ErrMigrationContract, history.Version)
		}
	}
	return nil
}

func verifyApplicationSchema(ctx context.Context, transaction *gorm.DB) error {
	for _, objects := range [][]storeschema.Object{
		migrationSchemaObjects, coreSchemaObjects, currentRuntimeSchemaObjects(), storeretention.SchemaObjects(),
		ingestSchemaObjects, attributionSchemaObjects, costSchemaObjects, bootstrapSchemaObjects,
		schedulerSchemaObjects, lifecycleSchemaObjects,
		currentQuotaSchemaObjects(), quotaProjectionSchemaObjectsV32, quotaScheduleSchemaObjectsV32,
		currentAccountBindingSchemaObjects(),
		metricsSchemaObjects, quotaPerformanceSchemaObjects, quotaRevisionObjects, openCodeUnknownUsageObjects, incrementalExportObjects, originObjects,
		storelight.CurrentSchemaObjects(),
		currentAGYProviderSchemaObjects(),
		dshMissingUsageObjects, agyCapacityObjects,
		openCodeSchemaObjects,
		cursorDashboardSchemaObjects,
		cursorDashboardQuotaSchemaObjects,
		apiSubscriptionSchemaObjects,
		apiSubscriptionQuotaSchemaObjects,
		codexSubscriptionSchemaObjects,
		quotaHistoryAssociationSchemaObjects,
		paidCreditSchemaObjects,
	} {
		for _, object := range objects {
			exists, err := storeschema.VerifyObject(ctx, transaction, object)
			if err != nil {
				return err
			}
			if !exists {
				return fmt.Errorf("%w: missing %s %q", storeschema.ErrContract, object.ObjectType, object.Name)
			}
		}
	}
	if err := verifyMigrationColumns(
		transaction,
		sourceFailureMigrationColumns,
		metricsMigrationColumns,
		lightModelMigrationColumns,
		quotaLimitNameMigrationColumns,
		cursorSessionMetadataMigrationColumns,
		lightTokenCounterCheckpointMigrationColumns,
	); err != nil {
		return err
	}
	var redundantIndex int64
	if err := transaction.WithContext(ctx).
		Raw(`SELECT COUNT(*) FROM sqlite_schema WHERE type = 'index' AND name = 'idx_light_token_timed_observed'`).
		Scan(&redundantIndex).Error; err != nil {
		return err
	}
	if redundantIndex != 0 {
		return fmt.Errorf("%w: redundant index idx_light_token_timed_observed still exists", storeschema.ErrContract)
	}
	return nil
}

func migrateLightIndexForV41(ctx context.Context, transaction *gorm.DB) error {
	database := transaction.WithContext(ctx)
	for _, statement := range []string{
		"DROP INDEX IF EXISTS idx_light_token_timed_observed",
		"DROP INDEX IF EXISTS idx_light_token_timed_usage_summary",
	} {
		if err := database.Exec(statement).Error; err != nil {
			return err
		}
	}
	return storeschema.EnsureObjects(ctx, database, storelight.V41SchemaObjects())
}

func runtimeSchemaObjectsThroughV12() []storeschema.Object {
	objects := append([]storeschema.Object(nil), runtimeSchemaObjects...)
	for index := range objects {
		switch objects[index].Name {
		case "source_state":
			objects[index].Statement = appendSQLiteMigratedColumns(
				objects[index].Statement,
				"\n\t\tCHECK (last_success_at_ms",
				"`last_failure_code` TEXT CHECK (last_failure_code IS NULL OR last_failure_code IN ('network_unavailable','timeout','auth_required','http_429','server_error','schema_incompatible','cancelled'))",
			)
		case "source_attempts":
			objects[index].Statement = appendSQLiteMigratedColumns(
				objects[index].Statement,
				"\n\t\tCHECK ((outcome",
				"`failure_code` TEXT CHECK (failure_code IS NULL OR failure_code IN ('network_unavailable','timeout','auth_required','http_429','server_error','schema_incompatible','cancelled'))",
				"`attempt_count` INTEGER NOT NULL DEFAULT 1 CHECK (attempt_count BETWEEN 0 AND 3)",
				"`response_bytes` INTEGER NOT NULL DEFAULT 0 CHECK (response_bytes >= 0)",
				"`retry_at_ms` INTEGER CHECK (retry_at_ms IS NULL OR retry_at_ms >= finished_at_ms)",
			)
		}
	}
	return objects
}

func runtimeSchemaObjectsThroughV14() []storeschema.Object {
	objects := runtimeSchemaObjectsThroughV13()
	for index := range objects {
		if objects[index].Name == "health_events" {
			objects[index] = healthEventsSchemaObjectV14(objects[index])
		}
	}
	return objects
}

func currentRuntimeSchemaObjects() []storeschema.Object {
	objects := runtimeSchemaObjectsThroughV14()
	for index := range objects {
		if objects[index].Name == "source_attempts" {
			objects[index].Statement = appendSQLiteMigratedColumns(
				objects[index].Statement,
				"\n\t\tCHECK ((outcome",
				"`binding_generation` INTEGER NOT NULL DEFAULT 0 CHECK (binding_generation >= 0)",
			)
		}
	}
	return objects
}

func runtimeSchemaObjectsThroughV13() []storeschema.Object {
	objects := runtimeSchemaObjectsThroughV12()
	for index := range objects {
		if objects[index].Name == "job_runs" {
			objects[index].Statement = appendSQLiteMigratedColumns(
				objects[index].Statement,
				"\n\t\tCHECK (progress_current",
				"`resume_consumed_by_job_id` TEXT CHECK (resume_consumed_by_job_id IS NULL OR (state = 'interrupted' AND length(resume_consumed_by_job_id) > 0 AND resume_consumed_by_job_id != job_id))",
			)
		}
	}
	return objects
}

func healthEventsSchemaObjectV14(object storeschema.Object) storeschema.Object {
	statement := object.Statement
	statement = strings.Replace(statement,
		"'source.timeout', 'source.unavailable', 'source.permission', 'source.corrupt', 'source.stale'",
		"'source.timeout', 'source.unavailable', 'source.permission', 'source.corrupt', 'source.stale', 'source.auth_required', 'source.failure_streak'", 1)
	statement = strings.Replace(statement,
		"'job.interrupted', 'job.failed', 'job.cancelled'",
		"'job.interrupted', 'job.failed', 'job.cancelled', 'job.live_queue_stalled', 'job.backfill_stalled'", 1)
	statement = strings.Replace(statement,
		"'store.io', 'store.corrupt', 'store.unavailable', 'store.unknown'",
		"'store.io', 'store.corrupt', 'store.unavailable', 'store.unknown', 'store.disk_low', 'store.wal_pressure'", 1)
	statement = strings.Replace(statement,
		"(domain = 'runtime' AND code = 'runtime.unknown')",
		"(domain = 'runtime' AND code IN ('runtime.unknown', 'runtime.cpu_pressure', 'runtime.memory_pressure', 'runtime.metrics_stale', 'runtime.updater_unavailable', 'runtime.updater_unknown'))", 1)
	object.Statement = statement
	return object
}

func appendSQLiteMigratedColumns(statement, before string, columns ...string) string {
	boundary := strings.Index(statement, before)
	if boundary < 0 {
		return statement
	}
	return statement[:boundary] + " " + strings.Join(columns, ", ") + "," + statement[boundary:]
}

func currentQuotaSchemaObjects() []storeschema.Object {
	return append([]storeschema.Object(nil), quotaSchemaObjectsV32...)
}

type schemaChecksumSpec struct {
	version         int
	name            string
	leadingLines    []string
	columns         []columnMigration
	omitColumnTable bool
	middleLines     []string
	objectGroups    [][]storeschema.Object
	trailingLines   []string
}

func computeSchemaChecksum(spec schemaChecksumSpec) string {
	hasher := sha256.New()
	_, _ = fmt.Fprintln(hasher, spec.version, spec.name)
	for _, line := range spec.leadingLines {
		_, _ = fmt.Fprintln(hasher, line)
	}
	for _, column := range spec.columns {
		if spec.omitColumnTable {
			_, _ = fmt.Fprintln(hasher, column.column, column.definition)
		} else {
			_, _ = fmt.Fprintln(hasher, column.table, column.column, column.definition)
		}
	}
	for _, line := range spec.middleLines {
		_, _ = fmt.Fprintln(hasher, line)
	}
	for _, group := range spec.objectGroups {
		for _, object := range group {
			_, _ = fmt.Fprintln(
				hasher, object.ObjectType, object.Name,
				strings.TrimSpace(storeschema.NormalizeSQL(storeschema.CanonicalSQL(object.Statement))),
			)
		}
	}
	for _, line := range spec.trailingLines {
		_, _ = fmt.Fprintln(hasher, line)
	}
	return fmt.Sprintf("%x", hasher.Sum(nil))
}

func findSchemaObject(objects []storeschema.Object, objectType, name string) storeschema.Object {
	for _, object := range objects {
		if (objectType == "" || object.ObjectType == objectType) && object.Name == name {
			return object
		}
	}
	return storeschema.Object{}
}

func applicationSchemaChecksum(version int) string {
	switch version {
	case applicationSchemaV35Version:
		return applicationSchemaV35Checksum()
	case applicationSchemaV38Version:
		return applicationSchemaV38Checksum()
	case applicationSchemaV39Version:
		return applicationSchemaV39Checksum()
	}
	spec, ok := applicationSchemaChecksumSpec(version)
	if !ok {
		panic(fmt.Sprintf("unknown application schema version %d", version))
	}
	return computeSchemaChecksum(spec)
}

func applicationSchemaChecksumSpec(version int) (schemaChecksumSpec, bool) {
	switch version {
	case applicationSchemaV1Version:
		return schemaChecksumSpec{
			version: applicationSchemaV1Version, name: "initial-application-schema",
			objectGroups: [][]storeschema.Object{migrationSchemaObjects, applicationSchemaV1CoreObjects(), runtimeSchemaObjects},
		}, true
	case applicationSchemaV2Version:
		return schemaChecksumSpec{
			version: applicationSchemaV2Version, name: "retention-query-indexes",
			objectGroups: [][]storeschema.Object{storeretention.SchemaObjects()},
		}, true
	case applicationSchemaV3Version:
		return schemaChecksumSpec{
			version: applicationSchemaV3Version, name: "incremental-ingest-checkpoints",
			objectGroups: [][]storeschema.Object{{currentTurnsSchemaObject()}, ingestSchemaObjects},
		}, true
	case applicationSchemaV4Version:
		return schemaChecksumSpec{
			version: applicationSchemaV4Version, name: "session-project-model-attribution",
			objectGroups: [][]storeschema.Object{attributionSchemaObjects},
		}, true
	case applicationSchemaV5Version:
		return schemaChecksumSpec{
			version: applicationSchemaV5Version, name: "pricing-cost-daily-rollup",
			objectGroups: [][]storeschema.Object{costSchemaObjects},
		}, true
	case applicationSchemaV6Version:
		return schemaChecksumSpec{
			version: applicationSchemaV6Version, name: "bootstrap-plan-and-job-facts",
			objectGroups: [][]storeschema.Object{bootstrapSchemaObjects},
		}, true
	case applicationSchemaV7Version:
		return schemaChecksumSpec{
			version: applicationSchemaV7Version, name: "live-backfill-scheduler",
			objectGroups: [][]storeschema.Object{schedulerSchemaObjects},
		}, true
	case applicationSchemaV8Version:
		return schemaChecksumSpec{
			version: applicationSchemaV8Version, name: "scheduler-lifecycle-and-retry",
			objectGroups: [][]storeschema.Object{lifecycleSchemaObjects},
		}, true
	case applicationSchemaV9Version:
		return schemaChecksumSpec{
			version: applicationSchemaV9Version, name: "local-jsonl-quota-observations",
			objectGroups: [][]storeschema.Object{quotaSchemaObjects},
		}, true
	case applicationSchemaV10Version:
		return schemaChecksumSpec{
			version: applicationSchemaV10Version, name: "online-source-failure-metrics",
			columns: sourceFailureMigrationColumns,
		}, true
	case applicationSchemaV11Version:
		return schemaChecksumSpec{
			version: applicationSchemaV11Version, name: "quota-window-arbitration-projection",
			objectGroups: [][]storeschema.Object{quotaProjectionSchemaObjects},
		}, true
	case applicationSchemaV12Version:
		return schemaChecksumSpec{
			version: applicationSchemaV12Version, name: "reset-credits-and-quota-scheduling",
			objectGroups: [][]storeschema.Object{quotaScheduleSchemaObjects},
		}, true
	case applicationSchemaV13Version:
		return schemaChecksumSpec{
			version: applicationSchemaV13Version, name: "app-runtime-metrics",
			columns:      metricsMigrationColumns,
			middleLines:  []string{"backfill interrupted-resume-consumption minimum-existing-resume-child-id"},
			objectGroups: [][]storeschema.Object{metricsSchemaObjects},
		}, true
	case applicationSchemaV14Version:
		return schemaChecksumSpec{
			version: applicationSchemaV14Version, name: "health-evaluator-events",
			objectGroups: [][]storeschema.Object{{findSchemaObject(currentRuntimeSchemaObjects(), "table", "health_events")}},
			trailingLines: []string{
				"rebuild gorm-read-write isolated-sqlite-ddl",
				fmt.Sprintf("write-batch-size %d", healthEventMigrationBatchSize),
			},
		}, true
	case applicationSchemaV15Version:
		return schemaChecksumSpec{
			version: applicationSchemaV15Version, name: "quota-projection-performance-index",
			objectGroups: [][]storeschema.Object{quotaPerformanceSchemaObjects},
		}, true
	case applicationSchemaV16Version:
		return schemaChecksumSpec{
			version: applicationSchemaV16Version, name: "lightweight-session-token-index",
			objectGroups: [][]storeschema.Object{storelight.SchemaObjects()},
		}, true
	case applicationSchemaV17Version:
		return schemaChecksumSpec{
			version: applicationSchemaV17Version, name: "lightweight-model-attribution",
			columns: lightModelMigrationColumns,
		}, true
	case applicationSchemaV18Version:
		return schemaChecksumSpec{
			version: applicationSchemaV18Version, name: "project-identity-rule-v2",
			trailingLines: []string{
				"attribution-rule-version " + strconv.Itoa(attribution.RuleVersion),
				"recompute session-and-turn-attributions",
				"invalidate cost-rollup-generations",
			},
		}, true
	case applicationSchemaV19Version:
		return schemaChecksumSpec{
			version: applicationSchemaV19Version, name: "quota-limit-display-name",
			columns: quotaLimitNameMigrationColumns,
		}, true
	case applicationSchemaV20Version:
		return schemaChecksumSpec{
			version: applicationSchemaV20Version, name: "lightweight-tool-skill-invocations",
			objectGroups: [][]storeschema.Object{storelight.InvocationSchemaObjects()},
		}, true
	case applicationSchemaV21Version:
		return schemaChecksumSpec{
			version: applicationSchemaV21Version, name: "lightweight-token-usage-summary-index",
			objectGroups: [][]storeschema.Object{storelight.UsageSummarySchemaObjects()},
		}, true
	case applicationSchemaV22Version:
		return schemaChecksumSpec{
			version: applicationSchemaV22Version, name: "cursor-provider-snapshots",
			objectGroups: [][]storeschema.Object{cursorProviderSchemaObjects},
		}, true
	case applicationSchemaV23Version:
		return schemaChecksumSpec{
			version: applicationSchemaV23Version, name: "cursor-dashboard-snapshots",
			objectGroups: [][]storeschema.Object{
				{findSchemaObject(currentCursorProviderSchemaObjects(), "", "agent_provider_sources")},
				cursorDashboardV23SchemaObjects,
			},
		}, true
	case applicationSchemaV24Version:
		return schemaChecksumSpec{
			version: applicationSchemaV24Version, name: "cursor-dashboard-billing-summary",
			objectGroups: [][]storeschema.Object{cursorDashboardSchemaObjects},
		}, true
	case applicationSchemaV25Version:
		return schemaChecksumSpec{
			version: applicationSchemaV25Version, name: "cursor-session-presentation-metadata",
			columns: cursorSessionMetadataMigrationColumns, omitColumnTable: true,
		}, true
	case applicationSchemaV26Version:
		return schemaChecksumSpec{
			version: applicationSchemaV26Version, name: "cursor-dashboard-quota-history",
			objectGroups: [][]storeschema.Object{cursorDashboardQuotaV26SchemaObjects},
		}, true
	case applicationSchemaV27Version:
		return schemaChecksumSpec{
			version: applicationSchemaV27Version, name: "grok-independent-provider",
			leadingLines: []string{currentAgentProviderSnapshotStatement(), currentAgentProviderSourceStatement()},
			objectGroups: [][]storeschema.Object{grokProviderSchemaObjects},
		}, true
	case applicationSchemaV28Version:
		return schemaChecksumSpec{
			version: applicationSchemaV28Version, name: "api-subscription-balance-history",
			objectGroups: [][]storeschema.Object{apiSubscriptionSchemaObjects},
		}, true
	case applicationSchemaV29Version:
		return schemaChecksumSpec{
			version: applicationSchemaV29Version, name: "api-subscription-quota-history",
			objectGroups: [][]storeschema.Object{apiSubscriptionQuotaSchemaObjects},
		}, true
	case applicationSchemaV30Version:
		return schemaChecksumSpec{
			version: applicationSchemaV30Version, name: "cursor-dashboard-grok-bot-quota",
			objectGroups: [][]storeschema.Object{cursorDashboardQuotaSchemaObjects},
		}, true
	case applicationSchemaV31Version:
		return schemaChecksumSpec{
			version: applicationSchemaV31Version, name: "lightweight-token-counter-epochs",
			columns: lightTokenCounterCheckpointMigrationColumns,
		}, true
	case applicationSchemaV32Version:
		return schemaChecksumSpec{
			version: applicationSchemaV32Version, name: codexAccountBindingMigrationName,
			objectGroups: [][]storeschema.Object{
				accountBindingSchemaObjects,
				quotaSchemaObjectsV32,
				quotaProjectionSchemaObjectsV32,
				quotaScheduleSchemaObjectsV32,
				{sourceAttemptsSchemaObjectV32()},
				quotaPerformanceSchemaObjects,
			},
			trailingLines: []string{"repair abandon-active-claims disable-default-schedules foreign_key_check"},
		}, true
	case applicationSchemaV33Version:
		return schemaChecksumSpec{
			version: applicationSchemaV33Version, name: codexSubscriptionAccountsMigrationName,
			objectGroups:  [][]storeschema.Object{codexSubscriptionSchemaObjects},
			trailingLines: []string{"backfill detected-accounts-from-scopes foreign_key_check"},
		}, true
	case applicationSchemaV34Version:
		return schemaChecksumSpec{
			version: applicationSchemaV34Version, name: quotaHistoryAssociationMigrationName,
			objectGroups:  [][]storeschema.Object{quotaHistoryAssociationSchemaObjects},
			trailingLines: []string{"verify foreign_key_check"},
		}, true
	case applicationSchemaV36Version:
		return schemaChecksumSpec{
			version: applicationSchemaV36Version, name: "dsh-local-facts",
			objectGroups: [][]storeschema.Object{dshRegistryObjects(), dshProviderSchemaObjects},
		}, true
	case applicationSchemaV37Version:
		return schemaChecksumSpec{
			version: applicationSchemaV37Version, name: "dsh-session-titles",
			objectGroups: [][]storeschema.Object{currentDSHTitleSchemaObjects()},
		}, true
	case applicationSchemaV40Version:
		return schemaChecksumSpec{
			version: applicationSchemaV40Version, name: "agy-local-facts",
			objectGroups: [][]storeschema.Object{agyRegistryObjects(), agyProviderSchemaObjects},
		}, true
	case applicationSchemaV43Version:
		return schemaChecksumSpec{version: applicationSchemaV43Version, name: "agy-capacity-catalog", objectGroups: [][]storeschema.Object{agyCapacityObjects}}, true
	case applicationSchemaV50Version:
		return schemaChecksumSpec{version: applicationSchemaV50Version, name: "codex-session-origin", leadingLines: []string{storelight.AddOriginColumn}, objectGroups: [][]storeschema.Object{originObjects}}, true
	case applicationSchemaV49Version:
		return schemaChecksumSpec{version: applicationSchemaV49Version, name: "incremental-codex-export", objectGroups: [][]storeschema.Object{incrementalExportObjects}}, true
	case applicationSchemaV48Version:
		return schemaChecksumSpec{version: applicationSchemaV48Version, name: "opencode-unknown-usage-index", objectGroups: [][]storeschema.Object{openCodeUnknownUsageObjects}}, true
	case applicationSchemaV47Version:
		return schemaChecksumSpec{version: applicationSchemaV47Version, name: "quota-revisions-and-reporting-indexes", objectGroups: [][]storeschema.Object{quotaRevisionObjects}}, true
	case applicationSchemaV46Version:
		return schemaChecksumSpec{version: applicationSchemaV46Version, name: "codex-owned-usage", leadingLines: []string{storelight.AddPriorColumn}}, true
	case applicationSchemaV45Version:
		return schemaChecksumSpec{version: applicationSchemaV45Version, name: "codex-spawn-lineage", leadingLines: []string{storelight.AddParentColumn, storelight.AddInclusiveColumn}, objectGroups: [][]storeschema.Object{storelight.SpawnIndexes()}}, true
	case applicationSchemaV44Version:
		return schemaChecksumSpec{version: applicationSchemaV44Version, name: "opencode-local-usage", objectGroups: [][]storeschema.Object{openCodeSchemaObjects}}, true
	case applicationSchemaV42Version:
		return schemaChecksumSpec{version: applicationSchemaV42Version, name: "dsh-missing-usage-requests", objectGroups: [][]storeschema.Object{dshMissingUsageObjects}}, true
	case applicationSchemaV41Version:
		return schemaChecksumSpec{
			version: applicationSchemaV41Version, name: "light-token-index-and-append-stage",
			leadingLines: []string{
				"drop-index idx_light_token_timed_observed",
				"drop-index idx_light_token_timed_usage_summary",
			},
			objectGroups: [][]storeschema.Object{storelight.V41SchemaObjects()},
		}, true
	default:
		return schemaChecksumSpec{}, false
	}
}

type tableRebuildSpec struct {
	table       storeschema.Object
	backupTable string
	dropIndexes []string
	indexes     []storeschema.Object
	restore     func(context.Context, *gorm.DB) error
}

func rebuildTable(ctx context.Context, transaction *gorm.DB, spec tableRebuildSpec) error {
	if transaction == nil || spec.table.Name == "" || spec.backupTable == "" {
		return fmt.Errorf("%w: invalid table rebuild specification", ErrMigrationContract)
	}
	database := transaction.WithContext(ctx)
	for _, indexName := range spec.dropIndexes {
		if err := database.Exec("DROP INDEX IF EXISTS " + indexName).Error; err != nil {
			return fmt.Errorf("%w: drop index %s: %v", ErrMigrationContract, indexName, err)
		}
	}
	if err := database.Exec("ALTER TABLE " + spec.table.Name + " RENAME TO " + spec.backupTable).Error; err != nil {
		return fmt.Errorf("%w: rename %s: %v", ErrMigrationContract, spec.table.Name, err)
	}
	if err := storeschema.EnsureObjects(ctx, database, []storeschema.Object{spec.table}); err != nil {
		return err
	}
	if spec.restore != nil {
		if err := spec.restore(ctx, database); err != nil {
			return fmt.Errorf("%w: restore %s: %v", ErrMigrationContract, spec.table.Name, err)
		}
	}
	if err := database.Exec("DROP TABLE " + spec.backupTable).Error; err != nil {
		return fmt.Errorf("%w: drop %s: %v", ErrMigrationContract, spec.backupTable, err)
	}
	if len(spec.indexes) > 0 {
		return storeschema.EnsureObjects(ctx, database, spec.indexes)
	}
	return nil
}

func rebuildTableWithGORM[Model any](
	ctx context.Context,
	transaction *gorm.DB,
	orderBy string,
	batchSize int,
	spec tableRebuildSpec,
) error {
	if transaction == nil {
		return fmt.Errorf("%w: invalid table rebuild database", ErrMigrationContract)
	}
	var rows []Model
	if err := transaction.WithContext(ctx).Order(orderBy).Find(&rows).Error; err != nil {
		return fmt.Errorf("%w: read %s: %v", ErrMigrationContract, spec.table.Name, err)
	}
	spec.restore = func(ctx context.Context, database *gorm.DB) error {
		if len(rows) == 0 {
			return nil
		}
		if batchSize <= 0 {
			batchSize = 100
		}
		return database.WithContext(ctx).CreateInBatches(&rows, batchSize).Error
	}
	return rebuildTable(ctx, transaction, spec)
}

func rebuildTableCopyAll(
	ctx context.Context,
	transaction *gorm.DB,
	table storeschema.Object,
	backupTable string,
) error {
	return rebuildTable(ctx, transaction, tableRebuildSpec{
		table:       table,
		backupTable: backupTable,
		restore: func(ctx context.Context, database *gorm.DB) error {
			return database.WithContext(ctx).Exec("INSERT INTO " + table.Name + " SELECT * FROM " + backupTable).Error
		},
	})
}

func migrateCursorDashboardGrokBotQuotaForV30(ctx context.Context, transaction *gorm.DB) error {
	var table storeschema.Object
	var indexes []storeschema.Object
	for _, object := range cursorDashboardQuotaSchemaObjects {
		switch object.ObjectType {
		case "table":
			table = object
		case "index":
			indexes = append(indexes, object)
		}
	}
	if table.Name == "" {
		return fmt.Errorf("%w: cursor dashboard grok bot quota table is missing", ErrMigrationContract)
	}
	return rebuildTableWithGORM[cursorDashboardQuotaObservationModel](
		ctx, transaction, "provider, generation, limit_id", 100,
		tableRebuildSpec{
			table:       table,
			backupTable: "cursor_dashboard_quota_observations_v29",
			dropIndexes: []string{"idx_cursor_dashboard_quota_history"},
			indexes:     indexes,
		},
	)
}

func migrateGrokProviderForV27(ctx context.Context, transaction *gorm.DB) error {
	if transaction == nil {
		return fmt.Errorf("%w: invalid grok provider migration database", ErrMigrationContract)
	}
	if err := rebuildAgentProviderRegistryForV27(ctx, transaction); err != nil {
		return err
	}
	return storeschema.EnsureObjects(ctx, transaction, grokProviderSchemaObjects)
}

func rebuildAgentProviderRegistryForV27(ctx context.Context, transaction *gorm.DB) error {
	if err := rebuildTableWithGORM[cursorSnapshotModel](ctx, transaction, "provider", 100, tableRebuildSpec{
		table: storeschema.Object{
			ObjectType: "table", Name: "agent_provider_snapshots", Statement: currentAgentProviderSnapshotStatement(),
		},
		backupTable: "agent_provider_snapshots_v26",
	}); err != nil {
		return err
	}
	return rebuildTableWithGORM[cursorSourceModel](ctx, transaction, "provider, source_key", 100, tableRebuildSpec{
		table: storeschema.Object{
			ObjectType: "table", Name: "agent_provider_sources", Statement: currentAgentProviderSourceStatement(),
		},
		backupTable: "agent_provider_sources_v26",
	})
}

type cursorDashboardV23SnapshotModel struct {
	Provider      string `gorm:"column:provider;primaryKey"`
	Generation    int64  `gorm:"column:generation"`
	CollectedAtMS int64  `gorm:"column:collected_at_ms"`
	WindowStartMS int64  `gorm:"column:window_start_ms"`
	WindowEndMS   int64  `gorm:"column:window_end_ms"`
	EventCount    int64  `gorm:"column:event_count"`
}

func (cursorDashboardV23SnapshotModel) TableName() string { return "cursor_dashboard_snapshots" }

func migrateCursorDashboardBillingForV24(ctx context.Context, transaction *gorm.DB) error {
	if transaction == nil {
		return fmt.Errorf("%w: invalid cursor dashboard billing migration database", ErrMigrationContract)
	}
	var snapshot cursorDashboardV23SnapshotModel
	err := transaction.WithContext(ctx).Where("provider = ?", "cursor").Take(&snapshot).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: read cursor dashboard v23 snapshot: %v", ErrMigrationContract, err)
	}
	hasSnapshot := err == nil
	if err := rebuildTable(ctx, transaction, tableRebuildSpec{
		table:       cursorDashboardSchemaObjects[0],
		backupTable: "cursor_dashboard_snapshots_v23",
		restore: func(ctx context.Context, database *gorm.DB) error {
			if !hasSnapshot {
				return nil
			}
			return database.WithContext(ctx).Create(&cursorDashboardSnapshotModel{
				Provider: snapshot.Provider, Generation: snapshot.Generation, CollectedAtMS: snapshot.CollectedAtMS,
				WindowStartMS: snapshot.WindowStartMS, WindowEndMS: snapshot.WindowEndMS,
				BillingCycleEndMS: snapshot.WindowEndMS, EventCount: snapshot.EventCount,
			}).Error
		},
	}); err != nil {
		return err
	}
	return storeschema.EnsureObjects(ctx, transaction.WithContext(ctx), cursorDashboardSchemaObjects[1:])
}

func migrateCursorProviderSourcesForV23(ctx context.Context, transaction *gorm.DB) error {
	sourceObject := findSchemaObject(currentCursorProviderSchemaObjects(), "", "agent_provider_sources")
	if sourceObject.Name == "" {
		return fmt.Errorf("%w: current cursor source schema missing", ErrMigrationContract)
	}
	return rebuildTableWithGORM[cursorSourceModel](ctx, transaction, "provider, source_key", 100, tableRebuildSpec{
		table:       sourceObject,
		backupTable: "agent_provider_sources_v22",
	})
}

func migrateProjectIdentityRuleV2(ctx context.Context, transaction *gorm.DB) error {
	if transaction == nil {
		return fmt.Errorf("%w: invalid project identity migration database", ErrMigrationContract)
	}
	if _, err := recomputeAttributionsInTransaction(ctx, transaction, nil); err != nil {
		return err
	}
	return transaction.WithContext(ctx).Session(&gorm.Session{AllowGlobalUpdate: true}).
		Delete(&costRollupGenerationModel{}).Error
}

const healthEventMigrationBatchSize = 100

// rebuildHealthEventsForV14 只用 SQLite 必需 DDL 重建 CHECK；数据搬运保持 GORM 强类型边界。
func rebuildHealthEventsForV14(ctx context.Context, transaction *gorm.DB) error {
	var table storeschema.Object
	var indexes []storeschema.Object
	for _, object := range currentRuntimeSchemaObjects() {
		switch {
		case object.ObjectType == "table" && object.Name == "health_events":
			table = object
		case object.ObjectType == "index" && strings.HasPrefix(object.Name, "idx_health_events_"):
			indexes = append(indexes, object)
		}
	}
	for _, object := range storeretention.SchemaObjects() {
		if object.ObjectType == "index" && object.Name == "idx_health_events_retention" {
			indexes = append(indexes, object)
		}
	}
	if table.Name == "" {
		return fmt.Errorf("%w: v14 health event table is missing", ErrMigrationContract)
	}
	return rebuildTableWithGORM[healthEventModel](ctx, transaction, "event_id", healthEventMigrationBatchSize, tableRebuildSpec{
		table:       table,
		backupTable: "health_events_v13",
		dropIndexes: []string{
			"idx_health_events_active", "idx_health_events_history", "idx_health_events_severity",
			"idx_health_events_relation", "idx_health_events_job", "idx_health_events_retention",
		},
		indexes: indexes,
	})
}

func applicationSchemaV1CoreObjects() []storeschema.Object {
	objects := append([]storeschema.Object(nil), coreSchemaObjects...)
	for index := range objects {
		if objects[index].ObjectType == "table" && objects[index].Name == "turns" {
			objects[index].Statement = turnsSchemaV1Statement
			break
		}
	}
	return objects
}

func ensureApplicationSchemaV1(ctx context.Context, transaction *gorm.DB) error {
	objects := applicationSchemaV1CoreObjects()
	for _, object := range objects {
		if object.ObjectType != "table" || object.Name != "turns" {
			if err := storeschema.EnsureObjects(ctx, transaction, []storeschema.Object{object}); err != nil {
				return err
			}
			continue
		}
		if !transaction.Migrator().HasTable("turns") {
			if err := storeschema.EnsureObjects(ctx, transaction, []storeschema.Object{object}); err != nil {
				return err
			}
			continue
		}
		validHistorical, historicalErr := storeschema.VerifyObject(ctx, transaction, object)
		if validHistorical {
			continue
		}
		validCurrent, currentErr := storeschema.VerifyObject(ctx, transaction, currentTurnsSchemaObject())
		if validCurrent {
			continue
		}
		if historicalErr != nil {
			return historicalErr
		}
		if currentErr != nil {
			return currentErr
		}
		if !validCurrent {
			return fmt.Errorf("%w: table %q differs from canonical definition", storeschema.ErrContract, "turns")
		}
	}
	return nil
}

func currentTurnsSchemaObject() storeschema.Object {
	return storeschema.Object{ObjectType: "table", Name: "turns", Statement: turnsSchemaCurrentStatement}
}

// rebuildTurnTablesForV3 是 v3 唯一的 table-rebuild raw SQL bridge。SQLite 不支持
// ALTER TABLE DROP CHECK；同时 turns 被 session_current/turn_usage 引用，所以三张表
// 必须在同一 migration transaction 内一起重建，避免 rename 后子表外键指向旧表。
func rebuildTurnTablesForV3(ctx context.Context, transaction *gorm.DB) error {
	for _, index := range []string{
		"idx_turns_source_position", "idx_turns_session_lifecycle", "idx_turns_project_time",
		"idx_turns_model_time", "idx_session_current_activity", "idx_turn_usage_observed_final",
	} {
		if err := transaction.WithContext(ctx).Exec("DROP INDEX IF EXISTS " + index).Error; err != nil {
			return fmt.Errorf("drop v2 index %q: %w", index, err)
		}
	}
	for _, rename := range []string{
		"ALTER TABLE session_current RENAME TO session_current_v2",
		"ALTER TABLE turn_usage RENAME TO turn_usage_v2",
		"ALTER TABLE turns RENAME TO turns_v2",
	} {
		if err := transaction.WithContext(ctx).Exec(rename).Error; err != nil {
			return fmt.Errorf("prepare v3 turn rebuild: %w", err)
		}
	}

	var tables, indexes []storeschema.Object
	for _, object := range coreSchemaObjects {
		switch {
		case object.ObjectType == "table" &&
			(object.Name == "turns" || object.Name == "session_current" || object.Name == "turn_usage"):
			tables = append(tables, object)
		case object.ObjectType == "index" &&
			(object.Name == "idx_turns_source_position" || object.Name == "idx_turns_session_lifecycle" ||
				object.Name == "idx_turns_project_time" || object.Name == "idx_turns_model_time" ||
				object.Name == "idx_session_current_activity" || object.Name == "idx_turn_usage_observed_final"):
			indexes = append(indexes, object)
		}
	}
	if err := storeschema.EnsureObjects(ctx, transaction, tables); err != nil {
		return err
	}
	for _, copyStatement := range []string{
		`INSERT INTO turns (
			turn_id, session_id, started_at_ms, completed_at_ms, outcome, model,
			reasoning_effort, cwd, project_id, source_generation, start_offset, complete_offset
		) SELECT
			turn_id, session_id, started_at_ms, completed_at_ms, outcome, model,
			reasoning_effort, cwd, project_id, source_generation, start_offset, complete_offset
		FROM turns_v2`,
		`INSERT INTO turn_usage (
			turn_id, observed_at_ms, is_final, input_tokens, cached_input_tokens, output_tokens,
			reasoning_tokens, context_window, source_generation, source_offset, confidence, updated_at_ms
		) SELECT
			turn_id, observed_at_ms, is_final, input_tokens, cached_input_tokens, output_tokens,
			reasoning_tokens, context_window, source_generation, source_offset, confidence, updated_at_ms
		FROM turn_usage_v2`,
		`INSERT INTO session_current (
			session_id, thread_name, thread_name_updated_at_ms, active_turn_id,
			current_model, current_cwd, last_activity_at_ms, updated_at_ms
		) SELECT
			session_id, thread_name, thread_name_updated_at_ms, active_turn_id,
			current_model, current_cwd, last_activity_at_ms, updated_at_ms
		FROM session_current_v2`,
	} {
		if err := transaction.WithContext(ctx).Exec(copyStatement).Error; err != nil {
			return fmt.Errorf("copy v2 turn data: %w", err)
		}
	}
	for _, table := range []string{"session_current_v2", "turn_usage_v2", "turns_v2"} {
		if err := transaction.WithContext(ctx).Exec("DROP TABLE " + table).Error; err != nil {
			return fmt.Errorf("drop rebuilt v2 table %q: %w", table, err)
		}
	}
	return storeschema.EnsureObjects(ctx, transaction, indexes)
}
