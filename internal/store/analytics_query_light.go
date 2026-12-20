package store

import (
	"maps"
	"math"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
	"github.com/SisyphusSQ/codex-pulse/internal/projectidentity"
)

type lightSessionAnalyticsProjection struct {
	Origin, SourceFileID string
	ParentSessionID      *string
	Revision             int64
	ScanComplete         bool
	DurableOffset        int64   `gorm:"column:durable_offset"`
	Fingerprint          string  `gorm:"column:fingerprint_sha256"`
	SessionID            string  `gorm:"column:session_id"`
	ThreadName           *string `gorm:"column:thread_name"`
	CWD                  string  `gorm:"column:cwd"`
	LastActivityAtMS     int64   `gorm:"column:last_activity_at_ms"`
	Generation           *int64  `gorm:"column:generation"`
	InputTokens          *int64  `gorm:"column:input_tokens"`
	CachedInputTokens    *int64  `gorm:"column:cached_input_tokens"`
	OutputTokens         *int64  `gorm:"column:output_tokens"`
	ReasoningTokens      *int64  `gorm:"column:reasoning_tokens"`
	TotalTokens          *int64  `gorm:"column:total_tokens"`
}

type lightSessionPricingGroupKey struct {
	sessionID, dimensionKey, pricingVersion string
}

type lightSessionPricingEvidence struct {
	source, currency   string
	versions           []string
	incompleteSessions map[string]bool
}

func (repository *Repository) listLightSessionAnalytics(
	database *gorm.DB,
	filter SessionAnalyticsFilter,
) (SessionAnalyticsPage, bool, error) {
	available, err := hasLightAnalyticsSnapshot(database)
	if err != nil {
		return SessionAnalyticsPage{}, false, err
	}
	if !available {
		return SessionAnalyticsPage{}, false, nil
	}
	page := SessionAnalyticsPage{
		Mode: AnalyticsReadLightIndex, Records: make([]SessionAnalyticsRecord, 0), MatchedCount: 0,
	}
	if len(filter.ModelKeys) > 0 ||
		(filter.Activity != nil && *filter.Activity == SessionActivityActive) {
		empty := lightTotalsForRecords(nil, nil)
		page.MatchedTotals = &empty
		page.PageTotals = &empty
		return page, true, nil
	}
	var query *gorm.DB
	if filter.RangeExact {
		exactScan := database.Table("light_token_timed AS timed").
			Joins(`JOIN light_sessions AS source_session
				ON source_session.session_id = timed.session_id
				AND source_session.active_token_generation = timed.generation`).
			Where("timed.observed_at_ms >= ? AND timed.observed_at_ms < ?",
				*filter.LastActivityAtOrAfterMS, *filter.LastActivityBeforeMS).
			Select(`timed.session_id, MAX(timed.generation) AS generation,
				MAX(timed.observed_at_ms) AS last_activity_at_ms,
				SUM(timed.input_tokens) AS input_tokens,
				SUM(timed.cached_input_tokens) AS cached_input_tokens,
				SUM(timed.output_tokens) AS output_tokens,
				SUM(timed.reasoning_tokens) AS reasoning_tokens,
				SUM(timed.input_tokens + timed.output_tokens + timed.reasoning_tokens) AS total_tokens`).
			Group("timed.session_id")
		query = database.Table("light_sessions AS session").
			Joins("JOIN (?) AS scan ON scan.session_id = session.session_id", exactScan).
			Joins("JOIN light_token_scans AS head ON head.session_id = session.session_id AND head.generation = scan.generation").
			Select(`COALESCE((SELECT revision FROM codex_export_changes WHERE session_id=session.session_id),0) AS revision,session.session_id, session.thread_name, session.cwd,session.origin,session.parent_session_id,head.source_file_id,
				head.durable_offset, head.fingerprint_sha256, scan.last_activity_at_ms, scan.generation, scan.input_tokens,
				scan.cached_input_tokens, scan.output_tokens, scan.reasoning_tokens,
				scan.total_tokens`)
	} else {
		query = database.Table("light_sessions AS session").
			Joins(`LEFT JOIN light_token_scans AS scan
				ON scan.session_id = session.session_id
				AND scan.generation = session.active_token_generation`).
			Select(`COALESCE((SELECT revision FROM codex_export_changes WHERE session_id=session.session_id),0) AS revision,session.session_id, session.thread_name, session.cwd,session.origin,session.parent_session_id,scan.source_file_id,
				scan.durable_offset, scan.fingerprint_sha256, COALESCE(session.recency_at_ms, session.updated_at_ms) AS last_activity_at_ms,
				scan.generation, scan.input_tokens, scan.cached_input_tokens,
				scan.output_tokens, scan.reasoning_tokens,
				CASE WHEN scan.generation IS NULL THEN NULL
					ELSE scan.input_tokens + scan.output_tokens + scan.reasoning_tokens END AS total_tokens`)
	}
	if !filter.RangeExact && filter.LastActivityAtOrAfterMS != nil {
		query = query.Where(
			"(session.recency_at_ms IS NOT NULL AND session.recency_at_ms >= ?) OR (session.recency_at_ms IS NULL AND session.updated_at_ms >= ?)",
			*filter.LastActivityAtOrAfterMS, *filter.LastActivityAtOrAfterMS,
		)
	}
	if !filter.RangeExact && filter.LastActivityBeforeMS != nil {
		query = query.Where(
			"(session.recency_at_ms IS NOT NULL AND session.recency_at_ms < ?) OR (session.recency_at_ms IS NULL AND session.updated_at_ms < ?)",
			*filter.LastActivityBeforeMS, *filter.LastActivityBeforeMS,
		)
	}
	var projections []lightSessionAnalyticsProjection
	if err := query.Find(&projections).Error; err != nil {
		return SessionAnalyticsPage{}, false, err
	}
	projectResolver, err := lightProjectIdentityResolver(database)
	if err != nil {
		return SessionAnalyticsPage{}, false, err
	}
	records := make([]SessionAnalyticsRecord, 0, len(projections))
	heads := make(map[string]lightSessionPriceHead, len(projections))
	for _, projection := range projections {
		record := lightSessionRecord(projection, projectResolver)
		if len(filter.ProjectIDs) == 0 || lightProjectIDIncluded(record.Project.ProjectID, filter.ProjectIDs) {
			records = append(records, record)
			head := lightSessionPriceHead{revision: projection.Revision, fingerprint: projection.Fingerprint, offset: projection.DurableOffset}
			if projection.Generation != nil {
				head.generation = *projection.Generation
			}
			heads[record.SessionID] = head
		}
	}
	pricingEvidence, err := repository.priceLightSessionPage(database, filter, records, heads)
	if err != nil {
		return SessionAnalyticsPage{}, true, err
	}
	sortLightSessionRecords(records, filter)
	page.MatchedCount = int64(len(records))
	matchedTotals := lightTotalsForRecords(records, pricingEvidence.incompleteSessions)
	if filter.Cursor != nil {
		filtered := records[:0]
		for _, record := range records {
			if lightSessionAfterCursor(record, filter) {
				filtered = append(filtered, record)
			}
		}
		records = filtered
	}
	hasMore := len(records) > filter.Limit
	if hasMore {
		records = records[:filter.Limit]
	}
	page.PricingSource = pricingEvidence.source
	page.Currency = pricingEvidence.currency
	if err := repository.attachPageThroughput(database, records, heads); err != nil {
		return SessionAnalyticsPage{}, true, err
	}
	page.Records = records
	pageTotals := lightTotalsForRecords(records, pricingEvidence.incompleteSessions)
	page.MatchedTotals = &matchedTotals
	page.PageTotals = &pageTotals
	if hasMore && len(records) > 0 {
		page.NextCursor = sessionCursorForRecord(records[len(records)-1], filter.SortField)
	}
	return page, true, nil
}

func lightSessionAnalytics(
	database *gorm.DB,
	filter SessionAnalyticsDetailFilter,
) (SessionAnalyticsSnapshot, bool, error) {
	available, err := hasLightAnalyticsSnapshot(database)
	if err != nil {
		return SessionAnalyticsSnapshot{}, false, err
	}
	if !available {
		return SessionAnalyticsSnapshot{}, false, nil
	}
	var projection lightSessionAnalyticsProjection
	result := database.Table("light_sessions AS session").
		Joins(`LEFT JOIN light_token_scans AS scan
			ON scan.session_id = session.session_id
			AND scan.generation = session.active_token_generation`).
		Select(`(session.scan_state = 'complete' AND scan.complete = 1) AS scan_complete, session.session_id, session.thread_name, session.cwd,session.origin,session.parent_session_id,scan.source_file_id,
			COALESCE(session.recency_at_ms, session.updated_at_ms) AS last_activity_at_ms,
			scan.generation, scan.input_tokens, scan.cached_input_tokens,
			scan.output_tokens, scan.reasoning_tokens,
			CASE WHEN scan.generation IS NULL THEN NULL
				ELSE scan.input_tokens + scan.output_tokens + scan.reasoning_tokens END AS total_tokens`).
		Where("session.session_id = ?", filter.SessionID).Take(&projection)
	if result.Error != nil {
		if result.Error == gorm.ErrRecordNotFound {
			return SessionAnalyticsSnapshot{}, true, ErrNotFound
		}
		return SessionAnalyticsSnapshot{}, true, result.Error
	}
	projectResolver, err := lightProjectIdentityResolver(database)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	records := []SessionAnalyticsRecord{lightSessionRecord(projection, projectResolver)}
	throughputBySession, err := attachLightThroughput(database, records)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	pricingEvidence, err := attachLightSessionPricing(database, SessionAnalyticsFilter{}, records, nil, nil)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	turns, nextCursor, err := loadSessionTurnAnalytics(database, filter, nil)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	throughputTurns := throughputBySession[filter.SessionID]
	for index := range turns {
		for _, item := range throughputTurns {
			if item.ID == turns[index].TurnID && item.StartedAtMS != nil && absThroughputTime(*item.StartedAtMS-turns[index].StartedAtMS) <= 1000 {
				value := item.Stats
				turns[index].Throughput = &value
				break
			}
		}
	}
	if len(throughputTurns) > filter.TurnLimit {
		throughputTurns = throughputTurns[:filter.TurnLimit]
	}
	reportingTimezone := "UTC"
	if filter.ReportingTimezone != nil {
		reportingTimezone = *filter.ReportingTimezone
	}
	daily, err := loadLightSessionDaily(
		database,
		filter.SessionID,
		projection.Generation,
		records[0].Rollup,
		reportingTimezone,
	)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	own := projection.TotalTokens
	if !projection.ScanComplete {
		own = nil
	}
	tree, err := lightTreeUsage(database, filter.SessionID, own)
	if err != nil {
		return SessionAnalyticsSnapshot{}, true, err
	}
	return SessionAnalyticsSnapshot{
		TreeUsage:       tree,
		ThroughputTurns: throughputTurns,
		Mode:            AnalyticsReadLightIndex, Record: records[0],
		PricingSource: pricingEvidence.source, Currency: pricingEvidence.currency,
		ReportingTimezone: reportingTimezone, Daily: daily,
		Turns: turns, NextTurnCursor: nextCursor, PricingVersions: pricingEvidence.versions,
		UnpricedReasons: make([]CostReasonCount, 0),
	}, true, nil
}

func absThroughputTime(value int64) int64 {
	if value < 0 {
		return -value
	}
	return value
}

func loadLightSessionDaily(
	database *gorm.DB,
	sessionID string,
	generation *int64,
	expected *RollupTotals,
	reportingTimezone string,
) ([]UsageDaily, error) {
	location, err := time.LoadLocation(reportingTimezone)
	if err != nil {
		return nil, invalidRecord("light session reporting timezone is invalid")
	}
	if generation == nil {
		if expected != nil {
			return nil, invalidRecord("light session generation is inconsistent")
		}
		return make([]UsageDaily, 0), nil
	}
	if expected == nil {
		return nil, invalidRecord("light session rollup is missing")
	}
	var models []lightTokenTimedQueryRow
	if err := database.Table("light_token_timed AS timed").
		Select("timed.*").
		Where("timed.session_id = ? AND timed.generation = ?", sessionID, *generation).
		Order("timed.observed_at_ms, timed.source_offset").
		Find(&models).Error; err != nil {
		return nil, err
	}
	granularity := AnalyticsGranularityHour
	if len(models) > 0 {
		firstLocal := time.UnixMilli(models[0].ObservedAtMS).In(location)
		for _, model := range models {
			local := time.UnixMilli(model.ObservedAtMS).In(location)
			if local.Year() != firstLocal.Year() ||
				local.Month() != firstLocal.Month() ||
				local.Day() != firstLocal.Day() {
				granularity = AnalyticsGranularityDay
				break
			}
		}
	}
	groups := make(map[int64]*lightRollupAccumulator)
	reconciled := &lightRollupAccumulator{}
	filter := AnalyticsRange{
		ReportingTimezone: reportingTimezone,
		Granularity:       granularity,
	}
	for _, model := range models {
		bucket := analyticsBucketStart(model.ObservedAtMS, filter, location)
		group := &lightCostGroup{
			input: model.InputTokens, cached: model.CachedInputTokens,
			output: model.OutputTokens, reasoning: model.ReasoningTokens,
		}
		if err := accumulatorForLight(groups, bucket).add(group, lightCalculatedCost{}); err != nil {
			return nil, err
		}
		if err := reconciled.add(group, lightCalculatedCost{}); err != nil {
			return nil, err
		}
	}
	if !lightSessionTokenTotalsEqual(*expected, reconciled.totals()) {
		return nil, invalidRecord("light session timed totals are inconsistent")
	}
	keys := make([]int64, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(left, right int) bool { return keys[left] < keys[right] })
	result := make([]UsageDaily, 0, len(keys))
	for _, key := range keys {
		result = append(result, UsageDaily{
			BucketStartMS: key, ReportingTimezone: reportingTimezone,
			RollupTotals: groups[key].totals(),
		})
	}
	return result, nil
}

func lightSessionRecord(
	projection lightSessionAnalyticsProjection,
	projectResolver projectidentity.Resolver,
) SessionAnalyticsRecord {
	title := attribution.NormalizeSessionTitle(projection.SessionID)
	if projection.ThreadName != nil && *projection.ThreadName != "" {
		title.DisplayTitle = *projection.ThreadName
		title.Source = attribution.SourceAppServerName
		title.Reason = attribution.ReasonObserved
	}
	lastActivity := projection.LastActivityAtMS
	project := lightProjectDecision(projectResolver, projection.CWD)
	record := SessionAnalyticsRecord{
		CodexRole: codexRole(projection.Origin, projection.ParentSessionID, projection.SourceFileID), SessionID: projection.SessionID, DisplayTitle: title.DisplayTitle,
		TitleConfidence: title.Confidence, TitleSource: title.Source, TitleReason: title.Reason,
		Project: ProjectAttribution{
			ProjectID: cloneStringIfPresent(project.ProjectID), DisplayName: cloneStringIfPresent(project.DisplayName),
			Confidence: project.Confidence, Source: project.Source, Reason: project.Reason,
		},
		Model: ModelAttribution{
			Confidence: attribution.ConfidenceUnknown, Source: attribution.SourceMissing, Reason: attribution.ReasonMissing,
		},
		Activity: SessionActivityIdle, LastActivityAtMS: &lastActivity,
	}
	if projection.Generation != nil {
		record.Rollup = &RollupTotals{
			InputTokens: clonePtr(projection.InputTokens), CachedInputTokens: clonePtr(projection.CachedInputTokens),
			OutputTokens: clonePtr(projection.OutputTokens), ReasoningTokens: clonePtr(projection.ReasoningTokens),
			TotalTokens: clonePtr(projection.TotalTokens), LastActivityAtMS: projection.LastActivityAtMS,
			UpdatedAtMS: projection.LastActivityAtMS,
		}
	}
	return record
}

func lightProjectIdentityResolver(database *gorm.DB) (projectidentity.Resolver, error) {
	var paths []string
	if err := database.Table("light_sessions").Distinct().Order("cwd").Pluck("cwd", &paths).Error; err != nil {
		return projectidentity.Resolver{}, err
	}
	return projectidentity.NewResolver(paths), nil
}

func lightProjectDecision(
	resolver projectidentity.Resolver,
	cwd string,
) attribution.ProjectDecision {
	resolution := resolver.Resolve(cwd)
	if resolution.Other {
		return attribution.ResolveProject(attribution.ProjectInput{})
	}
	return attribution.ResolveProject(attribution.ProjectInput{CWD: resolution.CanonicalPath})
}

func lightProjectIDIncluded(projectID *string, allowed []string) bool {
	if projectID == nil {
		return false
	}
	for _, value := range allowed {
		if value == *projectID {
			return true
		}
	}
	return false
}

func cloneStringIfPresent(value string) *string {
	if value == "" {
		return nil
	}
	cloned := value
	return &cloned
}

func lightTotalsForRecords(
	records []SessionAnalyticsRecord,
	incompleteSessions map[string]bool,
) RollupTotals {
	input, cached, output, reasoning, total, estimated := int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)
	hasEstimated := false
	complete := true
	costIncomplete := false
	for _, record := range records {
		costIncomplete = costIncomplete || incompleteSessions[record.SessionID]
		if record.Rollup == nil || record.Rollup.InputTokens == nil || record.Rollup.CachedInputTokens == nil ||
			record.Rollup.OutputTokens == nil || record.Rollup.ReasoningTokens == nil || record.Rollup.TotalTokens == nil {
			complete = false
			continue
		}
		input += *record.Rollup.InputTokens
		cached += *record.Rollup.CachedInputTokens
		output += *record.Rollup.OutputTokens
		reasoning += *record.Rollup.ReasoningTokens
		total += *record.Rollup.TotalTokens
		if record.Rollup.EstimatedUSDMicros != nil {
			estimated += *record.Rollup.EstimatedUSDMicros
			hasEstimated = true
		}
	}
	if !complete {
		return RollupTotals{}
	}
	result := RollupTotals{
		InputTokens: &input, CachedInputTokens: &cached, OutputTokens: &output,
		ReasoningTokens: &reasoning, TotalTokens: &total,
	}
	if hasEstimated && !costIncomplete {
		result.EstimatedUSDMicros = &estimated
	}
	return result
}

func sortLightSessionRecords(records []SessionAnalyticsRecord, filter SessionAnalyticsFilter) {
	sort.SliceStable(records, func(left, right int) bool {
		leftValue := lightSessionSortValue(records[left], filter.SortField)
		rightValue := lightSessionSortValue(records[right], filter.SortField)
		if leftValue == nil || rightValue == nil {
			if leftValue == nil && rightValue == nil {
				return records[left].SessionID > records[right].SessionID
			}
			return rightValue == nil
		}
		if *leftValue == *rightValue {
			return records[left].SessionID > records[right].SessionID
		}
		if filter.SortDirection == AnalyticsSortAscending {
			return *leftValue < *rightValue
		}
		return *leftValue > *rightValue
	})
}

func lightSessionSortValue(record SessionAnalyticsRecord, field SessionAnalyticsSortField) *int64 {
	switch field {
	case SessionAnalyticsSortTotalTokens:
		if record.Rollup != nil {
			return record.Rollup.TotalTokens
		}
		return nil
	case SessionAnalyticsSortEstimatedCost:
		if record.Rollup != nil {
			return record.Rollup.EstimatedUSDMicros
		}
		return nil
	default:
		return record.LastActivityAtMS
	}
}

type lightSessionPriceHead struct {
	fingerprint                  string
	generation, offset, revision int64
}

type lightSessionPriceGeneration struct {
	PriceRevision                                         int64
	HomePath, HomeDeviceID                                string
	HomeInode                                             uint64
	MetadataGeneration, TokenScanGeneration, CatalogCount int64
	startMS, endMS                                        int64
}

type lightSessionPriceCache struct {
	generation lightSessionPriceGeneration
	heads      map[string]lightSessionPriceHead
	costs      map[string]int64
	evidence   lightSessionPricingEvidence
}

// Keep the last matching set across pages and sorts. All stamps and prices
// come from the caller's read transaction. Catalog versions are immutable;
// partial in-place appends advance the durable offset within the same generation.
func (repository *Repository) priceLightSessionPage(database *gorm.DB, filter SessionAnalyticsFilter, records []SessionAnalyticsRecord, heads map[string]lightSessionPriceHead) (lightSessionPricingEvidence, error) {
	var generation lightSessionPriceGeneration
	if err := database.Raw(`SELECT home_path, home_device_id, home_inode, metadata_generation, token_scan_generation,
 COALESCE((SELECT revision FROM codex_export_changes WHERE session_id=''),0) AS price_revision,
		(SELECT COUNT(*) FROM pricing_versions WHERE source = 'openai-api' AND currency = 'USD') AS catalog_count
		FROM light_index_state WHERE state_id = 1`).Scan(&generation).Error; err != nil {
		return lightSessionPricingEvidence{}, err
	}
	if filter.RangeExact {
		generation.startMS, generation.endMS = *filter.LastActivityAtOrAfterMS, *filter.LastActivityBeforeMS
	}
	if cached := repository.sessionPrices.Load(); cached != nil && generation == cached.generation && maps.Equal(heads, cached.heads) {
		for i := range records {
			if cost, known := cached.costs[records[i].SessionID]; known {
				records[i].Rollup.EstimatedUSDMicros = &cost
			}
		}
		return cached.evidence, nil
	}
	evidence, err := attachLightSessionPricing(database, filter, records, repository, heads)
	if err != nil {
		return lightSessionPricingEvidence{}, err
	}
	costs := make(map[string]int64, len(records))
	for _, record := range records {
		if record.Rollup != nil && record.Rollup.EstimatedUSDMicros != nil {
			costs[record.SessionID] = *record.Rollup.EstimatedUSDMicros
		}
	}
	repository.sessionPrices.Store(&lightSessionPriceCache{generation: generation, heads: heads, costs: costs, evidence: evidence})
	return evidence, nil
}

func attachLightSessionPricing(
	database *gorm.DB,
	filter SessionAnalyticsFilter,
	records []SessionAnalyticsRecord,
	repository *Repository, heads map[string]lightSessionPriceHead,
) (lightSessionPricingEvidence, error) {
	if len(records) == 0 {
		return lightSessionPricingEvidence{versions: make([]string, 0)}, nil
	}
	sessionIDs := make([]string, 0, len(records))
	for _, record := range records {
		sessionIDs = append(sessionIDs, record.SessionID)
	}
	// Keep all matching sessions, with one rounding boundary per session, model and price interval.
	var startMS, endMS int64
	if filter.RangeExact {
		startMS, endMS = *filter.LastActivityAtOrAfterMS, *filter.LastActivityBeforeMS
	} else {
		// The observed-time index supplies both endpoints without scanning the
		// events. Avoid querying unused historical and future price intervals.
		var bounds struct{ First, Last *int64 }
		err := database.Raw(`SELECT
			(SELECT MIN(observed_at_ms) FROM light_token_timed) AS first,
			(SELECT MAX(observed_at_ms) FROM light_token_timed) AS last`).Scan(&bounds).Error
		if err != nil {
			return lightSessionPricingEvidence{}, err
		}
		if bounds.Last == nil {
			return lightSessionPricingEvidence{versions: []string{}}, nil
		}
		startMS = *bounds.First
		endMS = *bounds.Last
		if endMS < math.MaxInt64 {
			endMS++
		} else {
			// Reject an unrepresentable exclusive end only for a matching,
			// active event. Other sessions and unpublished generations are isolated.
			for start := 0; start < len(sessionIDs); start += providerDeleteBatchSize {
				var exists bool
				batch := sessionIDs[start:min(start+providerDeleteBatchSize, len(sessionIDs))]
				err := database.Raw(`SELECT EXISTS(SELECT 1 FROM light_token_timed AS timed
					JOIN light_sessions AS session ON session.session_id=timed.session_id AND session.active_token_generation=timed.generation
					WHERE timed.observed_at_ms=? AND timed.session_id IN ?)`, endMS, batch).Scan(&exists).Error
				if err != nil {
					return lightSessionPricingEvidence{}, err
				}
				if exists {
					return lightSessionPricingEvidence{}, invalidRecord("light session pricing timestamp overflows")
				}
			}
		}
	}
	catalogs, err := loadLightPricingCatalogs(database, endMS)
	if err != nil {
		return lightSessionPricingEvidence{}, err
	}
	evidence := lightSessionPricingEvidence{versions: []string{}, incompleteSessions: make(map[string]bool)}
	if len(catalogs) == 0 {
		return evidence, nil
	}
	catalogByVersion := make(map[string]lightPricingCatalog, len(catalogs))
	for _, catalog := range catalogs {
		catalogByVersion[catalog.version.PricingVersion] = catalog
	}
	groups := make(map[lightSessionPricingGroupKey]*lightCostGroup)
	usedVersions := make(map[string]struct{})
	segments := splitLightPricingSegments([]lightUsageSegment{{startAtMS: startMS, endAtMS: endMS}}, catalogs)
	var rows []lightTimedModelAggregateProjection
	cached := false
	if repository != nil {
		rows, _, cached, err = repository.timedAggregates(database, AnalyticsRange{StartAtMS: startMS, EndAtMS: endMS}, segments, true, heads)
		if err != nil {
			return lightSessionPricingEvidence{}, err
		}
	}
	if !cached {
		for _, segment := range segments {
			for start := 0; start < len(sessionIDs); start += providerDeleteBatchSize {
				batch := sessionIDs[start:min(start+providerDeleteBatchSize, len(sessionIDs))]
				var batchRows []lightTimedModelAggregateProjection
				err := database.Table("light_token_timed AS timed").
					Select(`timed.session_id, timed.model_key, timed.model_source,
					SUM(timed.input_tokens) AS input_tokens, SUM(timed.cached_input_tokens) AS cached_input_tokens,
					SUM(timed.output_tokens) AS output_tokens, SUM(timed.reasoning_tokens) AS reasoning_tokens`).
					Joins(`JOIN light_sessions AS session ON session.session_id = timed.session_id
					AND session.active_token_generation = timed.generation`).
					Where("timed.session_id IN ? AND timed.observed_at_ms >= ? AND timed.observed_at_ms < ?", batch, segment.startAtMS, segment.endAtMS).
					Group("timed.session_id, timed.model_key, timed.model_source").Scan(&batchRows).Error
				if err != nil {
					return lightSessionPricingEvidence{}, err
				}
				for i := range batchRows {
					batchRows[i].PricingVersion = segment.pricingVersion
				}
				rows = append(rows, batchRows...)
			}
		}
	}
	for _, row := range rows {
		if filter.RangeExact || row.PricingVersion != "" {
			evidence.source, evidence.currency = "openai-api", "USD"
		}
		dimension := lightModelDimension(row.ModelKey, row.ModelSource)
		key := lightSessionPricingGroupKey{row.SessionID, dimension.key, row.PricingVersion}
		if row.PricingVersion != "" {
			usedVersions[row.PricingVersion] = struct{}{}
		}
		group := groups[key]
		if group == nil {
			group = &lightCostGroup{dimension: dimension}
			groups[key] = group
		}
		if err := addLightTokens(group, row.InputTokens, row.CachedInputTokens, row.OutputTokens, row.ReasoningTokens); err != nil {
			return lightSessionPricingEvidence{}, err
		}
	}
	bySession := make(map[string]*lightRollupAccumulator)
	for key, group := range groups {
		cost, err := calculateLightGroupCost(group, catalogByVersion, key.pricingVersion)
		if err != nil {
			return lightSessionPricingEvidence{}, err
		}
		if err := accumulatorForLight(bySession, key.sessionID).add(group, cost); err != nil {
			return lightSessionPricingEvidence{}, err
		}
	}
	for sessionID, aggregate := range bySession {
		if aggregate.costIncomplete {
			evidence.incompleteSessions[sessionID] = true
		}
	}
	for version := range usedVersions {
		evidence.versions = append(evidence.versions, version)
	}
	sort.Strings(evidence.versions)
	for index := range records {
		priced := bySession[records[index].SessionID]
		if priced == nil || records[index].Rollup == nil {
			continue
		}
		pricedTotals := priced.totals()
		if !lightSessionTokenTotalsEqual(*records[index].Rollup, pricedTotals) {
			if filter.RangeExact {
				return lightSessionPricingEvidence{}, invalidRecord("light session pricing totals are inconsistent")
			}
			continue
		}
		records[index].Rollup.EstimatedUSDMicros = clonePtr(pricedTotals.EstimatedUSDMicros)
	}
	return evidence, nil
}

func lightSessionTokenTotalsEqual(left, right RollupTotals) bool {
	return equalInt64Pointer(left.InputTokens, right.InputTokens) &&
		equalInt64Pointer(left.CachedInputTokens, right.CachedInputTokens) &&
		equalInt64Pointer(left.OutputTokens, right.OutputTokens) &&
		equalInt64Pointer(left.ReasoningTokens, right.ReasoningTokens) &&
		equalInt64Pointer(left.TotalTokens, right.TotalTokens)
}

func lightSessionAfterCursor(record SessionAnalyticsRecord, filter SessionAnalyticsFilter) bool {
	if filter.Cursor == nil {
		return true
	}
	value := lightSessionSortValue(record, filter.SortField)
	cursor := filter.Cursor
	if cursor.Null {
		return value == nil && record.SessionID < cursor.SessionID
	}
	if value == nil {
		return true
	}
	if *value == *cursor.Value {
		return record.SessionID < cursor.SessionID
	}
	if filter.SortDirection == AnalyticsSortAscending {
		return *value > *cursor.Value
	}
	return *value < *cursor.Value
}

// Every descendant belongs to one immediate branch. UNION also bounds recursion
// if the source contains a malformed cycle.
func lightTreeUsage(db *gorm.DB, id string, own *int64) (*SessionTreeUsage, error) {
	var children []SessionBranchUsage
	err := db.Raw(`WITH RECURSIVE branches(branch,id) AS (
 SELECT session_id,session_id FROM light_sessions WHERE parent_session_id=? AND session_id<>?
 UNION
 SELECT b.branch,s.session_id FROM branches b JOIN light_sessions s ON s.parent_session_id=b.id WHERE s.session_id<>?
 ), usage AS (
 SELECT b.branch,b.id,CASE WHEN s.scan_state='complete' AND t.complete=1 THEN
 t.input_tokens+t.output_tokens+t.reasoning_tokens END AS tokens
 FROM branches b JOIN light_sessions s ON s.session_id=b.id
 LEFT JOIN light_token_scans t ON t.session_id=s.session_id AND t.generation=s.active_token_generation)
 SELECT branch AS session_id,MAX(CASE WHEN id=branch THEN tokens END) AS own_tokens,
 CASE WHEN COUNT(*)=COUNT(tokens) THEN SUM(tokens) END AS tree_tokens FROM usage GROUP BY branch ORDER BY branch`, id, id, id).Scan(&children).Error
	if err != nil || len(children) == 0 {
		return nil, err
	}
	tree := &SessionTreeUsage{OwnTokens: own, Children: children}
	var sum int64
	for _, child := range children {
		if child.TreeTokens == nil {
			return tree, nil
		}
		sum, err = checkedAdd(sum, *child.TreeTokens)
		if err != nil {
			return nil, err
		}
	}
	tree.DescendantTokens = new(sum)
	if own != nil {
		total, err := checkedAdd(sum, *own)
		if err != nil {
			return nil, err
		}
		tree.TreeTokens = new(total)
	}
	return tree, nil
}
