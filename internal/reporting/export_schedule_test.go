package reporting

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPeriodicExportFinishesEachSweepBeforeWaitingAndAllowsManualReset(t *testing.T) {
	for pages := 1; pages <= 4; pages++ {
		t.Run(string(rune('0'+pages))+" pages", func(t *testing.T) {
			ctx := t.Context()
			state, _ := testState(t)
			r := &Runtime{state: state}
			cfg := credentialSettings{IntervalSeconds: 60, HistoryStartAtMS: 21}
			now := time.Now().UnixMilli()
			attempts := 0
			unavailable := true
			export := func(_ context.Context, partition string, start int64) (bool, error) {
				if partition != cfg.partition() || start != cfg.HistoryStartAtMS {
					t.Fatal("export scope changed")
				}
				attempts++
				if unavailable {
					return false, ErrTransport
				}
				return attempts <= pages, nil
			}
			step := func(now int64, wantMore bool, wantError error) {
				t.Helper()
				more, err := r.periodicExport(ctx, cfg, now, "codex-test", export)
				if more != wantMore || !errors.Is(err, wantError) {
					t.Fatalf("more=%v err=%v; want %v, %v", more, err, wantMore, wantError)
				}
			}
			step(now, false, ErrTransport)
			unavailable = false
			for page := 1; page <= pages; page++ {
				step(now, page < pages, nil)
			}
			due, err := state.cursor(ctx, cfg.partition(), "export-schedule", "codex-test")
			if err != nil || due.NextDueAtMS < now+60_000 {
				t.Fatal(due, err)
			}
			for range 6 {
				step(due.NextDueAtMS-1, false, nil)
			}
			if attempts != pages+1 {
				t.Fatalf("another source's fast wake restarted a completed sweep: %d", attempts)
			}
			step(due.NextDueAtMS, false, nil)
			if err := state.resetCursors(ctx, cfg.partition()); err != nil {
				t.Fatal(err)
			}
			step(now, false, nil)
			if attempts != pages+3 {
				t.Fatalf("deadline or manual sync failed to restart: %d", attempts)
			}
		})
	}
}
