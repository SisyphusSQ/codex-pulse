package schema_repo

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/server/docs/sqls/schema"
)

// TestMySQLFinalSchemaJoinColumnsHaveAlignedCharsetAndCollation 断言最终 MySQL 结构下
// 所有跨表联查键的字符集与排序规则完全一致，避免隐式转码导致索引失效（#1739）。
func TestMySQLFinalSchemaJoinColumnsHaveAlignedCharsetAndCollation(t *testing.T) {
	statements, _, _, err := schema.Definition("mysql")
	if err != nil {
		t.Fatal(err)
	}
	cols := make(map[string]map[string]mysqlColumn)
	for _, stmt := range statements {
		if strings.HasPrefix(stmt, "CREATE TABLE IF NOT EXISTS ") {
			table := mysqlDefinition(stmt)
			cols[table.name] = table.columns
		}
	}

	type colRef struct{ table, column string }
	assertGroup := func(name string, want string, refs ...colRef) {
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
			if got.collation != want {
				t.Fatalf("%s: %s.%s has %s, want %s", name, ref.table, ref.column, got.collation, want)
			}
		}
	}

	const utf8mb4Bin = "utf8mb4_bin"

	assertGroup("client_id", utf8mb4Bin,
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

	assertGroup("session_key", utf8mb4Bin,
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

	assertGroup("source_and_capsule_id", utf8mb4Bin,
		colRef{"pulse_session_sources", "id"},
		colRef{"pulse_sessions", "canonical_source_id"},
		colRef{"pulse_snapshot_chunks", "source_key"},
		colRef{"pulse_session_capsules", "id"},
		colRef{"pulse_publication_jobs", "source_key"},
		colRef{"pulse_machine_usage_sources", "source_id"},
	)

	assertGroup("account_key", utf8mb4Bin,
		colRef{"pulse_accounts", "id"},
		colRef{"pulse_quota_observations", "account_key"},
		colRef{"pulse_reset_credits", "account_key"},
		colRef{"pulse_account_bindings", "account_key"},
		colRef{"pulse_account_settings", "account_key"},
		colRef{"pulse_account_token_facts", "account_key"},
		colRef{"pulse_account_token_periods", "account_key"},
		colRef{"pulse_paid_credits", "account_key"},
	)

	assertGroup("contribution_and_token_fact_id", utf8mb4Bin,
		colRef{"pulse_usage_versions", "contribution_id"},
		colRef{"pulse_account_token_facts", "id"},
		colRef{"pulse_account_token_sources", "fact_id"},
	)

	assertGroup("generation_and_payload_keys", utf8mb4Bin,
		colRef{"pulse_usage_versions", "generation"},
		colRef{"pulse_session_publications", "generation"},
		colRef{"pulse_payload_owners", "id"},
		colRef{"pulse_payload_owners", "payload_key"},
		colRef{"pulse_payload_parts", "payload_key"},
		colRef{"pulse_retired_versions", "target_key"},
	)

	assertGroup("project_and_observation_keys", utf8mb4Bin,
		colRef{"pulse_projects", "id"},
		colRef{"pulse_projects", "group_id"},
		colRef{"pulse_sessions", "project_id"},
		colRef{"pulse_machine_usage_sources", "project_id"},
		colRef{"pulse_quota_observations", "id"},
		colRef{"pulse_retired_observations", "id"},
	)

	assertGroup("local_scope", utf8mb4Bin,
		colRef{"pulse_quota_observations", "local_scope"},
		colRef{"pulse_quota_observations", "association_scope"},
		colRef{"pulse_account_bindings", "local_scope"},
		colRef{"pulse_reset_credits", "local_scope"},
		colRef{"pulse_paid_credits", "local_scope"},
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
		"mysql":  "5463aa3ced4fee4ae72e1c495fcf40be3e6bbc8833dd1bc0722fca5780e1e152",
		"sqlite": "f7606bcfdac976c0a2b7bffee1e55cb81d91b672220119ee3c90e162a6638b3a",
	}
	for driver, expected := range want {
		var buf []byte
		for _, prefix := range []string{"center", "v3", "v4", "v5", "v6", "v7", "v8", "v10", "v11"} {
			b, err := os.ReadFile(filepath.Join(base, prefix+"_"+driver+".sql"))
			if err != nil {
				t.Fatal(err)
			}
			buf = append(buf, b...)
		}
		sum := sha256.Sum256(append(buf, cutover...))
		if got := hex.EncodeToString(sum[:]); got != expected {
			t.Fatalf("released %s v1..v11 SQL bytes changed: got %s want %s", driver, got, expected)
		}
	}
}
