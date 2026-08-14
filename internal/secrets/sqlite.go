package secrets

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SQLiteStore is the SQLite-backed implementation of Store. It
// uses the `secrets` table created by migration 0002.
type SQLiteStore struct {
	db  *sql.DB
	key MasterKey
}

// NewSQLiteStore wires a SQLiteStore to db and key. The caller
// retains ownership of db; closing it invalidates the store.
func NewSQLiteStore(db *sql.DB, key MasterKey) (*SQLiteStore, error) {
	if db == nil {
		return nil, errors.New("secrets: nil database handle")
	}
	if len(key) < 32 {
		return nil, fmt.Errorf("%w (got %d bytes, need 32)", ErrInvalidMasterKey, len(key))
	}
	return &SQLiteStore{db: db, key: key}, nil
}

// Compile-time interface check.
var _ Store = (*SQLiteStore)(nil)

// Get returns the decrypted plaintext for name.
func (s *SQLiteStore) Get(ctx context.Context, name string) (string, error) {
	if name == "" {
		return "", errors.New("secrets: name must not be empty")
	}
	row := s.db.QueryRowContext(ctx, `SELECT encrypted_value FROM secrets WHERE name = ?`, name)
	var blob []byte
	if err := row.Scan(&blob); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", fmt.Errorf("%w: %s", ErrSecretNotFound, name)
		}
		return "", fmt.Errorf("secrets: select: %w", err)
	}
	plain, err := Decrypt(s.key, blob)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

// Set encrypts and writes value under name, overwriting any prior row.
func (s *SQLiteStore) Set(ctx context.Context, name, value string) error {
	if name == "" {
		return errors.New("secrets: name must not be empty")
	}
	blob, err := Encrypt(s.key, []byte(value))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO secrets (name, encrypted_value, created_at, updated_at)
		VALUES (?, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'), strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		ON CONFLICT(name) DO UPDATE SET
			encrypted_value = excluded.encrypted_value,
			updated_at      = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
	`, name, blob)
	if err != nil {
		return fmt.Errorf("secrets: upsert: %w", err)
	}
	return nil
}

// List returns the names of all stored secrets, sorted
// lexicographically. Decrypted values are not returned.
func (s *SQLiteStore) List(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM secrets ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("secrets: list: %w", err)
	}
	defer rows.Close()

	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return names, nil
}

// Now is a package-private helper that returns the current UTC
// time. It exists so the store layer is easy to test against a
// frozen clock.
var Now = func() time.Time { return time.Now().UTC() }
