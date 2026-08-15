// Package sqlite provides the SQLite-backed implementation of the
// store interfaces defined in internal/store. The package uses
// modernc.org/sqlite, a pure-Go translation of the SQLite C library,
// so the resulting binary needs no CGO toolchain.
//
// A single *sql.DB is shared by every concrete store. Each store is
// stateless and safe for concurrent use; the *sql.DB itself enforces
// connection-level serialisation through its internal pool.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	// Pure-Go SQLite driver. No CGO.
	_ "modernc.org/sqlite"

	"github.com/leonnonnast/osint-case-manager/internal/store"
)

// Open opens (or creates) the SQLite database at path and configures
// the connection pool for the v1 single-binary deployment. It returns
// a *sql.DB ready to be passed into migrate.Run and the concrete
// store constructors.
func Open(path string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %q: %w", path, err)
	}
	// SQLite is happiest with a single writer; the rest of the pool
	// handles concurrent reads. Capping at one writer avoids
	// "database is locked" errors in typical workloads.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	// Fail fast if the database is unreachable.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: ping %q: %w", path, err)
	}
	return db, nil
}

// asTime parses a SQLite timestamp produced by strftime into a
// time.Time. The schema always stores UTC ISO-8601 strings; an empty
// string maps to the zero time so callers can use IsZero to detect
// missing values.
func asTime(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	// SQLite default format from strftime is
	// "YYYY-MM-DDTHH:MM:SSfffZ" with millisecond precision.
	t, err := time.Parse("2006-01-02T15:04:05.000Z", s)
	if err == nil {
		return t.UTC(), nil
	}
	t, err = time.Parse(time.RFC3339Nano, s)
	if err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("sqlite: parse time %q: %w", s, err)
}

// formatTime serialises t as the canonical UTC string used in the
// schema. A zero time is stored as the empty string so that
// round-tripping through SQLite preserves the "unset" state.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// nullableString returns nil when s is empty so the corresponding
// column is stored as SQL NULL, and s otherwise. Mirrors the
// `omitempty` JSON semantics of the model types.
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// boolToInt encodes a Go bool as the 0/1 value expected by the
// SQLite CHECK constraints. SQLite has no native boolean type and
// the project standard is INTEGER with a CHECK (col IN (0, 1))
// guard, so this helper is the single point of truth for that
// encoding.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// stringFromNullable extracts a string from a sql.NullString or
// interface{}-typed column, returning "" for SQL NULL.
func stringFromNullable(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return ""
}

// wrapNotFound converts a sql.ErrNoRows into store.ErrNotFound so
// callers can rely on errors.Is. The original error is preserved in
// the wrap for diagnostic purposes.
func wrapNotFound(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: %v", store.ErrNotFound, err)
	}
	return err
}
