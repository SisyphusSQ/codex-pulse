package lightindex

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrLightHomeFence = errors.New("light index Home identity changed")

type LightHomeIdentity struct {
	Path     string
	DeviceID string
	Inode    int64
}

type LightSessionMetadata struct {
	Origin             string
	ParentSessionID    *string
	SessionID          string
	ThreadName         *string
	CWD                string
	RolloutPath        *string
	CreatedAtMS        int64
	UpdatedAtMS        int64
	RecencyAtMS        *int64
	MetadataGeneration int64
	ActiveGeneration   int64
	PendingGeneration  *int64
	ScanState          string
}

func (s LightSessionMetadata) SpawnedAtMS() int64 {
	if s.ParentSessionID == nil {
		return 0
	}
	return s.CreatedAtMS
}

type LightMetadataSnapshot struct {
	Home       LightHomeIdentity
	Generation int64
	ReadyAtMS  int64
	Sessions   []LightSessionMetadata
}

type LightIndexState struct {
	Home                  LightHomeIdentity
	MetadataGeneration    int64
	MetadataReadyAtMS     *int64
	TokenScanGeneration   int64
	TokenScanState        string
	TokenScanStartedAtMS  *int64
	TokenScanFinishedAtMS *int64
	UpdatedAtMS           int64
}

// LightSessionScanSnapshot groups the current metadata and token scan heads
// from one read transaction for a lightweight refresh cycle.
type LightSessionScanSnapshot struct {
	Session LightSessionMetadata
	Active  *LightTokenScan
	Pending *LightTokenScan
}

type lightIndexStateModel struct {
	StateID               int    `gorm:"column:state_id;primaryKey"`
	HomePath              string `gorm:"column:home_path"`
	HomeDeviceID          string `gorm:"column:home_device_id"`
	HomeInode             int64  `gorm:"column:home_inode"`
	MetadataGeneration    int64  `gorm:"column:metadata_generation"`
	MetadataReadyAtMS     *int64 `gorm:"column:metadata_ready_at_ms"`
	TokenScanGeneration   int64  `gorm:"column:token_scan_generation"`
	TokenScanState        string `gorm:"column:token_scan_state"`
	TokenScanStartedAtMS  *int64 `gorm:"column:token_scan_started_at_ms"`
	TokenScanFinishedAtMS *int64 `gorm:"column:token_scan_finished_at_ms"`
	UpdatedAtMS           int64  `gorm:"column:updated_at_ms"`
}

func (lightIndexStateModel) TableName() string { return "light_index_state" }

type lightSessionModel struct {
	Origin                string  `gorm:"column:origin"`
	ParentSessionID       *string `gorm:"column:parent_session_id"`
	SessionID             string  `gorm:"column:session_id;primaryKey"`
	ThreadName            *string `gorm:"column:thread_name"`
	CWD                   string  `gorm:"column:cwd"`
	RolloutPath           *string `gorm:"column:rollout_path"`
	CreatedAtMS           int64   `gorm:"column:created_at_ms"`
	UpdatedAtMS           int64   `gorm:"column:updated_at_ms"`
	RecencyAtMS           *int64  `gorm:"column:recency_at_ms"`
	MetadataGeneration    int64   `gorm:"column:metadata_generation"`
	ActiveTokenGeneration int64   `gorm:"column:active_token_generation"`
	PendingGeneration     *int64  `gorm:"column:pending_token_generation"`
	ScanState             string  `gorm:"column:scan_state"`
	RowUpdatedAtMS        int64   `gorm:"column:row_updated_at_ms"`
}

func (lightSessionModel) TableName() string { return "light_sessions" }

func (repository *Repository) ReplaceLightMetadata(ctx context.Context, snapshot LightMetadataSnapshot) error {
	_, err := repository.replaceLightMetadata(ctx, snapshot, nil, false)
	return err
}

// ReconcileLightMetadata publishes a new metadata generation only when the
// App Server snapshot changes. Periodic refreshes therefore do not invalidate
// query cursors or rewrite every light_sessions row for an identical snapshot.
func (repository *Repository) ReconcileLightMetadata(
	ctx context.Context,
	snapshot LightMetadataSnapshot,
) (bool, error) {
	return repository.replaceLightMetadata(ctx, snapshot, nil, true)
}

// ReplaceLightMetadataForHomeSwitch atomically fences the previously confirmed
// Home and replaces only the lightweight derived index. Rollout files are never
// modified; old session/token rows are removed through their foreign-key
// cascades before the new Home becomes visible.
func (repository *Repository) ReplaceLightMetadataForHomeSwitch(
	ctx context.Context,
	expected LightHomeIdentity,
	snapshot LightMetadataSnapshot,
) error {
	if err := validateLightHomeIdentity(expected); err != nil || expected == snapshot.Home {
		return invalidRecord("invalid light Home switch")
	}
	_, err := repository.replaceLightMetadata(ctx, snapshot, &expected, false)
	return err
}

// MigrateLightHomeIdentity 只改写同一路径、同一 inode 的根身份表示，
// 保留轻量索引 generation、session 与 token 派生结果。
func (repository *Repository) MigrateLightHomeIdentity(
	ctx context.Context,
	expected LightHomeIdentity,
	next LightHomeIdentity,
) (bool, error) {
	if repository == nil || repository.database == nil {
		return false, ErrInvalidRepository
	}
	if validateLightHomeIdentity(expected) != nil || validateLightHomeIdentity(next) != nil ||
		expected.Path != next.Path || expected.Inode != next.Inode ||
		expected.DeviceID == next.DeviceID {
		return false, invalidRecord("invalid light Home identity migration")
	}
	migrated := false
	err := repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		result := transaction.WithContext(ctx).Where("state_id = 1").Take(&state)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return nil
		}
		if result.Error != nil {
			return result.Error
		}
		current := LightHomeIdentity{
			Path: state.HomePath, DeviceID: state.HomeDeviceID, Inode: state.HomeInode,
		}
		if current != expected {
			return ErrLightHomeFence
		}
		var mismatchedScans int64
		if err := transaction.WithContext(ctx).Model(&lightTokenScanModel{}).
			Where(
				"home_path <> ? OR home_device_id <> ? OR home_inode <> ?",
				expected.Path,
				expected.DeviceID,
				expected.Inode,
			).
			Count(&mismatchedScans).Error; err != nil {
			return err
		}
		if mismatchedScans != 0 {
			return ErrLightHomeFence
		}
		updated := transaction.WithContext(ctx).Model(&lightIndexStateModel{}).
			Where(
				"state_id = 1 AND home_path = ? AND home_device_id = ? AND home_inode = ?",
				expected.Path,
				expected.DeviceID,
				expected.Inode,
			).
			Update("home_device_id", next.DeviceID)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrLightHomeFence
		}
		if err := transaction.WithContext(ctx).Model(&lightTokenScanModel{}).
			Where(
				"home_path = ? AND home_device_id = ? AND home_inode = ?",
				expected.Path,
				expected.DeviceID,
				expected.Inode,
			).
			Update("home_device_id", next.DeviceID).Error; err != nil {
			return err
		}
		migrated = true
		return nil
	})
	return migrated, err
}

func (repository *Repository) replaceLightMetadata(
	ctx context.Context,
	snapshot LightMetadataSnapshot,
	expected *LightHomeIdentity,
	detectNoop bool,
) (bool, error) {
	if repository == nil || repository.database == nil {
		return false, ErrInvalidRepository
	}
	if err := validateLightMetadataSnapshot(snapshot); err != nil {
		return false, err
	}
	changed := false
	err := repository.database.Write(ctx, func(ctx context.Context, transaction *gorm.DB) error {
		var state lightIndexStateModel
		var existing map[string]lightSessionModel
		result := transaction.WithContext(ctx).Where("state_id = 1").Take(&state)
		switch {
		case result.Error == nil:
			current := LightHomeIdentity{Path: state.HomePath, DeviceID: state.HomeDeviceID, Inode: state.HomeInode}
			if expected != nil {
				if current != *expected {
					return ErrLightHomeFence
				}
				if err := transaction.WithContext(ctx).Where("1 = 1").Delete(&lightSessionModel{}).Error; err != nil {
					return err
				}
				state = lightIndexStateModel{
					StateID: 1, HomePath: snapshot.Home.Path, HomeDeviceID: snapshot.Home.DeviceID,
					HomeInode: snapshot.Home.Inode, TokenScanState: "idle",
				}
			} else {
				if current != snapshot.Home {
					return ErrLightHomeFence
				}
				if snapshot.Generation <= state.MetadataGeneration {
					return invalidRecord("light metadata generation must advance")
				}
				if detectNoop {
					var err error
					existing, err = loadLightSessionMetadata(ctx, transaction)
					if err != nil {
						return err
					}
					if lightMetadataSnapshotMatches(existing, snapshot) {
						return nil
					}
				}
			}
		case errors.Is(result.Error, gorm.ErrRecordNotFound):
			if expected != nil {
				return ErrLightHomeFence
			}
			state = lightIndexStateModel{
				StateID: 1, HomePath: snapshot.Home.Path, HomeDeviceID: snapshot.Home.DeviceID,
				HomeInode: snapshot.Home.Inode, TokenScanState: "idle",
			}
		default:
			return result.Error
		}
		changed = true

		for _, session := range snapshot.Sessions {
			if persisted, ok := existing[session.SessionID]; ok && lightSessionMetadataMatches(persisted, session) {
				delete(existing, session.SessionID)
				continue
			}
			delete(existing, session.SessionID)
			model := lightSessionModel{
				Origin: session.Origin, ParentSessionID: session.ParentSessionID, SessionID: session.SessionID, ThreadName: session.ThreadName, CWD: session.CWD,
				RolloutPath: session.RolloutPath, CreatedAtMS: session.CreatedAtMS, UpdatedAtMS: session.UpdatedAtMS,
				RecencyAtMS: session.RecencyAtMS, MetadataGeneration: snapshot.Generation,
				ScanState: "pending", RowUpdatedAtMS: snapshot.ReadyAtMS,
			}
			if err := transaction.WithContext(ctx).Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "session_id"}},
				DoUpdates: clause.AssignmentColumns([]string{
					"thread_name", "origin", "parent_session_id", "cwd", "rollout_path", "created_at_ms", "updated_at_ms",
					"recency_at_ms", "metadata_generation", "row_updated_at_ms",
				}),
			}).Create(&model).Error; err != nil {
				return err
			}
		}
		if detectNoop && existing != nil {
			// The global generation advances atomically, while unchanged rows keep
			// their last-changed generation and avoid a periodic WAL rewrite.
			for sessionID := range existing {
				if err := transaction.WithContext(ctx).Where("session_id = ?", sessionID).
					Delete(&lightSessionModel{}).Error; err != nil {
					return err
				}
			}
		} else {
			if err := transaction.WithContext(ctx).Where("metadata_generation <> ?", snapshot.Generation).
				Delete(&lightSessionModel{}).Error; err != nil {
				return err
			}
		}
		state.MetadataGeneration = snapshot.Generation
		state.MetadataReadyAtMS = &snapshot.ReadyAtMS
		state.UpdatedAtMS = snapshot.ReadyAtMS
		return transaction.WithContext(ctx).Save(&state).Error
	})
	return changed, err
}

func loadLightSessionMetadata(ctx context.Context, transaction *gorm.DB) (map[string]lightSessionModel, error) {
	var current []lightSessionModel
	if err := transaction.WithContext(ctx).Find(&current).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]lightSessionModel, len(current))
	for _, session := range current {
		byID[session.SessionID] = session
	}
	return byID, nil
}

func lightMetadataSnapshotMatches(current map[string]lightSessionModel, snapshot LightMetadataSnapshot) bool {
	if len(current) != len(snapshot.Sessions) {
		return false
	}
	for _, session := range snapshot.Sessions {
		persisted, ok := current[session.SessionID]
		if !ok || !lightSessionMetadataMatches(persisted, session) {
			return false
		}
	}
	return true
}

func lightSessionMetadataMatches(persisted lightSessionModel, candidate LightSessionMetadata) bool {
	return persisted.Origin == candidate.Origin && equalLightString(persisted.ParentSessionID, candidate.ParentSessionID) && equalLightString(persisted.ThreadName, candidate.ThreadName) &&
		persisted.CWD == candidate.CWD &&
		equalLightString(persisted.RolloutPath, candidate.RolloutPath) &&
		persisted.CreatedAtMS == candidate.CreatedAtMS &&
		persisted.UpdatedAtMS == candidate.UpdatedAtMS &&
		equalLightInt64(persisted.RecencyAtMS, candidate.RecencyAtMS)
}

func equalLightString(left, right *string) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func equalLightInt64(left, right *int64) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func (repository *Repository) LightIndexState(ctx context.Context) (LightIndexState, error) {
	if repository == nil || repository.database == nil {
		return LightIndexState{}, ErrInvalidRepository
	}
	var model lightIndexStateModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		result := connection.WithContext(ctx).Where("state_id = 1").Take(&model)
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		return result.Error
	})
	if err != nil {
		return LightIndexState{}, err
	}
	return lightIndexStateFromModel(model), nil
}

func (repository *Repository) ListLightSessions(ctx context.Context) ([]LightSessionMetadata, error) {
	if repository == nil || repository.database == nil {
		return nil, ErrInvalidRepository
	}
	var models []lightSessionModel
	err := repository.database.View(ctx, func(ctx context.Context, connection *gorm.DB) error {
		return connection.WithContext(ctx).Order("updated_at_ms DESC, session_id").Find(&models).Error
	})
	if err != nil {
		return nil, err
	}
	output := make([]LightSessionMetadata, 0, len(models))
	for _, model := range models {
		output = append(output, lightSessionFromModel(model))
	}
	return output, nil
}

// ListLightSessionScans avoids two point queries per session in every refresh.
// The read transaction keeps session generations and their scan heads aligned.
func (repository *Repository) ListLightSessionScans(ctx context.Context) ([]LightSessionScanSnapshot, error) {
	if repository == nil || repository.database == nil {
		return nil, ErrInvalidRepository
	}
	var sessions []lightSessionModel
	var scans []lightTokenScanModel
	var targets []lightTokenAppendTargetModel
	err := repository.database.ViewSnapshot(ctx, func(ctx context.Context, connection *gorm.DB) error {
		if err := connection.WithContext(ctx).Order("updated_at_ms DESC, session_id").Find(&sessions).Error; err != nil {
			return err
		}
		if err := connection.WithContext(ctx).Table("light_token_scans AS scans").
			Select("scans.*").
			Joins("JOIN light_sessions AS sessions ON sessions.session_id = scans.session_id AND (sessions.active_token_generation = scans.generation OR sessions.pending_token_generation = scans.generation)").
			Find(&scans).Error; err != nil {
			return err
		}
		return connection.WithContext(ctx).Find(&targets).Error
	})
	if err != nil {
		return nil, err
	}
	type scanKey struct {
		sessionID  string
		generation int64
	}
	targetsByKey := make(map[scanKey]*lightTokenAppendTargetModel, len(targets))
	for index := range targets {
		t := &targets[index]
		targetsByKey[scanKey{sessionID: t.SessionID, generation: t.Generation}] = t
	}
	output := make([]LightSessionScanSnapshot, 0, len(sessions))
	byID := make(map[string]int, len(sessions))
	for _, session := range sessions {
		byID[session.SessionID] = len(output)
		output = append(output, LightSessionScanSnapshot{Session: lightSessionFromModel(session)})
	}
	for _, model := range scans {
		position, ok := byID[model.SessionID]
		if !ok {
			return nil, ErrLightTokenConflict
		}
		session := &output[position]
		pending := session.Session.PendingGeneration != nil && model.Generation == *session.Session.PendingGeneration
		active := session.Session.ActiveGeneration == model.Generation
		if !pending && !active {
			return nil, ErrLightTokenConflict
		}
		// 原位追加通过暂存表隔离待写入目标，Active 保持已提交快照，Pending 叠加目标元数据。
		if pending {
			pendingScan := lightTokenScanFromModel(applyAppendTargetToScan(
				model,
				targetsByKey[scanKey{sessionID: model.SessionID, generation: model.Generation}],
			))
			session.Pending = &pendingScan
		}
		if active {
			activeScan := lightTokenScanFromModel(model)
			session.Active = &activeScan
		}
	}
	for _, session := range output {
		if session.Session.PendingGeneration != nil && session.Pending == nil ||
			session.Session.ActiveGeneration > 0 && session.Active == nil {
			return nil, ErrLightTokenConflict
		}
	}
	return output, nil
}

func validateLightMetadataSnapshot(snapshot LightMetadataSnapshot) error {
	if snapshot.Generation <= 0 || snapshot.ReadyAtMS < 0 || validateLightHomeIdentity(snapshot.Home) != nil {
		return invalidRecord("invalid light metadata snapshot")
	}
	seen := make(map[string]struct{}, len(snapshot.Sessions))
	for _, session := range snapshot.Sessions {
		if session.SessionID == "" || len(session.SessionID) > 4096 || !utf8.ValidString(session.SessionID) ||
			session.CreatedAtMS <= 0 || session.UpdatedAtMS <= 0 {
			return invalidRecord("invalid light session metadata")
		}
		if _, exists := seen[session.SessionID]; exists {
			return invalidRecord("duplicate light session metadata")
		}
		seen[session.SessionID] = struct{}{}
		if session.ThreadName != nil && (strings.TrimSpace(*session.ThreadName) == "" || !utf8.ValidString(*session.ThreadName)) {
			return invalidRecord("invalid light session name")
		}
		if session.RolloutPath != nil && !filepath.IsAbs(*session.RolloutPath) {
			return invalidRecord("invalid light rollout path")
		}
		if session.RecencyAtMS != nil && *session.RecencyAtMS <= 0 {
			return invalidRecord("invalid light session recency")
		}
	}
	return nil
}

func validateLightHomeIdentity(home LightHomeIdentity) error {
	if home.Path == "" || !filepath.IsAbs(home.Path) || home.DeviceID == "" || home.Inode <= 0 {
		return invalidRecord("invalid light Home identity")
	}
	return nil
}

func lightIndexStateFromModel(model lightIndexStateModel) LightIndexState {
	return LightIndexState{
		Home:               LightHomeIdentity{Path: model.HomePath, DeviceID: model.HomeDeviceID, Inode: model.HomeInode},
		MetadataGeneration: model.MetadataGeneration, MetadataReadyAtMS: model.MetadataReadyAtMS,
		TokenScanGeneration: model.TokenScanGeneration, TokenScanState: model.TokenScanState,
		TokenScanStartedAtMS: model.TokenScanStartedAtMS, TokenScanFinishedAtMS: model.TokenScanFinishedAtMS,
		UpdatedAtMS: model.UpdatedAtMS,
	}
}

func lightSessionFromModel(model lightSessionModel) LightSessionMetadata {
	return LightSessionMetadata{
		Origin: model.Origin, ParentSessionID: model.ParentSessionID, SessionID: model.SessionID, ThreadName: model.ThreadName, CWD: model.CWD, RolloutPath: model.RolloutPath,
		CreatedAtMS: model.CreatedAtMS, UpdatedAtMS: model.UpdatedAtMS, RecencyAtMS: model.RecencyAtMS,
		MetadataGeneration: model.MetadataGeneration, ActiveGeneration: model.ActiveTokenGeneration,
		PendingGeneration: model.PendingGeneration, ScanState: model.ScanState,
	}
}
