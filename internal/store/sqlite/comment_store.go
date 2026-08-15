package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// CommentStore is the SQLite-backed implementation of store.CommentStore.
type CommentStore struct {
	db *sql.DB
}

// NewCommentStore returns a CommentStore that uses db for persistence.
func NewCommentStore(db *sql.DB) *CommentStore { return &CommentStore{db: db} }

var _ store.CommentStore = (*CommentStore)(nil)

// Create inserts a new comment row.
func (s *CommentStore) Create(ctx context.Context, c *models.Comment) error {
	if c == nil {
		return errors.New("sqlite: nil comment")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO comments (id, issue_id, author_id, kind, body, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  NULL)
	`, c.ID, c.IssueID, c.AuthorID, string(c.Kind), c.Body, formatTime(c.CreatedAt), formatTime(c.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert comment: %w", err)
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Get returns the comment with the given id.
func (s *CommentStore) Get(ctx context.Context, id string) (*models.Comment, error) {
	row := s.db.QueryRowContext(ctx, commentSelect+` WHERE id = ?`, id)
	return scanComment(row)
}

// ListByIssue returns comments for an issue, ordered by created_at ASC.
func (s *CommentStore) ListByIssue(ctx context.Context, issueID string, limit, offset int) ([]models.Comment, error) {
	rows, err := s.db.QueryContext(ctx, commentSelect+`
		WHERE issue_id = ?
		ORDER BY created_at ASC
		LIMIT ? OFFSET ?
	`, issueID, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list comments: %w", err)
	}
	return collectComments(rows)
}

// Update overwrites mutable fields of the comment identified by c.ID.
func (s *CommentStore) Update(ctx context.Context, c *models.Comment) error {
	if c == nil {
		return errors.New("sqlite: nil comment")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE comments SET body = ?, kind = ? WHERE id = ?
	`, c.Body, string(c.Kind), c.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update comment: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update comment rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, c.ID, c)
}

// Archive soft-deletes the comment by setting archived_at.
func (s *CommentStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE comments SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive comment: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive comment rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const commentSelect = `
	SELECT id, issue_id, author_id, kind, body, created_at, updated_at, archived_at
	FROM comments
`

func scanComment(row interface {
	Scan(dest ...any) error
}) (*models.Comment, error) {
	var (
		c        models.Comment
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&c.ID, &c.IssueID, &c.AuthorID, &c.Kind, &c.Body, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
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

func collectComments(rows *sql.Rows) ([]models.Comment, error) {
	defer rows.Close()
	var out []models.Comment
	for rows.Next() {
		c, err := scanComment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *CommentStore) refreshTimestamps(ctx context.Context, id string, c *models.Comment) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM comments WHERE id = ?`, id)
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
