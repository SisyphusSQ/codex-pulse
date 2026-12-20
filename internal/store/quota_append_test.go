package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestQuotaAppendMatchesFullArbitration(t *testing.T) {
	r := openRuntimeRepository(t)
	ctx := t.Context()
	now := int64(1784000000000)
	_, scope, generation := confirmSyntheticCodexAccount(t, r, "acct-append", now)
	r.quotaNow = func() time.Time { return time.UnixMilli(now) }
	reset := now + 4*quotaTestHourMS
	var reader *Repository
	for i, offset := range []int64{0, -1000, 0, 2000, -1000, -180000, 0, 0} {
		now += 300000
		f := appServerQuotaFetchRecordWithUsage(fmt.Sprintf("quota-%d", i), scope, generation, now, float64(i+1), 0)
		f.Observations = f.Observations[:1]
		f.Observations[0].WindowMinutes = quotaWeeklyWindowMinutes
		f.Observations[0].ResetsAtMS = reset + offset
		if i == 1 {
			fail := errors.New("rollback")
			r.quotaProjectionHook = func(stage string) error {
				if stage == "after_write" {
					return fail
				}
				return nil
			}
			if err := r.RecordQuotaFetch(ctx, f); !errors.Is(err, fail) {
				t.Fatalf("rollback: %v", err)
			}
			r.quotaProjectionHook = nil
		}
		if err := r.RecordQuotaFetch(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := r.RecordQuotaFetch(ctx, f); err != nil {
			t.Fatal(err)
		}
		if err := r.VerifyQuotaProjection(ctx, scope, QuotaWindowPrimary, "codex"); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		snapshot, err := r.QuotaCurrentSnapshot(ctx, scope, now)
		if err != nil {
			t.Fatal(err)
		}
		reader = NewRepository(r.database)
		rebuilt, err := reader.QuotaCurrentSnapshot(ctx, scope, now)
		if err != nil || !reflect.DeepEqual(snapshot, rebuilt) {
			t.Fatalf("step %d: history mismatch err=%v", i, err)
		}
		got, err := r.ListQuotaCurrent(ctx, scope, now)
		if err != nil {
			t.Fatal(err)
		}
		want, err := NewRepository(r.database).ListQuotaCurrent(ctx, scope, now)
		cold, coldErr := reader.ListQuotaCurrent(ctx, scope, now)
		if coldErr != nil || !reflect.DeepEqual(cold, want) {
			t.Fatalf("step %d: cold scheduler disagrees after snapshot: %v", i, coldErr)
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("step %d: inconsistent projection, err=%v", i, err)
		}
	}
	// 修改历史证据后，缓存不能掩盖不一致。
	if err := r.database.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("DELETE FROM quota_arbitration_evidence WHERE observation_id='quota-quota-0-primary'").Error
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.ListQuotaCurrent(ctx, scope, now); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("scheduler reused stale read snapshot: %v", err)
	}
	if _, err := r.ListQuotaCurrent(ctx, scope, now); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("missing evidence: %v", err)
	}
}

func TestQuotaAppendSequence(t *testing.T) {
	ctx := t.Context()
	r := openRuntimeRepository(t)
	now := int64(1784000000000)
	_, scope, generation := confirmSyntheticCodexAccount(t, r, "acct-sequence", now)
	r.quotaNow = func() time.Time { return time.UnixMilli(now) }
	// 覆盖多个代际、锚点两侧的抖动、迟到观测和重启。
	for i := range 48 {
		now += 60000
		if i == 22 {
			r = NewRepository(r.database)
			r.quotaNow = func() time.Time { return time.UnixMilli(now) }
		}
		at := now
		if i%11 == 8 {
			at -= 91000
		}
		rec := appServerQuotaFetchRecordWithUsage(fmt.Sprintf("seq-%02d", i), scope, generation, at, float64(i%12), 0)
		rec.Observations = rec.Observations[:1]
		rec.Observations[0].ResetsAtMS = now + int64(12-i%12)*60000 + int64((i*19)%5)*1000
		if err := r.RecordQuotaFetch(ctx, rec); err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
		if err := r.VerifyQuotaProjection(ctx, scope, QuotaWindowPrimary, "codex"); err != nil {
			t.Fatalf("verify %d: %v", i, err)
		}
	}
}

func TestQuotaAppendDualWindowWithRetiredHistory(t *testing.T) {
	ctx := t.Context()
	r := openRuntimeRepository(t)
	now := int64(1784000000000)
	_, scope, generation := confirmSyntheticCodexAccount(t, r, "acct-dual", now)
	r.quotaNow = func() time.Time { return time.UnixMilli(now) }
	primary, secondary := now+4*quotaTestHourMS, now+150*quotaTestHourMS
	rebuilds, reads := 0, 0
	r.quotaProjectionHook = func(stage string) error {
		if stage == "rebuild" {
			rebuilds++
		}
		return nil
	}
	r.quotaProjectionReadHook = func(stage string) error { reads++; return nil }
	var first *quotaAppendTail
	for i, want := range []int{2, 0, 3, 0, 1} {
		now += 300000
		if i == 4 {
			now = primary + 60000
			primary = now + 4*quotaTestHourMS
		}
		rec := appServerQuotaFetchRecord(fmt.Sprintf("dual-%d", i), scope, generation, now)
		rec.Observations[0].ResetsAtMS = primary
		rec.Observations[1].ResetsAtMS = secondary
		if i == 2 {
			old := rec.Observations[0]
			old.LimitID = new("codex_spark")
			old.ObservationID += "-retired"
			rec.Observations = append(rec.Observations, old)
		}
		rebuilds, reads = 0, 0
		if err := r.RecordQuotaFetch(ctx, rec); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = r.quotaTail.Load()
		} else {
			r.publishQuotaTail(first)
		}
		if rebuilds != want {
			t.Fatalf("round %d rebuilt %d windows want %d", i, rebuilds, want)
		}
		got, err := r.ListQuotaCurrent(ctx, scope, now)
		if err != nil || reads != 0 || len(got) != 2 {
			t.Fatalf("round %d full reads=%d current=%d err=%v", i, reads, len(got), err)
		}
		snapshot, err := r.QuotaCurrentSnapshot(ctx, scope, now)
		if err != nil {
			t.Fatal(err)
		}
		if i == 3 && reads != 0 {
			t.Fatalf("history rebuilt with retired window: %d", reads)
		}
		restored, err := NewRepository(r.database).QuotaCurrentSnapshot(ctx, scope, now)
		if err != nil || !reflect.DeepEqual(snapshot, restored) {
			t.Fatalf("round %d history differs: %v", i, err)
		}
		if i >= 2 {
			if err := r.VerifyQuotaProjection(ctx, scope, QuotaWindowPrimary, "codex_spark"); err != nil {
				t.Fatal(err)
			}
		}
		wantRows, err := NewRepository(r.database).ListQuotaCurrent(ctx, scope, now)
		if err != nil || !reflect.DeepEqual(got, wantRows) {
			t.Fatalf("round %d full arbitration differs: %v", i, err)
		}
	}
	// 来源状态独立变化必须让已有版本的读取重新校验。
	if err := r.database.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("UPDATE source_state SET updated_at_ms=updated_at_ms+1 WHERE source_instance_id=?", QuotaSourceInstanceAppServer(scope)).Error
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ListQuotaCurrent(ctx, scope, now); err != nil || reads == 0 {
		t.Fatalf("source change did not recheck: reads=%d err=%v", reads, err)
	}
}
