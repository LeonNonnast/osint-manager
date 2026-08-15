package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// IssueStore is the SQLite-backed implementation of store.IssueStore.
type IssueStore struct {
	db *sql.DB
}

// NewIssueStore returns an IssueStore that uses db for persistence.
func NewIssueStore(db *sql.DB) *IssueStore { return &IssueStore{db: db} }

var _ store.IssueStore = (*IssueStore)(nil)

// Create inserts a new issue row.
func (s *IssueStore) Create(ctx context.Context, i *models.Issue) error {
	if i == nil {
		return errors.New("sqlite: nil issue")
	}
	var parent any
	if i.ParentID != nil && *i.ParentID != "" {
		parent = *i.ParentID
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO issues (id, case_id, parent_id, number, title, description, status, priority, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                              COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                              NULL)
	`, i.ID, i.CaseID, parent, i.Number, i.Title, i.Description, string(i.Status), i.Priority,
		formatTime(i.CreatedAt), formatTime(i.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert issue: %w", err)
	}
	return s.refreshTimestamps(ctx, i.ID, i)
}

// Get returns the issue with the given id.
func (s *IssueStore) Get(ctx context.Context, id string) (*models.Issue, error) {
	row := s.db.QueryRowContext(ctx, issueSelect+` WHERE id = ?`, id)
	return scanIssue(row)
}

// ListByCase returns issues for a case, ordered by number ASC.
func (s *IssueStore) ListByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Issue, error) {
	rows, err := s.db.QueryContext(ctx, issueSelect+`
		WHERE case_id = ?
		ORDER BY number ASC
		LIMIT ? OFFSET ?
	`, caseID, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list issues by case: %w", err)
	}
	return collectIssues(rows)
}

// List returns every issue, paginated.
func (s *IssueStore) List(ctx context.Context, limit, offset int) ([]models.Issue, error) {
	rows, err := s.db.QueryContext(ctx, issueSelect+`
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list issues: %w", err)
	}
	return collectIssues(rows)
}

// Update overwrites mutable fields of the issue identified by i.ID.
func (s *IssueStore) Update(ctx context.Context, i *models.Issue) error {
	if i == nil {
		return errors.New("sqlite: nil issue")
	}
	var parent any
	if i.ParentID != nil && *i.ParentID != "" {
		parent = *i.ParentID
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE issues SET case_id = ?, parent_id = ?, number = ?, title = ?,
		                  description = ?, status = ?, priority = ?
		WHERE id = ?
	`, i.CaseID, parent, i.Number, i.Title, i.Description, string(i.Status), i.Priority, i.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update issue: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update issue rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, i.ID, i)
}

// Archive soft-deletes the issue by setting archived_at.
func (s *IssueStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE issues SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive issue: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive issue rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const issueSelect = `
	SELECT id, case_id, parent_id, number, title, description, status, priority, created_at, updated_at, archived_at
	FROM issues
`

func scanIssue(row interface {
	Scan(dest ...any) error
}) (*models.Issue, error) {
	var (
		i        models.Issue
		parent   sql.NullString
		status   string
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&i.ID, &i.CaseID, &parent, &i.Number, &i.Title, &i.Description, &status, &i.Priority, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	if parent.Valid {
		v := parent.String
		i.ParentID = &v
	}
	i.Status = models.IssueStatus(status)
	var err error
	if i.CreatedAt, err = asTime(created); err != nil {
		return nil, err
	}
	if i.UpdatedAt, err = asTime(updated); err != nil {
		return nil, err
	}
	if archived.Valid {
		t, _ := asTime(archived.String)
		i.ArchivedAt = &t
	}
	return &i, nil
}

func collectIssues(rows *sql.Rows) ([]models.Issue, error) {
	defer rows.Close()
	var out []models.Issue
	for rows.Next() {
		i, err := scanIssue(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *i)
	}
	return out, rows.Err()
}

func (s *IssueStore) refreshTimestamps(ctx context.Context, id string, i *models.Issue) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM issues WHERE id = ?`, id)
	var created, updated string
	if err := row.Scan(&created, &updated); err != nil {
		return wrapNotFound(err)
	}
	var err error
	if i.CreatedAt, err = asTime(created); err != nil {
		return err
	}
	if i.UpdatedAt, err = asTime(updated); err != nil {
		return err
	}
	return nil
}
