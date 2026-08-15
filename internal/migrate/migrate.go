// Package migrate wires golang-migrate to the embedded SQL migration
// files. The migrations live under internal/migrate/migrations and are
// baked into the binary with embed.FS so the v1 single-binary
// deployment never needs an external migrations directory.
//
// The package exposes a single Run helper that applies every pending
// migration to an open *sql.DB. It is intentionally thin: callers
// that need finer control can construct a migrate.Migrate directly
// from the embedded iofs source.
package migrate

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	migratedb "github.com/golang-migrate/migrate/v4/database/sqlite"
	migrateiofs "github.com/golang-migrate/migrate/v4/source/iofs"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// migrationsDir is the directory inside the embedded filesystem where
// the .up.sql / .down.sql pairs live. It must match the embed pattern
// above.
const migrationsDir = "migrations"

// Run applies all pending migrations to db and brings its schema up to
// the latest version. It is safe to call on a freshly created database
// or one that already has migrations applied; the underlying migrator
// is idempotent and returns migrate.ErrNoChange when there is nothing
// to do.
//
// The caller owns db and is responsible for closing it.
func Run(db *sql.DB) error {
	if db == nil {
		return errors.New("migrate: nil database handle")
	}

	src, err := migrateiofs.New(migrationsFS, migrationsDir)
	if err != nil {
		return fmt.Errorf("migrate: build iofs source: %w", err)
	}

	// The generic-sqlite database driver opens its own *sql.DB based
	// on the connection's driver. We construct it from our existing
	// handle so the schema migrations and the application see the
	// same database.
	driver, err := migratedb.WithInstance(db, &migratedb.Config{})
	if err != nil {
		return fmt.Errorf("migrate: init database driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", src, "sqlite", driver)
	if err != nil {
		return fmt.Errorf("migrate: build migrator: %w", err)
	}

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate: apply: %w", err)
	}
	return nil
}
