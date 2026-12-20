package store

import (
	"database/sql"
	"slices"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/quotaevidence"
)

type codexCapacityProjection struct {
	facts    []quotaevidence.Fact
	coverage []quotaevidence.Coverage
	complete bool
}

type codexCapacityIndex struct {
	MetadataReadyAtMS               sql.NullInt64
	MetadataGeneration, UpdatedAtMS int64
	TokenScanGeneration             int64
	TokenScanState                  string
}

type codexCapacityCache struct {
	latest, previous *codexCapacitySnapshot
}

type codexCapacitySnapshot struct {
	index          codexCapacityIndex
	home           string
	generation     uint64
	recentAfter    int64
	firstRetained  sql.NullInt64
	filtersHistory bool
	heads          string
	input          []quotaevidence.Coverage
	projection     codexCapacityProjection
}

func (r *Repository) projectCodexCapacity(db *gorm.DB, source ReportingSource, index codexCapacityIndex, coverage []quotaevidence.Coverage) (codexCapacityProjection, error) {
	// All inputs are read from the same transaction. Published timed rows
	// are immutable: appends advance the durable offset, and replacements
	// change the active generation. A re-created session is fenced by the
	// metadata generation, including re-creation with the same session ID.
	key := codexCapacitySnapshot{
		index: index, home: source.HomeID, generation: source.HomeGeneration,
		recentAfter: source.RecentAfterMS, filtersHistory: source.StartAtMS != 0,
		input: coverage,
	}
	if key.filtersHistory {
		// A moving cutoff changes the filtered facts only when it crosses a
		// timed row. The observed-time index can find that boundary directly.
		if err := db.Raw("SELECT MIN(observed_at_ms) FROM light_token_timed WHERE observed_at_ms >= ?", source.StartAtMS).Row().Scan(&key.firstRetained); err != nil {
			return codexCapacityProjection{}, err
		}
	}
	if err := db.Raw(`SELECT json_group_array(json_array(
		s.session_id, c.revision, s.scan_state, s.created_at_ms, s.active_token_generation,
		t.state, t.durable_offset, t.updated_at_ms, t.input_tokens,
		t.cached_input_tokens, t.output_tokens, t.reasoning_tokens, t.complete) ORDER BY s.session_id)
		FROM light_sessions s LEFT JOIN codex_export_changes c USING(session_id) LEFT JOIN light_token_scans t ON t.session_id=s.session_id
			AND t.generation=s.active_token_generation`).Row().Scan(&key.heads); err != nil {
		return codexCapacityProjection{}, err
	}
	cache := r.codexCapacity.Load()
	if cache != nil {
		for _, cached := range []*codexCapacitySnapshot{cache.latest, cache.previous} {
			if cached != nil && key.index == cached.index && key.home == cached.home && key.generation == cached.generation &&
				key.recentAfter == cached.recentAfter && key.filtersHistory == cached.filtersHistory && key.firstRetained == cached.firstRetained &&
				key.heads == cached.heads && slices.Equal(coverage, cached.input) {
				return cached.projection, nil
			}
		}
	}
	projection, err := r.scanCodexCapacity(db, source, coverage)
	if err != nil {
		return codexCapacityProjection{}, err
	}
	key.projection = projection
	// The window and proof exporters can have different history bounds.
	// Retain both projections for the active Home.
	next := &codexCapacityCache{latest: &key}
	if cache != nil && cache.latest.home == key.home && cache.latest.generation == key.generation {
		next.previous = cache.latest
	}
	r.codexCapacity.Store(next)
	return projection, nil
}
