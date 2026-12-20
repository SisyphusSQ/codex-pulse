package quota

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestPreparedHistoryMatchesFreshQueriesAcrossClockAndDataChanges(t *testing.T) {
	repo, service := newCurrentQueryTestService(t)
	now := time.Now().UnixMilli()
	const week = int64(7 * 24 * 60 * 60000)
	reset := now + week - 3600000
	confirmCurrentQueryAccount(t, repo, "acct-test-a", now-3600000)
	for i, id := range []string{"first", "second", "third", "fourth"} {
		recordPaceQueryAppServerWeekly(t, repo, id, now-3600000+int64(i)*600000, float64(i*7), reset)
	}
	fresh, err := NewCurrentQueryService(currentSnapshotReaderFunc(func(ctx context.Context, scope string, at int64) (store.QuotaCurrentSnapshot, error) {
		snapshot, err := repo.QuotaCurrentSnapshot(ctx, scope, at)
		snapshot.HistoryVersion = 0
		return snapshot, err
	}))
	if err != nil {
		t.Fatal(err)
	}
	check := func(at int64) {
		t.Helper()
		current, err := service.Query(t.Context(), at)
		expected, currentErr := fresh.Query(t.Context(), at)
		if err != nil || currentErr != nil || !reflect.DeepEqual(current, expected) {
			t.Fatalf("current mismatch at %+d: %v %v", at-now, err, currentErr)
		}
		pace, err := service.Pace(t.Context(), at)
		ref, paceErr := fresh.Pace(t.Context(), at)
		if err != nil || paceErr != nil || !reflect.DeepEqual(pace, ref) {
			t.Fatalf("pace mismatch at %+d: %v %v", at-now, err, paceErr)
		}
	}
	for i := range 24 {
		check(now + int64(i)*30000)
	}
	for _, at := range []int64{reset - 1, reset, reset + 1, now} {
		check(at)
	}
	recordPaceQueryAppServerWeekly(t, repo, "updated", now, 32, reset)
	check(now)
	check(now + 30000)
}
