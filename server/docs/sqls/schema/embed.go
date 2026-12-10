// Package schema 提供运行时使用的唯一 SQL 结构事实源。
package schema

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// Version 只在已交付结构发生有意升级时递增。
const Version int64 = 15

//go:embed *_mysql.sql *_sqlite.sql
var files embed.FS

//go:embed v9_usage_cutover.sql
var usageCutover string

// UsageCutoverStatements 仅用于已有中心，和版本标记在同一事务中执行。
func UsageCutoverStatements() []string {
	var statements []string
	for statement := range strings.SplitSeq(usageCutover, ";") {
		if statement = strings.TrimSpace(statement); statement != "" {
			statements = append(statements, statement)
		}
	}
	return statements
}

// Definition 返回受控 dialect 的建库 SQL、摘要与字段清单。
func Definition(driver string) ([]string, string, map[string][]string, error) {
	var content []byte
	var err error
	switch driver {
	case "mysql":
		content, err = files.ReadFile("v12_mysql.sql")
	case "sqlite":
		content, err = legacyContent(driver, 11)
	default:
		return nil, "", nil, fmt.Errorf("unsupported schema driver")
	}
	if err != nil {
		return nil, "", nil, err
	}
	addition, err := files.ReadFile("v13_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	lineage, err := files.ReadFile("v14_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	prefix, _, ok := strings.Cut(string(lineage), "CREATE TABLE IF NOT EXISTS pulse_codex_usage_corrections (")
	if !ok {
		return nil, "", nil, fmt.Errorf("missing correction ledger definition")
	}
	owned, err := files.ReadFile("v15_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, prefix...)
	content = append(content, owned...)
	statements, columns := parseDefinition(content)
	delete(columns, "pulse_usage")
	statements = slices.DeleteFunc(statements, func(statement string) bool {
		return strings.HasPrefix(statement, "CREATE TABLE IF NOT EXISTS pulse_usage (") ||
			strings.HasPrefix(statement, "CREATE UNIQUE INDEX IF NOT EXISTS unq_usage_position ON pulse_usage ") ||
			strings.HasPrefix(statement, "CREATE INDEX IF NOT EXISTS idx_usage_time ON pulse_usage ")
	})
	if driver == "mysql" {
		retained, err := files.ReadFile("v12_retained_usage_mysql.sql")
		if err != nil {
			return nil, "", nil, err
		}
		content = append(content, retained...)
	}
	sum := sha256.Sum256(append(content, usageCutover...))
	return statements, hex.EncodeToString(sum[:]), columns, nil
}

// PreviousMySQLColumns 返回已登记旧版本应存在的表、列；旧 SQL 仅用于识别，不在目标库执行。
func PreviousMySQLColumns(version int64) (map[string][]string, error) {
	content, err := legacyContent("mysql", version)
	if version >= 12 {
		content, err = files.ReadFile("v12_mysql.sql")
	}
	if err != nil {
		return nil, err
	}
	if version >= 13 {
		extra, e := files.ReadFile("v13_mysql.sql")
		if e != nil {
			return nil, e
		}
		content = append(content, extra...)
	}
	if version >= 14 {
		v, e := files.ReadFile("v14_mysql.sql")
		if e != nil {
			return nil, e
		}
		content = append(content, v...)
	}
	_, columns := parseDefinition(content)
	if version == 1 {
		delete(columns, "pulse_account_settings")
	}
	return columns, nil
}

// RetainedMySQLUsage 返回仅在已有库中保留的旧用量表的目标定义。
func RetainedMySQLUsage() (string, error) {
	content, err := files.ReadFile("v12_retained_usage_mysql.sql")
	if err != nil {
		return "", err
	}
	statements, _ := parseDefinition(content)
	return statements[0], nil
}

func legacyContent(driver string, version int64) ([]byte, error) {
	content, err := files.ReadFile("center_" + driver + ".sql")
	if err != nil {
		return nil, err
	}
	for _, step := range []int64{3, 4, 5, 6, 7, 8, 10, 11} {
		if step > version {
			break
		}
		addition, err := files.ReadFile(fmt.Sprintf("v%d_%s.sql", step, driver))
		if err != nil {
			return nil, err
		}
		content = append(content, addition...)
	}
	return content, nil
}

func parseDefinition(content []byte) ([]string, map[string][]string) {
	var lines []string
	columns := make(map[string][]string)
	table := ""
	for line := range strings.SplitSeq(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		lines = append(lines, line)
		if strings.HasPrefix(line, "CREATE TABLE IF NOT EXISTS ") {
			table = strings.Fields(line)[5]
			columns[table] = nil
		} else if strings.HasPrefix(line, "ALTER TABLE ") {
			fields := strings.Fields(line)
			if len(fields) >= 6 && fields[3] == "ADD" && fields[4] == "COLUMN" {
				if !slices.Contains(columns[fields[2]], fields[5]) {
					columns[fields[2]] = append(columns[fields[2]], fields[5])
				}
			}
		} else if strings.HasPrefix(line, ")") {
			table = ""
		} else if table != "" {
			name := strings.Fields(line)[0]
			if name != "PRIMARY" && name != "UNIQUE" && name != "KEY" && name != "CONSTRAINT" && name != "CHECK" {
				columns[table] = append(columns[table], name)
			}
		}
	}
	var statements []string
	for statement := range strings.SplitSeq(strings.Join(lines, "\n"), ";") {
		statement = strings.TrimSpace(statement)
		if statement != "" {
			statements = append(statements, statement)
		}
	}
	return statements, columns
}
