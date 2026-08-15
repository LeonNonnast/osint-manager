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
	sensitivity := string(c.Sensitivity)
	if sensitivity == "" {
		sensitivity = string(models.CaseSensitivityNormal)
	}
	// The model column is NOT NULL with DEFAULT '' so we pass the
	// empty string verbatim — using NULL would violate the NOT NULL
	// constraint even though the DEFAULT would have applied on a
	// bare INSERT.
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO cases (id, title, description, status, model, allow_cloud, sensitivity,
		                   created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?,
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        NULL)
	`, c.ID, c.Title, c.Description, string(c.Status),
		c.Model, boolToInt(c.AllowCloud), sensitivity,
		formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert case: %w", err)
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Get returns the case with the given id.
func (s *CaseStore) Get(ctx context.Context, id string) (*models.Case, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, title, description, status, model, allow_cloud, sensitivity,
		       created_at, updated_at, archived_at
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
		SELECT id, title, description, status, model, allow_cloud, sensitivity,
		       created_at, updated_at, archived_at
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
	sensitivity := string(c.Sensitivity)
	if sensitivity == "" {
		sensitivity = string(models.CaseSensitivityNormal)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET title = ?, description = ?, status = ?,
		                 model = ?, allow_cloud = ?, sensitivity = ?
		WHERE id = ?
	`, c.Title, c.Description, string(c.Status),
		c.Model, boolToInt(c.AllowCloud), sensitivity,
		c.ID)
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

// UpdateCaseModel sets the case-specific model override. An empty
// string clears the override so the agent default applies again.
func (s *CaseStore) UpdateCaseModel(ctx context.Context, caseID, model string) error {
	if caseID == "" {
		return errors.New("sqlite: empty case id")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET model = ? WHERE id = ?
	`, model, caseID)
	if err != nil {
		return fmt.Errorf("sqlite: update case model: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("sqlite: update case model rows: %w", err)
	} else if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// UpdateCaseSensitivity sets the sensitivity level for a case. The
// value is stored verbatim; the CHECK constraint rejects anything
// outside the documented enum.
func (s *CaseStore) UpdateCaseSensitivity(ctx context.Context, caseID string, sensitivity models.CaseSensitivity) error {
	if caseID == "" {
		return errors.New("sqlite: empty case id")
	}
	if !sensitivity.Valid() {
		return fmt.Errorf("sqlite: invalid sensitivity %q", sensitivity)
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET sensitivity = ? WHERE id = ?
	`, string(sensitivity), caseID)
	if err != nil {
		return fmt.Errorf("sqlite: update case sensitivity: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("sqlite: update case sensitivity rows: %w", err)
	} else if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// UpdateCaseAllowCloud flips the cloud opt-in flag for a case. The
// resolver still refuses cloud endpoints when the case sensitivity
// is confidential, so flipping this flag is not a back door.
func (s *CaseStore) UpdateCaseAllowCloud(ctx context.Context, caseID string, allow bool) error {
	if caseID == "" {
		return errors.New("sqlite: empty case id")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE cases SET allow_cloud = ? WHERE id = ?
	`, boolToInt(allow), caseID)
	if err != nil {
		return fmt.Errorf("sqlite: update case allow_cloud: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("sqlite: update case allow_cloud rows: %w", err)
	} else if n == 0 {
		return store.ErrNotFound
	}
	return nil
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

// scanCase reads a Case from a row produced by the canonical SELECT
// (id, title, description, status, model, allow_cloud, sensitivity,
// created_at, updated_at, archived_at FROM cases).
func scanCase(row interface {
	Scan(dest ...any) error
}) (*models.Case, error) {
	var (
		c           models.Case
		status      string
		model       sql.NullString
		allowCloud  int
		sensitivity string
		created     string
		updated     string
		archived    sql.NullString
	)
	if err := row.Scan(&c.ID, &c.Title, &c.Description, &status, &model, &allowCloud, &sensitivity, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	c.Status = models.CaseStatus(status)
	if model.Valid {
		c.Model = model.String
	}
	c.AllowCloud = allowCloud != 0
	c.Sensitivity = models.CaseSensitivity(sensitivity)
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
