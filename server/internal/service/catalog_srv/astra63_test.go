package catalog_srv

import (
	"strings"
	"testing"
	"time"

	access_dto "github.com/SisyphusSQ/codex-pulse/server/internal/models/dto/access_dto"
	catalog_repo "github.com/SisyphusSQ/codex-pulse/server/internal/repository/mysql/catalog_repo"
	centerfixture "github.com/SisyphusSQ/codex-pulse/server/internal/testsupport/center"
)

func TestGPT63AstraCatalogConditions(t *testing.T) {
	out, err := NewCatalog(catalog_repo.NewCatalog(centerfixture.Engine(t))).Current(t.Context(), access_dto.Principal{ID: "synthetic-admin", Purpose: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	// 两种缓存保留时间只改变写入费率，不改变同模式、同上下文的三项基础费率。
	type prices struct{ currency, input, cached, output, write string }
	want := map[string]prices{
		"Standard · Codex Credits": {"credits", "200", "10", "1000", "null"},
		"Fast · Codex Credits":     {"credits", "400", "20", "2000", "null"},
	}
	for _, c := range []struct{ mode, input, cached, output, write30m, write12h string }{
		{"Standard · 短上下文", "8", "0.4", "40", "10", "20"},
		{"Standard · 长上下文", "16", "0.8", "60", "20", "40"},
		{"Batch · 短上下文", "4", "0.2", "20", "5", "10"},
		{"Batch · 长上下文", "8", "0.4", "30", "10", "20"},
		{"Fast · 短上下文", "16", "0.8", "80", "20", "40"},
		{"Fast · 长上下文", "32", "1.6", "120", "40", "80"},
	} {
		want[c.mode] = prices{"USD", c.input, c.cached, c.output, c.write30m}
		want[c.mode+" · 缓存12小时"] = prices{"USD", c.input, c.cached, c.output, c.write12h}
	}
	release := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC).UnixMilli()
	var dsh, historical bool
	for _, row := range out.Models {
		if row.Model != "gpt-6.3-astra" {
			continue
		}
		if row.ReleasedAtMS == nil || *row.ReleasedAtMS != release || row.ReleaseSourceURL == "" {
			t.Fatal("release metadata missing", row.Key)
		}
		got := prices{row.Currency, value(row.InputPrice), value(row.CachedPrice), value(row.OutputPrice), value(row.CacheWritePrice)}
		if row.Provider == "dsh" || row.Evidence == "historical" {
			if row.Version == "openai-api-2026-12-11" {
				if row.EffectiveFromMS == nil || *row.EffectiveFromMS != release || got != (prices{"USD", "8", "0.4", "40", "null"}) {
					t.Fatal("historical basis changed", row.Key, got)
				}
				dsh = dsh || row.Provider == "dsh" && row.Evidence == "current"
				historical = historical || row.Provider == "codex" && row.Evidence == "historical"
			}
			continue
		}
		if row.Provider != "codex" {
			continue
		}
		if row.Evidence != "current" || row.EffectiveFromMS != nil || row.VerifiedAtMS <= release || row.SourceURL == "" || row.Unit != "1M tokens" || got != want[row.Mode] {
			t.Fatal("invalid, duplicate or unsupported rate", row.Key, got)
		}
		if row.Mode == "Fast · Codex Credits" && (!strings.Contains(row.Notes, "Business") || !strings.Contains(row.Notes, "2026-12-31")) {
			t.Fatal("missing Business exception")
		}
		delete(want, row.Mode)
	}
	if len(want) != 0 || !dsh || !historical {
		t.Fatalf("missing prices: %v, dsh=%v historical=%v", want, dsh, historical)
	}
}
