package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// SynchronousNormal is SQLite's numeric readback for PRAGMA synchronous=NORMAL.
const SynchronousNormal = 1

// TempStoreMemory is SQLite's numeric readback for PRAGMA temp_store=MEMORY.
const TempStoreMemory = 2

// ConnectionPragmas is the startup readback from one physical connection.
type ConnectionPragmas struct {
	JournalMode       string
	ForeignKeys       bool
	BusyTimeoutMillis int
	Synchronous       int
	QueryOnly         bool
	CacheSize         int
	TempStore         int
	MMapSizeBytes     int64
}

// PragmaSnapshot records the validated writer and reader connection settings.
type PragmaSnapshot struct {
	Writer ConnectionPragmas
	Reader ConnectionPragmas
}

func readPragmas(ctx context.Context, database *sql.DB) (ConnectionPragmas, error) {
	connection, err := database.Conn(ctx)
	if err != nil {
		return ConnectionPragmas{}, classifyError("acquire pragma connection", err)
	}
	defer connection.Close()

	var pragmas ConnectionPragmas
	var foreignKeys int
	var queryOnly int
	queries := []struct {
		name   string
		target any
	}{
		{name: "journal_mode", target: &pragmas.JournalMode},
		{name: "foreign_keys", target: &foreignKeys},
		{name: "busy_timeout", target: &pragmas.BusyTimeoutMillis},
		{name: "synchronous", target: &pragmas.Synchronous},
		{name: "query_only", target: &queryOnly},
		{name: "cache_size", target: &pragmas.CacheSize},
		{name: "temp_store", target: &pragmas.TempStore},
		{name: "mmap_size", target: &pragmas.MMapSizeBytes},
	}
	for _, query := range queries {
		if err := connection.QueryRowContext(ctx, "PRAGMA "+query.name).Scan(query.target); err != nil {
			return ConnectionPragmas{}, classifyError("read PRAGMA "+query.name, err)
		}
	}
	pragmas.JournalMode = strings.ToLower(pragmas.JournalMode)
	pragmas.ForeignKeys = foreignKeys == 1
	pragmas.QueryOnly = queryOnly == 1

	return pragmas, nil
}

func validatePragmas(role string, got ConnectionPragmas, config Config, queryOnly bool) error {
	wantBusyTimeout := int(config.BusyTimeout / time.Millisecond)
	switch {
	case got.JournalMode != "wal":
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("journal_mode=%q, want wal", got.JournalMode))
	case !got.ForeignKeys:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("foreign_keys=off, want on"))
	case got.BusyTimeoutMillis != wantBusyTimeout:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("busy_timeout=%d, want %d", got.BusyTimeoutMillis, wantBusyTimeout))
	case got.Synchronous != SynchronousNormal:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("synchronous=%d, want %d", got.Synchronous, SynchronousNormal))
	case got.QueryOnly != queryOnly:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("query_only=%t, want %t", got.QueryOnly, queryOnly))
	case got.CacheSize != defaultCacheSizeKiB:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("cache_size=%d, want %d", got.CacheSize, defaultCacheSizeKiB))
	case got.TempStore != TempStoreMemory:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("temp_store=%d, want %d", got.TempStore, TempStoreMemory))
	case got.MMapSizeBytes < 0:
		return newClassifiedError("validate "+role+" pragmas", ErrInvalidConfig, fmt.Errorf("mmap_size=%d, want non-negative", got.MMapSizeBytes))
	default:
		return nil
	}
}
