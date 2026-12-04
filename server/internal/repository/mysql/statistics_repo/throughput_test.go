package statistics_repo

import (
	"fmt"
	"strings"
	"testing"

	reporting_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/reporting_do"
	reporting_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/reporting_repo"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
)

func TestStreamCanonicalAndSessionSourcesPaginateWithoutGORMChainingPollution(t *testing.T) {
	engine := centerfixture.Engine(t)
	db := engine.DB(t.Context())
	rep := reporting_repo.NewReporting(engine)
	repo := NewStatistics(engine)

	// 写入 19 个会话与对应来源（跨 3 个 Limit(8) 分页），部分正文落入 pulse_payload_parts 以验证批量解引用。
	const totalSessions = 19
	keys := make([]string, 0, totalSessions)
	wantPayloads := make(map[string]string, totalSessions)
	for i := range totalSessions {
		key := fmt.Sprintf("sess-%02d", i)
		keys = append(keys, key)
		raw := fmt.Sprintf(`{"id":%q,"pad":%q}`, key, strings.Repeat("x", 64))
		wantPayloads[key] = raw
		stored := raw
		if i%2 == 0 {
			ref, err := rep.StagePayload(t.Context(), raw, true, false)
			if err != nil {
				t.Fatal(err)
			}
			stored = ref
		}
		if err := db.Create(&reporting_do.CanonicalSnapshot{SessionKey: key, Payload: stored}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&reporting_do.SessionSource{
			ID:         fmt.Sprintf("src-%02d", i),
			SessionKey: key,
			ClientID:   "client-1",
			HomeID:     "home-1",
			Payload:    stored,
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	gotCanonical := make(map[string]string, totalSessions)
	if err := repo.StreamCanonicalSessions(t.Context(), keys, func(row reporting_do.CanonicalSnapshot) error {
		if _, dup := gotCanonical[row.SessionKey]; dup {
			t.Fatalf("duplicate canonical row %s", row.SessionKey)
		}
		gotCanonical[row.SessionKey] = row.Payload
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(gotCanonical) != totalSessions {
		t.Fatalf("canonical count=%d, want %d", len(gotCanonical), totalSessions)
	}
	for k, want := range wantPayloads {
		if gotCanonical[k] != want {
			t.Fatalf("canonical %s payload mismatch", k)
		}
	}

	gotSources := make(map[string]string, totalSessions)
	if err := repo.StreamSessionSources(t.Context(), keys, "client-1", func(row reporting_do.SessionSource) error {
		if _, dup := gotSources[row.SessionKey]; dup {
			t.Fatalf("duplicate source row %s", row.SessionKey)
		}
		gotSources[row.SessionKey] = row.Payload
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(gotSources) != totalSessions {
		t.Fatalf("source count=%d, want %d", len(gotSources), totalSessions)
	}
	for k, want := range wantPayloads {
		if gotSources[k] != want {
			t.Fatalf("source %s payload mismatch", k)
		}
	}
}
