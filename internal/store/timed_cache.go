package store

import (
	"database/sql"
	"sort"
	"sync"

	"gorm.io/gorm"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

// Only populated inside read snapshots. The head and the facts must come from
// the same transaction. Even corrections that leave totals unchanged advance
// the session revision. Readers never modify a published slice or its models.
const (
	timedSessionBudget = 4096
	timedRowBudget     = 600000
)

type timedCache struct {
	mu       sync.Mutex
	entries  map[string]timedEntry
	loading  map[timedKey]chan struct{}
	retained int
}

type timedKey struct {
	id                   string
	generation, revision int64
}

type timedEntry struct {
	timedKey
	count int
	facts []timedFact
}

type timedSession struct {
	SessionID            string
	Generation, Revision int64
	CWD                  string `gorm:"column:cwd"`
	ThreadName           *string
}

type timedModel struct {
	key    sql.NullString
	source string
}

func (m timedModel) modelKey() *string {
	if !m.key.Valid {
		return nil
	}
	return &m.key.String
}

type timedFact struct {
	ObservedAtMS, InputTokens, CachedInputTokens, OutputTokens, ReasoningTokens int64
	model                                                                       *timedModel
	PriorUsage                                                                  *string
	InclusiveReasoning                                                          bool
}

// Bound retained rows independently of Home size. An oversized session is
// signalled by MaxSnapshotFacts+1, never consumed as a truncated projection.
func (c *timedCache) load(db *gorm.DB, id string, generation, revision int64) ([]timedFact, error) {
	key := timedKey{id, generation, revision}
	for {
		c.mu.Lock()
		old, ok := c.entries[id]
		if ok && old.timedKey == key && old.facts != nil {
			c.mu.Unlock()
			return old.facts, nil
		}
		if ready := c.loading[key]; ready != nil {
			c.mu.Unlock()
			select {
			case <-ready:
				continue
			case <-db.Statement.Context.Done():
				return nil, db.Statement.Context.Err()
			}
		}
		ready := make(chan struct{})
		if c.loading == nil {
			c.loading = make(map[timedKey]chan struct{})
		}
		c.loading[key] = ready
		c.mu.Unlock()

		facts, err := readTimedFacts(db, key, len(old.facts))
		c.mu.Lock()
		if err == nil {
			c.publish(key, facts)
		}
		delete(c.loading, key)
		close(ready)
		c.mu.Unlock()
		return facts, err
	}
}

func readTimedFacts(db *gorm.DB, key timedKey, expected int) ([]timedFact, error) {
	rows, err := db.Raw(`SELECT observed_at_ms,model_key,model_source,input_tokens,cached_input_tokens,
 output_tokens,reasoning_tokens,inclusive_reasoning,prior_usage FROM light_token_timed
 WHERE session_id=? AND generation=? ORDER BY source_offset LIMIT ?`, key.id, key.generation, reportingv1.MaxSnapshotFacts+1).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := make(map[timedModel]*timedModel)
	facts := make([]timedFact, 0, expected)
	var f timedFact
	var model timedModel
	for rows.Next() {
		if err := rows.Scan(&f.ObservedAtMS, &model.key, &model.source, &f.InputTokens, &f.CachedInputTokens, &f.OutputTokens, &f.ReasoningTokens, &f.InclusiveReasoning, &f.PriorUsage); err != nil {
			return nil, err
		}
		f.model = models[model]
		if f.model == nil {
			f.model = new(model)
			models[model] = f.model
		}
		facts = append(facts, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if cap(facts) > len(facts) {
		compact := make([]timedFact, len(facts))
		copy(compact, facts)
		facts = compact
	}
	return facts, nil
}

// Called with mu held. Preserve a newer read even if an older query finishes
// last. Remember just the size when a session cannot fit, so other sessions
// stay hot and the next analytics request can fall back before scanning.
func (c *timedCache) publish(key timedKey, facts []timedFact) {
	old, found := c.entries[key.id]
	if old.revision > key.revision || (!found && len(c.entries) >= timedSessionBudget) {
		return
	}
	if c.entries == nil {
		c.entries = make(map[string]timedEntry)
	}
	c.retained -= len(old.facts)
	entry := timedEntry{timedKey: key, count: len(facts)}
	if c.retained+len(facts) <= timedRowBudget && len(facts) <= reportingv1.MaxSnapshotFacts {
		entry.facts = facts
		c.retained += len(facts)
	}
	c.entries[key.id] = entry
}

// Reconsider admission against the current set on every snapshot. A Home
// switch, deletion or smaller replacement can bring the set back in budget.
func (c *timedCache) ready(sessions []timedSession, subset map[string]lightSessionPriceHead, narrow bool, watermark int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	live := make(map[string]bool, len(sessions))
	total := 0
	ok := true
	for _, s := range sessions {
		live[s.SessionID] = true
		e, found := c.entries[s.SessionID]
		if found && e.revision < s.Revision {
			c.retained -= len(e.facts)
			delete(c.entries, s.SessionID)
		}
		if subset != nil {
			if _, wanted := subset[s.SessionID]; !wanted {
				continue
			}
		}
		if narrow && (!found || e.facts == nil) {
			ok = false
		}
		if found && e.revision == s.Revision && e.generation == s.Generation {
			if e.count > reportingv1.MaxSnapshotFacts {
				ok = false
			}
			total += e.count
		}
	}
	for id, e := range c.entries {
		if !live[id] && e.revision <= watermark {
			c.retained -= len(e.facts)
			delete(c.entries, id)
		}
	}
	return ok && total <= timedRowBudget
}

// A single pass also supplies the activity slots when requested. Use the
// indexed SQL path for Homes beyond the cache budget instead of thrashing.
func (r *Repository) timedAggregates(db *gorm.DB, filter AnalyticsRange, segments []lightPricedUsageSegment, bySession bool, subset map[string]lightSessionPriceHead) ([]lightTimedModelAggregateProjection, []usageActivityFact, bool, error) {
	var sessions []timedSession
	if err := db.Raw(`SELECT s.session_id,s.active_token_generation AS generation,coalesce(c.revision,0) AS revision,s.cwd,s.thread_name
 FROM light_sessions s LEFT JOIN codex_export_changes c USING(session_id)
 WHERE s.active_token_generation>0 ORDER BY s.session_id LIMIT ?`, timedSessionBudget+1).Scan(&sessions).Error; err != nil {
		return nil, nil, false, err
	}
	var watermark int64
	if err := db.Raw("SELECT COALESCE((SELECT seq FROM sqlite_sequence WHERE name='codex_export_changes'),0)").Row().Scan(&watermark); err != nil {
		return nil, nil, false, err
	}
	if len(sessions) > timedSessionBudget || !r.timed.ready(sessions, subset, filter.EndAtMS-filter.StartAtMS <= 7*86400000, watermark) {
		return nil, nil, false, nil
	}
	type group struct {
		segment int
		model   timedModel
		session string
	}
	var result []lightTimedModelAggregateProjection
	var activity []usageActivityFact
	groups := make(map[group]int)
	segment, loaded := 0, 0
	const slot = int64(15 * 60 * 1000)
	for _, s := range sessions {
		if subset != nil {
			if _, ok := subset[s.SessionID]; !ok {
				continue
			}
		}
		if err := db.Statement.Context.Err(); err != nil {
			return nil, nil, false, err
		}
		rows, err := r.timed.load(db, s.SessionID, s.Generation, s.Revision)
		if err != nil {
			return nil, nil, false, err
		}
		loaded += len(rows)
		if len(rows) > reportingv1.MaxSnapshotFacts || loaded > timedRowBudget {

			return nil, nil, false, nil
		}
		slots := map[int64]int{}
		var previous group
		index := -1
		for _, f := range rows {
			at := f.ObservedAtMS
			if at < filter.StartAtMS || at >= filter.EndAtMS {
				continue
			}
			// Source offsets are ordered, observation times need not be.
			if at < segments[segment].startAtMS || at >= segments[segment].endAtMS {
				segment = sort.Search(len(segments), func(i int) bool { return segments[i].endAtMS > at })
			}
			key := group{segment: segment}
			if bySession || !filter.LightTokenTotalsOnly {
				key.model = *f.model
			}
			if bySession {
				key.session = s.SessionID
			}
			if index < 0 || previous != key {
				previous = key
				i, ok := groups[key]
				if !ok {
					i = len(result)
					groups[key] = i
					seg := segments[segment]
					result = append(result, lightTimedModelAggregateProjection{BucketStartMS: seg.bucketStartMS, PricingVersion: seg.pricingVersion, ModelKey: key.model.modelKey(), ModelSource: key.model.source, SessionID: key.session, CWD: s.CWD, ThreadName: s.ThreadName, FirstObservedAtMS: at, LastObservedAtMS: at})
				}
				index = i
			}
			g := &result[index]
			g.FirstObservedAtMS = min(g.FirstObservedAtMS, at)
			g.LastObservedAtMS = max(g.LastObservedAtMS, at)
			if g.InputTokens, err = checkedAdd(g.InputTokens, f.InputTokens); err != nil {
				return nil, nil, false, err
			}
			if g.CachedInputTokens, err = checkedAdd(g.CachedInputTokens, f.CachedInputTokens); err != nil {
				return nil, nil, false, err
			}
			if g.OutputTokens, err = checkedAdd(g.OutputTokens, f.OutputTokens); err != nil {
				return nil, nil, false, err
			}
			if g.ReasoningTokens, err = checkedAdd(g.ReasoningTokens, f.ReasoningTokens); err != nil {
				return nil, nil, false, err
			}
			if filter.IncludeActivityDistribution && !bySession {
				if filter.StartAtMS%slot == 0 {
					at = at / slot * slot
				}
				n, found := slots[at]
				if !found {
					n = len(activity)
					slots[at] = n
					activity = append(activity, usageActivityFact{sessionID: s.SessionID, observedAtMS: at, totalTokens: new(int64)})
				}
				total := activity[n].totalTokens
				for _, v := range [...]int64{f.InputTokens, f.OutputTokens, f.ReasoningTokens} {
					if *total, err = addCostInteger(*total, v); err != nil {
						return nil, nil, false, err
					}
				}
			}
		}
	}

	return result, activity, true, nil
}
