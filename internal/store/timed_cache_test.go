package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestTimedCacheMatchesSQLAfterCorrection(t *testing.T) {
	ctx := t.Context()
	fixture := pricedSessionFixture(t, 2, 4)
	r := fixture.coreTestRepository.Repository
	oracle := NewRepository(r.database)

	at := time.Date(2026, 7, 19, 1, 0, 0, 0, time.UTC).UnixMilli()
	filter := AnalyticsRange{ReportingTimezone: "Asia/Shanghai", Exact: true, StartAtMS: at - 2*86400000, EndAtMS: at + 4, IncludeActivityDistribution: true}
	home := lightRolloutFixture().Home
	source := ReportingSource{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode}
	page := func() int64 {
		t.Helper()
		p, err := r.ReportingPage(ctx, "codex", source, "")
		if err != nil || len(p.Sessions) != 2 || len(p.Sessions[0].Contributions) != 4 {
			t.Fatalf("page data missing: %v", err)
		}
		return *p.Sessions[0].Contributions[1].ObservedAtMS
	}
	check := func(f AnalyticsRange) UsageCostRangeSnapshot {
		t.Helper()
		got, err := r.UsageCostRange(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		// The cold repository takes the indexed SQL path for narrow queries.
		want, err := oracle.UsageCostRange(ctx, f)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("usage diverged from SQL: %v", err)
		}
		return got
	}
	if page() != at+1 {
		t.Fatal("unexpected first page")
	}
	before := check(filter)
	// Same counters, generation and scan offset, timestamp now out of order.
	if err := r.database.Write(ctx, func(_ context.Context, db *gorm.DB) error {
		return db.Exec("UPDATE light_token_timed SET observed_at_ms=? WHERE session_id='session-000' AND source_offset=2", at-86400000).Error
	}); err != nil {
		t.Fatal(err)
	}
	if page() != at-86400000 || reflect.DeepEqual(before, check(filter)) {
		t.Fatal("stale corrected fact")
	}
	filter.StartAtMS = at + 1
	check(filter)
	filter.IncludeActivityDistribution = false
	filter.LightTokenTotalsOnly = true
	check(filter)
}

func TestTimedCacheSnapshotAndConcurrentRefresh(t *testing.T) {
	ctx := t.Context()
	r := pricedSessionFixture(t, 1, 2).coreTestRepository.Repository
	home := lightRolloutFixture().Home
	source := ReportingSource{Path: home.Path, DeviceID: home.DeviceID, Inode: home.Inode}
	read := func() (int64, error) {
		p, err := r.ReportingPage(ctx, "codex", source, "")
		if err != nil {
			return 0, err
		}
		return *p.Sessions[0].Contributions[0].ObservedAtMS, nil
	}
	old, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if !r.timed.ready([]timedSession{{SessionID: "session-000", Generation: 1}}, nil, true, 0) {
		t.Fatal("export did not warm narrow query")
	}
	err = r.database.ViewSnapshot(ctx, func(_ context.Context, db *gorm.DB) error {
		var rev int64
		if err := db.Raw("SELECT revision FROM codex_export_changes WHERE session_id='session-000'").Row().Scan(&rev); err != nil {
			return err
		}
		if err := r.database.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
			return tx.Exec("UPDATE light_token_timed SET observed_at_ms=observed_at_ms+1").Error
		}); err != nil {
			return err
		}
		type result struct {
			at  int64
			err error
		}
		results := make(chan result, 4)
		for range cap(results) {
			go func() { at, err := read(); results <- result{at, err} }()
		}
		for range cap(results) {
			got := <-results
			if got.err != nil || got.at != old+1 {
				t.Errorf("new read=%d err=%v", got.at, got.err)
			}
		}
		facts, err := r.timed.load(db, "session-000", 1, rev)
		if err != nil {
			return err
		}
		if facts[0].ObservedAtMS != old || r.timed.entries["session-000"].revision <= rev {
			t.Error("late reader replaced current facts")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTimedCacheReconsidersBudgetOnReplacementAndRemoval(t *testing.T) {
	c := timedCache{entries: map[string]timedEntry{}}
	sessions := []timedSession{}
	for i, id := range []string{"a", "b", "c", "d"} {
		k := timedKey{id, 1, int64(i + 1)}
		c.entries[id] = timedEntry{timedKey: k, count: 150001}
		sessions = append(sessions, timedSession{SessionID: id, Generation: 1, Revision: k.revision})
	}
	if c.ready(sessions, nil, false, 4) {
		t.Fatal("oversized set admitted")
	}
	sessions[3].Revision = 5
	if !c.ready(sessions, nil, false, 5) {
		t.Fatal("replacement not reconsidered")
	}
	c.publish(timedKey{"d", 1, 5}, make([]timedFact, 1))
	c.ready(nil, nil, false, 4)
	if c.retained != 1 {
		t.Fatal("old snapshot removed newer entry")
	}
	c.ready(nil, nil, false, 5)
	if c.retained != 0 || len(c.entries) != 0 {
		t.Fatal("stale sessions retained")
	}
}
