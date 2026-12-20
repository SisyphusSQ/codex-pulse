package lightindex

import (
	"context"
	"encoding/hex"
	"errors"
	"math"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

var ErrLightTokenConflict = errors.New("light token generation conflict")

// Source IDs of logical page streams are distinct from physical file IDs.
const PageSourcePrefix = "pages:"
const ForkSourcePrefix = PageSourcePrefix + "fork:"
const PageGapSourcePrefix = PageSourcePrefix + "gap:"

type LightRolloutIdentity struct {
	Path              string
	SourceFileID      string
	Home              LightHomeIdentity
	DeviceID          string
	Inode             int64
	SizeBytes         int64
	MTimeNS           int64
	PrefixBytes       int64
	PrefixSHA256      string
	FingerprintSHA256 string
	Comparison        *LightPrefixComparison
}

// LightPrefixComparison is transient proof of the current file's bytes at the
// previous snapshot prefix length. It allows short files to append without
// persisting or rereading source content through the token parser.
type LightPrefixComparison struct {
	PrefixBytes  int64
	PrefixSHA256 string
}

type LightTokenCheckpoint struct {
	DurableOffset             int64
	Complete                  bool
	InputTokens               int64
	CachedInputTokens         int64
	OutputTokens              int64
	ReasoningTokens           int64
	LastRawInputTokens        *int64
	LastRawInputPresent       bool
	LastRawCachedInputTokens  *int64
	LastRawCachedInputPresent bool
	LastRawOutputTokens       *int64
	LastRawOutputPresent      bool
	LastRawReasoningTokens    *int64
	LastRawReasoningPresent   bool
	CounterEpoch              int64
	CurrentModelKey           *string
	CurrentModelSource        attribution.Source
	LatestEventAtMS           *int64
	PhysicalBytesRead         int64
	LinesSeen                 int64
	CandidateLines            int64
	JSONDecoded               int64
}

type LightTokenDailyDelta struct {
	DayStartMS        int64
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
}

type LightTokenBatch struct {
	SessionID        string
	Generation       int64
	Checkpoint       LightTokenCheckpoint
	DailyDeltas      []LightTokenDailyDelta
	TimedDeltas      []LightTokenTimedDelta
	InvocationDeltas []LightInvocationDelta
	TurnEvents       []throughput.Event
	Activate         bool
	HistoryGap       bool
	UpdatedAtMS      int64
}

type LightTokenTimedDelta struct {
	PriorUsage         *string
	InclusiveReasoning bool
	SourceOffset       int64
	ObservedAtMS       int64
	ModelKey           *string
	ModelSource        attribution.Source
	InputTokens        int64
	CachedInputTokens  int64
	OutputTokens       int64
	ReasoningTokens    int64
}

type LightInvocationDelta struct {
	SourceOffset int64
	Ordinal      int
	ObservedAtMS int64
	Kind         string
	Name         string
	Source       string
	Outcome      string
	DurationMS   *int64
}

type LightInvocationEvent struct {
	SessionID    string
	Generation   int64
	SourceOffset int64
	Ordinal      int
	ObservedAtMS int64
	Kind         string
	Name         string
	Source       string
	Outcome      string
	DurationMS   *int64
}

type LightTokenScan struct {
	SessionID     string
	Generation    int64
	Identity      LightRolloutIdentity
	ParserVersion string
	Checkpoint    LightTokenCheckpoint
	State         string
	UpdatedAtMS   int64
}

type LightSessionTokenUsage struct {
	SessionID         string
	Generation        int64
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
	LatestEventAtMS   *int64
	Complete          bool
}

type LightSessionTokenDaily struct {
	SessionID         string
	Generation        int64
	DayStartMS        int64
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
}

type LightSessionTokenTimed struct {
	SessionID         string
	Generation        int64
	SourceOffset      int64
	ObservedAtMS      int64
	ModelKey          *string
	ModelSource       attribution.Source
	InputTokens       int64
	CachedInputTokens int64
	OutputTokens      int64
	ReasoningTokens   int64
}

type lightTokenScanModel struct {
	SessionID                 string  `gorm:"column:session_id;primaryKey"`
	Generation                int64   `gorm:"column:generation;primaryKey"`
	RolloutPath               string  `gorm:"column:rollout_path"`
	SourceFileID              string  `gorm:"column:source_file_id"`
	HomePath                  string  `gorm:"column:home_path"`
	HomeDeviceID              string  `gorm:"column:home_device_id"`
	HomeInode                 int64   `gorm:"column:home_inode"`
	FileDeviceID              string  `gorm:"column:file_device_id"`
	FileInode                 int64   `gorm:"column:file_inode"`
	FileSizeBytes             int64   `gorm:"column:file_size_bytes"`
	FileMTimeNS               int64   `gorm:"column:file_mtime_ns"`
	PrefixBytes               int64   `gorm:"column:prefix_bytes"`
	PrefixSHA256              string  `gorm:"column:prefix_sha256"`
	FingerprintSHA256         string  `gorm:"column:fingerprint_sha256"`
	ParserVersion             string  `gorm:"column:parser_version"`
	DurableOffset             int64   `gorm:"column:durable_offset"`
	Complete                  bool    `gorm:"column:complete"`
	InputTokens               int64   `gorm:"column:input_tokens"`
	CachedInputTokens         int64   `gorm:"column:cached_input_tokens"`
	OutputTokens              int64   `gorm:"column:output_tokens"`
	ReasoningTokens           int64   `gorm:"column:reasoning_tokens"`
	LastRawInputTokens        *int64  `gorm:"column:last_raw_input_tokens;type:INTEGER CHECK (last_raw_input_tokens IS NULL OR last_raw_input_tokens >= 0)"`
	LastRawInputPresent       bool    `gorm:"column:last_raw_input_present;type:INTEGER NOT NULL DEFAULT 0 CHECK (last_raw_input_present IN (0, 1))"`
	LastRawCachedInputTokens  *int64  `gorm:"column:last_raw_cached_input_tokens;type:INTEGER CHECK (last_raw_cached_input_tokens IS NULL OR last_raw_cached_input_tokens >= 0)"`
	LastRawCachedInputPresent bool    `gorm:"column:last_raw_cached_input_present;type:INTEGER NOT NULL DEFAULT 0 CHECK (last_raw_cached_input_present IN (0, 1))"`
	LastRawOutputTokens       *int64  `gorm:"column:last_raw_output_tokens;type:INTEGER CHECK (last_raw_output_tokens IS NULL OR last_raw_output_tokens >= 0)"`
	LastRawOutputPresent      bool    `gorm:"column:last_raw_output_present;type:INTEGER NOT NULL DEFAULT 0 CHECK (last_raw_output_present IN (0, 1))"`
	LastRawReasoningTokens    *int64  `gorm:"column:last_raw_reasoning_tokens;type:INTEGER CHECK (last_raw_reasoning_tokens IS NULL OR last_raw_reasoning_tokens >= 0)"`
	LastRawReasoningPresent   bool    `gorm:"column:last_raw_reasoning_present;type:INTEGER NOT NULL DEFAULT 0 CHECK (last_raw_reasoning_present IN (0, 1))"`
	CounterEpoch              int64   `gorm:"column:counter_epoch;type:INTEGER NOT NULL DEFAULT 0 CHECK (counter_epoch >= 0)"`
	CurrentModelKey           *string `gorm:"column:current_model_key;type:TEXT CHECK (current_model_key IS NULL OR (length(current_model_key) BETWEEN 1 AND 128))"`
	CurrentModelSource        string  `gorm:"column:current_model_source;type:TEXT NOT NULL DEFAULT 'missing' CHECK (current_model_source IN ('model_canonical','model_alias','missing','invalid_model'))"`
	LatestEventAtMS           *int64  `gorm:"column:latest_event_at_ms"`
	PhysicalBytesRead         int64   `gorm:"column:physical_bytes_read"`
	LinesSeen                 int64   `gorm:"column:lines_seen"`
	CandidateLines            int64   `gorm:"column:candidate_lines"`
	JSONDecoded               int64   `gorm:"column:json_decoded"`
	State                     string  `gorm:"column:state"`
	UpdatedAtMS               int64   `gorm:"column:updated_at_ms"`
}

func (lightTokenScanModel) TableName() string { return "light_token_scans" }

type lightTokenDailyModel struct {
	SessionID         string `gorm:"column:session_id;primaryKey"`
	Generation        int64  `gorm:"column:generation;primaryKey"`
	DayStartMS        int64  `gorm:"column:day_start_ms;primaryKey"`
	InputTokens       int64  `gorm:"column:input_tokens"`
	CachedInputTokens int64  `gorm:"column:cached_input_tokens"`
	OutputTokens      int64  `gorm:"column:output_tokens"`
	ReasoningTokens   int64  `gorm:"column:reasoning_tokens"`
}

func (lightTokenDailyModel) TableName() string { return "light_token_daily" }

type lightTokenTimedModel struct {
	PriorUsage         *string
	InclusiveReasoning bool
	SessionID          string  `gorm:"column:session_id;primaryKey"`
	Generation         int64   `gorm:"column:generation;primaryKey"`
	SourceOffset       int64   `gorm:"column:source_offset;primaryKey"`
	ObservedAtMS       int64   `gorm:"column:observed_at_ms"`
	ModelKey           *string `gorm:"column:model_key;type:TEXT CHECK (model_key IS NULL OR (length(model_key) BETWEEN 1 AND 128))"`
	ModelSource        string  `gorm:"column:model_source;type:TEXT NOT NULL DEFAULT 'missing' CHECK (model_source IN ('model_canonical','model_alias','missing','invalid_model'))"`
	InputTokens        int64   `gorm:"column:input_tokens"`
	CachedInputTokens  int64   `gorm:"column:cached_input_tokens"`
	OutputTokens       int64   `gorm:"column:output_tokens"`
	ReasoningTokens    int64   `gorm:"column:reasoning_tokens"`
}

func (lightTokenTimedModel) TableName() string { return "light_token_timed" }

type lightInvocationModel struct {
	SessionID    string `gorm:"column:session_id;primaryKey"`
	Generation   int64  `gorm:"column:generation;primaryKey"`
	SourceOffset int64  `gorm:"column:source_offset;primaryKey"`
	EventOrdinal int    `gorm:"column:event_ordinal;primaryKey"`
	ObservedAtMS int64  `gorm:"column:observed_at_ms"`
	Kind         string `gorm:"column:kind"`
	Name         string `gorm:"column:name"`
	Source       string `gorm:"column:source"`
	Outcome      string `gorm:"column:outcome"`
	DurationMS   *int64 `gorm:"column:duration_ms"`
}

func (lightInvocationModel) TableName() string { return "light_invocation_events" }

type lightTokenAppendTargetModel struct {
	SessionID         string `gorm:"column:session_id;primaryKey"`
	Generation        int64  `gorm:"column:generation;primaryKey"`
	FileSizeBytes     int64  `gorm:"column:file_size_bytes"`
	FileMTimeNS       int64  `gorm:"column:file_mtime_ns"`
	PrefixBytes       int64  `gorm:"column:prefix_bytes"`
	PrefixSHA256      string `gorm:"column:prefix_sha256"`
	FingerprintSHA256 string `gorm:"column:fingerprint_sha256"`
	UpdatedAtMS       int64  `gorm:"column:updated_at_ms"`
}

func (lightTokenAppendTargetModel) TableName() string { return "light_token_append_targets" }

const lightTokenInsertBatchSize = 200

func loadLightTokenAppendTarget(
	ctx context.Context,
	db *gorm.DB,
	sessionID string,
	generation int64,
) (*lightTokenAppendTargetModel, error) {
	var target lightTokenAppendTargetModel
	err := db.WithContext(ctx).
		Where("session_id = ? AND generation = ?", sessionID, generation).
		Take(&target).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &target, nil
}

func applyAppendTargetToScan(scan lightTokenScanModel, target *lightTokenAppendTargetModel) lightTokenScanModel {
	if target == nil {
		return scan
	}
	scan.FileSizeBytes = target.FileSizeBytes
	scan.FileMTimeNS = target.FileMTimeNS
	scan.PrefixBytes = target.PrefixBytes
	scan.PrefixSHA256 = target.PrefixSHA256
	scan.FingerprintSHA256 = target.FingerprintSHA256
	scan.Complete = false
	scan.State = "building"
	scan.UpdatedAtMS = target.UpdatedAtMS
	return scan
}

func (repository *Repository) StartLightTokenRebuild(
	ctx context.Context,
	sessionID string,
	identity LightRolloutIdentity,
	parserVersion string,
	startedAtMS int64,
) (int64, error) {
	if repository == nil || repository.database == nil {
		return 0, ErrInvalidRepository
	}
	if err := validateLightRolloutIdentity(sessionID, identity, parserVersion, startedAtMS); err != nil {
		return 0, err
	}
	var generation int64
	err := repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		if err := transaction.WithContext(ctx).Where("state_id = 1").Take(&state).Error; err != nil {
			return err
		}
		if state.HomePath != identity.Home.Path || state.HomeDeviceID != identity.Home.DeviceID || state.HomeInode != identity.Home.Inode {
			return ErrLightHomeFence
		}
		var session lightSessionModel
		if err := transaction.WithContext(ctx).Where("session_id = ?", sessionID).Take(&session).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if session.RolloutPath == nil || *session.RolloutPath != identity.Path || session.PendingGeneration != nil {
			return ErrLightTokenConflict
		}
		generation = session.ActiveTokenGeneration + 1
		if generation <= 0 {
			return invalidRecord("light token generation overflow")
		}
		model := lightTokenScanModel{
			SessionID: sessionID, Generation: generation, RolloutPath: identity.Path, SourceFileID: identity.SourceFileID,
			HomePath: identity.Home.Path, HomeDeviceID: identity.Home.DeviceID, HomeInode: identity.Home.Inode,
			FileDeviceID: identity.DeviceID, FileInode: identity.Inode, FileSizeBytes: identity.SizeBytes,
			FileMTimeNS: identity.MTimeNS, PrefixBytes: identity.PrefixBytes, PrefixSHA256: identity.PrefixSHA256,
			FingerprintSHA256: identity.FingerprintSHA256,
			ParserVersion:     parserVersion, CurrentModelSource: string(attribution.SourceMissing),
			State: "building", UpdatedAtMS: startedAtMS,
		}
		if err := transaction.WithContext(ctx).Create(&model).Error; err != nil {
			return err
		}
		session.PendingGeneration = &generation
		session.ScanState = "scanning"
		session.RowUpdatedAtMS = startedAtMS
		if err := transaction.WithContext(ctx).Save(&session).Error; err != nil {
			return err
		}
		state.TokenScanGeneration++
		state.TokenScanState = "running"
		state.TokenScanStartedAtMS = &startedAtMS
		state.TokenScanFinishedAtMS = nil
		state.UpdatedAtMS = startedAtMS
		return transaction.WithContext(ctx).Save(&state).Error
	})
	return generation, err
}

func (repository *Repository) StartLightTokenAppend(
	ctx context.Context,
	sessionID string,
	identity LightRolloutIdentity,
	parserVersion string,
	startedAtMS int64,
) (int64, error) {
	if repository == nil || repository.database == nil {
		return 0, ErrInvalidRepository
	}
	if err := validateLightRolloutIdentity(sessionID, identity, parserVersion, startedAtMS); err != nil {
		return 0, err
	}
	var generation int64
	err := repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		if err := transaction.WithContext(ctx).Where("state_id = 1").Take(&state).Error; err != nil {
			return err
		}
		if state.HomePath != identity.Home.Path || state.HomeDeviceID != identity.Home.DeviceID || state.HomeInode != identity.Home.Inode {
			return ErrLightHomeFence
		}
		var session lightSessionModel
		if err := transaction.WithContext(ctx).Where("session_id = ?", sessionID).Take(&session).Error; err != nil {
			return err
		}
		if session.ActiveTokenGeneration <= 0 || session.PendingGeneration != nil ||
			session.RolloutPath == nil || *session.RolloutPath != identity.Path {
			return ErrLightTokenConflict
		}
		generation = session.ActiveTokenGeneration
		var scan lightTokenScanModel
		if err := transaction.WithContext(ctx).
			Where("session_id = ? AND generation = ?", sessionID, generation).Take(&scan).Error; err != nil {
			return err
		}
		proofBytes := identity.PrefixBytes
		proofSHA256 := identity.PrefixSHA256
		if identity.Comparison != nil {
			proofBytes = identity.Comparison.PrefixBytes
			proofSHA256 = identity.Comparison.PrefixSHA256
		}
		if scan.State != "active" || scan.ParserVersion != parserVersion || scan.RolloutPath != identity.Path ||
			scan.SourceFileID != identity.SourceFileID || scan.FileDeviceID != identity.DeviceID ||
			scan.FileInode != identity.Inode || identity.SizeBytes <= scan.FileSizeBytes ||
			identity.MTimeNS < scan.FileMTimeNS || scan.PrefixBytes != proofBytes ||
			scan.PrefixSHA256 != proofSHA256 {
			return ErrLightTokenConflict
		}
		target := lightTokenAppendTargetModel{
			SessionID:         sessionID,
			Generation:        generation,
			FileSizeBytes:     identity.SizeBytes,
			FileMTimeNS:       identity.MTimeNS,
			PrefixBytes:       identity.PrefixBytes,
			PrefixSHA256:      identity.PrefixSHA256,
			FingerprintSHA256: identity.FingerprintSHA256,
			UpdatedAtMS:       startedAtMS,
		}
		if err := transaction.WithContext(ctx).Create(&target).Error; err != nil {
			return err
		}
		session.PendingGeneration = &generation
		session.ScanState = "scanning"
		session.RowUpdatedAtMS = startedAtMS
		if err := transaction.WithContext(ctx).Save(&session).Error; err != nil {
			return err
		}
		state.TokenScanGeneration++
		state.TokenScanState = "running"
		state.TokenScanStartedAtMS = &startedAtMS
		state.TokenScanFinishedAtMS = nil
		state.UpdatedAtMS = startedAtMS
		return transaction.WithContext(ctx).Save(&state).Error
	})
	return generation, err
}

func (repository *Repository) UpdateLightTokenPendingIdentity(
	ctx context.Context,
	sessionID string,
	expected LightRolloutIdentity,
	next LightRolloutIdentity,
	parserVersion string,
	updatedAtMS int64,
) error {
	if repository == nil || repository.database == nil {
		return ErrInvalidRepository
	}
	if err := validateLightRolloutIdentity(sessionID, expected, parserVersion, updatedAtMS); err != nil {
		return err
	}
	if err := validateLightRolloutIdentity(sessionID, next, parserVersion, updatedAtMS); err != nil {
		return err
	}
	return repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		if err := transaction.WithContext(ctx).Where("state_id = 1").Take(&state).Error; err != nil {
			return err
		}
		if state.HomePath != next.Home.Path || state.HomeDeviceID != next.Home.DeviceID || state.HomeInode != next.Home.Inode {
			return ErrLightHomeFence
		}
		var session lightSessionModel
		if err := transaction.WithContext(ctx).Where("session_id = ?", sessionID).Take(&session).Error; err != nil {
			return err
		}
		if session.PendingGeneration == nil || session.RolloutPath == nil || *session.RolloutPath != next.Path {
			return ErrLightTokenConflict
		}
		var scan lightTokenScanModel
		if err := transaction.WithContext(ctx).
			Where("session_id = ? AND generation = ?", sessionID, *session.PendingGeneration).Take(&scan).Error; err != nil {
			return err
		}
		target, err := loadLightTokenAppendTarget(ctx, transaction, sessionID, *session.PendingGeneration)
		if err != nil {
			return err
		}
		effective := applyAppendTargetToScan(scan, target)
		if effective.State != "building" || effective.ParserVersion != parserVersion ||
			!sameStoredLightIdentity(effective, expected) {
			return ErrLightTokenConflict
		}
		if next.Path != expected.Path || next.SourceFileID != expected.SourceFileID ||
			next.DeviceID != expected.DeviceID || next.Inode != expected.Inode ||
			next.SizeBytes < effective.FileSizeBytes || next.MTimeNS < effective.FileMTimeNS {
			return ErrLightTokenConflict
		}
		proofBytes := next.PrefixBytes
		proofSHA256 := next.PrefixSHA256
		if next.Comparison != nil {
			proofBytes = next.Comparison.PrefixBytes
			proofSHA256 = next.Comparison.PrefixSHA256
		}
		if effective.PrefixBytes != proofBytes || effective.PrefixSHA256 != proofSHA256 {
			return ErrLightTokenConflict
		}
		if target != nil {
			target.FileSizeBytes = next.SizeBytes
			target.FileMTimeNS = next.MTimeNS
			target.PrefixBytes = next.PrefixBytes
			target.PrefixSHA256 = next.PrefixSHA256
			target.FingerprintSHA256 = next.FingerprintSHA256
			target.UpdatedAtMS = updatedAtMS
			if err := transaction.WithContext(ctx).Save(target).Error; err != nil {
				return err
			}
		} else {
			scan.FileSizeBytes = next.SizeBytes
			scan.FileMTimeNS = next.MTimeNS
			scan.PrefixBytes = next.PrefixBytes
			scan.PrefixSHA256 = next.PrefixSHA256
			scan.FingerprintSHA256 = next.FingerprintSHA256
			scan.Complete = false
			scan.UpdatedAtMS = updatedAtMS
			if err := transaction.WithContext(ctx).Save(&scan).Error; err != nil {
				return err
			}
		}
		session.RowUpdatedAtMS = updatedAtMS
		return transaction.WithContext(ctx).Save(&session).Error
	})
}

func (repository *Repository) RestartLightTokenPendingRebuild(
	ctx context.Context,
	sessionID string,
	expected LightRolloutIdentity,
	next LightRolloutIdentity,
	parserVersion string,
	startedAtMS int64,
) (int64, error) {
	if repository == nil || repository.database == nil {
		return 0, ErrInvalidRepository
	}
	if err := validateLightRolloutIdentity(sessionID, expected, parserVersion, startedAtMS); err != nil {
		return 0, err
	}
	if err := validateLightRolloutIdentity(sessionID, next, parserVersion, startedAtMS); err != nil {
		return 0, err
	}
	var generation int64
	err := repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		if err := transaction.WithContext(ctx).Where("state_id = 1").Take(&state).Error; err != nil {
			return err
		}
		if state.HomePath != next.Home.Path || state.HomeDeviceID != next.Home.DeviceID || state.HomeInode != next.Home.Inode {
			return ErrLightHomeFence
		}
		var session lightSessionModel
		if err := transaction.WithContext(ctx).Where("session_id = ?", sessionID).Take(&session).Error; err != nil {
			return err
		}
		if session.PendingGeneration == nil || session.RolloutPath == nil || *session.RolloutPath != next.Path {
			return ErrLightTokenConflict
		}
		pendingGeneration := *session.PendingGeneration
		var scan lightTokenScanModel
		if err := transaction.WithContext(ctx).
			Where("session_id = ? AND generation = ?", sessionID, pendingGeneration).Take(&scan).Error; err != nil {
			return err
		}
		target, err := loadLightTokenAppendTarget(ctx, transaction, sessionID, pendingGeneration)
		if err != nil {
			return err
		}
		effective := applyAppendTargetToScan(scan, target)
		if effective.State != "building" || !sameStoredLightIdentity(effective, expected) {
			return ErrLightTokenConflict
		}
		if pendingGeneration != session.ActiveTokenGeneration {
			if err := transaction.WithContext(ctx).
				Where("session_id = ? AND generation = ?", sessionID, pendingGeneration).
				Delete(&lightTokenScanModel{}).Error; err != nil {
				return err
			}
		} else if target != nil {
			// 原位追加暂存表承载目标元数据，删除暂存行即可让 active 行保持原 Complete/元信息。
			if err := transaction.WithContext(ctx).
				Where("session_id = ? AND generation = ?", sessionID, pendingGeneration).
				Delete(&lightTokenAppendTargetModel{}).Error; err != nil {
				return err
			}
		} else {
			scan.State = "active"
			scan.Complete = scan.DurableOffset == scan.FileSizeBytes
			scan.UpdatedAtMS = startedAtMS
			if err := transaction.WithContext(ctx).Save(&scan).Error; err != nil {
				return err
			}
		}
		session.PendingGeneration = nil
		generation = session.ActiveTokenGeneration + 1
		if generation <= 0 {
			return invalidRecord("light token generation overflow")
		}
		model := lightTokenScanModel{
			SessionID: sessionID, Generation: generation, RolloutPath: next.Path, SourceFileID: next.SourceFileID,
			HomePath: next.Home.Path, HomeDeviceID: next.Home.DeviceID, HomeInode: next.Home.Inode,
			FileDeviceID: next.DeviceID, FileInode: next.Inode, FileSizeBytes: next.SizeBytes,
			FileMTimeNS: next.MTimeNS, PrefixBytes: next.PrefixBytes, PrefixSHA256: next.PrefixSHA256,
			FingerprintSHA256: next.FingerprintSHA256,
			ParserVersion:     parserVersion, CurrentModelSource: string(attribution.SourceMissing),
			State: "building", UpdatedAtMS: startedAtMS,
		}
		if err := transaction.WithContext(ctx).Create(&model).Error; err != nil {
			return err
		}
		session.PendingGeneration = &generation
		session.ScanState = "scanning"
		session.RowUpdatedAtMS = startedAtMS
		if err := transaction.WithContext(ctx).Save(&session).Error; err != nil {
			return err
		}
		state.TokenScanGeneration++
		state.TokenScanState = "running"
		state.TokenScanStartedAtMS = &startedAtMS
		state.TokenScanFinishedAtMS = nil
		state.UpdatedAtMS = startedAtMS
		return transaction.WithContext(ctx).Save(&state).Error
	})
	return generation, err
}

func sameStoredLightIdentity(scan lightTokenScanModel, identity LightRolloutIdentity) bool {
	return scan.RolloutPath == identity.Path && scan.SourceFileID == identity.SourceFileID &&
		scan.FileDeviceID == identity.DeviceID && scan.FileInode == identity.Inode &&
		scan.FileSizeBytes == identity.SizeBytes && scan.FileMTimeNS == identity.MTimeNS &&
		scan.PrefixBytes == identity.PrefixBytes && scan.PrefixSHA256 == identity.PrefixSHA256 &&
		scan.FingerprintSHA256 == identity.FingerprintSHA256
}

func (repository *Repository) CommitLightTokenBatch(ctx context.Context, batch LightTokenBatch) error {
	if repository == nil || repository.database == nil {
		return ErrInvalidRepository
	}
	if err := validateLightTokenBatch(batch); err != nil {
		return err
	}
	return repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var session lightSessionModel
		if err := transaction.WithContext(ctx).Where("session_id = ?", batch.SessionID).Take(&session).Error; err != nil {
			return err
		}
		if session.PendingGeneration == nil || *session.PendingGeneration != batch.Generation {
			return ErrLightTokenConflict
		}
		var scan lightTokenScanModel
		if err := transaction.WithContext(ctx).
			Where("session_id = ? AND generation = ?", batch.SessionID, batch.Generation).Take(&scan).Error; err != nil {
			return err
		}
		if session.RolloutPath == nil || *session.RolloutPath != scan.RolloutPath {
			return ErrLightTokenConflict
		}
		target, err := loadLightTokenAppendTarget(ctx, transaction, batch.SessionID, batch.Generation)
		if err != nil {
			return err
		}
		effective := applyAppendTargetToScan(scan, target)
		if err := validateLightCheckpointAdvance(effective, batch.Checkpoint); err != nil {
			return err
		}
		if err := reconcileLightTokenBatchDelta(scan, batch); err != nil {
			return err
		}
		if len(batch.DailyDeltas) > 0 {
			dailyModels := make([]lightTokenDailyModel, 0, len(batch.DailyDeltas))
			for _, delta := range batch.DailyDeltas {
				dailyModels = append(dailyModels, lightTokenDailyModel{
					SessionID: batch.SessionID, Generation: batch.Generation, DayStartMS: delta.DayStartMS,
					InputTokens: delta.InputTokens, CachedInputTokens: delta.CachedInputTokens,
					OutputTokens: delta.OutputTokens, ReasoningTokens: delta.ReasoningTokens,
				})
			}
			if err := transaction.WithContext(ctx).Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "session_id"}, {Name: "generation"}, {Name: "day_start_ms"}},
				DoUpdates: clause.Assignments(map[string]any{
					"input_tokens":        gorm.Expr("light_token_daily.input_tokens + excluded.input_tokens"),
					"cached_input_tokens": gorm.Expr("light_token_daily.cached_input_tokens + excluded.cached_input_tokens"),
					"output_tokens":       gorm.Expr("light_token_daily.output_tokens + excluded.output_tokens"),
					"reasoning_tokens":    gorm.Expr("light_token_daily.reasoning_tokens + excluded.reasoning_tokens"),
				}),
			}).CreateInBatches(&dailyModels, lightTokenInsertBatchSize).Error; err != nil {
				return err
			}
		}
		if len(batch.TimedDeltas) > 0 {
			timedModels := make([]lightTokenTimedModel, 0, len(batch.TimedDeltas))
			for _, delta := range batch.TimedDeltas {
				timedModels = append(timedModels, lightTokenTimedModel{
					InclusiveReasoning: delta.InclusiveReasoning, PriorUsage: delta.PriorUsage,
					SessionID: batch.SessionID, Generation: batch.Generation,
					SourceOffset: delta.SourceOffset, ObservedAtMS: delta.ObservedAtMS,
					ModelKey: clonePtr(delta.ModelKey), ModelSource: string(lightModelSource(delta.ModelSource)),
					InputTokens: delta.InputTokens, CachedInputTokens: delta.CachedInputTokens,
					OutputTokens: delta.OutputTokens, ReasoningTokens: delta.ReasoningTokens,
				})
			}
			result := transaction.WithContext(ctx).
				Clauses(clause.OnConflict{DoNothing: true}).
				CreateInBatches(&timedModels, lightTokenInsertBatchSize)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(timedModels)) {
				return ErrLightTokenConflict
			}
		}
		if len(batch.InvocationDeltas) > 0 {
			invocationModels := make([]lightInvocationModel, 0, len(batch.InvocationDeltas))
			for _, delta := range batch.InvocationDeltas {
				invocationModels = append(invocationModels, lightInvocationModel{
					SessionID: batch.SessionID, Generation: batch.Generation,
					SourceOffset: delta.SourceOffset, EventOrdinal: delta.Ordinal,
					ObservedAtMS: delta.ObservedAtMS, Kind: delta.Kind, Name: delta.Name,
					Source: delta.Source, Outcome: delta.Outcome, DurationMS: clonePtr(delta.DurationMS),
				})
			}
			result := transaction.WithContext(ctx).
				Clauses(clause.OnConflict{DoNothing: true}).
				CreateInBatches(&invocationModels, lightTokenInsertBatchSize)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != int64(len(invocationModels)) {
				return ErrLightTokenConflict
			}
		}
		if err := commitTurnEvents(transaction.WithContext(ctx), batch); err != nil {
			return err
		}
		if batch.Activate {
			if err := reconcileStoredLightTimedTotals(
				ctx,
				transaction,
				batch.SessionID,
				batch.Generation,
				batch.Checkpoint,
			); err != nil {
				return err
			}
			if !batch.Checkpoint.Complete || batch.Checkpoint.DurableOffset != effective.FileSizeBytes {
				return invalidRecord("active light token generation must be complete")
			}
		}
		// Publishing any append batch advances the visible counters and offset.
		// Keep the matching target fingerprint and report partial until its EOF.
		effective.State = scan.State
		scan = effective
		applyLightCheckpoint(&scan, batch.Checkpoint, batch.UpdatedAtMS)
		if batch.Activate {
			scan.State = "active"
		}
		if err := transaction.WithContext(ctx).Save(&scan).Error; err != nil {
			return err
		}
		if !batch.Activate {
			session.ScanState = "partial"
			session.RowUpdatedAtMS = batch.UpdatedAtMS
			return transaction.WithContext(ctx).Save(&session).Error
		}
		if target != nil {
			if err := transaction.WithContext(ctx).
				Where("session_id = ? AND generation = ?", batch.SessionID, batch.Generation).
				Delete(&lightTokenAppendTargetModel{}).Error; err != nil {
				return err
			}
		}
		session.ActiveTokenGeneration = batch.Generation
		session.PendingGeneration = nil
		session.ScanState = "complete"
		if batch.HistoryGap {
			session.ScanState = "deferred"
		}
		session.RowUpdatedAtMS = batch.UpdatedAtMS
		if err := transaction.WithContext(ctx).Save(&session).Error; err != nil {
			return err
		}
		return transaction.WithContext(ctx).
			Where("session_id = ? AND generation <> ?", batch.SessionID, batch.Generation).
			Delete(&lightTokenScanModel{}).Error
	})
}

type lightTokenCounters struct {
	input     int64
	cached    int64
	output    int64
	reasoning int64
}

func reconcileLightTokenBatchDelta(
	previous lightTokenScanModel,
	batch LightTokenBatch,
) error {
	want := lightTokenCounters{
		input:     batch.Checkpoint.InputTokens - previous.InputTokens,
		cached:    batch.Checkpoint.CachedInputTokens - previous.CachedInputTokens,
		output:    batch.Checkpoint.OutputTokens - previous.OutputTokens,
		reasoning: batch.Checkpoint.ReasoningTokens - previous.ReasoningTokens,
	}
	got := lightTokenCounters{}
	seenOffsets := make(map[int64]struct{}, len(batch.TimedDeltas))
	for _, delta := range batch.TimedDeltas {
		if _, duplicated := seenOffsets[delta.SourceOffset]; duplicated {
			return ErrLightTokenConflict
		}
		seenOffsets[delta.SourceOffset] = struct{}{}
		var err error
		got.input, err = checkedAdd(got.input, delta.InputTokens)
		if err == nil {
			got.cached, err = checkedAdd(got.cached, delta.CachedInputTokens)
		}
		if err == nil {
			got.output, err = checkedAdd(got.output, delta.OutputTokens)
		}
		if err == nil {
			got.reasoning, err = checkedAdd(got.reasoning, delta.ReasoningTokens)
		}
		if err != nil {
			return ErrLightTokenConflict
		}
	}
	if !lightTokenCountersEqual(got, want) ||
		!lightTokenCounterTotalsEqual(got, want) {
		return ErrLightTokenConflict
	}
	return nil
}

func reconcileStoredLightTimedTotals(
	ctx context.Context,
	transaction *gorm.DB,
	sessionID string,
	generation int64,
	checkpoint LightTokenCheckpoint,
) error {
	var stored struct {
		InputTokens       int64 `gorm:"column:input_tokens"`
		CachedInputTokens int64 `gorm:"column:cached_input_tokens"`
		OutputTokens      int64 `gorm:"column:output_tokens"`
		ReasoningTokens   int64 `gorm:"column:reasoning_tokens"`
	}
	if err := transaction.WithContext(ctx).
		Table("light_token_timed").
		Select(`COALESCE(SUM(input_tokens), 0) AS input_tokens,
			COALESCE(SUM(cached_input_tokens), 0) AS cached_input_tokens,
			COALESCE(SUM(output_tokens), 0) AS output_tokens,
			COALESCE(SUM(reasoning_tokens), 0) AS reasoning_tokens`).
		Where("session_id = ? AND generation = ?", sessionID, generation).
		Scan(&stored).Error; err != nil {
		return err
	}
	got := lightTokenCounters{
		input: stored.InputTokens, cached: stored.CachedInputTokens,
		output: stored.OutputTokens, reasoning: stored.ReasoningTokens,
	}
	want := lightTokenCounters{
		input: checkpoint.InputTokens, cached: checkpoint.CachedInputTokens,
		output: checkpoint.OutputTokens, reasoning: checkpoint.ReasoningTokens,
	}
	if !lightTokenCountersEqual(got, want) ||
		!lightTokenCounterTotalsEqual(got, want) {
		return ErrLightTokenConflict
	}
	return nil
}

func lightTokenCountersEqual(left, right lightTokenCounters) bool {
	return left.input == right.input &&
		left.cached == right.cached &&
		left.output == right.output &&
		left.reasoning == right.reasoning
}

func lightTokenCounterTotalsEqual(left, right lightTokenCounters) bool {
	leftTotal, leftErr := checkedAdd(left.input, left.output)
	if leftErr == nil {
		leftTotal, leftErr = checkedAdd(leftTotal, left.reasoning)
	}
	rightTotal, rightErr := checkedAdd(right.input, right.output)
	if rightErr == nil {
		rightTotal, rightErr = checkedAdd(rightTotal, right.reasoning)
	}
	return leftErr == nil && rightErr == nil && leftTotal == rightTotal
}

func (repository *Repository) PendingLightTokenScan(ctx context.Context, sessionID string) (LightTokenScan, error) {
	if repository == nil || repository.database == nil || sessionID == "" {
		return LightTokenScan{}, ErrInvalidRepository
	}
	var scan lightTokenScanModel
	var target *lightTokenAppendTargetModel
	err := repository.database.ViewSnapshot(ctx, func(ctx context.Context, connection *gorm.DB) error {
		result := connection.WithContext(ctx).Table("light_token_scans AS scans").
			Select("scans.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = scans.session_id AND sessions.pending_token_generation = scans.generation").
			Where("scans.session_id = ?", sessionID).Take(&scan)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if result.Error != nil {
			return result.Error
		}
		var err error
		target, err = loadLightTokenAppendTarget(ctx, connection, scan.SessionID, scan.Generation)
		return err
	})
	return lightTokenScanFromModel(applyAppendTargetToScan(scan, target)), err
}

func (repository *Repository) ActiveLightTokenScan(ctx context.Context, sessionID string) (LightTokenScan, error) {
	if repository == nil || repository.database == nil || sessionID == "" {
		return LightTokenScan{}, ErrInvalidRepository
	}
	var scan lightTokenScanModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		result := connection.WithContext(ctx).Table("light_token_scans AS scans").
			Select("scans.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = scans.session_id AND sessions.active_token_generation = scans.generation").
			Where("scans.session_id = ?", sessionID).Take(&scan)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return result.Error
	})
	return lightTokenScanFromModel(scan), err
}

func (repository *Repository) LightSessionTokenUsage(ctx context.Context, sessionID string) (LightSessionTokenUsage, error) {
	if repository == nil || repository.database == nil || sessionID == "" {
		return LightSessionTokenUsage{}, ErrInvalidRepository
	}
	var scan lightTokenScanModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		result := connection.WithContext(ctx).Table("light_token_scans AS scans").
			Select("scans.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = scans.session_id AND sessions.active_token_generation = scans.generation").
			Where("scans.session_id = ?", sessionID).Take(&scan)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return result.Error
	})
	if err != nil {
		return LightSessionTokenUsage{}, err
	}
	return LightSessionTokenUsage{
		SessionID: scan.SessionID, Generation: scan.Generation, InputTokens: scan.InputTokens,
		CachedInputTokens: scan.CachedInputTokens, OutputTokens: scan.OutputTokens,
		ReasoningTokens: scan.ReasoningTokens, LatestEventAtMS: scan.LatestEventAtMS, Complete: scan.Complete && !strings.HasPrefix(scan.SourceFileID, PageGapSourcePrefix),
	}, nil
}

func (repository *Repository) LightSessionTokenDaily(ctx context.Context, sessionID string) ([]LightSessionTokenDaily, error) {
	if repository == nil || repository.database == nil || sessionID == "" {
		return nil, ErrInvalidRepository
	}
	var models []lightTokenDailyModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Table("light_token_daily AS daily").
			Select("daily.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = daily.session_id AND sessions.active_token_generation = daily.generation").
			Where("daily.session_id = ?", sessionID).Order("daily.day_start_ms").Find(&models).Error
	})
	if err != nil {
		return nil, err
	}
	output := make([]LightSessionTokenDaily, 0, len(models))
	for _, model := range models {
		output = append(output, LightSessionTokenDaily{
			SessionID: model.SessionID, Generation: model.Generation, DayStartMS: model.DayStartMS,
			InputTokens: model.InputTokens, CachedInputTokens: model.CachedInputTokens,
			OutputTokens: model.OutputTokens, ReasoningTokens: model.ReasoningTokens,
		})
	}
	return output, nil
}

func (repository *Repository) LightSessionTokenTimed(
	ctx context.Context,
	sessionID string,
	startAtMS int64,
	endAtMS int64,
) ([]LightSessionTokenTimed, error) {
	if repository == nil || repository.database == nil || sessionID == "" || startAtMS < 0 || endAtMS <= startAtMS {
		return nil, ErrInvalidRepository
	}
	var models []lightTokenTimedModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Table("light_token_timed AS timed").
			Select("timed.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = timed.session_id AND sessions.active_token_generation = timed.generation").
			Where("timed.session_id = ? AND timed.observed_at_ms >= ? AND timed.observed_at_ms < ?", sessionID, startAtMS, endAtMS).
			Order("timed.observed_at_ms, timed.source_offset").Find(&models).Error
	})
	if err != nil {
		return nil, err
	}
	output := make([]LightSessionTokenTimed, 0, len(models))
	for _, model := range models {
		output = append(output, LightSessionTokenTimed{
			SessionID: model.SessionID, Generation: model.Generation, SourceOffset: model.SourceOffset,
			ObservedAtMS: model.ObservedAtMS, ModelKey: clonePtr(model.ModelKey),
			ModelSource: attribution.Source(model.ModelSource), InputTokens: model.InputTokens,
			CachedInputTokens: model.CachedInputTokens, OutputTokens: model.OutputTokens,
			ReasoningTokens: model.ReasoningTokens,
		})
	}
	return output, nil
}

func (repository *Repository) ListLightInvocations(
	ctx context.Context,
	startAtMS int64,
	endAtMS int64,
) ([]LightInvocationEvent, error) {
	if repository == nil || repository.database == nil || startAtMS < 0 || endAtMS <= startAtMS {
		return nil, ErrInvalidRepository
	}
	var models []lightInvocationModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Table("light_invocation_events AS events").
			Select("events.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = events.session_id AND sessions.active_token_generation = events.generation").
			Where("events.observed_at_ms >= ? AND events.observed_at_ms < ?", startAtMS, endAtMS).
			Order("events.observed_at_ms, events.session_id, events.source_offset, events.event_ordinal").
			Find(&models).Error
	})
	if err != nil {
		return nil, err
	}
	output := make([]LightInvocationEvent, 0, len(models))
	for _, model := range models {
		output = append(output, LightInvocationEvent{
			SessionID: model.SessionID, Generation: model.Generation,
			SourceOffset: model.SourceOffset, Ordinal: model.EventOrdinal,
			ObservedAtMS: model.ObservedAtMS, Kind: model.Kind, Name: model.Name,
			Source: model.Source, Outcome: model.Outcome, DurationMS: clonePtr(model.DurationMS),
		})
	}
	return output, nil
}

func validateLightRolloutIdentity(sessionID string, identity LightRolloutIdentity, parserVersion string, timestampMS int64) error {
	prefixDigest, prefixDigestErr := hex.DecodeString(identity.PrefixSHA256)
	fingerprintDigest, fingerprintDigestErr := hex.DecodeString(identity.FingerprintSHA256)
	if sessionID == "" || identity.Path == "" || identity.SourceFileID == "" || identity.Home.Path == "" || identity.Home.DeviceID == "" ||
		identity.Home.Inode <= 0 || identity.DeviceID == "" || identity.Inode <= 0 || identity.SizeBytes < 0 ||
		identity.PrefixBytes < 0 || identity.PrefixBytes > identity.SizeBytes || prefixDigestErr != nil || len(prefixDigest) != 32 ||
		fingerprintDigestErr != nil || len(fingerprintDigest) != 32 ||
		strings.TrimSpace(parserVersion) == "" || timestampMS < 0 {
		return invalidRecord("invalid light rollout identity")
	}
	if identity.Comparison != nil {
		comparisonDigest, comparisonDigestErr := hex.DecodeString(identity.Comparison.PrefixSHA256)
		if identity.Comparison.PrefixBytes < 0 || identity.Comparison.PrefixBytes > identity.PrefixBytes ||
			comparisonDigestErr != nil || len(comparisonDigest) != 32 {
			return invalidRecord("invalid light rollout comparison")
		}
	}
	return nil
}

func validateLightTokenBatch(batch LightTokenBatch) error {
	checkpoint := batch.Checkpoint
	if batch.SessionID == "" || batch.Generation <= 0 || batch.UpdatedAtMS < 0 || checkpoint.DurableOffset < 0 ||
		checkpoint.InputTokens < 0 || checkpoint.CachedInputTokens < 0 || checkpoint.OutputTokens < 0 ||
		checkpoint.ReasoningTokens < 0 || checkpoint.PhysicalBytesRead < 0 || checkpoint.LinesSeen < 0 ||
		checkpoint.CandidateLines < 0 || checkpoint.JSONDecoded < 0 || checkpoint.CounterEpoch < 0 ||
		checkpoint.CachedInputTokens > checkpoint.InputTokens ||
		!validLightRawCounter(checkpoint.LastRawInputPresent, checkpoint.LastRawInputTokens) ||
		!validLightRawCounter(checkpoint.LastRawCachedInputPresent, checkpoint.LastRawCachedInputTokens) ||
		!validLightRawCounter(checkpoint.LastRawOutputPresent, checkpoint.LastRawOutputTokens) ||
		!validLightRawCounter(checkpoint.LastRawReasoningPresent, checkpoint.LastRawReasoningTokens) ||
		!validLightModelAttribution(checkpoint.CurrentModelKey, checkpoint.CurrentModelSource) ||
		(checkpoint.LatestEventAtMS != nil && *checkpoint.LatestEventAtMS < 0) {
		return invalidRecord("invalid light token batch")
	}
	for _, delta := range batch.DailyDeltas {
		if delta.DayStartMS < 0 || delta.DayStartMS%86_400_000 != 0 || delta.InputTokens < 0 ||
			delta.CachedInputTokens < 0 || delta.OutputTokens < 0 || delta.ReasoningTokens < 0 {
			return invalidRecord("invalid light token daily delta")
		}
	}
	outputByOffset := make(map[int64]int64, len(batch.TimedDeltas))
	for _, delta := range batch.TimedDeltas {
		if delta.SourceOffset <= 0 || delta.SourceOffset > checkpoint.DurableOffset || delta.ObservedAtMS < 0 ||
			delta.InputTokens < 0 || delta.CachedInputTokens < 0 || delta.OutputTokens < 0 || delta.ReasoningTokens < 0 ||
			!validLightModelAttribution(delta.ModelKey, delta.ModelSource) {
			return invalidRecord("invalid light token timed delta")
		}
		outputByOffset[delta.SourceOffset] = delta.OutputTokens
		if delta.InclusiveReasoning {
			if delta.ReasoningTokens <= 0 || delta.OutputTokens > math.MaxInt64-delta.ReasoningTokens {
				return invalidRecord("invalid inclusive output")
			}
			outputByOffset[delta.SourceOffset] += delta.ReasoningTokens
		}
	}
	for _, delta := range batch.InvocationDeltas {
		if !validLightInvocationDelta(delta, checkpoint.DurableOffset) {
			return invalidRecord("invalid light invocation delta")
		}
	}
	for _, event := range batch.TurnEvents {
		if err := validateTurnEvent(event, checkpoint.DurableOffset); err != nil {
			return err
		}
		if event.Kind == "usage" && event.OutputDelta != nil &&
			(!event.OutputObserved || *event.OutputDelta != outputByOffset[event.Offset]) {
			return invalidRecord("throughput output differs from token delta")
		}
	}
	return nil
}

func validateLightCheckpointAdvance(previous lightTokenScanModel, current LightTokenCheckpoint) error {
	if current.DurableOffset < previous.DurableOffset || current.DurableOffset > previous.FileSizeBytes ||
		current.InputTokens < previous.InputTokens || current.CachedInputTokens < previous.CachedInputTokens ||
		current.OutputTokens < previous.OutputTokens || current.ReasoningTokens < previous.ReasoningTokens ||
		current.CounterEpoch < previous.CounterEpoch ||
		current.PhysicalBytesRead < previous.PhysicalBytesRead || current.LinesSeen < previous.LinesSeen ||
		current.CandidateLines < previous.CandidateLines || current.JSONDecoded < previous.JSONDecoded {
		return ErrLightTokenConflict
	}
	return nil
}

func applyLightCheckpoint(model *lightTokenScanModel, checkpoint LightTokenCheckpoint, updatedAtMS int64) {
	model.DurableOffset = checkpoint.DurableOffset
	model.Complete = checkpoint.Complete
	model.InputTokens = checkpoint.InputTokens
	model.CachedInputTokens = checkpoint.CachedInputTokens
	model.OutputTokens = checkpoint.OutputTokens
	model.ReasoningTokens = checkpoint.ReasoningTokens
	model.LastRawInputTokens = clonePtr(checkpoint.LastRawInputTokens)
	model.LastRawInputPresent = checkpoint.LastRawInputPresent
	model.LastRawCachedInputTokens = clonePtr(checkpoint.LastRawCachedInputTokens)
	model.LastRawCachedInputPresent = checkpoint.LastRawCachedInputPresent
	model.LastRawOutputTokens = clonePtr(checkpoint.LastRawOutputTokens)
	model.LastRawOutputPresent = checkpoint.LastRawOutputPresent
	model.LastRawReasoningTokens = clonePtr(checkpoint.LastRawReasoningTokens)
	model.LastRawReasoningPresent = checkpoint.LastRawReasoningPresent
	model.CounterEpoch = checkpoint.CounterEpoch
	model.CurrentModelKey = clonePtr(checkpoint.CurrentModelKey)
	model.CurrentModelSource = string(lightModelSource(checkpoint.CurrentModelSource))
	model.LatestEventAtMS = checkpoint.LatestEventAtMS
	model.PhysicalBytesRead = checkpoint.PhysicalBytesRead
	model.LinesSeen = checkpoint.LinesSeen
	model.CandidateLines = checkpoint.CandidateLines
	model.JSONDecoded = checkpoint.JSONDecoded
	model.UpdatedAtMS = updatedAtMS
}

func lightTokenScanFromModel(model lightTokenScanModel) LightTokenScan {
	return LightTokenScan{
		SessionID: model.SessionID, Generation: model.Generation,
		Identity: LightRolloutIdentity{
			Path: model.RolloutPath, SourceFileID: model.SourceFileID,
			Home:     LightHomeIdentity{Path: model.HomePath, DeviceID: model.HomeDeviceID, Inode: model.HomeInode},
			DeviceID: model.FileDeviceID, Inode: model.FileInode, SizeBytes: model.FileSizeBytes,
			MTimeNS: model.FileMTimeNS, PrefixBytes: model.PrefixBytes, PrefixSHA256: model.PrefixSHA256,
			FingerprintSHA256: model.FingerprintSHA256,
		},
		ParserVersion: model.ParserVersion,
		Checkpoint: LightTokenCheckpoint{
			DurableOffset: model.DurableOffset, Complete: model.Complete,
			InputTokens: model.InputTokens, CachedInputTokens: model.CachedInputTokens,
			OutputTokens: model.OutputTokens, ReasoningTokens: model.ReasoningTokens,
			LastRawInputTokens: clonePtr(model.LastRawInputTokens), LastRawInputPresent: model.LastRawInputPresent,
			LastRawCachedInputTokens:  clonePtr(model.LastRawCachedInputTokens),
			LastRawCachedInputPresent: model.LastRawCachedInputPresent,
			LastRawOutputTokens:       clonePtr(model.LastRawOutputTokens), LastRawOutputPresent: model.LastRawOutputPresent,
			LastRawReasoningTokens:  clonePtr(model.LastRawReasoningTokens),
			LastRawReasoningPresent: model.LastRawReasoningPresent, CounterEpoch: model.CounterEpoch,
			CurrentModelKey:    clonePtr(model.CurrentModelKey),
			CurrentModelSource: attribution.Source(model.CurrentModelSource),
			LatestEventAtMS:    model.LatestEventAtMS, PhysicalBytesRead: model.PhysicalBytesRead,
			LinesSeen: model.LinesSeen, CandidateLines: model.CandidateLines, JSONDecoded: model.JSONDecoded,
		},
		State: model.State, UpdatedAtMS: model.UpdatedAtMS,
	}
}

func lightModelSource(source attribution.Source) attribution.Source {
	if source == "" {
		return attribution.SourceMissing
	}
	return source
}

func validLightRawCounter(present bool, value *int64) bool {
	if !present {
		return value == nil
	}
	return value != nil && *value >= 0
}

func validLightModelAttribution(modelKey *string, source attribution.Source) bool {
	source = lightModelSource(source)
	switch source {
	case attribution.SourceModelCanonical, attribution.SourceModelAlias:
		return modelKey != nil && attribution.NormalizeModel(*modelKey).Key == *modelKey
	case attribution.SourceMissing, attribution.SourceInvalidModel:
		return modelKey == nil
	default:
		return false
	}
}

func clonePtr[T any](value *T) *T {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

func validLightInvocationDelta(delta LightInvocationDelta, durableOffset int64) bool {
	if delta.SourceOffset <= 0 || delta.SourceOffset > durableOffset || delta.Ordinal < 0 ||
		delta.ObservedAtMS < 0 || delta.ObservedAtMS > 9_007_199_254_740_991 ||
		len(delta.Name) == 0 || len(delta.Name) > 128 || strings.TrimSpace(delta.Name) != delta.Name ||
		(delta.DurationMS != nil && (*delta.DurationMS < 0 || *delta.DurationMS > 9_007_199_254_740_991)) {
		return false
	}
	if delta.Kind != "tool" && delta.Kind != "skill" {
		return false
	}
	switch delta.Source {
	case "response_function", "response_custom", "exec_nested", "mcp", "web_search", "image_generation":
		if delta.Kind != "tool" {
			return false
		}
	case "skill_explicit", "skill_file_loaded":
		if delta.Kind != "skill" {
			return false
		}
	default:
		return false
	}
	return delta.Outcome == "unknown" || delta.Outcome == "succeeded" || delta.Outcome == "failed"
}
