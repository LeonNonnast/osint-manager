package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// ActorStore is the SQLite-backed implementation of store.ActorStore.
type ActorStore struct {
	db *sql.DB
}

// NewActorStore returns an ActorStore that uses db for persistence.
func NewActorStore(db *sql.DB) *ActorStore { return &ActorStore{db: db} }

var _ store.ActorStore = (*ActorStore)(nil)

// Create inserts a new actor row.
func (s *ActorStore) Create(ctx context.Context, a *models.Actor) error {
	if a == nil {
		return errors.New("sqlite: nil actor")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO actors (id, kind, name, email, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                  NULL)
	`, a.ID, string(a.Kind), a.Name, nullableString(a.Email),
		formatTime(a.CreatedAt), formatTime(a.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert actor: %w", err)
	}
	return s.refreshTimestamps(ctx, a.ID, a)
}

// Get returns the actor with the given id.
func (s *ActorStore) Get(ctx context.Context, id string) (*models.Actor, error) {
	row := s.db.QueryRowContext(ctx, actorSelect+` WHERE id = ?`, id)
	return scanActor(row)
}

// List returns every actor, paginated.
func (s *ActorStore) List(ctx context.Context, limit, offset int) ([]models.Actor, error) {
	rows, err := s.db.QueryContext(ctx, actorSelect+`
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list actors: %w", err)
	}
	return collectActors(rows)
}

// Update overwrites mutable fields of the actor identified by a.ID.
func (s *ActorStore) Update(ctx context.Context, a *models.Actor) error {
	if a == nil {
		return errors.New("sqlite: nil actor")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE actors SET kind = ?, name = ?, email = ? WHERE id = ?
	`, string(a.Kind), a.Name, nullableString(a.Email), a.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update actor: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update actor rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, a.ID, a)
}

// Archive soft-deletes the actor by setting archived_at.
func (s *ActorStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE actors SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive actor: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive actor rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const actorSelect = `
	SELECT id, kind, name, email, created_at, updated_at, archived_at
	FROM actors
`

func scanActor(row interface {
	Scan(dest ...any) error
}) (*models.Actor, error) {
	var (
		a        models.Actor
		kind     string
		email    sql.NullString
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&a.ID, &kind, &a.Name, &email, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	a.Kind = models.ActorKind(kind)
	if email.Valid {
		a.Email = email.String
	}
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

func collectActors(rows *sql.Rows) ([]models.Actor, error) {
	defer rows.Close()
	var out []models.Actor
	for rows.Next() {
		a, err := scanActor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *ActorStore) refreshTimestamps(ctx context.Context, id string, a *models.Actor) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM actors WHERE id = ?`, id)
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
