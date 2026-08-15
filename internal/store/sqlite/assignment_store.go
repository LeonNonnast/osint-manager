package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// AssignmentRequestStore is the SQLite-backed implementation of
// store.AssignmentRequestStore.
type AssignmentRequestStore struct {
	db *sql.DB
}

// NewAssignmentRequestStore returns an AssignmentRequestStore that
// uses db for persistence.
func NewAssignmentRequestStore(db *sql.DB) *AssignmentRequestStore {
	return &AssignmentRequestStore{db: db}
}

var _ store.AssignmentRequestStore = (*AssignmentRequestStore)(nil)

// Create inserts a new assignment request row.
func (s *AssignmentRequestStore) Create(ctx context.Context, a *models.AssignmentRequest) error {
	if a == nil {
		return errors.New("sqlite: nil assignment request")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO assignment_requests (id, issue_id, actor_id, status, reason, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                          COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                          NULL)
	`, a.ID, a.IssueID, a.ActorID, string(a.Status), a.Reason, formatTime(a.CreatedAt), formatTime(a.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert assignment request: %w", err)
	}
	return s.refreshTimestamps(ctx, a.ID, a)
}

// Get returns the assignment request with the given id.
func (s *AssignmentRequestStore) Get(ctx context.Context, id string) (*models.AssignmentRequest, error) {
	row := s.db.QueryRowContext(ctx, assignmentSelect+` WHERE id = ?`, id)
	return scanAssignment(row)
}

// ListByIssue returns assignment requests for an issue, newest first.
func (s *AssignmentRequestStore) ListByIssue(ctx context.Context, issueID string, limit, offset int) ([]models.AssignmentRequest, error) {
	rows, err := s.db.QueryContext(ctx, assignmentSelect+`
		WHERE issue_id = ?
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, issueID, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list assignment requests: %w", err)
	}
	return collectAssignments(rows)
}

// Update overwrites mutable fields of the assignment request
// identified by a.ID.
func (s *AssignmentRequestStore) Update(ctx context.Context, a *models.AssignmentRequest) error {
	if a == nil {
		return errors.New("sqlite: nil assignment request")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE assignment_requests SET status = ?, reason = ? WHERE id = ?
	`, string(a.Status), a.Reason, a.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update assignment request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update assignment request rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, a.ID, a)
}

// Archive soft-deletes the assignment request by setting archived_at.
func (s *AssignmentRequestStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE assignment_requests SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive assignment request: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive assignment request rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const assignmentSelect = `
	SELECT id, issue_id, actor_id, status, reason, created_at, updated_at, archived_at
	FROM assignment_requests
`

func scanAssignment(row interface {
	Scan(dest ...any) error
}) (*models.AssignmentRequest, error) {
	var (
		a        models.AssignmentRequest
		status   string
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&a.ID, &a.IssueID, &a.ActorID, &status, &a.Reason, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	a.Status = models.AssignmentRequestStatus(status)
	var err error
	if a.CreatedAt, err = asTime(created); err != nil {
		return nil, err
	}
	if a.UpdatedAt, err = asTime(updated); err != nil {
		return nil, err
	}
	if archived.Valid {
		t, _ := asTime(archived.String)
		a.ArchivedAt = &t
	}
	return &a, nil
}

func collectAssignments(rows *sql.Rows) ([]models.AssignmentRequest, error) {
	defer rows.Close()
	var out []models.AssignmentRequest
	for rows.Next() {
		a, err := scanAssignment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *AssignmentRequestStore) refreshTimestamps(ctx context.Context, id string, a *models.AssignmentRequest) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM assignment_requests WHERE id = ?`, id)
	var created, updated string
	if err := row.Scan(&created, &updated); err != nil {
		return wrapNotFound(err)
	}
	var err error
	if a.CreatedAt, err = asTime(created); err != nil {
		return err
	}
	if a.UpdatedAt, err = asTime(updated); err != nil {
		return err
	}
	return nil
}
