package store

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/creditbalance"
)

func TestQuotaHistorySingleReadInvalidationAndRollback(t *testing.T) {
	ctx := t.Context()
	repo := openRuntimeRepository(t)
	now := int64(1784300000000)
	repo.quotaNow = func() time.Time { return time.UnixMilli(now) }
	_, scope, generation := confirmSyntheticCodexAccount(t, repo, "acct-test-a", now)
	write := func(id string, used float64) {
		t.Helper()
		if err := repo.RecordQuotaFetch(ctx, appServerQuotaFetchRecordWithUsage(id, scope, generation, now, used, 12)); err != nil {
			t.Fatal(err)
		}
	}
	write("first", 40)
	var reads atomic.Int32
	repo.quotaProjectionReadHook = func(string) error { reads.Add(1); return nil }
	var group sync.WaitGroup
	for i := range 16 {
		group.Go(func() {
			snap, err := repo.QuotaCurrentSnapshot(ctx, QuotaAccountScopeDefault, now+int64(i)*30000)
			if err != nil || len(snap.Windows) != 2 || snap.HistoryVersion == 0 {
				t.Errorf("snapshot windows=%d err=%v", len(snap.Windows), err)
			}
		})
	}
	group.Wait()
	if reads.Load() != 2 {
		t.Fatalf("read %d windows, want 2", reads.Load())
	}
	remove := func(rollback bool) error {
		return repo.database.Write(ctx, func(_ context.Context, db *gorm.DB) error {
			if err := db.Exec("DELETE FROM quota_arbitration_evidence WHERE account_scope=?", scope).Error; err != nil {
				return err
			}
			if rollback {
				return context.Canceled
			}
			return nil
		})
	}
	if err := remove(true); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	before, err := repo.QuotaCurrentSnapshot(ctx, QuotaAccountScopeDefault, now)
	if err != nil || reads.Load() != 2 {
		t.Fatalf("rollback lost history: reads=%d err=%v", reads.Load(), err)
	}
	now += 60000
	write("second", 42)
	after, err := repo.QuotaCurrentSnapshot(ctx, QuotaAccountScopeDefault, now)
	if err != nil || after.HistoryVersion <= before.HistoryVersion || *after.Windows[0].Current.EffectiveUsedPercent != 42 || *before.Windows[0].Current.EffectiveUsedPercent != 40 {
		t.Fatalf("invalid revision transition: %d -> %d, %v", before.HistoryVersion, after.HistoryVersion, err)
	}
	if err := remove(false); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.QuotaCurrentSnapshot(ctx, QuotaAccountScopeDefault, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing evidence served from cache: %v", err)
	}
}

func TestReportingLatestQuotaReuseAndMovingBoundaries(t *testing.T) {
	ctx := t.Context()
	repo := openRuntimeRepository(t)
	const now = int64(1784300000000)
	repo.quotaNow = func() time.Time { return time.UnixMilli(now + 60000) }
	_, scope, generation := confirmSyntheticCodexAccount(t, repo, "acct-test-a", now)
	write := func(id string, at int64, used float64) {
		t.Helper()
		if err := repo.RecordQuotaFetch(ctx, appServerQuotaFetchRecordWithUsage(id, scope, generation, at, used, 12)); err != nil {
			t.Fatal(err)
		}
	}
	write("initial", now, 40)
	var rankings atomic.Int32
	if err := repo.database.View(ctx, func(_ context.Context, db *gorm.DB) error {
		return db.Callback().Query().After("gorm:query").Register("test:count_rankings", func(tx *gorm.DB) {
			if strings.Contains(tx.Statement.SQL.String(), "ROW_NUMBER() OVER (PARTITION BY account_scope, limit_id") {
				rankings.Add(1)
			}
		})
	}); err != nil {
		t.Fatal(err)
	}
	read := func(r *Repository, start int64) ReportingQuotaPage {
		t.Helper()
		page, err := r.ReportingCurrentQuotaPage(ctx, "codex", start)
		if err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := read(repo, 0)
	if len(first.Batch.Quotas) != 2 {
		t.Fatalf("expected two windows, got %d", len(first.Batch.Quotas))
	}
	modified := read(repo, 0)
	*modified.Batch.Quotas[0].UsedPercent = 99
	modified.Batch.Quotas[0].ID = "changed"
	if *first.Batch.Quotas[0].UsedPercent == 99 || first.Batch.Quotas[0].ID == "changed" {
		t.Fatal("latest page leaked writable cache")
	}
	for i := range 100 {
		if _, err := repo.ReportingQuotaPage(ctx, "codex", "", 0); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(first, read(repo, 0)) || !reflect.DeepEqual(first, read(repo, now-100+int64(i))) {
			t.Fatal("current results changed on unchanged page")
		}
	}
	if n := rankings.Load(); n != 1 {
		t.Fatalf("rankings=%d, want one", n)
	}
	write("merge", now+30000, 40)
	write("updated", now+60000, 43)
	for _, start := range []int64{0, now - 1, now, now + 1, now + 30000, now + 30001, now + 60000, now + 60001, now, 0} {
		got := read(repo, start)
		want := read(NewRepository(repo.database), start)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("cached and fresh facts differ at offset %d", start-now)
		}
	}
}

func TestPaidHistoryFollowsFutureSamplesExpiryAndClockRewind(t *testing.T) {
	repo := openRuntimeRepository(t)
	ctx := t.Context()
	const now = int64(1784300000000)
	_, scope, generation := confirmSyntheticCodexAccount(t, repo, "acct-test-a", now)
	write := func(id, balance string, at int64) {
		t.Helper()
		record := appServerQuotaFetchRecord(id, scope, generation, at)
		record.PaidCredits = []creditbalance.Snapshot{{LimitID: "codex", State: "known", Balance: &balance, HasCredits: new(true), Unlimited: new(false), ObservedAtMS: at}}
		if err := repo.RecordQuotaFetch(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	check := func(at int64) {
		t.Helper()
		got, err := repo.QuotaCurrentSnapshot(ctx, scope, at)
		if err != nil {
			t.Fatal(err)
		}
		err = repo.database.ViewSnapshot(ctx, func(ctx context.Context, db *gorm.DB) error {
			want, err := readPaidCredits(ctx, db, scope, at)
			if !reflect.DeepEqual(got.PaidCredits, want) {
				t.Fatalf("credit views differ at %+d", at-now)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.PaidCredits) > 0 {
			*got.PaidCredits[0].Balance = "0"
		}
	}
	write("a", "42", now+100)
	paid, err := repo.ReportingPaidCredits(ctx, 0)
	if err != nil || len(paid) != 1 {
		t.Fatalf("paid=%d err=%v", len(paid), err)
	}
	*paid[0].Snapshot.Balance = "0"
	paid[0].LocalScope = "changed"
	cached, err := repo.ReportingPaidCredits(ctx, 0)
	if err != nil || cached[0].LocalScope != scope || *cached[0].Snapshot.Balance != "42" {
		t.Fatal("paid credits leaked writable cache")
	}
	check(now + 100)
	write("b", "38", now+creditbalance.DayMS)
	for _, offset := range []int64{100, 101, creditbalance.DayMS - 1, creditbalance.DayMS, 30*creditbalance.DayMS + 100, 30*creditbalance.DayMS + 101, 32 * creditbalance.DayMS, 50, 100} {
		check(now + offset)
	}
}

func TestApplicationSchemaV47ChecksumIsFrozen(t *testing.T) {
	const want = "db9a2f44f7fc5a330e906653e86e8f3a00325950d68e1ef9b63b055d19bf1de3"
	if got := applicationSchemaChecksum(47); got != want {
		t.Fatalf("v47 checksum %q, want %q", got, want)
	}
}

func TestQuotaKeysetPagesKeepTiesAcrossBoundaries(t *testing.T) {
	ctx := t.Context()
	repo := openRuntimeRepository(t)
	const at = int64(1784300000000)
	const count = 205
	if err := repo.WithinWriteUnit(ctx, func(unit *WriteUnit) error {
		for i := range count {
			sample := quotaProjectionWhamSample("tie-"+strconv.Itoa(i), float64(i)/10, at, at+18000000)
			if err := unit.UpsertFacts(FactBatch{QuotaObservation: &sample}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	after := ""
	seen := make(map[string]bool)
	for {
		page, err := repo.ReportingQuotaPage(ctx, "codex", after, at)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Batch.Quotas {
			if seen[item.ID] || item.ObservedAtMS != at {
				t.Fatal("duplicate or misplaced quota")
			}
			seen[item.ID] = true
		}
		if page.Done {
			break
		}
		if page.Next == "" || page.Next == after {
			t.Fatal("non-advancing quota cursor")
		}
		after = page.Next
	}
	if len(seen) != count {
		t.Fatalf("got %d distinct quota facts, want %d", len(seen), count)
	}
}

func TestReportingUpgradePreservesV46Facts(t *testing.T) {
	ctx := t.Context()
	db := openTestDatabase(t)
	repo := NewRepository(db)
	initial := migrationRunner{repository: repo, catalog: applicationMigrations[:applicationSchemaV46Version], now: time.Now, verifyCurrent: func(context.Context, *gorm.DB) error { return nil }}
	if _, err := initial.run(ctx); err != nil {
		t.Fatal(err)
	}
	const at = int64(1784300000000)
	sample := quotaProjectionWhamSample("preserved", 30, at, at+18000000)
	if err := repo.UpsertFacts(ctx, FactBatch{QuotaObservation: &sample}); err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveOpenCodeSource(ctx, OpenCodeSource{ID: "source", State: "complete", LastSuccessAtMS: at}, []OpenCodeUsage{{ID: "turn", SessionID: "session", SourceID: "source", OccurredAtMS: at, UpdatedAtMS: at, Known: false}}, true); err != nil {
		t.Fatal(err)
	}
	report, err := repo.MigrateApplicationSchema(ctx)
	if err != nil || report.FromVersion != 46 || report.TargetVersion != applicationSchemaVersion || report.BackupPath == "" {
		t.Fatalf("upgrade report=%+v err=%v", report, err)
	}
	page, err := repo.ReportingCurrentQuotaPage(ctx, "codex", 0)
	if err != nil || len(page.Batch.Quotas) != 1 || *page.Batch.Quotas[0].UsedPercent != 30 {
		t.Fatalf("lost pre-migration quota: %v", err)
	}
	for _, skip := range []bool{true, false} {
		for _, start := range []int64{at, at + 1} {
			st, err := repo.ReportingStatus(ctx, "opencode", ReportingSource{OpenCodeSourceIDs: []string{"source"}, SkipCoverage: skip, StartAtMS: start})
			want := "partial"
			if start > at {
				want = "ready"
			}
			if err != nil || st.Status != want {
				t.Fatalf("skip=%v, start=%d: got %s, want %s, err=%v", skip, start, st.Status, want, err)
			}
		}
	}
	const checksum = "a202688a5a5ae5cd1fdb66360a684142a436eb706acce95b061a89a0f5587d13"
	if got := applicationSchemaChecksum(48); got != checksum {
		t.Fatalf("v48 checksum %q, want %q", got, checksum)
	}
}

func TestLatestProviderPagesMatchFreshReadsAfterReplacement(t *testing.T) {
	ctx := t.Context()
	repo := openRuntimeRepository(t)
	const start = int64(1780000000000)
	const end = start + 300*60000
	scope := strings.Repeat("a", 64)
	for gen := int64(1); gen <= 2; gen++ {
		at := start + 1000 + gen
		if err := repo.CommitCursorDashboardSnapshot(ctx, CursorDashboardSnapshot{Generation: gen, CollectedAtMS: at, WindowStartMS: start, WindowEndMS: end, BillingCycleEndMS: end, QuotaWindows: []CursorDashboardQuotaWindow{{LimitID: "cursor.models", UsedPercent: float64(gen), CycleStartAtMS: start, CycleEndAtMS: end}}}); err != nil {
			t.Fatal(err)
		}
		if err := repo.CommitGrokBillingSnapshot(ctx, GrokBillingSnapshot{Generation: gen, CollectedAtMS: at, PeriodType: "weekly", PeriodStartMS: start, PeriodEndMS: end, UsedPercent: float64(gen)}); err != nil {
			t.Fatal(err)
		}
		if err := repo.ReplaceAGYQuotaSnapshots(ctx, scope, []AGYQuotaSnapshot{{AccountScope: scope, Generation: gen, LimitID: "agy.gemini", LimitName: "Gemini", WindowKind: "primary", WindowMinutes: 300, UsedPercent: &gen, ResetsAtMS: new(int64(end)), DataAsOfMS: at, UpdatedAtMS: at}}); err != nil {
			t.Fatal(err)
		}
		for _, provider := range []string{"cursor", "grok", "agy"} {
			for _, cutoff := range []int64{0, at - 1, at, at + 1, 0} {
				page, err := repo.ReportingCurrentQuotaPage(ctx, provider, cutoff)
				fresh, freshErr := NewRepository(repo.database).ReportingCurrentQuotaPage(ctx, provider, cutoff)
				if err != nil || freshErr != nil || !reflect.DeepEqual(page, fresh) || (len(page.Batch.Quotas) > 0) != (cutoff <= at) {
					t.Fatalf("%s generation %d at offset %d: cached=%d fresh=%d errors=%v/%v", provider, gen, cutoff-at, len(page.Batch.Quotas), len(fresh.Batch.Quotas), err, freshErr)
				}
			}
		}
	}
}

func TestApplicationSchemaV49ChecksumIsFrozen(t *testing.T) {
	const checksum = "7197bd978fbcdc036a71c1ce9a6a018f36104ff738a49b45027688353d4c1a27"
	if got := applicationSchemaChecksum(49); got != checksum {
		t.Fatalf("v49 checksum %q, want %q", got, checksum)
	}
}

func TestApplicationSchemaV50ChecksumIsFrozen(t *testing.T) {
	const checksum = "f1640d2854a63e4f9321b479932c97b533e153f59a0f61ef316655dd5177b7cd"
	if got := applicationSchemaChecksum(50); got != checksum {
		t.Fatalf("v50 checksum %q, want %q", got, checksum)
	}
}
