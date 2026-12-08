package store

import (
	"testing"

	reportingv1 "github.com/SisyphusSQ/codex-pulse/api/codexpulse/reporting/v1"
)

func TestOpenCodeExportRetainsPartialSourceAndConfirmDeletes(t *testing.T) {
	repo := openRuntimeRepository(t)
	ctx := t.Context()
	first := OpenCodeSource{ID: "one", State: "complete", LastSuccessAtMS: 2000}
	second := OpenCodeSource{ID: "two", State: "complete", LastSuccessAtMS: 2000}
	fact := OpenCodeUsage{ID: "turn", SessionID: "same", SourceID: first.ID,
		OccurredAtMS: 1000, UpdatedAtMS: 2000, ModelProvider: "route", ModelID: "model",
		Known: true, Input: 100, Output: 40, Reasoning: 5, CacheRead: 20, CacheWrite: 10}
	write := func(source OpenCodeSource, facts []OpenCodeUsage, authoritative bool) {
		t.Helper()
		if err := repo.SaveOpenCodeSource(ctx, source, facts, authoritative); err != nil {
			t.Fatal(err)
		}
	}
	write(first, []OpenCodeUsage{fact}, true)
	fact.SourceID = second.ID
	write(second, []OpenCodeUsage{fact}, true)

	source := ReportingSource{HomeID: "home", OpenCodeSourceIDs: []string{first.ID, second.ID}}
	read := func(authoritative bool, sessions int) ReportingPage {
		t.Helper()
		page, err := repo.ReportingPage(ctx, reportingv1.OpenCodeProvider, source, "")
		if err != nil || page.Authority != authoritative || len(page.Sessions) != sessions {
			t.Fatalf("page = %#v, %v; want authority=%t sessions=%d", page, err, authoritative, sessions)
		}
		return page
	}

	page := read(true, 1)
	got := page.Sessions[0]
	got.Revision = 1
	batch := reportingv1.Batch{Version: reportingv1.Version, ID: "00000000-0000-0000-0000-000000000001", Sessions: []reportingv1.SessionSnapshot{got}}
	if err := batch.Validate(); err != nil {
		t.Fatalf("exported batch: %v", err)
	}
	if len(got.Contributions) != 1 || *got.Contributions[0].TotalTokens != 175 {
		t.Fatalf("copied source counted twice: %#v", got.Contributions)
	}
	source.StartAtMS = 1000
	if read(true, 1).Sessions[0].Contributions[0].ID != got.Contributions[0].ID {
		t.Fatal("range boundary changed contribution identity")
	}

	fact.SourceID = first.ID
	fact.ModelID = "file:/private/example"
	write(first, []OpenCodeUsage{fact}, true)
	first.State = "unavailable"
	write(first, nil, false)
	write(second, nil, true)
	page = read(false, 1)
	if page.Sessions[0].Complete || len(page.Sessions[0].Contributions) != 1 {
		t.Fatal("partial scan erased last-good contribution")
	}
	retained := page.Sessions[0].Contributions[0]
	if retained.Model != nil || retained.TotalTokens == nil || *retained.TotalTokens != 175 {
		t.Fatalf("cached label was not redacted without changing usage: %#v", retained)
	}
	cursor := page.Next
	first.State = "complete"
	write(first, nil, true)
	read(true, 0)
	finalPage, err := repo.ReportingPage(ctx, reportingv1.OpenCodeProvider, source, cursor)
	if err != nil || finalPage.Authority {
		t.Fatalf("a changed generation completed the preceding sweep: %#v, %v", finalPage, err)
	}
}
