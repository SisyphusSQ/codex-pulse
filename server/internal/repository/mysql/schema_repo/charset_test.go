package schema_repo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/server/docs/sqls/schema"
)

type columnCollation struct {
	charset   string
	collation string
}

var (
	reTableCharset   = regexp.MustCompile(`(?i)DEFAULT\s+CHARSET\s*=\s*([a-z0-9_]+)`)
	reTableCollate   = regexp.MustCompile(`(?i)COLLATE\s*=\s*([a-z0-9_]+)`)
	reColumnCharset  = regexp.MustCompile(`(?i)\bCHARACTER\s+SET\s+([a-z0-9_]+)`)
	reColumnCollate  = regexp.MustCompile(`(?i)\bCOLLATE\s+([a-z0-9_]+)`)
	reAlterModifyAdd = regexp.MustCompile(`(?i)^ALTER\s+TABLE\s+([a-z0-9_]+)\s+(ADD|MODIFY)\s+COLUMN\s+([a-z0-9_]+)\s+(.+)$`)
)

func defaultCollationForCharset(charset string) string {
	switch strings.ToLower(charset) {
	case "ascii":
		return "ascii_general_ci"
	case "utf8mb4":
		return "utf8mb4_0900_ai_ci"
	default:
		return charset + "_general_ci"
	}
}

func charsetFromCollation(collation string) string {
	charset, _, _ := strings.Cut(strings.ToLower(collation), "_")
	return charset
}

func parseColumnCollation(def string, tableDefault columnCollation) columnCollation {
	out := tableDefault
	if m := reColumnCharset.FindStringSubmatch(def); len(m) == 2 {
		out.charset = strings.ToLower(m[1])
		out.collation = defaultCollationForCharset(out.charset)
	}
	if m := reColumnCollate.FindStringSubmatch(def); len(m) == 2 {
		out.collation = strings.ToLower(m[1])
		out.charset = charsetFromCollation(out.collation)
	}
	return out
}

func parseMySQLFinalCollations(t *testing.T) map[string]map[string]columnCollation {
	t.Helper()
	statements, _, _, err := schema.Definition("mysql")
	if err != nil {
		t.Fatal(err)
	}
	tableDefaults := map[string]columnCollation{}
	result := map[string]map[string]columnCollation{}
	for _, stmt := range statements {
		switch {
		case strings.HasPrefix(stmt, "CREATE TABLE IF NOT EXISTS "):
			lines := strings.Split(stmt, "\n")
			table := strings.Fields(lines[0])[5]
			footer := lines[len(lines)-1]
			def := columnCollation{charset: "utf8mb4", collation: "utf8mb4_0900_ai_ci"}
			if m := reTableCharset.FindStringSubmatch(footer); len(m) == 2 {
				def.charset = strings.ToLower(m[1])
				def.collation = defaultCollationForCharset(def.charset)
			}
			if m := reTableCollate.FindStringSubmatch(footer); len(m) == 2 {
				def.collation = strings.ToLower(m[1])
				def.charset = charsetFromCollation(def.collation)
			}
			tableDefaults[table] = def
			cols := map[string]columnCollation{}
			for _, raw := range lines[1 : len(lines)-1] {
				line := strings.TrimSpace(raw)
				fields := strings.Fields(line)
				if len(fields) < 2 {
					continue
				}
				name := fields[0]
				if name == "PRIMARY" || name == "UNIQUE" || name == "KEY" || name == "CONSTRAINT" || name == "CHECK" {
					continue
				}
				cols[name] = parseColumnCollation(line, def)
			}
			result[table] = cols
		case strings.HasPrefix(stmt, "ALTER TABLE "):
			m := reAlterModifyAdd.FindStringSubmatch(stmt)
			if len(m) != 5 {
				t.Fatalf("unparsed ALTER TABLE statement: %s", stmt)
			}
			table, col, colDef := m[1], m[3], m[4]
			cols, ok := result[table]
			if !ok {
				t.Fatalf("ALTER TABLE references unknown table %s", table)
			}
			cols[col] = parseColumnCollation(colDef, tableDefaults[table])
		}
	}
	return result
}

// TestMySQLFinalSchemaJoinColumnsHaveAlignedCharsetAndCollation 断言最终 MySQL 结构下
// 所有跨表联查键的字符集与排序规则完全一致，避免隐式转码导致索引失效（#1739）。
func TestMySQLFinalSchemaJoinColumnsHaveAlignedCharsetAndCollation(t *testing.T) {
	cols := parseMySQLFinalCollations(t)

	type colRef struct{ table, column string }
	assertGroup := func(name string, want columnCollation, refs ...colRef) {
		t.Helper()
		for _, ref := range refs {
			tableCols, ok := cols[ref.table]
			if !ok {
				t.Fatalf("%s: missing table %s", name, ref.table)
			}
			got, ok := tableCols[ref.column]
			if !ok {
				t.Fatalf("%s: missing column %s.%s", name, ref.table, ref.column)
			}
			if got != want {
				t.Fatalf("%s: %s.%s has (%s, %s), want (%s, %s)", name, ref.table, ref.column, got.charset, got.collation, want.charset, want.collation)
			}
		}
	}

	asciiBin := columnCollation{charset: "ascii", collation: "ascii_bin"}
	utf8mb4Bin := columnCollation{charset: "utf8mb4", collation: "utf8mb4_bin"}

	assertGroup("client_id", asciiBin,
		colRef{"pulse_clients", "id"},
		colRef{"pulse_batches", "client_id"},
		colRef{"pulse_projects", "client_id"},
		colRef{"pulse_session_sources", "client_id"},
		colRef{"pulse_quota_observations", "client_id"},
		colRef{"pulse_reset_credits", "client_id"},
		colRef{"pulse_device_status", "client_id"},
		colRef{"pulse_account_bindings", "client_id"},
		colRef{"pulse_snapshot_chunks", "client_id"},
		colRef{"pulse_device_sync", "client_id"},
		colRef{"pulse_session_capsules", "client_id"},
		colRef{"pulse_account_token_sources", "client_id"},
		colRef{"pulse_account_token_periods", "client_id"},
		colRef{"pulse_publication_jobs", "client_id"},
		colRef{"pulse_paid_credits", "client_id"},
		colRef{"pulse_machine_usage_sources", "client_id"},
	)

	assertGroup("session_key", asciiBin,
		colRef{"pulse_sessions", "id"},
		colRef{"pulse_session_sources", "session_key"},
		colRef{"pulse_session_canonical", "session_key"},
		colRef{"pulse_invocations", "session_key"},
		colRef{"pulse_session_capsules", "session_key"},
		colRef{"pulse_session_publications", "session_key"},
		colRef{"pulse_usage_versions", "session_key"},
		colRef{"pulse_machine_usage_sources", "session_key"},
		colRef{"pulse_retired_versions", "session_key"},
	)

	assertGroup("source_and_capsule_id", asciiBin,
		colRef{"pulse_session_sources", "id"},
		colRef{"pulse_sessions", "canonical_source_id"},
		colRef{"pulse_snapshot_chunks", "source_key"},
		colRef{"pulse_session_capsules", "id"},
		colRef{"pulse_publication_jobs", "source_key"},
		colRef{"pulse_machine_usage_sources", "source_id"},
	)

	assertGroup("account_key", asciiBin,
		colRef{"pulse_accounts", "id"},
		colRef{"pulse_quota_observations", "account_key"},
		colRef{"pulse_reset_credits", "account_key"},
		colRef{"pulse_account_bindings", "account_key"},
		colRef{"pulse_account_settings", "account_key"},
		colRef{"pulse_account_token_facts", "account_key"},
		colRef{"pulse_account_token_periods", "account_key"},
		colRef{"pulse_paid_credits", "account_key"},
	)

	assertGroup("contribution_and_token_fact_id", asciiBin,
		colRef{"pulse_usage_versions", "contribution_id"},
		colRef{"pulse_account_token_facts", "id"},
		colRef{"pulse_account_token_sources", "fact_id"},
	)

	assertGroup("generation_and_payload_keys", asciiBin,
		colRef{"pulse_usage_versions", "generation"},
		colRef{"pulse_session_publications", "generation"},
		colRef{"pulse_payload_owners", "id"},
		colRef{"pulse_payload_owners", "payload_key"},
		colRef{"pulse_payload_parts", "payload_key"},
		colRef{"pulse_retired_versions", "target_key"},
	)

	assertGroup("project_and_observation_keys", asciiBin,
		colRef{"pulse_projects", "id"},
		colRef{"pulse_projects", "group_id"},
		colRef{"pulse_sessions", "project_id"},
		colRef{"pulse_machine_usage_sources", "project_id"},
		colRef{"pulse_quota_observations", "id"},
		colRef{"pulse_retired_observations", "id"},
	)

	assertGroup("provider", utf8mb4Bin,
		colRef{"pulse_projects", "provider"},
		colRef{"pulse_sessions", "provider"},
		colRef{"pulse_accounts", "provider"},
		colRef{"pulse_quota_observations", "provider"},
		colRef{"pulse_reset_credits", "provider"},
		colRef{"pulse_device_status", "provider"},
		colRef{"pulse_account_bindings", "provider"},
		colRef{"pulse_device_sync", "provider"},
		colRef{"pulse_account_token_facts", "provider"},
		colRef{"pulse_account_token_periods", "provider"},
		colRef{"pulse_paid_credits", "provider"},
		colRef{"pulse_machine_usage_sources", "provider"},
	)
}

func TestReleasedSQLBytesRemainImmutable(t *testing.T) {
	base := filepath.Join("..", "..", "..", "..", "docs", "sqls", "schema")
	cutover, err := os.ReadFile(filepath.Join(base, "v9_usage_cutover.sql"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"mysql":  "2c267679ea270287ed691a9315e6921e33d8011a2da8c14f2fff35c7257b464f",
		"sqlite": "ca49f8facf10578de111d673cce9149d3f95bfbbbed84b2846e69d22f9651148",
	}
	for driver, expected := range want {
		var buf []byte
		for _, prefix := range []string{"center", "v3", "v4", "v5", "v6", "v7", "v8", "v10"} {
			b, err := os.ReadFile(filepath.Join(base, prefix+"_"+driver+".sql"))
			if err != nil {
				t.Fatal(err)
			}
			buf = append(buf, b...)
		}
		sum := sha256.Sum256(append(buf, cutover...))
		if got := hex.EncodeToString(sum[:]); got != expected {
			t.Fatalf("released %s v1..v10 SQL bytes changed: got %s want %s", driver, got, expected)
		}
	}
}
