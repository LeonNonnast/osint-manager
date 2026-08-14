package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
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

// caseColumns is the canonical SELECT list for the cases table. It
// is shared between Get, List, and the governance helpers below so
// a schema change touches one place.
const caseColumns = "id, title, description, status, tool_scope, cost_limit_cents, created_at, updated_at, archived_at"

// Create inserts a new case row.
func (s *CaseStore) Create(ctx context.Context, c *models.Case) error {
	if c == nil {
		return errors.New("sqlite: nil case")
	}
	scopePayload, err := encodeToolScope(c.ToolScope)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO cases (id, title, description, status, tool_scope, cost_limit_cents, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?,
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        NULL)
	`, c.ID, c.Title, c.Description, string(c.Status), scopePayload, nullableInt64(c.CostLimitCents), formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert case: %w", err)
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Get returns the case with the given id.
func (s *CaseStore) Get(ctx context.Context, id string) (*models.Case, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+caseColumns+` FROM cases WHERE id = ?`, id)
	c, err := scanCase(row)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// List returns cases ordered by created_at DESC, paginated.
func (s *CaseStore) List(ctx context.Context, limit, offset int) ([]models.Case, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+caseColumns+` FROM cases ORDER BY created_at DESC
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
// ToolScope and CostLimitCents are NOT touched here; use the
// dedicated SetToolScope / SetCostLimit methods so their validation
// is enforced at the boundary.
func (s *CaseStore) Update(ctx context.Context, c *models.Case) error {
	if c == nil {
		return errors.New("sqlite: nil case")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET title = ?, description = ?, status = ?
		WHERE id = ?
	`, c.Title, c.Description, string(c.Status), c.ID)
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

// SetToolScope persists the case's tool whitelist. A nil or empty
// slice stores SQL NULL (meaning "any tool is allowed"). A non-nil,
// non-empty slice is stored as a JSON array.
func (s *CaseStore) SetToolScope(ctx context.Context, caseID string, names []string) error {
	payload, err := encodeToolScope(names)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE cases SET tool_scope = ? WHERE id = ?`, payload, caseID)
	if err != nil {
		return fmt.Errorf("sqlite: set tool scope: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: set tool scope rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// GetToolScope returns the case's tool whitelist. The result is nil
// when the column is unset (NULL) or empty (SQL `”`); both
// representations mean "any tool is allowed".
func (s *CaseStore) GetToolScope(ctx context.Context, caseID string) ([]string, error) {
	row := s.db.QueryRowContext(ctx, `SELECT tool_scope FROM cases WHERE id = ?`, caseID)
	var raw sql.NullString
	if err := row.Scan(&raw); err != nil {
		return nil, wrapNotFound(err)
	}
	return decodeToolScope(raw)
}

// SetCostLimit stores the case's cost cap in cents. Passing nil
// means "no cap" and stores SQL NULL. Negative values are rejected.
func (s *CaseStore) SetCostLimit(ctx context.Context, caseID string, cents *int64) error {
	if cents != nil && *cents < 0 {
		return fmt.Errorf("%w: cost limit must be >= 0", store.ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE cases SET cost_limit_cents = ? WHERE id = ?`, nullableInt64(cents), caseID)
	if err != nil {
		return fmt.Errorf("sqlite: set cost limit: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: set cost limit rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// GetCostLimit returns the case's cost cap in cents, or nil when no
// cap is set.
func (s *CaseStore) GetCostLimit(ctx context.Context, caseID string) (*int64, error) {
	row := s.db.QueryRowContext(ctx, `SELECT cost_limit_cents FROM cases WHERE id = ?`, caseID)
	var raw sql.NullInt64
	if err := row.Scan(&raw); err != nil {
		return nil, wrapNotFound(err)
	}
	if !raw.Valid {
		return nil, nil
	}
	v := raw.Int64
	return &v, nil
}

// scanCase reads a Case from a row produced by SELECT id, title,
// description, status, tool_scope, cost_limit_cents, created_at,
// updated_at, archived_at FROM cases.
func scanCase(row interface {
	Scan(dest ...any) error
}) (*models.Case, error) {
	var (
		c        models.Case
		status   string
		scopeRaw sql.NullString
		costRaw  sql.NullInt64
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&c.ID, &c.Title, &c.Description, &status, &scopeRaw, &costRaw, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	c.Status = models.CaseStatus(status)
	scope, err := decodeToolScope(scopeRaw)
	if err != nil {
		return nil, err
	}
	c.ToolScope = scope
	if costRaw.Valid {
		v := costRaw.Int64
		c.CostLimitCents = &v
	}
	var perr error
	if c.CreatedAt, perr = asTime(created); perr != nil {
		return nil, perr
	}
	if c.UpdatedAt, perr = asTime(updated); perr != nil {
		return nil, perr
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

// encodeToolScope turns a tool whitelist into the storage payload.
// A nil or empty slice maps to SQL NULL (semantic: "any tool is
// allowed"). A populated slice is stored as a JSON array.
func encodeToolScope(names []string) (any, error) {
	if len(names) == 0 {
		return nil, nil
	}
	// json.Marshal never fails for a []string; the error is
	// reserved for future complexity.
	b, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("%w: encode tool scope: %v", store.ErrInvalidInput, err)
	}
	return string(b), nil
}

// decodeToolScope parses the stored tool whitelist. NULL and empty
// strings both decode to nil. Malformed JSON is rejected with
// ErrInvalidInput so the caller can distinguish a corrupt DB from
// a missing case.
func decodeToolScope(raw sql.NullString) ([]string, error) {
	if !raw.Valid || raw.String == "" {
		return nil, nil
	}
	var names []string
	if err := json.Unmarshal([]byte(raw.String), &names); err != nil {
		return nil, fmt.Errorf("%w: decode tool scope: %v", store.ErrInvalidInput, err)
	}
	return names, nil
}

// nullableInt64 turns a *int64 into a value suitable for the driver:
// nil maps to SQL NULL, otherwise the pointed-to integer.
func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}
