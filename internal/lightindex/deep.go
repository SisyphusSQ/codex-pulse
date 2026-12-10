package lightindex

import (
	"context"
	"errors"
	"strings"

	logparser "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/parser"
	logsource "github.com/SisyphusSQ/codex-pulse/internal/codex/logs/source"
	"github.com/SisyphusSQ/codex-pulse/internal/indexer"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

type DeepIndexResult struct {
	SessionID       string `json:"session_id"`
	LoadedTurnCount int    `json:"loaded_turn_count"`
	Reused          bool   `json:"reused"`
}

// DeepIndexSession runs the existing strict rollout parser for one explicitly
// requested session. It persists only safe session/Turn projections; local
// quota observations are deliberately skipped and no source bytes are stored.
func (runtime *Runtime) DeepIndexSession(ctx context.Context, sessionID string) (DeepIndexResult, error) {
	if runtime == nil || runtime.repository == nil || runtime.deepRepository == nil ||
		ctx == nil || sessionID == "" {
		return DeepIndexResult{}, errors.New("invalid deep session index request")
	}
	runtime.deepMu.Lock()
	defer runtime.deepMu.Unlock()
	state, err := runtime.repository.LightIndexState(ctx)
	if err != nil {
		return DeepIndexResult{}, err
	}
	sessions, err := runtime.repository.ListLightSessions(ctx)
	if err != nil {
		return DeepIndexResult{}, err
	}
	var session *storelight.LightSessionMetadata
	for index := range sessions {
		if sessions[index].SessionID == sessionID {
			session = &sessions[index]
			break
		}
	}
	if session == nil || session.RolloutPath == nil {
		return DeepIndexResult{}, storelight.ErrNotFound
	}
	discoverer, err := logsource.NewConfirmedDiscoverer(state.Home.Path, state.Home.DeviceID, state.Home.Inode)
	if err != nil {
		return DeepIndexResult{}, err
	}
	snapshot, err := discoverer.Inspect(ctx, *session.RolloutPath, nil)
	if err != nil {
		return DeepIndexResult{}, err
	}
	reader, err := logsource.NewConfirmedSnapshotReader(state.Home.Path, state.Home.DeviceID, state.Home.Inode, DefaultTokenScanChunkBytes)
	if err != nil {
		return DeepIndexResult{}, err
	}
	if strings.HasSuffix(snapshot.Path, ".jsonl.zst") {
		reader, snapshot, err = reader.OpenZstdSnapshot(ctx, snapshot)
		if err != nil {
			return DeepIndexResult{}, err
		}
		defer reader.Close()
	}
	if file, lookupErr := runtime.deepRepository.SourceFile(ctx, snapshot.SourceFileID); lookupErr == nil &&
		file.State == store.SourceFileActive && file.SessionID != nil && *file.SessionID == sessionID &&
		file.CurrentPath == snapshot.Path && file.DeviceID == snapshot.Fingerprint.DeviceID &&
		file.Inode == snapshot.Fingerprint.Inode && file.SizeBytes == snapshot.Fingerprint.SizeBytes &&
		file.MTimeNS == snapshot.Fingerprint.MTimeNS && file.ParsedOffset == snapshot.Fingerprint.SizeBytes &&
		file.ParserVersion == logparser.VersionFor(session.SpawnedAtMS()) {
		return runtime.deepIndexResult(ctx, sessionID, true)
	} else if lookupErr != nil && !errors.Is(lookupErr, store.ErrNotFound) {
		return DeepIndexResult{}, lookupErr
	}
	ingester, err := indexer.New(runtime.deepRepository)
	if err != nil {
		return DeepIndexResult{}, err
	}
	action, err := runtime.deepReconcileAction(ctx, sessionID, snapshot)
	if err != nil {
		return DeepIndexResult{}, err
	}
	born := session.SpawnedAtMS()
	stream, err := ingester.Open(ctx, indexer.OpenRequest{
		SpawnedAtMS: born, Action: action,
		AtMS: runtime.clock().UnixMilli(), SkipQuotaFacts: true,
	})
	if err != nil {
		return DeepIndexResult{}, err
	}
	cursor, err := stream.Cursor()
	if err != nil {
		return DeepIndexResult{}, err
	}
	offset := cursor.CommittedOffset
	atMS := max(runtime.clock().UnixMilli(), cursor.UpdatedAtMS+1)
	_, err = reader.Read(ctx, snapshot, offset, func(chunk []byte, eof bool) error {
		result, feedErr := stream.Feed(ctx, chunk, eof, atMS)
		if feedErr != nil {
			return feedErr
		}
		offset = result.ReadOffset
		atMS++
		return nil
	})
	if err != nil {
		return DeepIndexResult{}, err
	}
	return runtime.deepIndexResult(ctx, sessionID, false)
}

func (runtime *Runtime) deepReconcileAction(ctx context.Context, sessionID string, snapshot logsource.Snapshot) (logsource.ReconcileAction, error) {
	action := logsource.ReconcileAction{Kind: logsource.ChangeAdded, Current: &snapshot}
	cursor, err := runtime.deepRepository.ActiveSessionGeneration(ctx, sessionID)
	if errors.Is(err, store.ErrNotFound) {
		return action, nil
	}
	if err != nil {
		return action, err
	}
	if strings.TrimSuffix(cursor.Fingerprint.CurrentPath, ".zst") == strings.TrimSuffix(snapshot.Path, ".zst") {
		fp := cursor.Fingerprint
		previous := logsource.Snapshot{SourceFileID: fp.SourceFileID, Provider: fp.Provider, Kind: logsource.SourceKind(fp.SourceKind), Path: fp.CurrentPath,
			Fingerprint: logsource.Fingerprint{DeviceID: fp.DeviceID, Inode: fp.Inode, SizeBytes: fp.SizeBytes, MTimeNS: fp.MTimeNS, PrefixBytes: fp.PrefixBytes, PrefixSHA256: fp.PrefixSHA256, Digest: fp.FingerprintSHA256}}
		action.Kind, action.Previous = logsource.ChangeReplaced, &previous
	}
	return action, nil
}

func (runtime *Runtime) deepIndexResult(ctx context.Context, sessionID string, reused bool) (DeepIndexResult, error) {
	snapshot, err := runtime.deepRepository.SessionAnalytics(ctx, store.SessionAnalyticsDetailFilter{
		SessionID: sessionID, TurnLimit: 50,
	})
	if err != nil {
		return DeepIndexResult{}, err
	}
	return DeepIndexResult{SessionID: sessionID, LoadedTurnCount: len(snapshot.Turns), Reused: reused}, nil
}
