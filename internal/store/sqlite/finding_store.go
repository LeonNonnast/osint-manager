package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// FindingStore is the SQLite-backed implementation of store.FindingStore.
type FindingStore struct {
	db *sql.DB
}

// NewFindingStore returns a FindingStore that uses db for persistence.
func NewFindingStore(db *sql.DB) *FindingStore { return &FindingStore{db: db} }

var _ store.FindingStore = (*FindingStore)(nil)

// Create inserts a new finding row.
func (s *FindingStore) Create(ctx context.Context, f *models.Finding) error {
	if f == nil {
		return errors.New("sqlite: nil finding")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO findings (id, case_id, source, url, content, confidence, confidence_changed_by, created_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  NULL)
	`, f.ID, f.CaseID, f.Source, f.URL, f.Content, f.Confidence, nullableString(f.ConfidenceChangedBy), formatTime(f.CreatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert finding: %w", err)
	}
	row := s.db.QueryRowContext(ctx, `SELECT created_at FROM findings WHERE id = ?`, f.ID)
	var created string
	if err := row.Scan(&created); err != nil {
		return wrapNotFound(err)
	}
	if t, err := asTime(created); err == nil {
		f.CreatedAt = t
	}
	return nil
}

// Get returns the finding with the given id.
func (s *FindingStore) Get(ctx context.Context, id string) (*models.Finding, error) {
	row := s.db.QueryRowContext(ctx, findingSelect+` WHERE id = ?`, id)
	return scanFinding(row)
}

// ListByCase returns findings for a case, ordered by created_at DESC.
func (s *FindingStore) ListByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Finding, error) {
	rows, err := s.db.QueryContext(ctx, findingSelect+`
		WHERE case_id = ?
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, caseID, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list findings: %w", err)
	}
	return collectFindings(rows)
}

// Update overwrites mutable fields of the finding identified by f.ID.
func (s *FindingStore) Update(ctx context.Context, f *models.Finding) error {
	if f == nil {
		return errors.New("sqlite: nil finding")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE findings SET source = ?, url = ?, content = ?, confidence = ?, confidence_changed_by = ?
		WHERE id = ?
	`, f.Source, f.URL, f.Content, f.Confidence, nullableString(f.ConfidenceChangedBy), f.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update finding: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update finding rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// UpdateConfidence sets the confidence level and records who changed it.
func (s *FindingStore) UpdateConfidence(ctx context.Context, findingID string, confidence int, changedBy string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE findings SET confidence = ?, confidence_changed_by = ?
		WHERE id = ?
	`, confidence, nullableString(changedBy), findingID)
	if err != nil {
		return fmt.Errorf("sqlite: update confidence: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update confidence rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// Archive soft-deletes the finding by setting archived_at.
func (s *FindingStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE findings SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive finding: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive finding rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const findingSelect = `
	SELECT id, case_id, source, url, content, confidence, confidence_changed_by, created_at, archived_at
	FROM findings
`

func scanFinding(row interface {
	Scan(dest ...any) error
}) (*models.Finding, error) {
	var (
		f         models.Finding
		created   string
		archived  sql.NullString
		changedBy sql.NullString
	)
	if err := row.Scan(&f.ID, &f.CaseID, &f.Source, &f.URL, &f.Content, &f.Confidence, &changedBy, &created, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	if changedBy.Valid {
		f.ConfidenceChangedBy = changedBy.String
	}
	t, err := asTime(created)
	if err != nil {
		return nil, err
	}
	f.CreatedAt = t
	if archived.Valid {
		ta, _ := asTime(archived.String)
		f.ArchivedAt = &ta
	}
	return &f, nil
}

func collectFindings(rows *sql.Rows) ([]models.Finding, error) {
	defer rows.Close()
	var out []models.Finding
	for rows.Next() {
		f, err := scanFinding(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *f)
	}
	return out, rows.Err()
}
