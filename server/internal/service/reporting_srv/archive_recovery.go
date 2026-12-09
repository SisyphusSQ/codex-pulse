package reporting_srv

import (
	"context"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"time"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
	"github.com/SisyphusSQ/codex-pulse/server/internal/sessionmerge"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

// RecoverCodexArchive 恢复经过人工核实的归档清单，逐会话用实时上报相同的锁提交。
// 不切换已发布代；重跑时已恢复的会话无副作用。预览在一个只读快照中完成。
func (s *Reporting) RecoverCodexArchive(ctx context.Context, targets []reporting_dto.ArchiveRecoveryTarget, location *time.Location, apply bool) (reporting_dto.ArchiveRecoveryResult, error) {
	result := reporting_dto.ArchiveRecoveryResult{Apply: apply, TotalTokens: "0", TokensByDay: map[string]string{}}
	if len(targets) == 0 || len(targets) > 4096 || location == nil {
		return result, utils.ErrBadParamInput
	}
	seen := make(map[string]bool, len(targets))
	for _, target := range targets {
		if target.Revision <= 0 || seen[target.SessionKey] {
			return result, utils.ErrBadParamInput
		}
		for _, value := range []string{target.SessionKey, target.SourceID, target.Digest} {
			if len(value) != 64 {
				return result, utils.ErrBadParamInput
			}
			if _, err := hex.DecodeString(value); err != nil {
				return result, utils.ErrBadParamInput
			}
		}
		seen[target.SessionKey] = true
	}

	var total big.Int
	days := make(map[string]*big.Int)
	run := func(ctx context.Context, target reporting_dto.ArchiveRecoveryTarget) error {
		var facts []reporting_do.Usage
		var active bool
		recover := func(ctx context.Context) error {
			var err error
			facts, active, err = s.recoverArchivedSession(ctx, target, apply)
			return err
		}
		if apply {
			if err := s.repository.Transaction(ctx, recover); err != nil {
				return err
			}
		} else if err := recover(ctx); err != nil {
			return err
		}
		if active {
			result.AlreadyActive++
			return nil
		}
		result.Eligible++
		if apply {
			result.Restored++
		}
		result.Facts += int64(len(facts))
		for _, fact := range facts {
			if fact.TotalTokens == nil {
				continue
			}
			total.Add(&total, big.NewInt(*fact.TotalTokens))
			if fact.ObservedAtMS == nil {
				continue
			}
			day := time.UnixMilli(*fact.ObservedAtMS).In(location).Format(time.DateOnly)
			if days[day] == nil {
				days[day] = new(big.Int)
			}
			days[day].Add(days[day], big.NewInt(*fact.TotalTokens))
		}
		return nil
	}
	all := func(ctx context.Context) error {
		for i, target := range targets {
			if err := run(ctx, target); err != nil {
				return fmt.Errorf("archive recovery item %d: %w", i+1, err)
			}
		}
		return nil
	}
	var err error
	if apply {
		err = all(ctx)
	} else {
		err = s.repository.ReadSnapshot(ctx, all)
	}
	result.TotalTokens = total.String()
	for day, tokens := range days {
		result.TokensByDay[day] = tokens.String()
	}
	return result, err
}

func (s *Reporting) recoverArchivedSession(ctx context.Context, target reporting_dto.ArchiveRecoveryTarget, apply bool) ([]reporting_do.Usage, bool, error) {
	read := s.repository.Session
	if apply {
		read = s.repository.SessionForUpdate
	}
	current, err := read(ctx, target.SessionKey)
	if err != nil {
		return nil, false, err
	}
	if current.Provider != "codex" {
		return nil, false, utils.ErrConflict
	}
	if !current.Deleted {
		return nil, true, nil
	}
	if current.CanonicalSourceID != target.SourceID {
		return nil, false, utils.ErrConflict
	}
	rows, err := s.repository.ReadSources(ctx, current.ID)
	if err != nil {
		return nil, false, err
	}
	index := slices.IndexFunc(rows, func(row reporting_do.SessionSource) bool { return row.ID == target.SourceID })
	if index < 0 || rows[index].Revision != target.Revision || rows[index].Digest != target.Digest {
		return nil, false, utils.ErrConflict
	}
	source := rows[index]
	tombstone, err := sessionmerge.DecodeSource(source)
	if err != nil {
		return nil, false, err
	}
	old, err := s.repository.Canonical(ctx, current.ID)
	if err != nil {
		return nil, false, err
	}
	accepted, err := sessionmerge.DecodeSource(reporting_do.SessionSource{ID: source.ID, ClientID: source.ClientID, Payload: old.Payload})
	if err != nil {
		return nil, false, err
	}
	snapshot := accepted.Snapshot
	if !tombstone.Snapshot.Deleted || snapshot.Deleted || snapshot.Provider != "codex" ||
		snapshot.SessionID != current.SessionID || snapshot.HomeID != source.HomeID ||
		snapshot.Revision != current.CanonicalRevision || snapshot.Revision >= source.Revision {
		return nil, false, utils.ErrConflict
	}
	facts, err := s.repository.PublishedSessionFacts(ctx, current.ID)
	if err != nil {
		return nil, false, err
	}
	if len(facts) == 0 || len(facts) != len(snapshot.Contributions) {
		return nil, false, utils.ErrConflict
	}
	confirmed := make(map[string]reporting_do.Usage, len(facts))
	for _, fact := range facts {
		confirmed[fact.ContributionID] = fact
	}
	for _, fact := range snapshot.Contributions {
		row, ok := confirmed[fact.ID]
		if !ok || !reflect.DeepEqual(row.ObservedAtMS, fact.ObservedAtMS) || !reflect.DeepEqual(row.TotalTokens, fact.TotalTokens) {
			return nil, false, utils.ErrConflict
		}
	}
	if !apply {
		return facts, false, nil
	}

	// 保持原始批次摘要和来源 revision，旧删除重试只取得同一确认。
	snapshot.Revision = source.Revision
	accepted.Snapshot = snapshot
	source.CollectedAtMS = snapshot.CollectedAtMS
	body, err := json.Marshal(snapshot)
	if err != nil {
		return nil, false, err
	}
	source.Payload, err = s.repository.StagePayload(ctx, string(body), snapshot.Complete, false)
	if err != nil {
		return nil, false, err
	}
	machine, err := sessionmerge.MachineUsageSource(current.ID, source.ClientID, []reporting_dto.SourceSnapshot{accepted})
	if err != nil {
		return nil, false, err
	}
	capsule, err := sessionCapsule("source", source.ID, current.ID, source.ClientID, snapshot)
	if err != nil {
		return nil, false, err
	}
	current.Deleted = false
	err = s.applySessionCommit(ctx, sessionCommit{
		clientID: source.ClientID, sessionKey: current.ID, source: &source, sourceCapsule: &capsule,
		updateMachine: true, machineUsage: machine,
		plan: reporting_dto.ProjectionPlan{Session: current, Changed: true, FlagsOnly: true},
	})
	return facts, false, err
}
