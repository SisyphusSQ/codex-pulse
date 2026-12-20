package store

import (
	"gorm.io/gorm"

	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
	"github.com/SisyphusSQ/codex-pulse/internal/throughput"
)

type throughputSource struct {
	SpawnedAtMS   int64
	SessionID     string  `gorm:"column:session_id"`
	ParserVersion *string `gorm:"column:parser_version"`
	Complete      bool    `gorm:"column:complete"`
	ScanState     string  `gorm:"column:scan_state"`
}

// loadLightThroughput reads only the returned page's active-generation safe facts.
// Rows are streamed rather than materializing every usage event in memory.
func loadLightThroughput(db *gorm.DB, ids []string) (map[string]throughput.Stats, map[string][]throughput.Turn, error) {
	stats := make(map[string]throughput.Stats, len(ids))
	turns := make(map[string][]throughput.Turn, len(ids))
	if len(ids) == 0 {
		return stats, turns, nil
	}
	var sources []throughputSource
	if err := db.Table("light_sessions AS session").
		Joins("LEFT JOIN light_token_scans AS scan ON scan.session_id = session.session_id AND scan.generation = session.active_token_generation").
		Where("session.session_id IN ?", ids).
		Select("session.session_id, session.scan_state, scan.parser_version, scan.complete, CASE WHEN session.parent_session_id IS NULL THEN 0 ELSE session.created_at_ms END AS spawned_at_ms").Find(&sources).Error; err != nil {
		return nil, nil, err
	}
	accumulators := make(map[string]*throughput.Accumulator, len(ids))
	var indexed []string
	for _, source := range sources {
		stats[source.SessionID] = throughput.Stats{Status: "unavailable", Reason: "index_pending"}
		if source.ScanState == "deferred" || source.ScanState == "failed" {
			stats[source.SessionID] = throughput.Stats{Status: "unavailable", Reason: "missing_facts"}
		}
		if source.ParserVersion != nil && *source.ParserVersion == throughput.ScanVersion(source.SpawnedAtMS) {
			indexed = append(indexed, source.SessionID)
			accumulators[source.SessionID] = throughput.NewAccumulator()
		}
	}
	rows, err := db.Table("light_turn_events AS event").
		Joins("JOIN light_sessions AS session ON session.session_id = event.session_id AND session.active_token_generation = event.generation").
		Where("event.session_id IN ?", indexed).
		Select(`event.session_id,event.source_offset,event.kind,event.turn_id,event.at_ms,
   event.time_source,event.started_at_ms,event.duration_ms,event.output_delta,event.output_observed`).Order("event.session_id, event.source_offset").Rows()
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var model storelight.TurnEventModel
		if err := rows.Scan(&model.SessionID, &model.SourceOffset, &model.Kind, &model.TurnID, &model.AtMS,
			&model.TimeSource, &model.StartedAtMS, &model.DurationMS, &model.OutputDelta, &model.OutputObserved); err != nil {
			return nil, nil, err
		}
		if a := accumulators[model.SessionID]; a != nil {
			a.Add(model.Event())
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, source := range sources {
		if a := accumulators[source.SessionID]; a != nil {
			s, items := a.Result()
			if s.AverageMilliTPS != nil && (!source.Complete || source.ScanState != "complete") {
				s.Status, s.Reason = "partial", "index_incomplete"
			}
			stats[source.SessionID], turns[source.SessionID] = s, items
		}
	}
	return stats, turns, nil
}

func attachLightThroughput(db *gorm.DB, records []SessionAnalyticsRecord) (map[string][]throughput.Turn, error) {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, record.SessionID)
	}
	stats, turns, err := loadLightThroughput(db, ids)
	if err != nil {
		return nil, err
	}
	for index := range records {
		if value, ok := stats[records[index].SessionID]; ok {
			records[index].Throughput = &value
		}
	}
	return turns, nil
}

// A list needs only lifetime statistics, not the detailed turns. Retain one
// page, reusing unchanged sessions across sorts and range changes. The heads
// include the transaction's revision for changes to turn events and scans.
type throughputPageCache map[string]struct {
	head  lightSessionPriceHead
	stats throughput.Stats
}

func (r *Repository) attachPageThroughput(db *gorm.DB, records []SessionAnalyticsRecord, heads map[string]lightSessionPriceHead) error {
	if len(records) == 0 {
		return nil
	}
	old := r.throughputPage.Load()
	next := make(throughputPageCache, len(records))
	var missing []string
	for _, record := range records {
		id := record.SessionID
		if old != nil {
			if entry, ok := (*old)[id]; ok && entry.head == heads[id] {
				next[id] = entry
				continue
			}
		}
		missing = append(missing, id)
	}
	stats, _, err := loadLightThroughput(db, missing)
	if err != nil {
		return err
	}
	for id, s := range stats {
		entry := next[id]
		entry.head, entry.stats = heads[id], s
		next[id] = entry
	}
	for i := range records {
		if entry, ok := next[records[i].SessionID]; ok {
			s := entry.stats
			s.AverageMilliTPS = clonePtr(s.AverageMilliTPS)
			s.OutputTokens = clonePtr(s.OutputTokens)
			s.ActiveMS = clonePtr(s.ActiveMS)
			records[i].Throughput = &s
		}
	}
	r.throughputPage.Store(&next)
	return nil
}
