package store

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"time"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/attribution"
)

type lightProjectGroup struct {
	record         ProjectAnalyticsRecord
	sessions       map[string]struct{}
	daily          map[int64]*RollupTotals
	pricing        map[lightCostGroupKey]*lightCostGroup
	costIncomplete bool
}

type lightProjectSessionTotals struct {
	name   *string
	totals RollupTotals
}

type lightProjectSummary struct {
	source, currency string
	versions         []string
	records          []ProjectAnalyticsRecord
	incomplete       map[string]bool
	global           RollupTotals
	target           *lightProjectGroup
	sessions         map[string]*lightProjectSessionTotals
	models           map[string]*lightRollupAccumulator
	dimensions       map[string]safeDimension
}

// Both pages use one grouped snapshot and the same rounded cost per project,
// bucket, model and price version. Session and model detail is scoped to target.
func (repository *Repository) loadLightProjectSummary(database *gorm.DB, period AnalyticsRange, target string) (lightProjectSummary, error) {
	var summary lightProjectSummary
	location, err := time.LoadLocation(period.ReportingTimezone)
	if err != nil {
		return summary, err
	}
	catalogs, err := loadLightPricingCatalogs(database, period.EndAtMS)
	if err != nil {
		return summary, err
	}
	rows, err := repository.loadLightTimedModelAggregates(database.Statement.Context, database, period, location, catalogs, true, nil)
	if err != nil {
		return summary, err
	}
	if len(rows) == 0 {
		if target != "" {
			return summary, ErrNotFound
		}
		summary.versions = []string{}
		summary.global, err = sumLightProjectRecords(nil, nil)
		return summary, err
	}
	resolver, err := lightProjectIdentityResolver(database)
	if err != nil {
		return summary, err
	}
	groups := make(map[string]*lightProjectGroup)
	byCWD := make(map[string]*lightProjectGroup)
	if target != "" {
		summary.sessions = make(map[string]*lightProjectSessionTotals)
		summary.models = make(map[string]*lightRollupAccumulator)
		summary.dimensions = make(map[string]safeDimension)
	}
	catalogByVersion := make(map[string]lightPricingCatalog, len(catalogs))
	for _, catalog := range catalogs {
		catalogByVersion[catalog.version.PricingVersion] = catalog
	}
	versions := make(map[string]struct{})
	for _, row := range rows {
		group := byCWD[row.CWD]
		if group == nil {
			decision := lightProjectDecision(resolver, row.CWD)
			key := decision.ProjectID
			if key == "" {
				key = "unknown|" + string(decision.Confidence) + "|" + string(decision.Source) + "|" + string(decision.Reason)
			}
			group = groups[key]
			if group == nil {
				group = &lightProjectGroup{
					record: ProjectAnalyticsRecord{
						DimensionKey: key, ProjectID: cloneStringIfPresent(decision.ProjectID),
						ProjectDisplayName:    cloneStringIfPresent(decision.DisplayName),
						AttributionConfidence: string(decision.Confidence), AttributionSource: string(decision.Source),
						AttributionReason: string(decision.Reason), Trend: []ProjectUsageDaily{},
					},
					pricing:  make(map[lightCostGroupKey]*lightCostGroup),
					sessions: make(map[string]struct{}), daily: make(map[int64]*RollupTotals),
				}
				groups[key] = group
			}
			byCWD[row.CWD] = group
			if key == target {
				summary.target = group
			}
		}
		group.sessions[row.SessionID] = struct{}{}
		if err := addLightProjectDelta(&group.record.Totals, row); err != nil {
			return summary, err
		}
		if target == "" || group == summary.target {
			day := group.daily[row.BucketStartMS]
			if day == nil {
				day = &RollupTotals{}
				group.daily[row.BucketStartMS] = day
			}
			if err := addLightProjectDelta(day, row); err != nil {
				return summary, err
			}
		}
		dimension := lightModelDimension(row.ModelKey, row.ModelSource)
		key := lightCostGroupKey{row.BucketStartMS, dimension.key, row.PricingVersion}
		if err := addLightCostGroup(group.pricing, key, dimension, row.InputTokens, row.CachedInputTokens, row.OutputTokens, row.ReasoningTokens); err != nil {
			return summary, err
		}
		if row.PricingVersion != "" {
			versions[row.PricingVersion] = struct{}{}
		}
		if group == summary.target {
			session := summary.sessions[row.SessionID]
			if session == nil {
				session = &lightProjectSessionTotals{name: row.ThreadName}
				summary.sessions[row.SessionID] = session
			}
			if err := addLightProjectDelta(&session.totals, row); err != nil {
				return summary, err
			}
		}
	}
	if target != "" && len(summary.sessions) == 0 {
		return summary, ErrNotFound
	}
	summary.incomplete = make(map[string]bool)
	for _, group := range groups {
		group.record.SessionCount = int64(len(group.sessions))
		dayUnknown := make(map[int64]bool, len(group.daily))
		for key, pricingGroup := range group.pricing {
			cost, err := calculateLightGroupCost(pricingGroup, catalogByVersion, key.pricingVersion)
			if err != nil {
				return summary, err
			}
			if err := applyLightCalculatedCost(&group.record.Totals, cost, &group.costIncomplete); err != nil {
				return summary, err
			}
			if day := group.daily[key.bucketStartMS]; day != nil {
				unknown := dayUnknown[key.bucketStartMS]
				if err := applyLightCalculatedCost(day, cost, &unknown); err != nil {
					return summary, err
				}
				dayUnknown[key.bucketStartMS] = unknown
			}
			if group == summary.target {
				summary.dimensions[key.dimensionKey] = pricingGroup.dimension
				if err := accumulatorForLight(summary.models, key.dimensionKey).add(pricingGroup, cost); err != nil {
					return summary, err
				}
			}
		}
		if group.costIncomplete {
			summary.incomplete[group.record.DimensionKey] = true
		}
		buckets := slices.Sorted(maps.Keys(group.daily))
		for _, bucket := range buckets[max(0, len(buckets)-30):] {
			group.record.Trend = append(group.record.Trend, lightProjectDaily(group.record, bucket, *group.daily[bucket], period.ReportingTimezone))
		}
		summary.records = append(summary.records, group.record)
	}
	summary.global, err = sumLightProjectRecords(summary.records, summary.incomplete)
	summary.versions = slices.Sorted(maps.Keys(versions))
	if summary.versions == nil {
		summary.versions = []string{}
	}
	if len(rows) > 0 && len(catalogs) > 0 {
		summary.source, summary.currency = "openai-api", "USD"
	}
	return summary, err
}

func (repository *Repository) listLightProjectAnalytics(
	database *gorm.DB,
	filter ProjectAnalyticsFilter,
) (ProjectAnalyticsPage, bool, error) {
	available, err := hasLightAnalyticsSnapshot(database)
	if err != nil {
		return ProjectAnalyticsPage{}, false, err
	}
	if !available {
		return ProjectAnalyticsPage{}, false, nil
	}
	summary, err := repository.loadLightProjectSummary(database, filter.Range, "")
	if err != nil {
		return ProjectAnalyticsPage{}, true, err
	}
	matched := make([]ProjectAnalyticsRecord, 0, len(summary.records))
	for _, record := range summary.records {
		if lightProjectRecordMatches(record, filter) {
			matched = append(matched, record)
		}
	}
	sortLightProjectRecords(matched, filter)
	matchedTotals, err := sumLightProjectRecords(matched, summary.incomplete)
	if err != nil {
		return ProjectAnalyticsPage{}, true, err
	}
	matchedCount := int64(len(matched))
	if filter.Cursor != nil {
		filtered := matched[:0]
		for _, record := range matched {
			if lightProjectAfterCursor(record, filter) {
				filtered = append(filtered, record)
			}
		}
		matched = filtered
	}
	hasMore := len(matched) > filter.Limit
	if hasMore {
		matched = matched[:filter.Limit]
	}
	pageTotals, err := sumLightProjectRecords(matched, summary.incomplete)
	if err != nil {
		return ProjectAnalyticsPage{}, true, err
	}
	page := ProjectAnalyticsPage{
		Mode: AnalyticsReadLightIndex, Records: matched, MatchedCount: matchedCount,
		GlobalTotals: summary.global, MatchedTotals: matchedTotals, PageTotals: pageTotals,
		PricingVersions: summary.versions, PricingSource: summary.source, Currency: summary.currency,
	}
	if hasMore && len(matched) > 0 {
		page.NextCursor = lightProjectCursor(matched[len(matched)-1], filter.SortField)
	}
	return page, true, nil
}

func (repository *Repository) lightProjectAnalytics(
	database *gorm.DB,
	filter ProjectAnalyticsDetailFilter,
) (ProjectAnalyticsSnapshot, bool, error) {
	available, err := hasLightAnalyticsSnapshot(database)
	if err != nil {
		return ProjectAnalyticsSnapshot{}, false, err
	}
	if !available {
		return ProjectAnalyticsSnapshot{}, false, nil
	}
	cursorGeneration, err := lightProjectCursorGeneration(database)
	if err != nil {
		return ProjectAnalyticsSnapshot{}, true, err
	}
	if (filter.SessionCursor != nil && filter.SessionCursor.GenerationID != cursorGeneration) ||
		(filter.ModelCursor != nil && filter.ModelCursor.GenerationID != cursorGeneration) {
		return ProjectAnalyticsSnapshot{}, true, invalidRecord("light project cursor generation is stale")
	}
	summary, err := repository.loadLightProjectSummary(database, filter.Range, filter.DimensionKey)
	if err != nil {
		return ProjectAnalyticsSnapshot{}, true, err
	}
	targetRecord := summary.target.record
	items := make([]ProjectSessionAnalyticsRecord, 0, len(summary.sessions))
	for sessionID, session := range summary.sessions {
		title := attribution.NormalizeSessionTitle(sessionID)
		if session.name != nil && *session.name != "" {
			title.DisplayTitle = *session.name
			title.Source = attribution.SourceAppServerName
			title.Reason = attribution.ReasonObserved
		}
		items = append(items, ProjectSessionAnalyticsRecord{
			SessionID: sessionID, DisplayTitle: title.DisplayTitle,
			TitleConfidence: title.Confidence, TitleSource: title.Source, TitleReason: title.Reason,
			Model: ModelAttribution{
				Confidence: attribution.ConfidenceUnknown, Source: attribution.SourceMissing, Reason: attribution.ReasonMissing,
			},
			Activity: SessionActivityIdle, LastActivityAtMS: session.totals.LastActivityAtMS, Totals: session.totals,
		})
	}
	sort.Slice(items, func(left, right int) bool {
		if items[left].LastActivityAtMS == items[right].LastActivityAtMS {
			return items[left].SessionID > items[right].SessionID
		}
		return items[left].LastActivityAtMS > items[right].LastActivityAtMS
	})
	if filter.SessionCursor != nil {
		filtered := items[:0]
		for _, item := range items {
			if item.LastActivityAtMS < filter.SessionCursor.LastActivityAtMS ||
				(item.LastActivityAtMS == filter.SessionCursor.LastActivityAtMS && item.SessionID < filter.SessionCursor.SessionID) {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	hasMore := len(items) > filter.SessionLimit
	if hasMore {
		items = items[:filter.SessionLimit]
	}
	models := make([]ProjectModelAnalyticsRecord, 0, len(summary.models))
	for dimensionKey, totals := range summary.models {
		dimension := summary.dimensions[dimensionKey]
		models = append(models, ProjectModelAnalyticsRecord{
			DimensionKey: dimensionKey,
			Model: ModelAttribution{
				ModelKey: clonePtr(dimension.identity), DisplayName: clonePtr(dimension.display),
				Confidence: attribution.Confidence(dimension.confidence),
				Source:     attribution.Source(dimension.source), Reason: attribution.Reason(dimension.reason),
			},
			Totals: totals.totals(),
		})
	}
	sort.Slice(models, func(left, right int) bool {
		leftTokens, rightTokens := models[left].Totals.TotalTokens, models[right].Totals.TotalTokens
		if leftTokens == nil || rightTokens == nil {
			if leftTokens == nil && rightTokens == nil {
				return models[left].DimensionKey > models[right].DimensionKey
			}
			return rightTokens == nil
		}
		if *leftTokens == *rightTokens {
			return models[left].DimensionKey > models[right].DimensionKey
		}
		return *leftTokens > *rightTokens
	})
	if filter.ModelCursor != nil {
		filtered := models[:0]
		for _, model := range models {
			if lightProjectModelAfterCursor(model, filter.ModelCursor) {
				filtered = append(filtered, model)
			}
		}
		models = filtered
	}
	modelsHaveMore := len(models) > filter.ModelLimit
	if modelsHaveMore {
		models = models[:filter.ModelLimit]
	}
	result := ProjectAnalyticsSnapshot{
		Mode: AnalyticsReadLightIndex, PricingSource: summary.source, Currency: summary.currency,
		Record: targetRecord,
		Daily:  append([]ProjectUsageDaily(nil), targetRecord.Trend...), Sessions: items,
		Models: models, GlobalTotals: summary.global,
		PricingVersions: summary.versions,
	}
	if hasMore && len(items) > 0 {
		last := items[len(items)-1]
		result.NextSessionCursor = &ProjectSessionAnalyticsCursor{
			GenerationID: cursorGeneration, DimensionKey: filter.DimensionKey,
			SessionID: last.SessionID, LastActivityAtMS: last.LastActivityAtMS,
		}
	}
	if modelsHaveMore && len(models) > 0 {
		last := models[len(models)-1]
		result.NextModelCursor = &ProjectModelAnalyticsCursor{
			GenerationID: cursorGeneration, DimensionKey: filter.DimensionKey,
			ModelDimensionKey: last.DimensionKey, Null: last.Totals.TotalTokens == nil,
			TotalTokens: clonePtr(last.Totals.TotalTokens),
		}
	}
	return result, true, nil
}

func lightProjectCursorGeneration(database *gorm.DB) (string, error) {
	var state lightIndexStateQueryRow
	if err := database.Table("light_index_state").Where("state_id = 1").Take(&state).Error; err != nil {
		return "", err
	}
	if state.MetadataGeneration <= 0 || state.TokenScanGeneration < 0 {
		return "", invalidRecord("light project cursor generation is invalid")
	}
	return fmt.Sprintf("light:%d:%d", state.MetadataGeneration, state.TokenScanGeneration), nil
}

func addLightProjectDelta(total *RollupTotals, row lightTimedModelAggregateProjection) error {
	values := []struct {
		target **int64
		value  int64
	}{
		{&total.InputTokens, row.InputTokens}, {&total.CachedInputTokens, row.CachedInputTokens},
		{&total.OutputTokens, row.OutputTokens}, {&total.ReasoningTokens, row.ReasoningTokens},
	}
	for _, value := range values {
		current := int64(0)
		if *value.target != nil {
			current = **value.target
		}
		next, err := checkedAdd(current, value.value)
		if err != nil {
			return err
		}
		*value.target = &next
	}
	totalValue, err := checkedAdd(*total.InputTokens, *total.OutputTokens)
	if err == nil {
		totalValue, err = checkedAdd(totalValue, *total.ReasoningTokens)
	}
	if err != nil {
		return err
	}
	total.TotalTokens = &totalValue
	if total.FirstActivityAtMS == 0 || row.FirstObservedAtMS < total.FirstActivityAtMS {
		total.FirstActivityAtMS = row.FirstObservedAtMS
	}
	if row.LastObservedAtMS > total.LastActivityAtMS {
		total.LastActivityAtMS = row.LastObservedAtMS
	}
	total.UpdatedAtMS = total.LastActivityAtMS
	return nil
}

func addLightProjectEstimatedCost(total *RollupTotals, estimated *int64) error {
	if total == nil || estimated == nil {
		return nil
	}
	current := int64(0)
	if total.EstimatedUSDMicros != nil {
		current = *total.EstimatedUSDMicros
	}
	next, err := checkedAdd(current, *estimated)
	if err != nil {
		return err
	}
	total.EstimatedUSDMicros = &next
	return nil
}

func lightProjectDaily(record ProjectAnalyticsRecord, bucket int64, totals RollupTotals, timezone string) ProjectUsageDaily {
	return ProjectUsageDaily{
		BucketStartMS: bucket, ReportingTimezone: timezone, DimensionKey: record.DimensionKey,
		ProjectID: clonePtr(record.ProjectID), ProjectDisplayName: clonePtr(record.ProjectDisplayName),
		AttributionConfidence: record.AttributionConfidence, AttributionSource: record.AttributionSource,
		AttributionReason: record.AttributionReason, RollupTotals: totals,
	}
}

func lightProjectRecordMatches(record ProjectAnalyticsRecord, filter ProjectAnalyticsFilter) bool {
	if len(filter.DimensionKeys) > 0 &&
		!lightProjectDimensionIncluded(record.DimensionKey, filter.DimensionKeys) {
		return false
	}
	if len(filter.ProjectIDs) > 0 && !lightProjectIDIncluded(record.ProjectID, filter.ProjectIDs) {
		return false
	}
	if len(filter.Confidences) > 0 {
		for _, value := range filter.Confidences {
			if record.AttributionConfidence == value {
				return true
			}
		}
		return false
	}
	return true
}

func lightProjectDimensionIncluded(dimensionKey string, allowed []string) bool {
	for _, value := range allowed {
		if value == dimensionKey {
			return true
		}
	}
	return false
}

func sumLightProjectRecords(
	records []ProjectAnalyticsRecord,
	incompleteProjects map[string]bool,
) (RollupTotals, error) {
	zero := int64(0)
	result := RollupTotals{
		InputTokens: &zero, CachedInputTokens: clonePtr(&zero), OutputTokens: clonePtr(&zero),
		ReasoningTokens: clonePtr(&zero), TotalTokens: clonePtr(&zero),
	}
	costIncomplete := false
	for _, record := range records {
		costIncomplete = costIncomplete || incompleteProjects[record.DimensionKey]
		for _, pair := range []struct{ target, value *int64 }{
			{result.InputTokens, record.Totals.InputTokens}, {result.CachedInputTokens, record.Totals.CachedInputTokens},
			{result.OutputTokens, record.Totals.OutputTokens}, {result.ReasoningTokens, record.Totals.ReasoningTokens},
			{result.TotalTokens, record.Totals.TotalTokens},
		} {
			if pair.value == nil {
				continue
			}
			next, err := checkedAdd(*pair.target, *pair.value)
			if err != nil {
				return RollupTotals{}, err
			}
			*pair.target = next
		}
		if record.Totals.EstimatedUSDMicros != nil {
			if result.EstimatedUSDMicros == nil {
				result.EstimatedUSDMicros = new(int64)
			}
			next, err := checkedAdd(*result.EstimatedUSDMicros, *record.Totals.EstimatedUSDMicros)
			if err != nil {
				return RollupTotals{}, err
			}
			*result.EstimatedUSDMicros = next
		}
		if result.FirstActivityAtMS == 0 || record.Totals.FirstActivityAtMS < result.FirstActivityAtMS {
			result.FirstActivityAtMS = record.Totals.FirstActivityAtMS
		}
		if record.Totals.LastActivityAtMS > result.LastActivityAtMS {
			result.LastActivityAtMS = record.Totals.LastActivityAtMS
		}
	}
	if costIncomplete {
		result.EstimatedUSDMicros = nil
	}
	result.UpdatedAtMS = result.LastActivityAtMS
	return result, nil
}

func sortLightProjectRecords(records []ProjectAnalyticsRecord, filter ProjectAnalyticsFilter) {
	sort.SliceStable(records, func(left, right int) bool {
		comparison := lightProjectCompare(records[left], records[right], filter.SortField)
		if comparison == 0 {
			return records[left].DimensionKey > records[right].DimensionKey
		}
		if filter.SortDirection == AnalyticsSortAscending {
			return comparison < 0
		}
		return comparison > 0
	})
}

func lightProjectCompare(left, right ProjectAnalyticsRecord, field ProjectAnalyticsSortField) int {
	if field == ProjectAnalyticsSortDisplayName {
		leftName, rightName := "", ""
		if left.ProjectDisplayName != nil {
			leftName = *left.ProjectDisplayName
		}
		if right.ProjectDisplayName != nil {
			rightName = *right.ProjectDisplayName
		}
		if leftName < rightName {
			return -1
		}
		if leftName > rightName {
			return 1
		}
		return 0
	}
	leftValue, rightValue := lightProjectSortNumeric(left, field), lightProjectSortNumeric(right, field)
	if leftValue == nil || rightValue == nil {
		if leftValue == nil && rightValue == nil {
			return 0
		}
		if leftValue == nil {
			return -1
		}
		return 1
	}
	if *leftValue < *rightValue {
		return -1
	}
	if *leftValue > *rightValue {
		return 1
	}
	return 0
}

func lightProjectSortNumeric(record ProjectAnalyticsRecord, field ProjectAnalyticsSortField) *int64 {
	switch field {
	case ProjectAnalyticsSortTotalTokens:
		return record.Totals.TotalTokens
	case ProjectAnalyticsSortEstimatedCost:
		return record.Totals.EstimatedUSDMicros
	default:
		return &record.Totals.LastActivityAtMS
	}
}

func lightProjectModelAfterCursor(
	record ProjectModelAnalyticsRecord,
	cursor *ProjectModelAnalyticsCursor,
) bool {
	if cursor == nil {
		return true
	}
	value := record.Totals.TotalTokens
	if cursor.Null {
		return value == nil && record.DimensionKey < cursor.ModelDimensionKey
	}
	if value == nil {
		return true
	}
	if *value == *cursor.TotalTokens {
		return record.DimensionKey < cursor.ModelDimensionKey
	}
	return *value < *cursor.TotalTokens
}

func lightProjectCursor(record ProjectAnalyticsRecord, field ProjectAnalyticsSortField) *ProjectAnalyticsCursor {
	cursor := &ProjectAnalyticsCursor{DimensionKey: record.DimensionKey}
	if field == ProjectAnalyticsSortDisplayName {
		cursor.TextValue = clonePtr(record.ProjectDisplayName)
	} else {
		cursor.NumericValue = clonePtr(lightProjectSortNumeric(record, field))
	}
	cursor.Null = cursor.NumericValue == nil && cursor.TextValue == nil
	return cursor
}

func lightProjectAfterCursor(record ProjectAnalyticsRecord, filter ProjectAnalyticsFilter) bool {
	if filter.Cursor == nil {
		return true
	}
	current := lightProjectCursor(record, filter.SortField)
	comparison := 0
	if filter.SortField == ProjectAnalyticsSortDisplayName {
		left, right := "", ""
		if current.TextValue != nil {
			left = *current.TextValue
		}
		if filter.Cursor.TextValue != nil {
			right = *filter.Cursor.TextValue
		}
		if left < right {
			comparison = -1
		} else if left > right {
			comparison = 1
		}
	} else if current.NumericValue == nil || filter.Cursor.NumericValue == nil {
		if current.NumericValue == nil && filter.Cursor.NumericValue != nil {
			comparison = -1
		}
		if current.NumericValue != nil && filter.Cursor.NumericValue == nil {
			comparison = 1
		}
	} else if *current.NumericValue < *filter.Cursor.NumericValue {
		comparison = -1
	} else if *current.NumericValue > *filter.Cursor.NumericValue {
		comparison = 1
	}
	if comparison == 0 {
		return record.DimensionKey < filter.Cursor.DimensionKey
	}
	if filter.SortDirection == AnalyticsSortAscending {
		return comparison > 0
	}
	return comparison < 0
}
