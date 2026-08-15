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

// TestRunAddsModelLayerColumns is the smoke test required by NON-35:
// after migration 0002 the cases table exposes model, allow_cloud,
// and sensitivity with the expected default values.
func TestRunAddsModelLayerColumns(t *testing.T) {
	t.Parallel()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := sql.Open("sqlite", "file:"+dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := migrate.Run(db); err != nil {
		t.Fatalf("migrate.Run: %v", err)
	}

	// Insert a row using only the legacy columns to confirm the new
	// columns accept their documented defaults.
	if _, err := db.Exec(`
		INSERT INTO cases (id, title, description, status)
		VALUES ('legacy-1', 'legacy', '', 'open')
	`); err != nil {
		t.Fatalf("insert legacy row: %v", err)
	}

	var (
		model       string
		allowCloud  int
		sensitivity string
	)
	err = db.QueryRow(`
		SELECT model, allow_cloud, sensitivity FROM cases WHERE id = 'legacy-1'
	`).Scan(&model, &allowCloud, &sensitivity)
	if err != nil {
		t.Fatalf("read model columns: %v", err)
	}
	if model != "" {
		t.Errorf("default model = %q, want empty", model)
	}
	if allowCloud != 0 {
		t.Errorf("default allow_cloud = %d, want 0", allowCloud)
	}
	if sensitivity != "normal" {
		t.Errorf("default sensitivity = %q, want normal", sensitivity)
	}

	// CHECK constraints must reject invalid values so a future bug
	// cannot smuggle in an unsupported sensitivity.
	if _, err := db.Exec(`UPDATE cases SET sensitivity = 'top-secret' WHERE id = 'legacy-1'`); err == nil {
		t.Errorf("expected CHECK constraint to reject unknown sensitivity")
	}
	if _, err := db.Exec(`UPDATE cases SET allow_cloud = 2 WHERE id = 'legacy-1'`); err == nil {
		t.Errorf("expected CHECK constraint to reject allow_cloud > 1")
	}
}
