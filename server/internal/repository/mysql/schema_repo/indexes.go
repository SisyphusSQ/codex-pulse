package schema_repo

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/SisyphusSQ/codex-pulse/server/docs/sqls/schema"
)

func queryIndexDefinition(ddl string) (name string, table string, columns []string, err error) {
	head, tail, ok := strings.Cut(ddl, " (")
	words := strings.Fields(head)
	if !ok || len(words) != 5 || !strings.HasSuffix(tail, ")") {
		return "", "", nil, fmt.Errorf("invalid managed index definition")
	}
	return words[2], words[4], strings.Split(strings.TrimSuffix(tail, ")"), ","), nil
}

// queryIndexes 只解析仓库受控的独立 CREATE INDEX；SQL 仍是列序的唯一事实源。
func (s *Schema) queryIndexes(ctx context.Context, fromVersion int64) error {
	db := s.engine.DB(ctx)
	statements, _, _, err := schema.Definition(db.Dialector.Name())
	if err != nil {
		return err
	}
	for _, ddl := range statements {
		if !strings.HasPrefix(ddl, "CREATE INDEX idx_") {
			continue
		}
		name, table, columns, err := queryIndexDefinition(ddl)
		if err != nil {
			return err
		}
		create := fromVersion < 8 || (fromVersion < 10 && table == "pulse_machine_usage_sources") || (fromVersion < 11 && (table == "pulse_quota_observations" || table == "pulse_machine_usage_sources")) || (fromVersion < 13 && table == "pulse_capacity_evidence") || (fromVersion < 14 && table == "pulse_codex_spawn_edges")
		if create && !db.Migrator().HasIndex(table, name) {
			if err := db.Exec(ddl).Error; err != nil {
				return fmt.Errorf("create query index %s: %w", name, err)
			}
		}
		indexes, err := db.Migrator().GetIndexes(table)
		if err != nil {
			return fmt.Errorf("read query indexes: %w", err)
		}
		found := false
		for _, index := range indexes {
			if index.Name() == name {
				unique, known := index.Unique()
				found = known && !unique && slices.Equal(index.Columns(), columns)
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: query index %s", ErrSchemaIncompatible, name)
		}
	}
	return nil
}
