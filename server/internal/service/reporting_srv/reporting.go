package reporting_srv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
	"uuid"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	reporting_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/reporting_dto"
	"github.com/SisyphusSQ/codex-pulse/server/internal/models/vo"
	reporting_vo "github.com/SisyphusSQ/codex-pulse/server/internal/models/vo/reporting_vo"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	access_srv "github.com/SisyphusSQ/codex-pulse/server/internal/service/access_srv"
	"github.com/SisyphusSQ/codex-pulse/server/internal/sessionmerge"
	"github.com/SisyphusSQ/codex-pulse/server/utils"
)

var ErrReportingVersion = errors.New("reporting version unsupported")
var ErrReportingBudget = errors.New("reporting merge budget exceeded")
var ErrPublicationPending = errors.New("reporting publication pending")
var ErrPublicationFailed = errors.New("reporting publication failed")

// Reporting 接收真实身份的原子批次，仲裁多个采集副本并保留来源证据。
type Reporting struct {
	repository      *reporting_repo.Reporting
	now             func() time.Time
	publicationWake chan struct{}
}

func NewReporting(repository *reporting_repo.Reporting) *Reporting {
	return &Reporting{repository: repository, now: time.Now, publicationWake: make(chan struct{}, 1)}
}
func requireCollector(p access_dto.Principal) error {
	if p.ID == "" || p.Purpose != access_dto.PurposeCollector {
		return utils.ErrForbidden
	}
	return nil
}
func jsonDigest(value any) (string, string, error) {
	bytes, err := json.Marshal(value)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256(bytes)
	return string(bytes), hex.EncodeToString(sum[:]), nil
}
func sourceDigest(s reportingv1.SessionSnapshot) (string, error) {
	s.Revision = 0
	s.CollectedAtMS = 0
	_, hash, err := jsonDigest(s)
	return hash, err
}
func validateStableIDs(batch reportingv1.Batch) error {
	for _, s := range batch.Sessions {
		if s.Chunk != nil {
			continue
		}
		facts := make(map[string]int64)
		calls := make(map[string]int64)
		for _, c := range s.Contributions {
			key := reportingv1.ContributionID(s.Provider, s.SessionID, c, 0)
			if c.ID != reportingv1.ContributionID(s.Provider, s.SessionID, c, facts[key]) {
				return utils.ErrBadParamInput
			}
			facts[key]++
		}
		for _, i := range s.Invocations {
			key := reportingv1.InvocationID(s.Provider, s.SessionID, i, 0)
			if i.ID != reportingv1.InvocationID(s.Provider, s.SessionID, i, calls[key]) {
				return utils.ErrBadParamInput
			}
			calls[key]++
		}
	}
	return nil
}
func (s *Reporting) Accept(ctx context.Context, p access_dto.Principal, batch reportingv1.Batch) (receipt reporting_vo.ReportingReceiptView, err error) {
	if err = requireCollector(p); err != nil {
		return
	}
	if err = batch.Validate(); err != nil {
		if errors.Is(err, reportingv1.ErrVersion) {
			err = ErrReportingVersion
		} else {
			err = utils.ErrBadParamInput
		}
		return
	}
	if _, err = uuid.Parse(batch.ID); err != nil {
		return receipt, utils.ErrBadParamInput
	}
	if err = validateStableIDs(batch); err != nil {
		return
	}
	_, hash, err := jsonDigest(batch)
	if err != nil {
		return receipt, err
	}
	now := s.now().UnixMilli()
	receipt = reporting_vo.ReportingReceiptView{Version: reportingv1.Version, BatchID: batch.ID, ReceivedAtMS: now}
	pending := false
	err = s.repository.Transaction(ctx, func(ctx context.Context) error {
		client, err := s.repository.LockClient(ctx, p.ID)
		if err != nil {
			return err
		}
		if client.Purpose != access_dto.PurposeCollector || client.RevokedAtMS != nil || (client.ExpiresAtMS != nil && *client.ExpiresAtMS <= now) {
			return utils.ErrUnauthorized
		}
		previous, err := s.repository.Batch(ctx, p.ID, batch.ID)
		if err == nil {
			if previous.Digest != hash {
				return utils.ErrConflict
			}
			receipt.ReceivedAtMS = previous.ReceivedAtMS
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		// Helper 持久队列一批一个 Session；混合批次仍保持既有原子事务语义。
		deferSnapshot := false
		if isSingleSessionOnlyBatch(batch) {
			part := batch.Sessions[0]
			deferSnapshot = part.Chunk != nil || len(part.Contributions) >= 1000
			if !deferSnapshot {
				var e error
				deferSnapshot, e = s.repository.HasLargeProjection(ctx, reportingv1.Key(part.Provider, part.SessionID))
				if e != nil {
					return e
				}
			}
		}
		if deferSnapshot {
			var stageErr error
			pending, stageErr = s.enqueuePublication(ctx, p, batch, hash, now)
			if stageErr != nil {
				return stageErr
			}
			if pending {
				return nil
			}
			return s.repository.CommitBatch(ctx, reporting_do.Batch{ClientID: p.ID, BatchID: batch.ID, Digest: hash, ReceivedAtMS: now})
		}
		snapshots := slices.Clone(batch.Sessions)
		slices.SortFunc(snapshots, func(a, b reportingv1.SessionSnapshot) int {
			return strings.Compare(reportingv1.Key(a.Provider, a.SessionID), reportingv1.Key(b.Provider, b.SessionID))
		})
		for _, snapshot := range snapshots {
			if snapshot.Chunk != nil {
				if err := s.acceptChunk(ctx, p, snapshot, now); err != nil {
					return err
				}
				continue
			}
			if err := s.acceptSession(ctx, p, snapshot); err != nil {
				return err
			}
		}
		if err := s.acceptAccountFacts(ctx, p, batch, now); err != nil {
			return err
		}
		if err := s.acceptPaidCredits(ctx, p, batch, now); err != nil {
			return err
		}
		if err := s.acceptAccountTokens(ctx, p, batch, now); err != nil {
			return err
		}
		if err := s.acceptCapacityEvidence(ctx, p, batch, now); err != nil {
			return err
		}
		for _, status := range batch.Status {
			if status.SyncCheckedAtMS != nil {
				if err := s.repository.SaveSync(ctx, reporting_do.DeviceSync{ClientID: p.ID, Provider: status.Provider, SyncState: status.SyncState, SyncCheckedAtMS: *status.SyncCheckedAtMS, FullSyncState: status.FullSyncState}); err != nil {
					return err
				}
			}
			previous, err := s.repository.DeviceStatus(ctx, p.ID, status.Provider)
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if err == nil && previous.CollectedAtMS != nil && status.CollectedAtMS != nil && *status.CollectedAtMS < *previous.CollectedAtMS {
				continue
			}
			row := reporting_do.DeviceStatus{ClientID: p.ID, Provider: status.Provider, Version: status.Version, CollectedAtMS: status.CollectedAtMS, CoverageStartMS: status.CoverageStartMS, CoverageEndMS: status.CoverageEndMS, PendingBatches: status.PendingBatches, Status: status.Status, ReceivedAtMS: now}
			if err := s.repository.SaveStatus(ctx, row); err != nil {
				return err
			}
		}
		return s.repository.CommitBatch(ctx, reporting_do.Batch{ClientID: p.ID, BatchID: batch.ID, Digest: hash, ReceivedAtMS: now})
	})
	if err == nil && pending {
		select {
		case s.publicationWake <- struct{}{}:
		default:
		}
		err = ErrPublicationPending
	}
	return
}
func (s *Reporting) Sync(ctx context.Context, p access_dto.Principal) (reporting_vo.SyncView, error) {
	if err := requireCollector(p); err != nil {
		return reporting_vo.SyncView{}, err
	}
	client, batches, err := s.repository.Sync(ctx, p.ID)
	if err != nil {
		return reporting_vo.SyncView{}, err
	}
	if client.RevokedAtMS != nil {
		return reporting_vo.SyncView{}, utils.ErrUnauthorized
	}
	return reporting_vo.SyncView{CodexRoles: true, CodexRolloutPages: true, CodexOwnership: true, CodexSpawnUsage: true, OpenCodeSummary: true, ProtocolVersion: reportingv1.Version, LastReceivedAtMS: client.LastReceivedAtMS, Batches: batches, PaidCredits: true, MultiProviderAccountUsage: true, AccountUsageWindowsV2: true, CapacityEvidence: true}, nil
}
func (s *Reporting) acceptSession(ctx context.Context, p access_dto.Principal, snapshot reportingv1.SessionSnapshot) error {
	sessionKey := reportingv1.Key(snapshot.Provider, snapshot.SessionID)
	current, err := s.repository.LockSession(ctx, reporting_do.Session{ID: sessionKey, Provider: snapshot.Provider, SessionID: snapshot.SessionID, Deleted: true})
	if err != nil {
		return err
	}
	id := reportingv1.Key(p.ID, snapshot.Provider, snapshot.HomeID, snapshot.SessionID)
	previous, err := s.repository.Source(ctx, id)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	hash, err := sourceDigest(snapshot)
	if err != nil {
		return err
	}
	if previous.ID != "" {
		if snapshot.Revision < previous.Revision {
			return nil
		}
		if snapshot.Revision == previous.Revision {
			if previous.Digest != hash {
				return utils.ErrConflict
			}
			return nil
		}
	}
	cutoff := sessionmerge.UsageCutoff(s.now())
	snapshot, err = protectSourceUsage(previous, snapshot, cutoff)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	source := reporting_do.SessionSource{ID: id, SessionKey: sessionKey, ClientID: p.ID, HomeID: snapshot.HomeID, SourceKind: snapshot.SourceKind, Revision: snapshot.Revision, CollectedAtMS: snapshot.CollectedAtMS, Digest: hash, Payload: string(payload)}
	sourceCapsule, err := sessionCapsule("source", id, sessionKey, p.ID, snapshot)
	if err != nil {
		return err
	}
	if err := s.repository.SaveSource(ctx, source); err != nil {
		return err
	}
	stored, err := s.repository.Sources(ctx, current.ID)
	if err != nil {
		return err
	}
	sources, err := decodeSessionSources(stored)
	if err != nil {
		return err
	}
	old, err := s.repository.Canonical(ctx, current.ID)
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	plan, err := planSession(current, sources, old, found, cutoff)
	if err != nil {
		return err
	}
	machineUsage, err := sessionmerge.MachineUsageSource(current.ID, p.ID, sources)
	if err != nil {
		return err
	}
	var canonicalPayload string
	if plan.Changed && !plan.FlagsOnly {
		encoded, err := json.Marshal(plan.Snapshot)
		if err != nil {
			return err
		}
		canonicalPayload = string(encoded)
	}
	return s.applySessionCommit(ctx, sessionCommit{
		clientID:         p.ID,
		sessionKey:       sessionKey,
		snapshot:         snapshot,
		sourceCapsule:    &sourceCapsule,
		updateProject:    true,
		updateMachine:    true,
		machineUsage:     machineUsage,
		plan:             plan,
		canonicalPayload: canonicalPayload,
	})
}

func isSingleSessionOnlyBatch(b reportingv1.Batch) bool {
	return len(b.Sessions) == 1 &&
		len(b.Accounts)+len(b.Bindings)+len(b.Quotas)+len(b.Credits)+len(b.Status)+len(b.AccountUsage)+len(b.PaidCredits)+len(b.CapacityEvidence) == 0
}

type sessionCommit struct {
	clientID         string
	sessionKey       string
	snapshot         reportingv1.SessionSnapshot
	source           *reporting_do.SessionSource
	sourceCapsule    *reporting_do.SessionCapsule
	updateProject    bool
	updateMachine    bool
	machineUsage     *reporting_do.MachineUsageSource
	plan             reporting_dto.ProjectionPlan
	canonicalPayload string
	stagedGeneration string
}

// applySessionCommit 是同步上报、后台大快照发布与游标重算共享的会话提交管线。
func (s *Reporting) applySessionCommit(ctx context.Context, commit sessionCommit) error {
	if commit.source != nil {
		if err := s.repository.SaveSource(ctx, *commit.source); err != nil {
			return err
		}
	}
	if commit.updateMachine && commit.clientID != "" {
		if err := s.repository.SaveMachineUsageSource(ctx, commit.sessionKey, commit.clientID, commit.machineUsage); err != nil {
			return err
		}
	}
	if commit.sourceCapsule != nil {
		if err := s.repository.SaveCapsule(ctx, *commit.sourceCapsule); err != nil {
			return err
		}
	}
	if commit.updateProject {
		projectID := reportingv1.Key(commit.clientID, commit.snapshot.Provider, commit.snapshot.ProjectID)
		project, err := s.repository.Project(ctx, projectID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			project = reporting_do.Project{ID: projectID, GroupID: projectID, ClientID: commit.clientID, Provider: commit.snapshot.Provider, LocalID: commit.snapshot.ProjectID}
		} else if err != nil {
			return err
		}
		if commit.snapshot.CollectedAtMS >= project.UpdatedAtMS {
			project.Name = commit.snapshot.ProjectName
			project.UpdatedAtMS = commit.snapshot.CollectedAtMS
			if err := s.repository.SaveProject(ctx, project); err != nil {
				return err
			}
		}
	}
	if !commit.plan.Changed {
		return nil
	}
	if commit.plan.FlagsOnly {
		return s.repository.SaveSessionFlags(ctx, commit.plan.Session)
	}
	var corrections []reporting_do.CodexUsageCorrection
	for _, c := range commit.plan.Snapshot.Contributions {
		if c.CodexOwnership != nil || c.CodexInclusiveOrdinal != nil {
			if !(c.CodexOwnership != nil && reportingv1.ValidCodexOwnership(commit.plan.Snapshot.Provider, commit.plan.Snapshot.SessionID, c)) && !reportingv1.ValidCodexCorrection(commit.plan.Snapshot.Provider, commit.plan.Snapshot.SessionID, c) {
				return utils.ErrBadParamInput
			}
			corrections = append(corrections, codexCorrection("codex", commit.plan.Snapshot.SessionID, c))
		}
	}
	if err := s.repository.ApplyCodexCorrections(ctx, corrections); err != nil {
		return err
	}
	if err := s.repository.SaveCapsule(ctx, commit.plan.Capsule); err != nil {
		return err
	}
	if commit.stagedGeneration != "" {
		return s.repository.Publish(ctx, commit.plan.Session, commit.stagedGeneration, commit.canonicalPayload)
	}
	return s.repository.SaveCanonical(ctx, commit.plan.Session, commit.canonicalPayload, commit.plan.Usage)
}

// rebuildSession 仅重建派生投影，来源、确认记录与 revision 均保持不变。
// 调用方必须持有 session 锁并在同一事务内提交。
func (s *Reporting) rebuildSession(ctx context.Context, current reporting_do.Session, sourceClientID string, apply bool) (bool, error) {
	stored, err := s.repository.Sources(ctx, current.ID)
	if err != nil {
		return false, err
	}
	sources, err := decodeSessionSources(stored)
	if err != nil {
		return false, err
	}
	old, err := s.repository.Canonical(ctx, current.ID)
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	// 显式运维修复沿用 Cursor 对账的既有历史校正契约。
	plan, err := planSession(current, sources, old, found, 0)
	if err != nil || !apply {
		return plan.Changed, err
	}
	var machineUsage *reporting_do.MachineUsageSource
	if sourceClientID != "" {
		machineUsage, err = sessionmerge.MachineUsageSource(current.ID, sourceClientID, sources)
		if err != nil {
			return false, err
		}
	}
	var canonicalPayload string
	if plan.Changed && !plan.FlagsOnly {
		payload, err := json.Marshal(plan.Snapshot)
		if err != nil {
			return false, err
		}
		canonicalPayload = string(payload)
	}
	return plan.Changed, s.applySessionCommit(ctx, sessionCommit{
		clientID:         sourceClientID,
		sessionKey:       current.ID,
		updateMachine:    sourceClientID != "",
		machineUsage:     machineUsage,
		plan:             plan,
		canonicalPayload: canonicalPayload,
	})
}

func decodeSessionSources(stored []reporting_do.SessionSource) ([]reporting_dto.SourceSnapshot, error) {
	if len(stored) > 128 {
		return nil, ErrReportingBudget
	}
	sources := make([]reporting_dto.SourceSnapshot, 0, len(stored))
	size := 0
	for _, row := range stored {
		size += len(row.Payload)
		if size > 64<<20 {
			return nil, ErrReportingBudget
		}
		source, err := sessionmerge.DecodeSource(row)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// protectSourceUsage 保留来源自己的已接收事实。存储的 Digest 仍描述客户端原批次，
// 以便旧客户端原样重试时继续收到确认。
func protectSourceUsage(previous reporting_do.SessionSource, incoming reportingv1.SessionSnapshot, cutoff int64) (reportingv1.SessionSnapshot, error) {
	if previous.ID == "" {
		return incoming, nil
	}
	var snapshot reportingv1.SessionSnapshot
	if err := json.Unmarshal([]byte(previous.Payload), &snapshot, json.RejectUnknownMembers(true)); err != nil {
		return incoming, err
	}
	return sessionmerge.ProtectUsage(snapshot, incoming, cutoff), nil
}

func planSession(current reporting_do.Session, sources []reporting_dto.SourceSnapshot, old reporting_do.CanonicalSnapshot, oldFound bool, cutoff int64) (out reporting_dto.ProjectionPlan, err error) {
	sessionKey := current.ID
	var accepted *reporting_dto.SourceSnapshot
	if oldFound {
		var snap reportingv1.SessionSnapshot
		if err := json.Unmarshal([]byte(old.Payload), &snap, json.RejectUnknownMembers(true)); err != nil {
			return out, err
		}
		snap.Invocations = nil
		for _, source := range sources {
			if source.ID == current.CanonicalSourceID {
				accepted = &reporting_dto.SourceSnapshot{ID: source.ID, ClientID: source.ClientID, Snapshot: snap, CorrectionFence: current.CorrectionFence}
				break
			}
		}
	}
	decision := sessionmerge.DecideSnapshot(sources, accepted)
	if accepted != nil && cutoff != 0 {
		if decision.Deleted && !current.Deleted {
			deleted := accepted.Snapshot
			deleted.Deleted, deleted.Contributions = true, nil
			kept := sessionmerge.ProtectUsage(accepted.Snapshot, deleted, cutoff)
			if !kept.Deleted {
				decision.Deleted = false
				decision.Source = *accepted
				decision.Source.Snapshot = kept
				decision.CorrectionFence = current.CorrectionFence
			}
		} else if !decision.Deleted {
			decision.Source.Snapshot = sessionmerge.ProtectUsage(accepted.Snapshot, decision.Source.Snapshot, cutoff)
		}
	}
	if decision.Deleted {
		out.Session = current
		out.Changed = !current.Deleted || current.Conflict
		out.Session.Deleted = true
		out.Session.Conflict = false
		out.FlagsOnly = true
		return out, nil
	}
	chosen := decision.Source.Snapshot
	encoded, err := json.Marshal(chosen)
	if err != nil {
		return out, err
	}
	if len(encoded) > 64<<20 || len(chosen.Contributions)+len(chosen.Invocations) > 200000 {
		return out, ErrReportingBudget
	}
	selectedProject := reportingv1.Key(decision.Source.ClientID, chosen.Provider, chosen.ProjectID)
	meta := reporting_do.Session{ID: sessionKey, Provider: chosen.Provider, SessionID: chosen.SessionID, Title: chosen.Title, ProjectID: selectedProject, SourceKind: chosen.SourceKind, SessionKind: chosen.SessionKind, HistoryStartAtMS: chosen.HistoryStartAtMS, CanonicalSourceID: decision.Source.ID, CanonicalRevision: chosen.Revision, CreatedAtMS: chosen.CreatedAtMS, LastActiveAtMS: chosen.LastActiveAtMS, CollectedAtMS: chosen.CollectedAtMS, Complete: chosen.Complete, Conflict: decision.Conflict, CorrectionFence: decision.CorrectionFence}
	out.Changed = old.Payload != string(encoded) || !reflect.DeepEqual(current, meta)
	usage := make([]reporting_do.Usage, 0, len(chosen.Contributions))
	for position, c := range chosen.Contributions {
		row := reporting_do.Usage{SessionKey: sessionKey, ContributionID: c.ID, Position: int64(position), ObservedAtMS: c.ObservedAtMS, Model: c.Model, InputTokens: c.InputTokens, CachedTokens: c.CachedTokens, CacheWriteTokens: c.CacheWriteTokens, OutputTokens: c.OutputTokens, ReasoningTokens: c.ReasoningTokens, TotalTokens: c.TotalTokens, CostMicroUSD: c.CostMicroUSD, ReportedChargeMicroUSD: c.ReportedChargeMicroUSD, PricingVersion: c.PricingVersion, PricingMode: c.PricingMode, CostStatus: c.CostStatus}
		if c.Rates != nil {
			row.InputPrice = c.Rates.InputMicroUSD
			row.CachedPrice = c.Rates.CachedMicroUSD
			row.CacheWritePrice = c.Rates.CacheWriteMicroUSD
			row.OutputPrice = c.Rates.OutputMicroUSD
		}
		usage = append(usage, row)
	}
	capsule, err := sessionCapsule("canonical", sessionKey, sessionKey, "", chosen)
	if err != nil {
		return out, err
	}
	out.Session, out.Snapshot, out.Usage, out.Capsule = meta, chosen, usage, capsule
	return out, nil
}
func normalizedPercent(value *float64) *float64 {
	if value == nil {
		return nil
	}
	return new(math.Round(*value*1e6) / 1e6)
}

// AssociateProjects 仅允许已授权管理浏览器执行显式关联，名称相同不触发合并。
func (s *Reporting) AssociateProjects(ctx context.Context, p access_dto.Principal, request reporting_vo.ProjectAssociationRequest) (vo.MutationView, error) {
	if err := access_srv.RequireAdmin(p); err != nil {
		return vo.MutationView{}, err
	}
	if len(request.ProjectIDs) == 0 || len(request.ProjectIDs) > 100 {
		return vo.MutationView{}, utils.ErrBadParamInput
	}
	ids := slices.Clone(request.ProjectIDs)
	if request.TargetID != "" {
		ids = append(ids, request.TargetID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		if len(id) != 64 {
			return vo.MutationView{}, utils.ErrBadParamInput
		}
		if _, err := hex.DecodeString(id); err != nil {
			return vo.MutationView{}, utils.ErrBadParamInput
		}
	}
	err := s.repository.Transaction(ctx, func(ctx context.Context) error {
		projects, err := s.repository.LockProjects(ctx, ids)
		if err != nil {
			return err
		}
		if len(projects) != len(ids) {
			return utils.ErrNotFound
		}
		group := request.TargetID
		if group != "" {
			for _, row := range projects {
				if row.ID == group {
					group = row.GroupID
					break
				}
			}
		}
		for _, id := range request.ProjectIDs {
			selected := group
			if selected == "" {
				selected = id
			}
			if err := s.repository.AssociateProject(ctx, id, selected); err != nil {
				return err
			}
		}
		return nil
	})
	return vo.MutationView{Applied: err == nil}, err
}
