package store

import (
	"context"
	"testing"

	"gorm.io/gorm"

	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func TestCodexExportMarksOnlyVisibleChanges(t *testing.T) {
	ctx := t.Context()
	r := pricedSessionFixture(t, 2, 1)
	db := r.database
	write := func(sql string) {
		t.Helper()
		if err := db.Write(ctx, func(_ context.Context, tx *gorm.DB) error { return tx.Exec(sql).Error }); err != nil {
			t.Fatal(err)
		}
	}
	since := int64(0)
	check := func(want int) {
		t.Helper()
		page, err := r.ReportingPage(ctx, "codex", ReportingSource{Path: lightRolloutFixture().Home.Path, DeviceID: lightRolloutFixture().Home.DeviceID, Inode: lightRolloutFixture().Home.Inode, CodexSince: &since}, "")
		if err != nil || len(page.Sessions) != want {
			t.Fatalf("sessions=%d want=%d err=%v", len(page.Sessions), want, err)
		}
		since = page.CodexNextRevision
	}
	check(2)
	check(0)
	write("UPDATE light_sessions SET row_updated_at_ms=row_updated_at_ms+1")
	check(0)
	write("UPDATE light_token_timed SET observed_at_ms=observed_at_ms+1 WHERE session_id='session-000'")
	check(1)
	write("INSERT INTO light_turn_events(session_id,generation,source_offset,kind,time_source,output_observed) VALUES('session-001',1,1,'gap','',0)")
	check(1)
	write("UPDATE model_prices SET model_pattern=model_pattern")
	check(2)
	write("UPDATE pricing_versions SET source=source")
	check(2)
	identity := lightRolloutFixture()
	identity.Path = lightTestPath("/confirmed-home/sessions/session-000.jsonl")
	gen, err := r.StartLightTokenRebuild(ctx, "session-000", identity, "parser-v3", 1800000000000)
	if err != nil {
		t.Fatal(err)
	}
	// scanning、partial 是可见的会话状态，状态变化与非活动代数据写入分开断言。
	check(1)
	if err := r.CommitLightTokenBatch(ctx, storelight.LightTokenBatch{SessionID: "session-000", Generation: gen, UpdatedAtMS: 1800000000001, Checkpoint: storelight.LightTokenCheckpoint{DurableOffset: 4000, InputTokens: 2}, TimedDeltas: []storelight.LightTokenTimedDelta{{SourceOffset: 100, ObservedAtMS: 1721347200000, InputTokens: 2}}}); err != nil {
		t.Fatal(err)
	}
	check(1)
	write("UPDATE light_token_timed SET observed_at_ms=observed_at_ms+1 WHERE session_id='session-000' AND generation=2")
	write("UPDATE light_token_scans SET updated_at_ms=updated_at_ms+1 WHERE session_id='session-000' AND generation=2")
	check(0)
	write("UPDATE light_token_scans SET updated_at_ms=updated_at_ms+1 WHERE session_id='session-000' AND generation=1")
	check(1)
	write("DELETE FROM light_sessions WHERE session_id='session-000'")
	check(0)
}
