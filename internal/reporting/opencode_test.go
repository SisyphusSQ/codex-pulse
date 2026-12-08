package reporting

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
	"github.com/SisyphusSQ/codex-pulse/internal/platformfs"
	"github.com/SisyphusSQ/codex-pulse/internal/preferences"
	"github.com/SisyphusSQ/codex-pulse/internal/store"
)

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
		sig, _ := platformfs.SQLiteWALSignature(path)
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
