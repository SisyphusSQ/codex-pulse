package schema_repo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"go.uber.org/fx"

	"github.com/SisyphusSQ/codex-pulse/server/config"
	gormv2 "github.com/SisyphusSQ/codex-pulse/server/internal/lib/gorm"
	schema_do "github.com/SisyphusSQ/codex-pulse/server/internal/models/do/mysql/schema_do"
)

func openTestDatabase(t *testing.T, path string) (*Schema, *gormv2.Engine, *fx.App) {
	t.Helper()
	cfg, err := config.Load("../../../../config/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Database.Enabled = true
	cfg.Database.Driver = "sqlite"
	cfg.Database.Path = path
	var engine *gormv2.Engine
	app := fx.New(fx.NopLogger, fx.Supply(cfg), fx.Provide(gormv2.New), fx.Populate(&engine))
	if err := app.Err(); err != nil {
		t.Fatal(err)
	}
	if err := app.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return NewSchema(engine), engine, app
}

func TestSchemaExplicitInitReopenAndVersionRejection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "center.sqlite")
	s, engine, app := openTestDatabase(t, path)
	if err := s.Check(t.Context()); !errors.Is(err, ErrSchemaMissing) {
		t.Fatalf("missing schema = %v", err)
	}
	if err := s.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := s.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	if engine.DB(t.Context()).Migrator().HasTable("pulse_usage") {
		t.Fatal("fresh schema still creates the old usage table")
	}
	if err := s.Init(t.Context()); err != nil {
		t.Fatalf("reentrant init: %v", err)
	}
	var count int64
	if err := engine.DB(t.Context()).Model(&schema_do.SchemaVersion{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("markers=%d err=%v", count, err)
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatalf("private file = %v %v", stat, err)
	}
	if err := app.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	s, engine, _ = openTestDatabase(t, path)
	if err := s.Check(t.Context()); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	if err := engine.DB(t.Context()).Model(&schema_do.SchemaVersion{}).Where("id = ?", 1).Update("version", 99).Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Check(t.Context()); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("future schema = %v", err)
	}
	if err := s.Init(t.Context()); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("init must not downgrade = %v", err)
	}
}

func TestUnmarkedInitializationOnlyResumesEmptyTables(t *testing.T) {
	s, engine, _ := openTestDatabase(t, filepath.Join(t.TempDir(), "private", "center.sqlite"))
	ctx := t.Context()
	if err := s.Init(ctx); err != nil {
		t.Fatal(err)
	}
	db := engine.DB(ctx)
	for _, ddl := range []string{
		"DELETE FROM pulse_schema",
		"DROP TABLE pulse_retired_versions",
		"INSERT INTO pulse_batches(client_id,batch_id,digest,received_at_ms) VALUES('device','batch','digest',1)",
	} {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Migrate(ctx); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("unmarked facts accepted: %v", err)
	}
	if db.Migrator().HasTable("pulse_retired_versions") {
		t.Fatal("incomplete restore was modified")
	}
	var value string
	if err := db.Table("pulse_batches").Select("digest").Take(&value).Error; err != nil || value != "digest" {
		t.Fatalf("unmarked fact changed: %q, %v", value, err)
	}
	if err := db.Exec("DELETE FROM pulse_batches").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("empty bootstrap did not resume: %v", err)
	}
	if err := s.Check(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSQLiteTransactionRollbackAndUniqueness(t *testing.T) {
	s, engine, _ := openTestDatabase(t, filepath.Join(t.TempDir(), "private", "center.sqlite"))
	if err := s.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	failure := errors.New("abort batch")
	err := engine.Transaction(t.Context(), func(ctx context.Context) error {
		if err := engine.DB(ctx).Exec("INSERT INTO pulse_batches(client_id,batch_id,digest,received_at_ms) VALUES(?,?,?,?)", "device", "batch", "digest", 1).Error; err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	var count int64
	if err := engine.DB(t.Context()).Table("pulse_batches").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rollback count=%d err=%v", count, err)
	}
	insert := func() error {
		return engine.DB(t.Context()).Exec("INSERT INTO pulse_batches(client_id,batch_id,digest,received_at_ms) VALUES(?,?,?,?)", "device", "batch", "digest", 1).Error
	}
	if err := insert(); err != nil {
		t.Fatal(err)
	}
	if err := insert(); err == nil {
		t.Fatal("duplicate batch accepted")
	}
	var foreignKeys int
	if err := engine.DB(t.Context()).Raw("PRAGMA foreign_keys").Scan(&foreignKeys).Error; err != nil || foreignKeys != 1 {
		t.Fatalf("foreign keys=%d err=%v", foreignKeys, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := s.Init(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled init=%v", err)
	}
}

func TestSchemaRejectsMissingColumnsWithoutRepairingThem(t *testing.T) {
	s, engine, _ := openTestDatabase(t, filepath.Join(t.TempDir(), "private", "center.sqlite"))
	if err := s.Init(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := engine.DB(t.Context()).Exec("ALTER TABLE pulse_clients DROP COLUMN origin").Error; err != nil {
		t.Fatal(err)
	}
	if err := s.Check(t.Context()); !errors.Is(err, ErrSchemaIncompatible) {
		t.Fatalf("structural drift=%v", err)
	}
}
