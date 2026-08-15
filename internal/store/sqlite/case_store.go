package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// CaseStore is the SQLite-backed implementation of store.CaseStore.
type CaseStore struct {
	db *sql.DB
}

// NewCaseStore returns a CaseStore that uses db for persistence.
func NewCaseStore(db *sql.DB) *CaseStore { return &CaseStore{db: db} }

// Compile-time interface check.
var _ store.CaseStore = (*CaseStore)(nil)

// Create inserts a new case row.
func (s *CaseStore) Create(ctx context.Context, c *models.Case) error {
	if c == nil {
		return errors.New("sqlite: nil case")
	}
	if c.Priority == "" {
		c.Priority = models.CasePriorityDefault
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cases (id, title, description, status, priority, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  NULL)
	`, c.ID, c.Title, c.Description, string(c.Status), string(c.Priority), formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert case: %w", err)
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Get returns the case with the given id.
func (s *CaseStore) Get(ctx context.Context, id string) (*models.Case, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, title, description, status, priority, created_at, updated_at, archived_at
		FROM cases WHERE id = ?
	`, id)
	c, err := scanCase(row)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// List returns cases ordered by created_at DESC, paginated.
func (s *CaseStore) List(ctx context.Context, limit, offset int) ([]models.Case, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, description, status, priority, created_at, updated_at, archived_at
		FROM cases ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list cases: %w", err)
	}
	defer rows.Close()

	var out []models.Case
	for rows.Next() {
		c, err := scanCase(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

// Update overwrites mutable fields of the case identified by c.ID.
func (s *CaseStore) Update(ctx context.Context, c *models.Case) error {
	if c == nil {
		return errors.New("sqlite: nil case")
	}
	if c.Priority == "" {
		c.Priority = models.CasePriorityDefault
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET title = ?, description = ?, status = ?, priority = ?
		WHERE id = ?
	`, c.Title, c.Description, string(c.Status), string(c.Priority), c.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update case: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update case rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Archive soft-deletes the case by setting archived_at. The schema
// cascades to child issues, comments, findings, and assignment_requests.
func (s *CaseStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive case: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive case rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// scanCase reads a Case from a row produced by SELECT id, title,
// description, status, created_at, updated_at, archived_at FROM cases.
func scanCase(row interface {
	Scan(dest ...any) error
}) (*models.Case, error) {
	var (
		c        models.Case
		status   string
		priority string
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&c.ID, &c.Title, &c.Description, &status, &priority, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	c.Status = models.CaseStatus(status)
	c.Priority = models.CasePriority(priority)
	if c.Priority == "" {
		c.Priority = models.CasePriorityDefault
	}
	var err error
	if c.CreatedAt, err = asTime(created); err != nil {
		return nil, err
	}
	if c.UpdatedAt, err = asTime(updated); err != nil {
		return nil, err
	}
	if archived.Valid {
		t, _ := asTime(archived.String)
		c.ArchivedAt = &t
	}
	return &c, nil
}

// refreshTimestamps reloads the timestamps of the row identified by
// id. SQLite triggers maintain updated_at on every UPDATE; this
// helper fetches the canonical values so the in-memory model stays
// in sync after a write.
func (s *CaseStore) refreshTimestamps(ctx context.Context, id string, c *models.Case) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM cases WHERE id = ?`, id)
	var created, updated string
	if err := row.Scan(&created, &updated); err != nil {
		return wrapNotFound(err)
	}
	var err error
	if c.CreatedAt, err = asTime(created); err != nil {
		return err
	}
	if c.UpdatedAt, err = asTime(updated); err != nil {
		return err
	}
	return nil
}
