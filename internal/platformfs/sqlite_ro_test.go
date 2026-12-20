package platformfs

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenReadOnlySQLiteAndWALSignature(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "source.db")

	if _, ok := SQLiteWALSignature(dbPath); ok {
		t.Fatal("SQLiteWALSignature(missing) = ok, want false")
	}
	if _, err := PinSourceDatabase("relative.db"); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("PinSourceDatabase(relative) = %v, want ErrUnsafe", err)
	}
	if _, err := PinSourceDatabase(dir); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("PinSourceDatabase(dir) = %v, want ErrUnsafe", err)
	}

	writer, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open(writer) error = %v", err)
	}
	defer writer.Close()
	if _, err := writer.Exec(`PRAGMA journal_mode=WAL; CREATE TABLE sample(ID INTEGER PRIMARY KEY, Name TEXT); INSERT INTO sample VALUES (1, 'ok');`); err != nil {
		t.Fatalf("seed db error = %v", err)
	}

	sig1, ok := SQLiteWALSignature(dbPath)
	if !ok || sig1 == "" {
		t.Fatalf("SQLiteWALSignature() = %q, %v", sig1, ok)
	}

	ctx := context.Background()
	pinned, tx, err := OpenReadOnlySQLite(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenReadOnlySQLite() error = %v", err)
	}
	defer func() {
		_ = tx.Rollback()
		_ = pinned.Close()
	}()

	if !HasColumns(ctx, tx, "sample", "id", "NAME") {
		t.Fatal("HasColumns(sample, id, NAME) = false, want true")
	}
	if HasColumns(ctx, tx, "sample", "missing_col") {
		t.Fatal("HasColumns(sample, missing_col) = true, want false")
	}

	var name string
	if err := tx.QueryRowContext(ctx, `SELECT Name FROM sample WHERE ID = 1`).Scan(&name); err != nil || name != "ok" {
		t.Fatalf("query read-only tx = %q, %v", name, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO sample VALUES (2, 'bad')`); err == nil {
		t.Fatal("read-only tx unexpectedly allowed write")
	}
	if err := os.Symlink(dbPath, filepath.Join(dir, "link.db")); err == nil {
		if _, err := PinSourceDatabase(filepath.Join(dir, "link.db")); !errors.Is(err, ErrUnsafe) {
			t.Fatalf("PinSourceDatabase(symlink) = %v, want ErrUnsafe", err)
		}
	}
}

func TestSQLiteWALSignatureIgnoresOnlyEmptyCompanion(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "source.db")
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	signature := func() string {
		t.Helper()
		s, ok := SQLiteWALSignature(path)
		if !ok {
			t.Fatal("missing database signature")
		}
		return s
	}
	write(path, "db")
	initial := signature()
	write(path+"-wal", "")
	if signature() != initial {
		t.Fatal("empty WAL invalidated an unchanged database")
	}
	write(path+"-wal", "frames")
	frames := signature()
	if frames == initial {
		t.Fatal("WAL growth missed")
	}
	write(path+"-wal", "")
	if signature() == frames {
		t.Fatal("WAL truncation missed")
	}
	write(path, "checkpoint")
	if signature() == initial {
		t.Fatal("main database change missed")
	}
}
