package reporting

import (
	"context"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/pricing"
	storelight "github.com/SisyphusSQ/codex-pulse/internal/store/lightindex"
)

func TestCodexIncrementalSweep(t *testing.T) {
	ctx := t.Context()
	repo, db := syncTestRepository(t)
	state, _ := testState(t)
	home := storelight.LightHomeIdentity{Path: t.TempDir(), DeviceID: "fixture", Inode: 1}
	prefs := &testPreferences{snapshot: preferences.Snapshot{CodexHome: &preferences.CodexHomePreferences{Source: preferences.ConfirmedSource{Path: home.Path, DeviceID: home.DeviceID, Inode: 1}}}}
	index := storelight.NewRepository(db)
	metadata := storelight.LightMetadataSnapshot{Home: home, Generation: 1, ReadyAtMS: 10000}
	for i := range 19 {
		metadata.Sessions = append(metadata.Sessions, storelight.LightSessionMetadata{SessionID: fmt.Sprintf("session-%02d", i), CWD: home.Path, CreatedAtMS: 100, UpdatedAtMS: 200})
	}
	if err := index.ReplaceLightMetadata(ctx, metadata); err != nil {
		t.Fatal(err)
	}
	cfg := credentialSettings{Endpoint: "https://example.com", ClientID: "fixture", IntervalSeconds: 600}
	r := &Runtime{source: NewExporter(repo, prefs, state), state: state}
	now := int64(15000)
	page := func(wantMore bool) {
		t.Helper()
		more, missing, err := r.exportSessions(ctx, cfg, "codex", now, syncCapabilities{CodexSpawnUsage: true, CodexRoles: true})
		if err != nil || missing || more != wantMore {
			t.Fatalf("more=%t missing=%t err=%v, want more=%t", more, missing, err, wantMore)
		}
		if !more {
			now += 601000
		}
	}
	page(true)
	// 第一页已经导出的会话在翻页间发生变化。
	if err := db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("UPDATE light_sessions SET thread_name='changed' WHERE session_id='session-00'").Error
	}); err != nil {
		t.Fatal(err)
	}
	page(true)
	page(false)
	page(true)
	page(false)
	page(false)
	var cp checkpoint
	if err := state.db.View(ctx, func(_ context.Context, tx *gorm.DB) error { return tx.Take(&cp, "session_id='session-00'").Error }); err != nil || cp.Revision != 2 {
		t.Fatalf("revision=%d err=%v", cp.Revision, err)
	}
	// 重启后的首轮必须重新校验所有快照。
	r = &Runtime{source: NewExporter(repo, prefs, state), state: state}
	page(true)
	page(true)
	page(false)
	page(false)

	// 定价在第一页之后更新，下一轮仍需重扫先前的页。
	if err := repo.AddPricingVersion(ctx, pricing.BuiltinOpenAICatalog()[0]); err != nil {
		t.Fatal(err)
	}
	page(true)
	if err := repo.AddPricingVersion(ctx, pricing.BuiltinOpenAICatalog()[1]); err != nil {
		t.Fatal(err)
	}
	page(true)
	page(false)
	page(true)
	r = &Runtime{source: NewExporter(repo, prefs, state), state: state}
	page(true)
	page(false)
	page(true)
	page(true)
	page(false)
	page(false)
	// 仅来源改变也要重传。旧中心不识别该值时不得跳过这一页。
	if err := db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("UPDATE light_sessions SET origin='exec' WHERE session_id='session-00'").Error
	}); err != nil {
		t.Fatal(err)
	}
	before := r.codexSweep.since
	if _, _, err := r.exportSessions(ctx, cfg, "codex", now, syncCapabilities{CodexSpawnUsage: true}); err != ErrBatchDeferred || before != r.codexSweep.since {
		t.Fatalf("legacy role gate: %v", err)
	}
	page(true)
	page(false)
	page(false)
	// 持久化结束游标失败，下一轮不得漏掉未提交的变更。
	if err := db.Write(ctx, func(_ context.Context, tx *gorm.DB) error {
		return tx.Exec("UPDATE light_sessions SET thread_name='again' WHERE session_id='session-00'").Error
	}); err != nil {
		t.Fatal(err)
	}
	page(true)
	trigger := func(sql string) {
		t.Helper()
		if err := state.db.Write(ctx, func(_ context.Context, tx *gorm.DB) error { return tx.Exec(sql).Error }); err != nil {
			t.Fatal(err)
		}
	}
	trigger("CREATE TRIGGER fail_cursor BEFORE UPDATE ON reporting_cursors BEGIN SELECT RAISE(ABORT,'cursor'); END")
	prior := r.codexSweep.since
	if _, _, err := r.exportSessions(ctx, cfg, "codex", now, syncCapabilities{CodexSpawnUsage: true, CodexRoles: true}); err == nil || r.codexSweep.since != prior {
		t.Fatal("cursor failure advanced the watermark")
	}
	trigger("DROP TRIGGER fail_cursor")
	page(false)
	page(false)
}
