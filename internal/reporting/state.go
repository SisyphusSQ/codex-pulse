package reporting

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	storesqlite "github.com/SisyphusSQ/codex-pulse/internal/store/sqlite"
)

type State struct {
	db   *storesqlite.Store
	salt []byte
}
type queued struct {
	Seq                           int64 `gorm:"primaryKey"`
	Partition, BatchID, SourceKey string
	Revision                      int64
	Priority                      int
	Body                          []byte
}

func (queued) TableName() string { return "reporting_outbox" }

type checkpoint struct {
	Partition, SourceKey                       string `gorm:"primaryKey"`
	Provider, HomeID, SessionID, Digest, Sweep string
	Revision, AcknowledgedRevision             int64
	Deleted                                    bool
	Metadata                                   []byte
}

func (checkpoint) TableName() string { return "reporting_checkpoints" }

// OpenState creates a separate private SQLite store; root source migrations remain untouched.
func OpenState(ctx context.Context, path string) (*State, error) {
	db, err := storesqlite.Open(ctx, storesqlite.Config{Path: path, WriteQueueCapacity: 8, MaxReadConnections: 1})
	if err != nil {
		return nil, ErrUnavailable
	}
	state := &State{db: db}
	err = db.Write(ctx, func(ctx context.Context, tx *gorm.DB) error {

		// Check an existing marker before any schema mutation; an older Helper must not
		// silently modify a newer reporting store.
		var exists int64
		if err := tx.Raw("SELECT COUNT(*) FROM sqlite_schema WHERE type='table' AND name='reporting_schema'").Scan(&exists).Error; err != nil {
			return err
		}
		if exists > 0 {
			var version int
			if err := tx.Raw("SELECT version FROM reporting_schema WHERE id=1").Scan(&version).Error; err != nil {
				return err
			}
			if version != 1 && version != 2 && version != 3 && version != 4 {
				return ErrUnavailable
			}
		}
		for _, sql := range []string{
			`CREATE TABLE IF NOT EXISTS reporting_account_identities(provider TEXT NOT NULL,local_scope TEXT NOT NULL,account_id TEXT NOT NULL,email TEXT,plan TEXT,confirmed_at_ms INTEGER NOT NULL,collected_at_ms INTEGER NOT NULL,PRIMARY KEY(provider,local_scope)) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_batch_retries(batch_id TEXT PRIMARY KEY,next_attempt_at_ms INTEGER NOT NULL,state TEXT NOT NULL,provider TEXT NOT NULL,failures INTEGER NOT NULL DEFAULT 0) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_facts_checkpoints(partition TEXT NOT NULL,source_key TEXT NOT NULL,digest TEXT NOT NULL,PRIMARY KEY(partition,source_key)) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_schema (id INTEGER PRIMARY KEY CHECK(id=1), version INTEGER NOT NULL, salt BLOB NOT NULL CHECK(length(salt)=32)) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_settings (id INTEGER PRIMARY KEY CHECK(id=1),endpoint TEXT NOT NULL,client_id TEXT NOT NULL,credential TEXT NOT NULL,enabled INTEGER NOT NULL,allow_http INTEGER NOT NULL,interval_seconds INTEGER NOT NULL,history_start_at_ms INTEGER NOT NULL,state TEXT NOT NULL,last_attempt_at_ms INTEGER,last_success_at_ms INTEGER) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_outbox (seq INTEGER PRIMARY KEY AUTOINCREMENT,partition TEXT NOT NULL,batch_id TEXT NOT NULL UNIQUE,source_key TEXT NOT NULL,revision INTEGER NOT NULL,body BLOB NOT NULL) STRICT`,
			`CREATE INDEX IF NOT EXISTS idx_reporting_outbox_partition ON reporting_outbox(partition,seq)`,
			`CREATE TABLE IF NOT EXISTS reporting_cursors (partition TEXT NOT NULL,provider TEXT NOT NULL,home_id TEXT NOT NULL,after TEXT NOT NULL,sweep TEXT NOT NULL,authority INTEGER NOT NULL,next_due_at_ms INTEGER NOT NULL,PRIMARY KEY(partition,provider,home_id)) STRICT`,
			`CREATE TABLE IF NOT EXISTS reporting_checkpoints (partition TEXT NOT NULL,source_key TEXT NOT NULL,provider TEXT NOT NULL,home_id TEXT NOT NULL,session_id TEXT NOT NULL,digest TEXT NOT NULL,sweep TEXT NOT NULL,revision INTEGER NOT NULL,acknowledged_revision INTEGER NOT NULL,deleted INTEGER NOT NULL,metadata BLOB NOT NULL,PRIMARY KEY(partition,source_key)) STRICT`,
			`CREATE INDEX IF NOT EXISTS idx_reporting_checkpoints_provider ON reporting_checkpoints(provider)`,
		} {
			if err := tx.Exec(sql).Error; err != nil {
				return err
			}
		}
		var schema struct {
			Version int
			Salt    []byte
		}
		result := tx.Table("reporting_schema").Where("id = 1").Take(&schema)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			schema.Version = 1
			schema.Salt = make([]byte, 32)
			if _, err := rand.Read(schema.Salt); err != nil {
				return err
			}
			if err := tx.Exec("INSERT INTO reporting_schema(id,version,salt) VALUES(1,?,?)", 1, schema.Salt).Error; err != nil {
				return err
			}
		} else if result.Error != nil {
			return result.Error
		}
		if (schema.Version != 1 && schema.Version != 2 && schema.Version != 3 && schema.Version != 4) || len(schema.Salt) != 32 {
			return ErrUnavailable
		}
		if !tx.Migrator().HasColumn(&queued{}, "priority") {
			if err := tx.Exec("ALTER TABLE reporting_outbox ADD COLUMN priority INTEGER NOT NULL DEFAULT 2").Error; err != nil {
				return err
			}
			if err := tx.Exec("UPDATE reporting_outbox SET priority=1 WHERE source_key='' ").Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("UPDATE reporting_schema SET version=4 WHERE id=1").Error; err != nil {
			return err
		}
		if err := tx.Exec(`CREATE TABLE IF NOT EXISTS reporting_full_sync(partition TEXT PRIMARY KEY,state TEXT NOT NULL,started_at_ms INTEGER NOT NULL,exported_sessions INTEGER NOT NULL,acknowledged_batches INTEGER NOT NULL) STRICT`).Error; err != nil {
			return err
		}
		state.salt = append([]byte(nil), schema.Salt...)
		var count int64
		if err := tx.Model(&credentialSettings{}).Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return tx.Create(&credentialSettings{ID: 1, IntervalSeconds: DefaultIntervalSeconds, State: "disabled"}).Error
		}
		return nil
	})
	if err != nil {
		_ = db.Close(context.Background())
		return nil, ErrUnavailable
	}
	return state, nil
}
func (s *State) Close(ctx context.Context) error { return s.db.Close(ctx) }
func (s *State) HomeID(parts ...string) string {
	bytes, _ := json.Marshal(parts)
	sum := hmac.New(sha256.New, s.salt)
	sum.Write(bytes)
	return hex.EncodeToString(sum.Sum(nil))
}
func (s *State) settings(ctx context.Context) (out credentialSettings, err error) {
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error { return db.First(&out, 1).Error })
	return
}
func (s *State) saveSettings(ctx context.Context, value credentialSettings) error {
	return s.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error { return tx.Save(&value).Error })
}
func (s *State) Status(ctx context.Context) (status Status, err error) {
	err = s.db.ViewSnapshot(ctx, func(_ context.Context, db *gorm.DB) error {
		var cfg credentialSettings
		if err := db.First(&cfg, 1).Error; err != nil {
			return err
		}
		status = Status{Endpoint: cfg.Endpoint, ClientID: cfg.ClientID, Enabled: cfg.Enabled, AllowHTTP: cfg.AllowHTTP, IntervalSeconds: cfg.IntervalSeconds, HistoryStartAtMS: cfg.HistoryStartAtMS, State: cfg.State, LastAttemptAtMS: cfg.LastAttemptAtMS, LastSuccessAtMS: cfg.LastSuccessAtMS}
		var counts struct{ Count, Bytes int64 }
		if err := db.Model(&queued{}).Select("COUNT(*) AS count,COALESCE(SUM(length(body)),0) AS bytes").Where("partition = ?", cfg.partition()).Scan(&counts).Error; err != nil {
			return err
		}
		var task fullSync
		if err := db.Where("partition = ?", cfg.partition()).Find(&task).Error; err != nil {
			return err
		}
		status.FullSyncState = task.State
		if task.StartedAtMS > 0 {
			status.FullSyncStartedAtMS = new(task.StartedAtMS)
		}
		status.FullSyncExportedSessions = task.ExportedSessions
		status.FullSyncAcknowledgedBatches = task.AcknowledgedBatches
		status.PendingBatches = counts.Count
		status.PendingBytes = counts.Bytes
		return db.Model(&queued{}).Where("partition <> ?", cfg.partition()).Count(&status.RetainedBatches).Error
	})
	return
}
func snapshotDigest(value reportingv1.SessionSnapshot) (string, error) {
	value.Revision = 0
	value.CollectedAtMS = 0
	bytes, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(bytes)
	return hex.EncodeToString(sum[:]), nil
}

// Enqueue atomically reserves the monotonic revision and immutable retry body. Only Ack
// advances acknowledged_revision; queue capacity errors don't advance the export checkpoint.
func (s *State) Enqueue(ctx context.Context, partition, sweep string, value reportingv1.SessionSnapshot) error {
	// 新快照不携带工具/技能；已入队的不可变旧分片仍按原摘要续传。
	value.Invocations = nil
	digest, err := snapshotDigest(value)
	if err != nil {
		return err
	}
	key := reportingv1.Key(value.Provider, value.HomeID, value.SessionID)
	return s.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		var previous checkpoint
		result := tx.Where("partition = ? AND source_key = ?", partition, key).Take(&previous)
		if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return result.Error
		}
		if result.Error == nil && previous.Digest == digest {
			return tx.Model(&checkpoint{}).Where("partition = ? AND source_key = ?", partition, key).Update("sweep", sweep).Error
		}
		if previous.Revision == 1<<63-1 {
			return ErrProtocol
		}
		value.Revision = previous.Revision + 1
		var rows []queued
		totalBytes := int64(0)
		err := reportingv1.EncodeSnapshotBatches(value, uuid.NewString, func(id string, body []byte) {
			rows = append(rows, queued{Partition: partition, BatchID: id, SourceKey: key, Revision: value.Revision, Priority: 2, Body: body})
			totalBytes += int64(len(body))
		})
		if err != nil {
			return ErrProtocol
		}
		var budget struct{ Count, Bytes int64 }
		if err := tx.Model(&queued{}).Select("COUNT(*) AS count,COALESCE(SUM(length(body)),0) AS bytes").Scan(&budget).Error; err != nil {
			return err
		}
		if budget.Count+int64(len(rows)) > QueueBatchBudget-CurrentQueueBatchBudget || budget.Bytes+totalBytes > QueueByteBudget-CurrentQueueByteBudget {
			return ErrQueueFull
		}
		metadata := value
		metadata.Contributions = nil
		metadata.Throughput = nil
		metadata.CacheUsage = nil
		metadata.Invocations = nil
		bytes, err := json.Marshal(metadata)
		if err != nil {
			return err
		}
		saved := checkpoint{Partition: partition, SourceKey: key, Provider: value.Provider, HomeID: value.HomeID, SessionID: value.SessionID, Digest: digest, Sweep: sweep, Revision: value.Revision, AcknowledgedRevision: previous.AcknowledgedRevision, Deleted: value.Deleted, Metadata: bytes}
		if err := tx.Save(&saved).Error; err != nil {
			return err
		}
		if err := tx.CreateInBatches(rows, 32).Error; err != nil {
			return err
		}
		return tx.Model(&fullSync{}).Where("partition = ? AND state = ?", partition, "running").Update("exported_sessions", gorm.Expr("exported_sessions+1")).Error
	})
}
func (s *State) next(ctx context.Context, partition string, priority ...int) (queued, error) {
	return s.nextCompatible(ctx, partition, syncCapabilities{OpenCodeSummary: true, CodexRoles: true, CodexRolloutPages: true, CodexOwnership: true}, priority...)
}

func (s *State) nextCompatible(ctx context.Context, partition string, caps syncCapabilities, priority ...int) (out queued, err error) {
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		query := db.Where("partition = ?", partition).Where("batch_id NOT IN (SELECT batch_id FROM reporting_batch_retries WHERE next_attempt_at_ms > ?)", time.Now().UnixMilli())
		// Filter before LIMIT so an incompatible batch never starves the
		// compatible batches behind it. Outbox JSON is locally encoded and
		// immutable. Escaped title text cannot contain these exact field names.
		if !caps.CodexRoles {
			query = query.Where(`instr(body,'"session_role":"exec"')=0 AND instr(body,'"session_role":"agent"')=0 AND instr(body,'"session_role":"fork"')=0`)
		}
		if !caps.CodexOwnership {
			query = query.Where(`instr(body,'"codex_ownership":')=0`)
		} else if !caps.CodexRolloutPages {
			query = query.Where(`instr(body,'"basis":"matched_rollout_page"')=0`)
		}
		if !caps.OpenCodeSummary {
			query = query.Where(`NOT EXISTS (
				SELECT 1 FROM reporting_checkpoints c
				WHERE c.partition = reporting_outbox.partition AND c.source_key = reporting_outbox.source_key AND c.provider = ?
			) AND NOT EXISTS (
				SELECT 1 FROM json_each(CAST(reporting_outbox.body AS TEXT), '$.status') AS st
				WHERE json_extract(st.value, '$.provider') = ?
			)`, reportingv1.OpenCodeProvider, reportingv1.OpenCodeProvider)
		}
		if len(priority) > 0 {
			query = query.Where("priority <= ?", priority[0])
		}
		if err := query.Order("priority, seq").First(&out).Error; err != nil {
			return err
		}
		if len(out.Body) > reportingv1.MaxBodyBytes {
			return ErrProtocol
		}
		var batch reportingv1.Batch
		decoder := json.NewDecoder(bytes.NewReader(out.Body))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&batch); err != nil {
			return ErrProtocol
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return ErrProtocol
		}
		if batch.Validate() != nil || batch.ID != out.BatchID {
			return ErrProtocol
		}
		if out.SourceKey != "" && (len(batch.Sessions) != 1 || reportingQueueKey(batch.Sessions[0]) != out.SourceKey || batch.Sessions[0].Revision != out.Revision) {
			return ErrProtocol
		}
		return nil
	})
	return
}
func (s *State) Ack(ctx context.Context, item queued, receipt reportingv1.Receipt) error {
	if receipt.Version != reportingv1.Version || receipt.BatchID != item.BatchID || receipt.ReceivedAtMS < 0 || receipt.ReceivedAtMS > reportingv1.MaxTimestampMS {
		return ErrProtocol
	}
	return s.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		var actual queued
		if err := tx.Where("seq = ? AND partition = ? AND batch_id = ?", item.Seq, item.Partition, item.BatchID).Take(&actual).Error; err != nil {
			return err
		}
		var remaining int64
		if err := tx.Model(&queued{}).Where("partition = ? AND source_key = ? AND revision = ? AND seq <> ?", item.Partition, item.SourceKey, item.Revision, item.Seq).Count(&remaining).Error; err != nil {
			return err
		}
		if remaining == 0 {
			if err := tx.Model(&checkpoint{}).Where("partition = ? AND source_key = ? AND acknowledged_revision < ?", item.Partition, item.SourceKey, item.Revision).Update("acknowledged_revision", item.Revision).Error; err != nil {
				return err
			}
		}
		if err := tx.Exec("DELETE FROM reporting_batch_retries WHERE batch_id=?", item.BatchID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&actual).Error; err != nil {
			return err
		}
		return tx.Model(&fullSync{}).Where("partition = ? AND state = ?", item.Partition, "running").Update("acknowledged_batches", gorm.Expr("acknowledged_batches+1")).Error
	})
}
func (s *State) removed(ctx context.Context, partition, provider, homeID, sweep string) (out []reportingv1.SessionSnapshot, err error) {
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		var rows []checkpoint
		if err := db.Where("partition = ? AND provider = ? AND home_id = ? AND sweep <> ? AND deleted = 0", partition, provider, homeID, sweep).Limit(128).Find(&rows).Error; err != nil {
			return err
		}
		for _, r := range rows {
			var snap reportingv1.SessionSnapshot
			if err := json.Unmarshal(r.Metadata, &snap); err != nil {
				return err
			}
			if !snap.Deleted {
				snap.Deleted = true
				snap.Contributions = []reportingv1.Contribution{}
				snap.Invocations = nil
				snap.Throughput = nil
				snap.CacheUsage = nil
				out = append(out, snap)
			}
		}
		return nil
	})
	return
}

// clearPending is an explicit local queue discard, not a deletion of center history.
func (s *State) clearPending(ctx context.Context, partition string) error {
	return s.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM reporting_batch_retries WHERE batch_id IN (SELECT batch_id FROM reporting_outbox WHERE partition = ?)", partition).Error; err != nil {
			return err
		}
		if err := tx.Where("partition = ?", partition).Delete(&queued{}).Error; err != nil {
			return err
		}
		if err := tx.Where("partition = ?", partition).Delete(&factsCheckpoint{}).Error; err != nil {
			return err
		}
		// Keep revision monotonic, but force fresh export after the explicit discard.
		return tx.Model(&checkpoint{}).Where("partition = ?", partition).Update("digest", "").Error
	})
}

func (s *State) resetRetries(ctx context.Context, partition string) error {
	return s.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("UPDATE reporting_batch_retries SET next_attempt_at_ms = 0 WHERE batch_id IN (SELECT batch_id FROM reporting_outbox WHERE partition = ?)", partition).Error
	})
}

type exportCursor struct {
	Partition, Provider, HomeID string `gorm:"primaryKey"`
	After, Sweep                string
	Authority                   bool
	NextDueAtMS                 int64
}

func (exportCursor) TableName() string { return "reporting_cursors" }
func (s *State) cursor(ctx context.Context, partition, provider, homeID string) (value exportCursor, err error) {
	value = exportCursor{Partition: partition, Provider: provider, HomeID: homeID, Sweep: uuid.NewString(), Authority: true}
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		var saved exportCursor
		err := db.Where("partition = ? AND provider = ? AND home_id = ?", partition, provider, homeID).Take(&saved).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err == nil {
			value = saved
		}
		return err
	})
	return
}
func (s *State) saveCursor(ctx context.Context, value exportCursor) error {
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error { return db.Save(&value).Error })
}

func (s *State) resetCursors(ctx context.Context, partition string) error {
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		return db.Model(&exportCursor{}).Where("partition = ?", partition).Update("next_due_at_ms", 0).Error
	})
}

func (s *State) markAGYUsageDue(ctx context.Context, partition string) error {
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		return db.Model(&exportCursor{}).
			Where("partition = ? AND provider = ? AND home_id = ?", partition, "export-schedule", "agy-account-usage").
			Update("next_due_at_ms", 0).Error
	})
}

func reportingQueueKey(s reportingv1.SessionSnapshot) string {
	return reportingv1.Key(s.Provider, s.HomeID, s.SessionID)
}

func (s *State) hasExport(ctx context.Context, partition string) (present bool, err error) {
	var count int64
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		if err := db.Model(&checkpoint{}).Where("partition = ?", partition).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		return db.Model(&factsCheckpoint{}).Where("partition = ?", partition).Count(&count).Error
	})
	return count > 0, err
}

// EnqueueFacts handles whitelisted account/quota/status batches without a Session checkpoint.
func (s *State) EnqueueFacts(ctx context.Context, partition string, batch reportingv1.Batch) error {
	batch.Version = reportingv1.Version
	batch.ID = uuid.NewString()
	if len(batch.Sessions) != 0 || batch.Validate() != nil {
		return ErrProtocol
	}
	body, err := json.Marshal(batch)
	if err != nil {
		return ErrProtocol
	}
	if len(body) > reportingv1.MaxBodyBytes {
		return ErrQueueFull
	}
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		var budget struct{ Count, Bytes int64 }
		if err := db.Model(&queued{}).Select("COUNT(*) AS count,COALESCE(SUM(length(body)),0) AS bytes").Scan(&budget).Error; err != nil {
			return err
		}
		if budget.Count >= QueueBatchBudget || budget.Bytes+int64(len(body)) > QueueByteBudget {
			return ErrQueueFull
		}
		return db.Create(&queued{Partition: partition, BatchID: batch.ID, Body: body}).Error
	})
}

// EnqueueCheckedFacts 只在允许字段发生变化时入队；确认丢失仍重发原批次。
func (s *State) EnqueueCheckedFacts(ctx context.Context, partition, key string, batch reportingv1.Batch) (changed bool, err error) {
	if !boundedFactsKey(key) || len(batch.Sessions) != 0 {
		return false, ErrProtocol
	}
	batch.Version = reportingv1.Version
	batch.ID = "00000000-0000-0000-0000-000000000000"
	if batch.Validate() != nil {
		return false, ErrProtocol
	}
	bytes, err := json.Marshal(batch)
	if err != nil {
		return false, ErrProtocol
	}
	sum := sha256.Sum256(bytes)
	digest := hex.EncodeToString(sum[:])
	batch.ID = uuid.NewString()
	body, err := json.Marshal(batch)
	if err != nil {
		return false, ErrProtocol
	}
	if len(body) > reportingv1.MaxBodyBytes {
		return false, ErrQueueFull
	}
	err = s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		var previous factsCheckpoint
		result := db.Where("partition = ? AND source_key = ?", partition, key).Take(&previous)
		if result.Error != nil && !errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return result.Error
		}
		if previous.Digest == digest {
			return nil
		}
		var budget struct{ Count, Bytes int64 }
		if err := db.Model(&queued{}).Select("COUNT(*) AS count,COALESCE(SUM(length(body)),0) AS bytes").Scan(&budget).Error; err != nil {
			return err
		}
		if budget.Count >= QueueBatchBudget || budget.Bytes+int64(len(body)) > QueueByteBudget {
			return ErrQueueFull
		}
		if err := db.Create(&queued{Partition: partition, BatchID: batch.ID, Body: body}).Error; err != nil {
			return err
		}
		if err := db.Save(&factsCheckpoint{Partition: partition, SourceKey: key, Digest: digest}).Error; err != nil {
			return err
		}
		changed = true
		return nil
	})
	return
}

type preparedFactGroup struct {
	key         string
	digest      string
	batch       reportingv1.Batch
	approxBytes int
}

type factBatchBuilder struct {
	batch           reportingv1.Batch
	accountIndex    map[string]int
	bindingIndex    map[string]int
	quotaKeys       map[string]struct{}
	creditKeys      map[string]struct{}
	paidCreditIDs   map[string]struct{}
	statusProviders map[string]struct{}
	usageFacts      int
	approxBytes     int
}

func newFactBatchBuilder() *factBatchBuilder {
	return &factBatchBuilder{
		batch:           reportingv1.Batch{Version: reportingv1.Version, ID: "00000000-0000-0000-0000-000000000000"},
		accountIndex:    make(map[string]int),
		bindingIndex:    make(map[string]int),
		quotaKeys:       make(map[string]struct{}),
		creditKeys:      make(map[string]struct{}),
		paidCreditIDs:   make(map[string]struct{}),
		statusProviders: make(map[string]struct{}),
	}
}

func (b *factBatchBuilder) empty() bool {
	return len(b.batch.Accounts)+len(b.batch.Bindings)+len(b.batch.Quotas)+len(b.batch.Credits)+len(b.batch.Status)+len(b.batch.AccountUsage)+len(b.batch.PaidCredits)+len(b.batch.CapacityEvidence) == 0
}

func (b *factBatchBuilder) canMergeStructural(g reportingv1.Batch) bool {
	if len(b.batch.Quotas)+len(g.Quotas) > 1000 ||
		len(b.batch.Credits)+len(g.Credits) > 100 ||
		len(b.batch.PaidCredits)+len(g.PaidCredits) > 100 ||
		len(b.batch.Status)+len(g.Status) > len(reportingv1.Providers) ||
		len(b.batch.AccountUsage)+len(g.AccountUsage) > 32 || len(b.batch.CapacityEvidence)+len(g.CapacityEvidence) > 32 {
		return false
	}
	newUsageFacts := 0
	for _, u := range g.AccountUsage {
		newUsageFacts += len(u.Facts)
	}
	if b.usageFacts+newUsageFacts > reportingv1.MaxContributions {
		return false
	}
	newAccounts := 0
	for _, account := range g.Accounts {
		if _, ok := b.accountIndex[account.Provider+"\x00"+account.ID]; !ok {
			newAccounts++
		}
	}
	if len(b.batch.Accounts)+newAccounts > 32 {
		return false
	}
	newBindings := 0
	for _, binding := range g.Bindings {
		if idx, ok := b.bindingIndex[binding.Provider+"\x00"+binding.LocalScope]; ok {
			if b.batch.Bindings[idx].AccountID != binding.AccountID {
				return false
			}
		} else {
			newBindings++
		}
	}
	if len(b.batch.Bindings)+newBindings > 32 {
		return false
	}
	for _, q := range g.Quotas {
		if _, dup := b.quotaKeys[q.Provider+"\x00"+q.ID]; dup {
			return false
		}
	}
	for _, c := range g.Credits {
		if _, dup := b.creditKeys[c.Provider+"\x00"+c.ID]; dup {
			return false
		}
	}
	for _, c := range g.PaidCredits {
		if _, dup := b.paidCreditIDs[c.ID]; dup {
			return false
		}
	}
	for _, st := range g.Status {
		if _, dup := b.statusProviders[st.Provider]; dup {
			return false
		}
	}
	return true
}

func (b *factBatchBuilder) add(g preparedFactGroup) {
	for _, account := range g.batch.Accounts {
		key := account.Provider + "\x00" + account.ID
		if idx, ok := b.accountIndex[key]; ok {
			if b.batch.Accounts[idx].CollectedAtMS <= account.CollectedAtMS {
				b.batch.Accounts[idx] = account
			}
		} else {
			b.accountIndex[key] = len(b.batch.Accounts)
			b.batch.Accounts = append(b.batch.Accounts, account)
		}
	}
	for _, binding := range g.batch.Bindings {
		key := binding.Provider + "\x00" + binding.LocalScope
		if idx, ok := b.bindingIndex[key]; ok {
			if b.batch.Bindings[idx].ConfirmedAtMS <= binding.ConfirmedAtMS {
				b.batch.Bindings[idx] = binding
			}
		} else {
			b.bindingIndex[key] = len(b.batch.Bindings)
			b.batch.Bindings = append(b.batch.Bindings, binding)
		}
	}
	for _, q := range g.batch.Quotas {
		b.quotaKeys[q.Provider+"\x00"+q.ID] = struct{}{}
	}
	b.batch.Quotas = append(b.batch.Quotas, g.batch.Quotas...)
	for _, c := range g.batch.Credits {
		b.creditKeys[c.Provider+"\x00"+c.ID] = struct{}{}
	}
	b.batch.Credits = append(b.batch.Credits, g.batch.Credits...)
	for _, c := range g.batch.PaidCredits {
		b.paidCreditIDs[c.ID] = struct{}{}
	}
	b.batch.PaidCredits = append(b.batch.PaidCredits, g.batch.PaidCredits...)
	for _, st := range g.batch.Status {
		b.statusProviders[st.Provider] = struct{}{}
	}
	b.batch.Status = append(b.batch.Status, g.batch.Status...)
	for _, u := range g.batch.AccountUsage {
		b.usageFacts += len(u.Facts)
	}
	b.batch.AccountUsage = append(b.batch.AccountUsage, g.batch.AccountUsage...)
	b.batch.CapacityEvidence = append(b.batch.CapacityEvidence, g.batch.CapacityEvidence...)
	b.approxBytes += g.approxBytes
}

// EnqueueFactGroups 将有变化的事实装成有界批次。批量预读 checkpoints 并按估算字节线性封批，
// 消除逐条查库与 O(N^2) 重复 Marshal/Validate；正文与 checkpoint 在单写事务内原子提交。
func (s *State) EnqueueFactGroups(ctx context.Context, partition string, groups []FactsGroup, priorities ...int) (changed bool, err error) {
	priority := 1
	if len(priorities) > 0 {
		priority = priorities[0]
	}
	if len(groups) > 1000 {
		return false, ErrQueueFull
	}
	if len(groups) == 0 {
		return false, nil
	}
	prepared := make([]preparedFactGroup, 0, len(groups))
	keys := make([]string, 0, len(groups))
	seen := make(map[string]string, len(groups))
	for _, group := range groups {
		if !boundedFactsKey(group.Key) || len(group.Batch.Sessions) != 0 {
			return false, ErrProtocol
		}
		batch := group.Batch
		batch.Version = reportingv1.Version
		batch.ID = "00000000-0000-0000-0000-000000000000"
		if batch.Validate() != nil {
			return false, ErrProtocol
		}
		body, err := json.Marshal(batch)
		if err != nil {
			return false, ErrProtocol
		}
		if len(body) > reportingv1.MaxBodyBytes {
			return false, ErrQueueFull
		}
		sum := sha256.Sum256(body)
		digest := hex.EncodeToString(sum[:])
		if earlier, ok := seen[group.Key]; ok {
			if earlier != digest {
				return false, ErrProtocol
			}
			continue
		}
		seen[group.Key] = digest
		prepared = append(prepared, preparedFactGroup{
			key:         group.Key,
			digest:      digest,
			batch:       batch,
			approxBytes: len(body),
		})
		keys = append(keys, group.Key)
	}
	err = s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		existing := make(map[string]string, len(keys))
		for start := 0; start < len(keys); start += 500 {
			var rows []factsCheckpoint
			if err := db.Where("partition = ? AND source_key IN ?", partition, keys[start:min(start+500, len(keys))]).Find(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				existing[row.SourceKey] = row.Digest
			}
		}
		checkpoints := make([]factsCheckpoint, 0, len(prepared))
		batches := make([]reportingv1.Batch, 0, 4)
		builder := newFactBatchBuilder()
		for _, g := range prepared {
			if existing[g.key] == g.digest {
				continue
			}
			checkpoints = append(checkpoints, factsCheckpoint{Partition: partition, SourceKey: g.key, Digest: g.digest})
			if !builder.empty() {
				fits := builder.canMergeStructural(g.batch)
				if fits && builder.approxBytes+g.approxBytes > reportingv1.MaxBodyBytes {
					// 接近 MaxBodyBytes 上限时才实际编码一次核对真实大小。
					candidate := newFactBatchBuilder()
					candidate.add(preparedFactGroup{batch: builder.batch})
					candidate.add(g)
					encoded, err := json.Marshal(candidate.batch)
					if err != nil {
						return ErrProtocol
					}
					if len(encoded) <= reportingv1.MaxBodyBytes {
						candidate.approxBytes = len(encoded)
						builder = candidate
						continue
					}
					fits = false
				}
				if !fits {
					batches = append(batches, builder.batch)
					builder = newFactBatchBuilder()
				}
			}
			builder.add(g)
		}
		if len(checkpoints) == 0 {
			return nil
		}
		if !builder.empty() {
			batches = append(batches, builder.batch)
		}
		rows := make([]queued, 0, len(batches))
		totalBytes := int64(0)
		for _, batch := range batches {
			batch.ID = uuid.NewString()
			if batch.Validate() != nil {
				return ErrProtocol
			}
			body, err := json.Marshal(batch)
			if err != nil {
				return ErrProtocol
			}
			if len(body) > reportingv1.MaxBodyBytes {
				return ErrQueueFull
			}
			rows = append(rows, queued{Partition: partition, BatchID: batch.ID, Priority: priority, Body: body})
			totalBytes += int64(len(body))
		}
		var budget struct{ Count, Bytes int64 }
		budgetQuery := db.Model(&queued{})
		countLimit, byteLimit := QueueBatchBudget-CurrentQueueBatchBudget, QueueByteBudget-CurrentQueueByteBudget
		if priority <= -2 {
			budgetQuery = budgetQuery.Where("priority <= ?", -2)
			countLimit, byteLimit = CurrentQueueBatchBudget, CurrentQueueByteBudget
		} else {
			budgetQuery = budgetQuery.Where("priority > ?", -2)
		}
		if err := budgetQuery.Select("COUNT(*) AS count,COALESCE(SUM(length(body)),0) AS bytes").Scan(&budget).Error; err != nil {
			return err
		}
		if budget.Count+int64(len(rows)) > int64(countLimit) || budget.Bytes+totalBytes > byteLimit {
			return ErrQueueFull
		}
		if err := db.CreateInBatches(rows, 32).Error; err != nil {
			return err
		}
		if err := db.Clauses(clause.OnConflict{UpdateAll: true}).CreateInBatches(checkpoints, 250).Error; err != nil {
			return err
		}
		changed = true
		return nil
	})
	return
}
func batchProvider(batch reportingv1.Batch) string {
	switch {
	case len(batch.Sessions) > 0:
		return batch.Sessions[0].Provider
	case len(batch.Quotas) > 0:
		return batch.Quotas[0].Provider
	case len(batch.Credits) > 0:
		return batch.Credits[0].Provider
	case len(batch.PaidCredits) > 0:
		return batch.PaidCredits[0].Provider
	case len(batch.CapacityEvidence) > 0:
		return batch.CapacityEvidence[0].Provider
	case len(batch.AccountUsage) > 0:
		return batch.AccountUsage[0].Provider
	case len(batch.Accounts) > 0:
		return batch.Accounts[0].Provider
	case len(batch.Bindings) > 0:
		return batch.Bindings[0].Provider
	case len(batch.Status) == 1:
		return batch.Status[0].Provider
	default:
		return "center"
	}
}

// deferBatch 只推迟该不可变批次（包括 session 批与非 session 事实批），防止单批毒丸阻塞其余批次与其他 Provider。
func (s *State) deferBatch(ctx context.Context, item queued, err error) error {
	return s.db.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		var failures int
		if e := db.Raw("SELECT COALESCE(MAX(failures),0) FROM reporting_batch_retries WHERE batch_id=?", item.BatchID).Scan(&failures).Error; e != nil {
			return e
		}
		delay := min(time.Second*time.Duration(1<<min(failures, 9)), 5*time.Minute)
		if errors.Is(err, ErrProcessing) {
			delay = 5 * time.Second
		}
		if errors.Is(err, ErrPublicationFailed) || errors.Is(err, ErrBatchRejected) {
			delay = 5 * time.Minute
		}
		var batch reportingv1.Batch
		if e := json.Unmarshal(item.Body, &batch); e != nil {
			return ErrProtocol
		}
		return db.Exec("INSERT INTO reporting_batch_retries(batch_id,next_attempt_at_ms,state,provider,failures) VALUES(?,?,?,?,?) ON CONFLICT(batch_id) DO UPDATE SET next_attempt_at_ms=excluded.next_attempt_at_ms,state=excluded.state,provider=excluded.provider,failures=excluded.failures", item.BatchID, time.Now().Add(delay).UnixMilli(), finiteState(err), batchProvider(batch), failures+1).Error
	})
}

func (s *State) pendingFailures(ctx context.Context, partition string) (out map[string]error, err error) {
	out = map[string]error{}
	err = s.db.View(ctx, func(_ context.Context, db *gorm.DB) error {
		var rows []struct{ Provider, State string }
		if e := db.Table("reporting_batch_retries r").Select("r.provider,r.state").Joins("JOIN reporting_outbox o ON o.batch_id=r.batch_id").Where("o.partition = ? AND r.next_attempt_at_ms > ?", partition, time.Now().UnixMilli()).Find(&rows).Error; e != nil {
			return e
		}
		for _, r := range rows {
			value := ErrBatchDeferred
			if r.State == "processing" {
				value = ErrProcessing
			}
			if r.State == "publication_failed" {
				value = ErrPublicationFailed
			}
			out[r.Provider] = value
		}
		return nil
	})
	return
}
