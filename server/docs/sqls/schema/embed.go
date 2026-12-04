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
const Version int64 = 11

//go:embed center_mysql.sql center_sqlite.sql v3_mysql.sql v3_sqlite.sql v4_mysql.sql v4_sqlite.sql v5_mysql.sql v5_sqlite.sql v6_mysql.sql v6_sqlite.sql v7_mysql.sql v7_sqlite.sql v8_mysql.sql v8_sqlite.sql v10_mysql.sql v10_sqlite.sql v11_mysql.sql v11_sqlite.sql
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

// Definition 返回受控 dialect 的 SQL、摘要以及从 SQL 提取的表字段清单。
func Definition(driver string) ([]string, string, map[string][]string, error) {
	if driver != "mysql" && driver != "sqlite" {
		return nil, "", nil, fmt.Errorf("unsupported schema driver")
	}
	content, err := files.ReadFile("center_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	addition, err := files.ReadFile("v3_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v4_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v5_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v6_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v7_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v8_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v10_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)
	addition, err = files.ReadFile("v11_" + driver + ".sql")
	if err != nil {
		return nil, "", nil, err
	}
	content = append(content, addition...)

	sum := sha256.Sum256(append(content, usageCutover...))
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
	delete(columns, "pulse_usage")
	for statement := range strings.SplitSeq(strings.Join(lines, "\n"), ";") {
		statement = strings.TrimSpace(statement)
		// 已发布的旧 SQL 字节保留。新库只初始化当前用量结构。
		if strings.HasPrefix(statement, "CREATE TABLE IF NOT EXISTS pulse_usage (") ||
			strings.HasPrefix(statement, "CREATE UNIQUE INDEX IF NOT EXISTS unq_usage_position ON pulse_usage ") ||
			strings.HasPrefix(statement, "CREATE INDEX IF NOT EXISTS idx_usage_time ON pulse_usage ") {
			continue
		}
		if statement != "" {
			statements = append(statements, statement)
		}
	}
	return statements, hex.EncodeToString(sum[:]), columns, nil
}
