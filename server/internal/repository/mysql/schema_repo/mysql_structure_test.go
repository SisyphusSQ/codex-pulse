package schema_repo

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/SisyphusSQ/codex-pulse/server/docs/sqls/schema"
)

func TestV12MySQLBootstrapPreservesV11ColumnsAndUsesTwoCollations(t *testing.T) {
	statements, _, current, err := schema.Definition("mysql")
	if err != nil {
		t.Fatal(err)
	}
	prior, err := schema.PreviousMySQLColumns(11)
	if err != nil {
		t.Fatal(err)
	}
	delete(prior, "pulse_usage")
	if len(current) != len(prior)+3 {
		t.Fatalf("got %d tables, expected %d", len(current), len(prior))
	}
	counts := make(map[string]int)
	for _, ddl := range statements {
		if !strings.HasPrefix(ddl, "CREATE TABLE") {
			continue
		}
		table := mysqlDefinition(ddl)
		if table.name == "pulse_codex_usage_corrections" || table.name == "pulse_codex_spawn_edges" || table.name == "pulse_capacity_evidence" {
			continue
		}
		if !slices.Equal(slices.Sorted(slices.Values(current[table.name])), slices.Sorted(slices.Values(prior[table.name]))) {
			t.Fatalf("lost or added columns in %s", table.name)
		}
		for name, col := range table.columns {
			if strings.HasPrefix(col.sqlType, "char(") || strings.HasPrefix(col.sqlType, "varchar(") || col.sqlType == "longtext" {
				if col.collation != "utf8mb4_bin" && col.collation != "utf8mb4_unicode_ci" {
					t.Fatalf("missing v12 collation on %s.%s", table.name, name)
				}
				counts[col.collation]++
			}
		}
	}
	if counts["utf8mb4_bin"] != 111 || counts["utf8mb4_unicode_ci"] != 37 {
		t.Fatal(counts)
	}
}

func TestPlanMySQLTableInspectsCompleteKeysBeforeChangingCollations(t *testing.T) {
	const ddl = "CREATE TABLE IF NOT EXISTS pulse_test (\nclient_id CHAR(36) COLLATE utf8mb4_bin NOT NULL,\nname VARCHAR(64) COLLATE utf8mb4_unicode_ci NULL,\nPRIMARY KEY (client_id),\nUNIQUE KEY names (client_id, name)\n) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
	want := mysqlDefinition(ddl)
	actual := want
	actual.columns = maps.Clone(want.columns)
	actual.columns["name"] = mysqlColumn{sqlType: "varchar(64)", collation: "utf8mb4_0900_ai_ci"}
	changes, checks, err := planMySQLTable(want, actual, []string{"client_id", "name"}, 11)
	if err != nil || len(changes) != 1 || len(checks) != 1 || checks[0].index != "names" {
		t.Fatal(changes, checks, err)
	}
	for _, part := range []string{"client_id IS NOT NULL AND name IS NOT NULL", "GROUP BY client_id,CONVERT(name USING utf8mb4) COLLATE utf8mb4_unicode_ci", "HAVING COUNT(*)>1"} {
		if !strings.Contains(checks[0].query, part) {
			t.Fatalf("missing %q in %s", part, checks[0].query)
		}
	}
	if _, _, err := planMySQLTable(want, actual, nil, schema.Version); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatal("current schema drift accepted", err)
	}
	changes, checks, err = planMySQLTable(want, want, nil, 11)
	if err != nil || len(changes)+len(checks) != 0 {
		t.Fatal("already aligned table rewritten", err)
	}
	actual.columns["client_id"] = mysqlColumn{sqlType: "char(36)", collation: "ascii_bin"}
	if _, _, err := planMySQLTable(want, actual, nil, 11); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatal("implicit nullable-to-NOT-NULL conversion accepted", err)
	}
	actual.columns["client_id"] = want.columns["client_id"]
	actual.indexes = maps.Clone(want.indexes)
	actual.indexes["names"] = mysqlIndex{unique: true, columns: []string{"name(10)", "client_id"}}
	if _, _, err := planMySQLTable(want, actual, nil, 11); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatal("wrong prefix or column order accepted", err)
	}
}

func TestMySQLRetryAfterChangingTableDefault(t *testing.T) {
	const ddl = "CREATE TABLE IF NOT EXISTS pulse_test (\nid CHAR(36) COLLATE utf8mb4_bin NOT NULL,\nscope VARCHAR(64) COLLATE utf8mb4_bin NOT NULL,\nPRIMARY KEY (id)\n) DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci"
	want := mysqlDefinition(ddl)
	old := want
	old.collation = "utf8mb4_0900_ai_ci"
	old.columns = maps.Clone(want.columns)
	id, scope := old.columns["id"], old.columns["scope"]
	id.collation, scope.collation = "ascii_bin", old.collation
	old.columns["id"], old.columns["scope"] = id, scope
	changes, checks, err := planMySQLTable(want, old, want.order, 11)
	if err != nil || len(changes) != 2 || len(checks) != 1 ||
		strings.Contains(changes[0], "MODIFY") || !strings.Contains(changes[0], "DEFAULT CHARACTER SET") ||
		strings.Count(changes[1], "MODIFY COLUMN") != 2 {
		t.Fatalf("DDL for seekdb 1.2: changes=%v checks=%v err=%v", changes, checks, err)
	}
	old.collation = want.collation
	retry, checks, err := planMySQLTable(want, old, want.order, 11)
	if err != nil || !slices.Equal(retry, changes[1:]) || len(checks) != 1 {
		t.Fatalf("retry after table default: changes=%v checks=%v err=%v", retry, checks, err)
	}
}

func TestExistingQueryIndexRejectsStringPrefix(t *testing.T) {
	ddl := []string{"CREATE INDEX idx_publications_generation ON pulse_session_publications (generation)"}
	tables := map[string]mysqlTable{"pulse_session_publications": {indexes: map[string]mysqlIndex{
		"idx_publications_generation": {columns: []string{"generation(8)"}},
	}}}
	if err := checkExistingQueryIndexes(ddl, tables); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("short prefix treated as a full key: %v", err)
	}
}

func TestSubscriptionChecksResumeAtEachDDLBoundary(t *testing.T) {
	stmts, _, _, err := schema.Definition("mysql")
	if err != nil {
		t.Fatal(err)
	}
	var want mysqlTable
	for _, ddl := range stmts {
		if strings.HasPrefix(ddl, "CREATE TABLE IF NOT EXISTS pulse_account_settings (") {
			want = mysqlDefinition(ddl)
		}
	}
	const date = "chk_settings_date"
	const rev = "chk_settings_revision"
	if len(want.checks) != 2 {
		t.Fatal("expected two subscription checks", want.checks)
	}
	// seekdb 1.2 information_schema.check_constraints 的实际表达式形状。
	const observed = "(((`date_kind` = '') and (`renewal_day` is null) and (`membership_date` is null)) or ((`date_kind` = 'monthly_renewal') and (`renewal_day` is not null) and ((`renewal_day` >= 1) and (`renewal_day` <= 31)) and (`membership_date` is null)) or ((`date_kind` = 'membership_expiry') and (`renewal_day` is null) and (`membership_date` is not null)))"
	old := want
	old.columns, old.checks = maps.Clone(want.columns), maps.Clone(want.checks)
	old.checks[date] = mysqlCheck{clause: observed, enforced: true}
	old.checks[rev] = mysqlCheck{clause: "(`revision` > 0)", enforced: true}
	old.checks["custom_check"] = mysqlCheck{clause: "revision < 99", enforced: true}
	col := old.columns["date_kind"]
	col.collation = "utf8mb4_0900_ai_ci"
	old.columns["date_kind"] = col
	changes, _, err := planMySQLTable(want, old, want.order, 11)
	if err != nil || len(changes) != 3 || !strings.HasSuffix(changes[0], " DROP CHECK "+date) ||
		!strings.Contains(changes[1], " MODIFY COLUMN date_kind ") || !strings.HasSuffix(changes[2], "ADD CONSTRAINT "+date+" CHECK "+want.checks[date].clause) {
		t.Fatalf("wrong change to subscriptions: %v, %v", changes, err)
	}
	delete(old.checks, date)
	retry, _, err := planMySQLTable(want, old, want.order, 11)
	if err != nil || !slices.Equal(retry, changes[1:]) {
		t.Fatalf("after DROP CHECK: %v, %v", retry, err)
	}
	old.columns["date_kind"] = want.columns["date_kind"]
	retry, _, err = planMySQLTable(want, old, want.order, 11)
	if err != nil || !slices.Equal(retry, changes[2:]) {
		t.Fatalf("after MODIFY COLUMN: %v, %v", retry, err)
	}
	if _, _, err := planMySQLTable(want, old, want.order, schema.Version); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("v12 accepted missing date check: %v", err)
	}
	old.checks[date] = mysqlCheck{clause: observed, enforced: true}
	if ready, _, err := planMySQLTable(want, old, want.order, schema.Version); err != nil || len(ready) != 0 {
		t.Fatalf("restored seekdb check did not pass: %v, %v", ready, err)
	}
	const mysql84 = "(((`date_kind` = _utf8mb4\\'\\') and (`renewal_day` is null) and (`membership_date` is null)) or ((`date_kind` = _utf8mb4\\'monthly_renewal\\') and (`renewal_day` is not null) and (`renewal_day` between 1 and 31) and (`membership_date` is null)) or ((`date_kind` = _utf8mb4\\'membership_expiry\\') and (`renewal_day` is null) and (`membership_date` is not null)))"

	old.checks[date] = mysqlCheck{clause: mysql84, enforced: true}
	if ready, _, err := planMySQLTable(want, old, want.order, schema.Version); err != nil || len(ready) != 0 {
		t.Fatalf("MySQL 8.4 check did not pass: %v, %v", ready, err)
	}

	for _, bad := range []mysqlCheck{
		{clause: observed, enforced: false},
		{clause: strings.Replace(observed, "or ((", "and ((", 1), enforced: true},
	} {
		old.checks[date] = bad
		if _, _, err := planMySQLTable(want, old, want.order, schema.Version); !errors.Is(err, ErrSchemaIncompatible) {
			t.Fatalf("disabled or altered check accepted: %v", err)
		}
	}
}
