package store

import (
	"context"
	"reflect"
	"slices"
	"strings"

	"gorm.io/gorm"
)

// 仅缓存一次已提交的账号投影。每个窗口独立判断是否能追加，未返回的
// 窗口也必须按本次时钟和来源状态刷新。缓存失效时恢复原来的完整仲裁。
type quotaAppendTail struct {
	version, previousVersion int64
	windows                  map[quotaProjectionKey]quotaWindowTail
	sources                  map[QuotaSource]SourceState
}
type quotaWindowTail struct {
	anchor, evaluated int64
	selected          QuotaObservation
	delta             *quotaAppendDelta
	retired           *QuotaCurrent
}

type quotaAppendDelta struct {
	raw        QuotaObservation
	projection quotaWindowProjection
}

// Only advance a verified read snapshot across one fully incremental write.
// Observations retain the raw reset, evidence retains observation-ID order.
// Copy both slices because a previous reader may still be evaluating them.
func (t *quotaAppendTail) advanceHistory(cache *quotaHistoryCache, s *QuotaCurrentSnapshot) bool {
	if t == nil || t.version+1 != s.HistoryVersion || cache.scope != s.AccountScope || cache.generation != s.BindingGeneration ||
		t.previousVersion == 0 || cache.version != t.previousVersion+1 {
		return false
	}
	active := 0
	for key := range t.windows {
		if !retiredCodexQuotaLimit(key.limitID) {
			active++
		}
	}
	// One observation, two decisions and one current row per active
	// window. An unchanged retired window updates only its current row.
	if active != len(cache.windows) || t.version-t.previousVersion != int64(3*active+len(t.windows)) {
		return false
	}
	windows := slices.Clone(cache.windows)
	for i := range windows {
		w := &windows[i]
		c := w.Current
		d := t.windows[quotaProjectionKey{c.AccountScope, c.WindowKind, c.LimitID}].delta
		if d == nil || len(d.projection.Evidence) != 2 || c.ObservationID == nil {
			return false
		}
		w.Observations = append(slices.Clip(w.Observations), d.raw)
		evidence := make([]QuotaArbitrationEvidence, len(w.Evidence), len(w.Evidence)+1)
		copy(evidence, w.Evidence)
		for _, v := range d.projection.Evidence {
			j, found := slices.BinarySearchFunc(evidence, v.ObservationID, func(e QuotaArbitrationEvidence, id string) int { return strings.Compare(e.ObservationID, id) })
			switch {
			case found && v.ObservationID == *c.ObservationID:
				evidence[j] = v
			case !found && v.ObservationID == d.raw.ObservationID:
				evidence = slices.Insert(evidence, j, v)
			default:
				return false
			}
		}
		w.Current = d.projection.Current
		w.Evidence = evidence
	}
	cache.windows, cache.version = windows, s.HistoryVersion
	return true
}

func (r *Repository) publishQuotaTail(next *quotaAppendTail) {
	for {
		old := r.quotaTail.Load()
		if old != nil && old.version >= next.version {
			return
		}
		if r.quotaTail.CompareAndSwap(old, next) {
			return
		}
	}
}

func (t *quotaAppendTail) capture(rows []QuotaObservation, p quotaWindowProjection, sources map[QuotaSource]SourceState) {
	c := p.Current
	t.sources = sources
	key := quotaProjectionKey{c.AccountScope, c.WindowKind, c.LimitID}
	t.windows[key] = quotaWindowTail{}
	if c.SelectedSource == nil || !isCodexOnlineQuotaSource(*c.SelectedSource) || c.FreshnessState != QuotaCurrentFresh || p.anchorReset <= 0 {
		return
	}
	var selected QuotaObservation
	for _, o := range rows {
		if o.Source != *c.SelectedSource || o.WindowMinutes != *c.WindowMinutes || o.FirstObservedAtMS != o.LastObservedAtMS || o.LastObservedAtMS > c.EvaluatedAtMS || o.LastObservedAtMS > *c.LastSuccessAtMS {
			return
		}
		if o.ObservationID == *c.ObservationID {
			selected = o
		} else if o.LastObservedAtMS == *c.LastSuccessAtMS {
			return
		}
	}
	// 已选中的是时间线末端，之前的周窗口修正已经有后继样本，不能再被追加改变。
	if selected.ObservationID == "" || !QuotaResetsEquivalentForWindow(selected.Source, selected.WindowMinutes, p.anchorReset, selected.ResetsAtMS) {
		return
	}
	selected.ResetsAtMS = *c.ResetsAtMS
	t.windows[key] = quotaWindowTail{anchor: p.anchorReset, evaluated: c.EvaluatedAtMS, selected: selected}
}

func (t *quotaAppendTail) matchesVersion(db *gorm.DB) bool {
	v, err := quotaRevision(db, "codex", "projection")
	return err == nil && v == t.version
}

func (r *Repository) verifiedQuotaTail(ctx context.Context, db *gorm.DB, key quotaProjectionKey) bool {
	t := r.quotaTail.Load()
	if t == nil {
		return false
	}
	if _, ok := t.windows[key]; !ok || !t.matchesVersion(db) {
		return false
	}
	states, err := quotaProjectionSources(ctx, db, key.accountScope)
	return err == nil && reflect.DeepEqual(states, t.sources)
}

func (r *Repository) projectQuotaFetch(ctx context.Context, db *gorm.DB, record QuotaFetchRecord, now int64, prior, next *quotaAppendTail) error {
	rule := defaultQuotaArbitrationRule()
	next.windows = make(map[quotaProjectionKey]quotaWindowTail)
	full := func() error { return r.rebuildQuotaScope(ctx, db, record.ScopeKey, now, rule, next) }
	if prior == nil || len(record.Observations) == 0 {
		return full()
	}
	samples := make(map[quotaProjectionKey]QuotaObservationSample, len(record.Observations))
	for _, sample := range record.Observations {
		if sample.LimitID == nil || sample.AccountScope != record.ScopeKey {
			return full()
		}
		key := quotaProjectionKey{sample.AccountScope, sample.WindowKind, *sample.LimitID}
		_, known := prior.windows[key]
		if _, dup := samples[key]; !known || dup {
			return full()
		}
		samples[key] = sample
	}
	revision, err := quotaRevision(db, "codex", "projection")
	if err != nil {
		return err
	}
	if revision != prior.version+int64(len(samples)) {
		return full()
	}
	states, err := quotaProjectionSources(ctx, db, record.ScopeKey)
	if err != nil {
		return err
	}
	next.sources = states
	next.previousVersion = prior.version
	for key, old := range prior.windows {
		if _, changed := samples[key]; !changed && old.retired != nil && now >= old.retired.EvaluatedAtMS {
			current := dynamicallyDegradeQuotaCurrent(*old.retired, now)
			applyQuotaSourceStates(&current, states)
			if err := r.writeProjection(ctx, db, key, quotaWindowProjection{Current: current}, true); err != nil {
				return err
			}
			next.windows[key] = old
			continue
		}
		if sample, found := samples[key]; found && old.anchor > 0 {
			ok, err := r.appendQuotaWindow(ctx, db, key, sample, record.Attempt.RequestID, now, old, next)
			if err != nil {
				return err
			}
			if ok {
				continue
			}
		}
		if err := r.rebuildQuotaWindowProjectionInTransaction(ctx, db, key, now, rule, next); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) appendQuotaWindow(ctx context.Context, db *gorm.DB, key quotaProjectionKey, sample QuotaObservationSample, requestID string, now int64, prior quotaWindowTail, next *quotaAppendTail) (bool, error) {
	old := prior.selected
	if now < prior.evaluated || sample.Source != old.Source || sample.WindowMinutes != old.WindowMinutes || sample.Validity != QuotaValidityAccepted ||
		sample.ObservedAtMS <= old.LastObservedAtMS || sample.ObservedAtMS > now || sample.ResetsAtMS <= sample.ObservedAtMS ||
		sample.ResetsAtMS > old.ResetsAtMS || !QuotaResetsEquivalentForWindow(sample.Source, sample.WindowMinutes, prior.anchor, sample.ResetsAtMS) {
		return false, nil
	}
	// 合并到已有段、重放、额外写入和非原子修改均不能走增量分支。
	var row quotaObservationModel
	result := db.Where("observation_id=? AND request_id=? AND sample_count=1", sample.ObservationID, requestID).Limit(1).Find(&row)
	if result.Error != nil || result.RowsAffected != 1 {
		return false, result.Error
	}
	fresh, err := quotaObservationFromModel(row)
	if err != nil {
		return false, err
	}
	// 锚点、规范 reset 及旧代际均不变，仅前后两个选中项可能改变 disposition。
	raw := fresh
	fresh.ResetsAtMS = old.ResetsAtMS
	p, err := arbitrateQuotaWindowWithSourceStates([]QuotaObservation{old, fresh}, now, defaultQuotaArbitrationRule(), next.sources)
	if err != nil {
		return false, err
	}
	if p.Current.FreshnessState != QuotaCurrentFresh || p.Current.ObservationID == nil || *p.Current.ObservationID != fresh.ObservationID {
		return false, nil
	}
	revision, err := quotaRevision(db, "codex", "projection")
	if err != nil {
		return false, err
	}
	if err := r.writeProjection(ctx, db, key, p, true); err != nil {
		return false, err
	}
	after, err := quotaRevision(db, "codex", "projection")
	if err != nil {
		return false, err
	}
	if after != revision+3 {
		return false, invalidRecord("unexpected quota projection changes during append")
	}
	next.windows[key] = quotaWindowTail{anchor: prior.anchor, evaluated: now, selected: fresh, delta: &quotaAppendDelta{raw, p}}
	return true, nil
}
