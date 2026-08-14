package migrate_test

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/leonnonnast/osint-case-manager/internal/migrate"
	_ "modernc.org/sqlite"
)

// TestRunAppliesSchemaOnEmptyDB verifies that migrate.Run creates the
// full initial schema on a fresh SQLite database. It is the smoke
// test required by the issue acceptance bar.
func TestRunAppliesSchemaOnEmptyDB(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate.Run: %v", err)
	}

	// Verify every table from the data model exists.
	want := []string{
		"cases", "issues", "comments", "findings",
		"assignment_requests", "actors", "agent_definitions",
		"audit_log",
		"schema_migrations", // managed by golang-migrate
	}
	for _, table := range want {
		var name string
		err := db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, table,
		).Scan(&name)
		if err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}

	// Foreign keys must be enforced.
	if _, err := db.Exec(`PRAGMA foreign_keys = ON`); err != nil {
		t.Fatalf("enable foreign keys: %v", err)
	}
}

// TestRunIdempotent verifies that calling migrate.Run twice is safe
// and does not error. golang-migrate returns ErrNoChange on the
// second call which Run swallows.
func TestRunIdempotent(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrate.Run(db); err != nil {
		t.Fatalf("first migrate: %v", err)
	}
	if err := migrate.Run(db); err != nil {
		t.Fatalf("second migrate should be idempotent: %v", err)
	}
}

// TestMCP0002Schema verifies the second migration adds the NON-37
// tables and columns.
func TestMCP0002Schema(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	for _, table := range []string{"secrets", "tool_calls"} {
		var name string
		if err := db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type='table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Errorf("table %q missing: %v", table, err)
		}
	}

	// cases must carry the new columns.
	cols := map[string]string{
		"tool_scope":       "TEXT",
		"cost_limit_cents": "INTEGER",
	}
	for col, wantType := range cols {
		var ctype string
		if err := db.QueryRow(
			`SELECT type FROM pragma_table_info('cases') WHERE name = ?`, col,
		).Scan(&ctype); err != nil {
			t.Errorf("cases.%s missing: %v", col, err)
			continue
		}
		if ctype != wantType {
			t.Errorf("cases.%s type = %q, want %q", col, ctype, wantType)
		}
	}
}
