package schema_repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/server/docs/sqls/schema"
)

// 只解析仓库受控的 CREATE TABLE，每个字段和表内索引占一行。
type mysqlColumn struct {
	definition string
	sqlType    string
	collation  string
	notNull    bool
}

type mysqlTable struct {
	name      string
	create    string
	collation string
	order     []string
	columns   map[string]mysqlColumn
	indexes   map[string]mysqlIndex
	checks    map[string]mysqlCheck
}

type mysqlIndex struct {
	columns []string
	unique  bool
}

func mysqlDefinition(ddl string) mysqlTable {
	lines := strings.Split(ddl, "\n")
	head := strings.Fields(lines[0])
	table := mysqlTable{name: head[5], create: ddl, columns: make(map[string]mysqlColumn), indexes: make(map[string]mysqlIndex), checks: make(map[string]mysqlCheck)}
	for _, raw := range lines[1 : len(lines)-1] {
		line := strings.TrimSuffix(strings.TrimSpace(raw), ",")
		fields := strings.Fields(line)
		var index string
		switch fields[0] {
		case "CONSTRAINT":
			if clause, ok := strings.CutPrefix(line, "CONSTRAINT "+fields[1]+" CHECK "); ok {
				table.checks[fields[1]] = mysqlCheck{clause: clause, enforced: true}
			}
			continue
		case "CHECK":
			continue
		case "KEY":
			index = fields[1]
		case "UNIQUE":
			index = fields[2]
		case "PRIMARY":
			index = "PRIMARY"
		default:
			definition, _, _ := strings.Cut(line, " COMMENT ")
			column := mysqlColumn{definition: line, sqlType: strings.ToLower(fields[1]), notNull: strings.Contains(definition, " NOT NULL")}
			if len(fields) > 3 && fields[2] == "COLLATE" {
				column.collation = fields[3]
			}
			table.columns[fields[0]] = column
			table.order = append(table.order, fields[0])
			continue
		}
		_, tail, _ := strings.Cut(line, "(")
		key := mysqlIndex{unique: fields[0] != "KEY"}
		for name := range strings.SplitSeq(strings.TrimSuffix(tail, ")"), ",") {
			key.columns = append(key.columns, strings.TrimSpace(name))
		}
		table.indexes[index] = key
	}
	_, tail, _ := strings.Cut(lines[len(lines)-1], "COLLATE=")
	table.collation = strings.Fields(tail)[0]
	return table
}

func (s *Schema) readMySQLTables(ctx context.Context, names []string) (map[string]mysqlTable, error) {
	db := s.engine.DB(ctx)
	type columnRow struct{ Tbl, Name, SQLType, Collation, TableCollation, IsNullable string }
	var columns []columnRow
	err := db.Raw(`SELECT c.table_name AS tbl, c.column_name AS name,
		CASE WHEN c.data_type IN ('char','varchar') THEN CONCAT(c.data_type,'(',c.character_maximum_length,')') ELSE c.data_type END AS sql_type,
		COALESCE(c.collation_name,'') AS collation, t.table_collation AS table_collation, c.is_nullable
		FROM information_schema.columns c JOIN information_schema.tables t
		ON t.table_schema=c.table_schema AND t.table_name=c.table_name
		WHERE c.table_schema=DATABASE() AND c.table_name IN ?`, names).Scan(&columns).Error
	if err != nil {
		return nil, fmt.Errorf("inspect MySQL columns: %w", err)
	}
	tables := make(map[string]mysqlTable)
	for _, row := range columns {
		t, ok := tables[row.Tbl]
		if !ok {
			t = mysqlTable{name: row.Tbl, collation: row.TableCollation, columns: make(map[string]mysqlColumn), indexes: make(map[string]mysqlIndex), checks: make(map[string]mysqlCheck)}
			tables[row.Tbl] = t
		}
		t.columns[row.Name] = mysqlColumn{sqlType: strings.ToLower(row.SQLType), collation: row.Collation, notNull: strings.EqualFold(row.IsNullable, "NO")}
	}
	var keys []struct {
		Tbl, Idx, Name string
		NonUnique      int
	}
	err = db.Raw(`SELECT table_name AS tbl, index_name AS idx, non_unique,
		CASE WHEN sub_part IS NOT NULL THEN CONCAT(column_name,'(',sub_part,')') ELSE COALESCE(column_name,'') END AS name
		FROM information_schema.statistics WHERE table_schema=DATABASE() AND table_name IN ?
		ORDER BY table_name,index_name,seq_in_index`, names).Scan(&keys).Error
	if err != nil {
		return nil, fmt.Errorf("inspect MySQL indexes: %w", err)
	}
	for _, row := range keys {
		t, ok := tables[row.Tbl]
		if !ok {
			return nil, fmt.Errorf("%w: index on missing table %s", ErrSchemaIncompatible, row.Tbl)
		}
		key := t.indexes[row.Idx]
		key.unique = row.NonUnique == 0
		key.columns = append(key.columns, row.Name)
		t.indexes[row.Idx] = key
	}
	var checks []struct{ Tbl, Name, Clause, Enforced string }
	err = db.Raw(`SELECT tc.table_name AS tbl,tc.constraint_name AS name,cc.check_clause AS clause,tc.enforced
		FROM information_schema.table_constraints tc JOIN information_schema.check_constraints cc
		ON cc.constraint_schema=tc.constraint_schema AND cc.constraint_name=tc.constraint_name
		WHERE tc.table_schema=DATABASE() AND tc.constraint_type='CHECK' AND tc.table_name IN ?`, names).Scan(&checks).Error
	if err != nil {
		return nil, fmt.Errorf("inspect MySQL check constraints: %w", err)
	}
	for _, row := range checks {
		if t, ok := tables[row.Tbl]; ok {
			t.checks[row.Name] = mysqlCheck{clause: row.Clause, enforced: strings.EqualFold(row.Enforced, "YES")}
		}
	}
	return tables, nil
}

type uniqueCheck struct{ table, index, query string }

// GORM 的 GetIndexes 仅返回列名；独立索引也要核对 metadata 中的前缀长度。
func checkExistingQueryIndexes(statements []string, actual map[string]mysqlTable) error {
	for _, ddl := range statements {
		if !strings.HasPrefix(ddl, "CREATE INDEX idx_") {
			continue
		}
		name, table, columns, err := queryIndexDefinition(ddl)
		if err != nil {
			return err
		}
		if index, ok := actual[table].indexes[name]; ok && (index.unique || !slices.Equal(columns, index.columns)) {
			return fmt.Errorf("%w: query index %s.%s", ErrSchemaIncompatible, table, name)
		}
	}
	return nil
}

// planMySQLTable 先核对实际键并为将改变比较规则的完整唯一键生成冲突检查。
func planMySQLTable(want, actual mysqlTable, previous []string, version int64) ([]string, []uniqueCheck, error) {
	for name, index := range actual.indexes {
		if _, known := want.indexes[name]; index.unique && !known {
			return nil, nil, fmt.Errorf("%w: unexpected unique index %s.%s", ErrSchemaIncompatible, want.name, name)
		}
	}
	var checks []uniqueCheck
	for index, key := range want.indexes {
		old := actual.indexes[index]
		if key.unique != old.unique || !slices.Equal(old.columns, key.columns) {
			return nil, nil, fmt.Errorf("%w: index %s.%s", ErrSchemaIncompatible, want.name, index)
		}
		if !key.unique {
			continue
		}
		changed := false
		var groups, notNull []string
		for _, name := range key.columns {
			col := want.columns[name]
			expr := name
			if col.collation != "" && actual.columns[name].collation != col.collation {
				expr = fmt.Sprintf("CONVERT(%s USING utf8mb4) COLLATE %s", name, col.collation)
				changed = true
			}
			groups = append(groups, expr)
			notNull = append(notNull, name+" IS NOT NULL")
		}
		if changed {
			query := "SELECT EXISTS(SELECT 1 FROM " + want.name + " WHERE " + strings.Join(notNull, " AND ") + " GROUP BY " + strings.Join(groups, ",") + " HAVING COUNT(*)>1)"
			checks = append(checks, uniqueCheck{want.name, index, query})
		}
	}
	alter := "ALTER TABLE " + want.name + " "
	var ddl, changes, modified []string
	if actual.collation != want.collation {
		// seekdb 1.2 的表选项和列变更必须分别执行。
		ddl = append(ddl, alter+"DEFAULT CHARACTER SET utf8mb4 COLLATE "+want.collation)
	}
	for name := range actual.columns {
		if _, ok := want.columns[name]; !ok {
			return nil, nil, fmt.Errorf("%w: unexpected column %s.%s", ErrSchemaIncompatible, want.name, name)
		}
	}
	for _, name := range want.order {
		col := want.columns[name]
		old, exists := actual.columns[name]
		if !exists {
			if slices.Contains(previous, name) {
				return nil, nil, fmt.Errorf("%w: missing column %s.%s", ErrSchemaIncompatible, want.name, name)
			}
			changes = append(changes, "ADD COLUMN "+col.definition)
			continue
		}
		if col.collation == "" {
			continue
		}
		if old.notNull != col.notNull {
			return nil, nil, fmt.Errorf("%w: nullability of %s.%s", ErrSchemaIncompatible, want.name, name)
		}
		if old.sqlType != col.sqlType {
			// v11 将这两个 provider 从 VARCHAR(16) 扩宽到 VARCHAR(32)。
			if version >= 11 || name != "provider" || (want.name != "pulse_account_token_facts" && want.name != "pulse_account_token_periods") || old.sqlType != "varchar(16)" || col.sqlType != "varchar(32)" {
				return nil, nil, fmt.Errorf("%w: type of %s.%s", ErrSchemaIncompatible, want.name, name)
			}
		} else if old.collation == col.collation {
			continue
		}
		changes = append(changes, "MODIFY COLUMN "+col.definition)
		modified = append(modified, name)
	}
	drop, restore, err := planMySQLChecks(want, actual, modified, version)
	if err != nil {
		return nil, nil, err
	}
	ddl = append(ddl, drop...)
	if len(changes) != 0 {
		ddl = append(ddl, alter+strings.Join(changes, ", "))
	}
	ddl = append(ddl, restore...)
	if len(ddl) == 0 {
		return nil, nil, nil
	}
	if version == 0 || version == schema.Version {
		return nil, nil, fmt.Errorf("%w: column or collation in %s", ErrSchemaIncompatible, want.name)
	}
	return ddl, checks, nil
}

// mysqlStructure 对空库、已登记旧库及当前版本使用同一份建表定义。
// 所有受影响的唯一键预检通过后才执行 DDL；部分完成时按实物续行。
func (s *Schema) mysqlStructure(ctx context.Context, statements []string, version int64) error {
	retained, err := schema.RetainedMySQLUsage()
	if err != nil {
		return err
	}
	var names []string
	var tables []mysqlTable
	for _, ddl := range append(slices.Clone(statements), retained) {
		if strings.HasPrefix(ddl, "CREATE TABLE IF NOT EXISTS ") {
			t := mysqlDefinition(ddl)
			tables = append(tables, t)
			names = append(names, t.name)
		}
	}
	actual, err := s.readMySQLTables(ctx, names)
	if err != nil {
		return err
	}
	if err := checkExistingQueryIndexes(statements, actual); err != nil {
		return err
	}
	var previous map[string][]string
	if version > 0 && version < schema.Version {
		previous, err = schema.PreviousMySQLColumns(version)
		if err != nil {
			return err
		}
	}
	var migrations []string
	var preflight []uniqueCheck
	for _, table := range tables {
		have, exists := actual[table.name]
		if !exists {
			if table.name == "pulse_usage" && (version == 0 || version >= 9) {
				continue
			}
			if previous[table.name] != nil || version == schema.Version {
				return fmt.Errorf("%w: missing table %s", ErrSchemaIncompatible, table.name)
			}
			migrations = append(migrations, table.create)
			continue
		}
		changes, checks, err := planMySQLTable(table, have, previous[table.name], version)
		if err != nil {
			return err
		}
		migrations = append(migrations, changes...)
		preflight = append(preflight, checks...)
	}
	db := s.engine.DB(ctx)
	for _, check := range preflight {
		var conflict bool
		if err := db.Raw(check.query).Row().Scan(&conflict); err != nil {
			return fmt.Errorf("inspect key %s.%s: %w", check.table, check.index, err)
		}
		if conflict {
			return fmt.Errorf("%w: colliding values for %s.%s", ErrSchemaIncompatible, check.table, check.index)
		}
	}
	for _, ddl := range migrations {
		if err := db.Exec(ddl).Error; err != nil {
			return fmt.Errorf("prepare MySQL schema: %w", err)
		}
	}
	return nil
}
