package reporting

import (
	"context"
	"errors"
	"strconv"
	"time"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/opencodeprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

type Preferences interface {
	LoadPreferences(context.Context) (preferences.Snapshot, error)
}
type Exporter struct {
	providers   providercontrol.StateReader
	repository  *store.Repository
	preferences Preferences
	state       *State
	identities  AccountIdentitySource
	usageEpoch  accountUsageEpoch
	startedAtMS int64
	now         func() time.Time
}

func NewExporter(repository *store.Repository, prefs Preferences, state *State, identities ...AccountIdentitySource) *Exporter {
	e := &Exporter{repository: repository, preferences: prefs, state: state, startedAtMS: time.Now().UnixMilli(), now: time.Now}
	if len(identities) > 0 {
		e.identities = identities[0]
	}
	return e
}
func (e *Exporter) source(ctx context.Context, provider string, start int64) (store.ReportingSource, error) {
	prefs, err := e.preferences.LoadPreferences(ctx)
	if err != nil {
		return store.ReportingSource{}, store.ErrReportingSource
	}
	var intent preferences.ProviderIntent
	switch provider {
	case "codex":
		intent = prefs.Providers.Codex.Intent
	case "cursor":
		intent = prefs.Providers.Cursor.Intent
	case "dsh":
		intent = prefs.Providers.DSH.Intent
	case "agy":
		intent = prefs.Providers.AGY.Intent
	case reportingv1.OpenCodeProvider:
		intent = prefs.Providers.OpenCode.Intent
	case "grok":
		intent = prefs.Providers.Grok.Intent
	default:
		return store.ReportingSource{}, store.ErrReportingSource
	}
	if intent == preferences.ProviderIntentDisabled {
		return store.ReportingSource{}, store.ErrReportingProviderDisabled
	}
	if prefs.PendingSwitch != nil || prefs.PendingResume != nil {
		return store.ReportingSource{}, store.ErrReportingSource
	}
	partition, err := e.repository.ReportingPartition(ctx, provider)
	if err != nil {
		return store.ReportingSource{}, err
	}
	s := store.ReportingSource{StartAtMS: start, Partition: partition, HomeID: e.state.HomeID("provider", provider, partition)}
	if provider == reportingv1.OpenCodeProvider {
		prior, err := e.repository.OpenCodeSources(ctx)
		if err != nil {
			return s, err
		}
		ids, visible, incomplete := opencodeprovider.ReportingLocations(prefs.OpenCodeDatabasePaths, prior)
		if !visible {
			return s, store.ErrReportingSource
		}
		s.OpenCodeSourceIDs = ids
		s.OpenCodeIncomplete = incomplete
		s.Partition = reportingv1.Key(ids...)
		s.HomeID = e.state.HomeID("provider", provider, s.Partition)
	}
	if provider == "codex" {
		if prefs.CodexHome == nil {
			return s, store.ErrReportingSource
		}
		h := prefs.CodexHome.Source
		s.Path = h.Path
		s.DeviceID = h.DeviceID
		s.Inode = h.Inode
		s.HomeConfirmedAtMS = h.ConfirmedAtMS
		s.HomeGeneration = prefs.CodexHome.Generation
		if prefs.LastSwitch != nil {
			s.HomeConfirmedAtMS = max(s.HomeConfirmedAtMS, prefs.LastSwitch.FinishedAtMS)
		}
		s.HomeID = e.state.HomeID("codex-home", h.Path, h.DeviceID, strconv.FormatInt(h.Inode, 10))
	}
	return s, nil
}
func (e *Exporter) Partition(ctx context.Context, provider string) (string, error) {
	s, err := e.source(ctx, provider, 0)
	return s.HomeID, err
}
func (e *Exporter) Page(ctx context.Context, provider, after string, start int64) (ExportPage, error) {
	return e.page(ctx, provider, after, start, nil)
}
func (e *Exporter) page(ctx context.Context, provider, after string, start int64, sweep *codexSweep) (ExportPage, error) {
	before, err := e.source(ctx, provider, start)
	if err != nil {
		return ExportPage{}, err
	}
	if sweep != nil {
		if before.HomeID != sweep.homeID {
			return ExportPage{}, store.ErrReportingSource
		}
		before.CodexSince = &sweep.since
	}
	page, err := e.repository.ReportingPage(ctx, provider, before, after)
	if err != nil {
		return ExportPage{}, err
	}
	later, err := e.source(ctx, provider, start)
	if errors.Is(err, store.ErrReportingProviderDisabled) {
		return ExportPage{}, err
	}
	if err != nil || later.HomeID != before.HomeID {
		return ExportPage{}, store.ErrReportingSource
	}
	if later.OpenCodeIncomplete {
		page.Authority = false
		for i := range page.Sessions {
			page.Sessions[i].Complete = false
		}
	}
	return ExportPage{codexNextRevision: page.CodexNextRevision, Sessions: page.Sessions, Next: page.Next, Authority: page.Authority}, nil
}

func (e *Exporter) Status(ctx context.Context, provider string, start int64) (reportingv1.DeviceStatus, error) {
	return e.status(ctx, provider, start, true)
}
func (e *Exporter) status(ctx context.Context, provider string, start int64, coverage bool) (reportingv1.DeviceStatus, error) {
	source, err := e.source(ctx, provider, start)
	source.SkipCoverage = !coverage
	if errors.Is(err, store.ErrReportingProviderDisabled) {
		return reportingv1.DeviceStatus{Provider: provider, Status: "disabled"}, nil
	}
	if errors.Is(err, store.ErrReportingSource) {
		return reportingv1.DeviceStatus{Provider: provider, Status: "source_unavailable"}, nil
	}
	if err != nil {
		return reportingv1.DeviceStatus{}, err
	}
	status, err := e.repository.ReportingStatus(ctx, provider, source)
	if err != nil {
		return status, err
	}
	later, err := e.source(ctx, provider, start)
	if errors.Is(err, store.ErrReportingProviderDisabled) {
		return reportingv1.DeviceStatus{Provider: provider, Status: "disabled"}, nil
	}
	if err != nil || source.HomeID != later.HomeID {
		return reportingv1.DeviceStatus{Provider: provider, Status: "source_unavailable"}, nil
	}
	if later.OpenCodeIncomplete && status.Status == "ready" {
		status.Status = "partial"
	}
	return status, nil
}

// Exporter 必须在所有客户端平台提供实际窗口导出能力。
var _ interface {
	ExportCodexWindowUsage(context.Context, string, int64) (bool, error)
} = (*Exporter)(nil)
