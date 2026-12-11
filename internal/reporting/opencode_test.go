package reporting

import (
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/opencodeprovider"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	basequery "github.com/SisyphusSQ/codex-pulse/internal/query"
	"github.com/SisyphusSQ/codex-pulse/internal/query/usagecost"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

func TestOpenCodeUpgradeReprojectsUnchangedSource(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "opencode.db")
	t.Setenv("OPENCODE_DB", path)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(ctx, `
		CREATE TABLE session_v2 (id TEXT, version TEXT, fork_session_id TEXT, fork_boundary TEXT,
			tokens_input INT, tokens_output INT, tokens_reasoning INT, tokens_cache_read INT, tokens_cache_write INT);
		CREATE TABLE session_message (id TEXT, session_id TEXT, type TEXT, seq INT, time_created INT, time_updated INT, data TEXT);
		INSERT INTO session_v2 VALUES ('session','2.5.1',NULL,NULL,20,3,2,10,0);
		INSERT INTO session_message VALUES ('message','session','assistant',1,1000,1100,
			'{"model":{"providerID":"route","id":"model"},"time":{"created":1000,"completed":1100},
			"tokens":{"input":20,"output":3,"reasoning":2,"cache":{"read":10,"write":0}}}');`)
	if err != nil {
		t.Fatal(err)
	}

	repo := openAGYReportingRepo(t)
	hash := func(id string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(id))) }
	legacySignature, _ := platformfs.SQLiteWALSignature(path)
	source := store.OpenCodeSource{ID: hash(path), Signature: legacySignature, State: "complete", LastSuccessAtMS: 1200}
	unknown := store.OpenCodeUsage{SourceID: source.ID, SessionID: hash("session"), ID: hash("message"),
		UpdatedAtMS: 1100, OccurredAtMS: 1000, ModelProvider: "route", ModelID: "model"}
	if err := repo.SaveOpenCodeSource(ctx, source, []store.OpenCodeUsage{unknown}, true); err != nil {
		t.Fatal(err)
	}
	state, _ := testState(t)
	prefs := &testPreferences{snapshot: preferences.Snapshot{Providers: preferences.DefaultProviderPreferences()}}
	exporter := NewExporter(repo, prefs, state)
	read := func() reportingv1.SessionSnapshot {
		t.Helper()
		page, err := exporter.Page(ctx, reportingv1.OpenCodeProvider, "", 0)
		if err != nil || len(page.Sessions) != 1 || len(page.Sessions[0].Contributions) != 1 {
			t.Fatalf("expected one exported operation: %+v, %v", page, err)
		}
		return page.Sessions[0]
	}
	before := read()
	if before.Complete || before.Contributions[0].TotalTokens != nil {
		t.Fatal("stale projection reported as current or known")
	}
	service := opencodeprovider.New(repo, prefs)
	if updated, err := service.RefreshIfDue(ctx); err != nil || !updated {
		t.Fatalf("upgrade refresh: updated=%t err=%v", updated, err)
	}
	after := read()
	fact := after.Contributions[0]
	if !after.Complete || after.SessionID != before.SessionID || after.HomeID != before.HomeID ||
		fact.TotalTokens == nil || *fact.TotalTokens != 35 || fact.CostStatus != "unpriced" ||
		fact.ObservedAtMS == nil || *fact.ObservedAtMS != 1000 || fact.Model == nil || *fact.Model != "route / model" {
		t.Fatalf("unexpected reprojected session: %+v, fact: %+v", after, fact)
	}
	usage, err := service.UsageCost(ctx, usagecost.UsageCostRequest{
		ExactRange: &basequery.UTCTimeRange{StartAtMS: 1000, EndAtMS: 2000, TimeZone: "UTC"}, Granularity: usagecost.TrendDay,
	})
	if err != nil || usage.Totals.TotalTokens.Value == nil || *usage.Totals.TotalTokens.Value != 35 {
		t.Fatalf("local usage after upgrade: %+v, %v", usage.Totals.TotalTokens, err)
	}
	restarted := opencodeprovider.New(repo, prefs)
	if updated, err := restarted.RefreshIfDue(ctx); err != nil || updated {
		t.Fatalf("unchanged source reprocessed after restart: updated=%t err=%v", updated, err)
	}
}

func TestOpenCodeExportKeepsPartitionWhenDefaultSourceIsMissing(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	defaultPath := filepath.Join(root, "default.db")
	configuredPath := filepath.Join(root, "configured.db")
	t.Setenv("OPENCODE_DB", defaultPath)
	repo := openAGYReportingRepo(t)
	state, _ := testState(t)
	prefs := &testPreferences{snapshot: preferences.Snapshot{
		Providers: preferences.DefaultProviderPreferences(), OpenCodeDatabasePaths: []string{configuredPath},
	}}
	exporter := NewExporter(repo, prefs, state)
	put := func(path, session string, tokens int64) {
		t.Helper()
		if err := os.WriteFile(path, []byte(session), 0600); err != nil {
			t.Fatal(err)
		}
		sig, _ := opencodeprovider.SourceSignature(path)
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(path)))
		source := store.OpenCodeSource{ID: id, Signature: sig, State: "complete", LastSuccessAtMS: 2000}
		uses := []store.OpenCodeUsage{{SourceID: id, SessionID: session, ID: "operation", OccurredAtMS: 1000, UpdatedAtMS: 2000, Input: tokens, Known: true}}
		if err := repo.SaveOpenCodeSource(ctx, source, uses, true); err != nil {
			t.Fatal(err)
		}
	}
	put(configuredPath, "active", 75)
	first, err := exporter.Page(ctx, reportingv1.OpenCodeProvider, "", 0)
	if err != nil || !first.Authority || len(first.Sessions) != 1 {
		t.Fatalf("an unobserved default should be optional: authority=%t sessions=%d err=%v", first.Authority, len(first.Sessions), err)
	}
	put(defaultPath, "cached-default", 100)
	read := func(authoritative bool) ExportPage {
		t.Helper()
		page, err := exporter.Page(ctx, reportingv1.OpenCodeProvider, "", 0)
		if err != nil || page.Authority != authoritative || len(page.Sessions) != 2 {
			t.Fatalf("page authority=%t sessions=%d err=%v; want authority=%t and both sessions", page.Authority, len(page.Sessions), err, authoritative)
		}
		return page
	}
	homeID := read(true).Sessions[0].HomeID
	if err := os.Rename(defaultPath, defaultPath+".offline"); err != nil {
		t.Fatal(err)
	}
	put(configuredPath, "active", 125)
	page := read(false)
	for _, snapshot := range page.Sessions {
		if snapshot.HomeID != homeID || snapshot.Complete {
			t.Fatal("disconnected source acquired a new partition or a complete snapshot")
		}
	}
	if got := page.Sessions[0].Contributions[0].TotalTokens; got == nil || *got != 125 {
		t.Fatal("healthy source stopped reporting updated usage")
	}
	status, err := exporter.Status(ctx, reportingv1.OpenCodeProvider, 0)
	if err != nil || status.Status != "partial" {
		t.Fatalf("disconnected source status = %q, %v", status.Status, err)
	}
	if err := os.Rename(defaultPath+".offline", defaultPath); err != nil {
		t.Fatal(err)
	}
	read(true)
	if err := os.WriteFile(configuredPath, []byte("uncollected change"), 0600); err != nil {
		t.Fatal(err)
	}
	read(false)
}
