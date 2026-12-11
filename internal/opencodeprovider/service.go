package opencodeprovider

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/agentprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/providercontrol"
	"github.com/SisyphusSQ/codex-pulse/internal/providerquery"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

type Service struct {
	repository  *store.Repository
	preferences providercontrol.PreferencesReader
}

func New(repository *store.Repository, preferences providercontrol.PreferencesReader) *Service {
	return &Service{repository: repository, preferences: preferences}
}

// ReportingLocations keeps previously collected databases in the reporting scope
// while they are unavailable. Freshness gates authoritative export separately.
func ReportingLocations(configured []string, prior []store.OpenCodeSource) (ids []string, visible, incomplete bool) {
	paths := locations(configured)
	ids = make([]string, 0, len(paths))
	for _, location := range paths {
		index := slices.IndexFunc(prior, func(source store.OpenCodeSource) bool { return source.ID == location.id })
		collected := index >= 0 && prior[index].LastSuccessAtMS > 0
		signature, available := SourceSignature(location.path)
		if !available && !collected && !slices.Contains(configured, location.path) {
			continue
		}
		ids = append(ids, location.id)
		visible = visible || available
		fresh := available && collected && signature == prior[index].Signature
		incomplete = incomplete || !fresh
	}
	slices.Sort(ids)
	return ids, visible, incomplete
}

type databaseLocation struct {
	path string
	id   string
	info fs.FileInfo
}

// SourceSignature includes the projection revision so a database collected by
// the version-gated reader is refreshed even if its files have not changed.
func SourceSignature(path string) (string, bool) {
	signature, available := platformfs.SQLiteWALSignature(path)
	if !available {
		return "", false
	}
	return "usage-v2:" + signature, true
}

func locations(configured []string) []databaseLocation {
	var result []databaseLocation
	for _, path := range providercontrol.OpenCodePaths(configured) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			info = nil
		}
		id := opaqueID(filepath.Clean(path))
		if slices.ContainsFunc(result, func(existing databaseLocation) bool {
			return existing.id == id || (existing.info != nil && info != nil && os.SameFile(existing.info, info))
		}) {
			continue
		}
		result = append(result, databaseLocation{path: path, id: id, info: info})
	}
	return result
}

func (s *Service) RefreshIfDue(ctx context.Context) (bool, error) {
	snapshot, err := s.preferences.LoadPreferences(ctx)
	if err != nil {
		return false, err
	}
	prior, err := s.repository.OpenCodeSources(ctx)
	if err != nil {
		return false, err
	}
	var updated bool
	var failure error
	for _, candidate := range locations(snapshot.OpenCodeDatabasePaths) {
		if err := ctx.Err(); err != nil {
			return updated, err
		}
		source := store.OpenCodeSource{ID: candidate.id}
		if i := slices.IndexFunc(prior, func(value store.OpenCodeSource) bool { return value.ID == candidate.id }); i >= 0 {
			source = prior[i]
		}
		signature, available := SourceSignature(candidate.path)
		if available && source.Signature == signature && source.LastSuccessAtMS > 0 {
			continue
		}
		if !available && source.LastSuccessAtMS == 0 {
			continue
		}
		var usage []store.OpenCodeUsage
		authoritative := false
		unassigned := int64(0)
		if available {
			usage, unassigned, authoritative, err = readSource(ctx, candidate.path, candidate.id)
		} else {
			err = fs.ErrNotExist
		}
		if err != nil {
			state := "unavailable"
			if errors.Is(err, errUnsupportedSchema) {
				state = "unsupported_schema"
			}
			if source.State == state {
				continue
			}
			source.State = state
			source.Signature = ""
			failure = errors.New("opencode source read unavailable")
		} else {
			source.State = "complete"
			if !authoritative {
				source.State = "partial"
			}
			source.Signature = signature
			source.LastSuccessAtMS = time.Now().UnixMilli()
			source.UnassignedTokens = unassigned
		}
		err = providercontrol.WriteWithCommit(ctx, func() error {
			return s.repository.SaveOpenCodeSource(ctx, source, usage, authoritative)
		})
		if err != nil {
			return updated, err
		}
		updated = true
	}
	// A source health update must invalidate the summary even when its facts are retained.
	if updated {
		return true, nil
	}
	return false, failure
}

// Facts selects the freshest per-operation observation while retaining the
// individual source projections for health and synchronization.
func (s *Service) Facts(ctx context.Context) ([]store.OpenCodeSource, []store.OpenCodeUsage, error) {
	snapshot, err := s.preferences.LoadPreferences(ctx)
	if err != nil {
		return nil, nil, err
	}
	paths := locations(snapshot.OpenCodeDatabasePaths)
	ids := make([]string, 0, len(paths))
	for _, location := range paths {
		ids = append(ids, location.id)
	}
	sources, facts, err := s.repository.OpenCodeUsageBySource(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	for _, path := range paths {
		index := slices.IndexFunc(sources, func(source store.OpenCodeSource) bool { return path.id == source.ID })
		if index >= 0 {
			if path.info == nil {
				sources[index].State = "unavailable"
			}
		} else if path.info != nil || slices.Contains(snapshot.OpenCodeDatabasePaths, path.path) {
			sources = append(sources, store.OpenCodeSource{ID: path.id, State: "unavailable"})
		}
	}
	return sources, slices.CompactFunc(facts, func(left, right store.OpenCodeUsage) bool {
		return left.SessionID == right.SessionID && left.ID == right.ID
	}), nil
}

func (s *Service) HasHistory(ctx context.Context) bool {
	snapshot, err := s.preferences.LoadPreferences(ctx)
	if err != nil {
		return false
	}
	sources, err := s.repository.OpenCodeSources(ctx)
	if err != nil {
		return false
	}
	for _, path := range providercontrol.OpenCodePaths(snapshot.OpenCodeDatabasePaths) {
		if slices.ContainsFunc(sources, func(value store.OpenCodeSource) bool {
			return value.ID == opaqueID(filepath.Clean(path)) && value.LastSuccessAtMS > 0
		}) {
			return true
		}
	}
	return false
}

func (s *Service) UsageCost(ctx context.Context, request usagecost.UsageCostRequest) (usagecost.UsageCostResponse, error) {
	window, err := providerquery.UsageRange(request.Range, request.ExactRange)
	if err != nil || !providerquery.ValidTrendGranularity(request.Granularity) {
		return usagecost.UsageCostResponse{}, basequery.NewValidationFailure("range", err)
	}
	sources, facts, err := s.Facts(ctx)
	if err != nil || !slices.ContainsFunc(sources, func(source store.OpenCodeSource) bool { return source.LastSuccessAtMS > 0 }) {
		return usagecost.UsageCostResponse{}, basequery.NewUnavailableFailure(err)
	}
	partial := false
	reason := ""
	var collected int64
	for _, source := range sources {
		collected = max(collected, source.LastSuccessAtMS)
		switch {
		case source.State == "unavailable" || source.State == "unsupported_schema":
			partial, reason = true, source.State
		case source.State == "partial":
			partial, reason = true, "partial_source"
		case source.UnassignedTokens > 0:
			partial, reason = true, "unassigned_usage"
		}
	}
	var missing int64
	facts = slices.DeleteFunc(facts, func(fact store.OpenCodeUsage) bool {
		if fact.OccurredAtMS == 0 {
			partial = true
			return true
		}
		if fact.OccurredAtMS < window.StartAtMS || fact.OccurredAtMS >= window.EndAtMS {
			return true
		}
		if !fact.Known {
			partial = true
			missing++
			return true
		}
		return false
	})
	agg := providerquery.AggregateUsage(facts, *window, request.Granularity, providerquery.AggregateOptions{
		IncludeTrend: true, IncludeModels: !request.TokenTotalsOnly, ModelAttribution: modelAttribution,
	}, usageFact)
	agg.Totals.MissingUsageRequestCount = &missing
	if len(facts) == 0 && partial {
		agg.Totals.TotalTokens = providerquery.Unknown(basequery.NumericTokens, basequery.UnknownUnavailable)
	}
	agg.Totals.EstimatedUSDMicros = providerquery.Unknown(basequery.NumericMicroUSD, basequery.UnknownNotApplicable)
	status := basequery.ResponseComplete
	var issues []basequery.ErrorCode
	if partial {
		status, issues = basequery.ResponsePartial, []basequery.ErrorCode{basequery.ErrorPartial}
	}
	meta, err := basequery.NewResponseMeta(status, nil, issues)
	if err != nil {
		return usagecost.UsageCostResponse{}, err
	}
	context := agentprovider.Context{
		EffectiveProvider: agentprovider.OpenCode,
		Sources:           []string{agentprovider.OpenCodeLocal},
		Capabilities:      []string{"summary", "sync"},
		Coverage:          []agentprovider.Coverage{{Capability: "tokens", State: string(status), Source: agentprovider.OpenCodeLocal, Reason: reason}},
	}
	var degraded *usagecost.DegradedReason
	if reason != "" {
		degraded = new(usagecost.DegradedReason(reason))
	}
	return usagecost.UsageCostResponse{
		DegradedReason: degraded, DataAsOfMS: new(providerquery.Known(collected, basequery.NumericMilliseconds)),
		ProviderContext: context, Meta: meta, Range: *window, ReportingTimeZone: window.TimeZone,
		Totals: agg.Totals, Trend: agg.Trend, Models: agg.Models,
	}, nil
}

func usageFact(fact store.OpenCodeUsage) providerquery.UsageFact {
	model := fact.ReportingModel()
	return providerquery.UsageFact{
		OccurredAtMS: fact.OccurredAtMS, ExternalSessionID: fact.SessionID, ModelKey: model,
		InputTokens: fact.InputTokens(), CachedInputTokens: fact.CacheRead,
		OutputTokens: fact.OutputTokens(), ReasoningTokens: fact.Reasoning,
		TotalTokens: fact.TotalTokens(), ActivityTokens: fact.TotalTokens(),
		CacheKnown: true, TotalKnown: true, ReasoningKnown: true, InputOutputKnown: true,
	}
}

func modelAttribution(model *string) usagecost.AttributionValue {
	if model == nil {
		return usagecost.AttributionValue{Confidence: "unknown", Source: "missing", Reason: "data_source_not_provided"}
	}
	name := *model
	return usagecost.AttributionValue{ID: &name, DisplayName: &name, Confidence: "high", Source: agentprovider.OpenCodeLocal, Reason: "provider_metadata"}
}
