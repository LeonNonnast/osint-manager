package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// AgentDefinitionStore is the SQLite-backed implementation of
// store.AgentDefinitionStore.
type AgentDefinitionStore struct {
	db *sql.DB
}

// NewAgentDefinitionStore returns an AgentDefinitionStore that uses
// db for persistence.
func NewAgentDefinitionStore(db *sql.DB) *AgentDefinitionStore { return &AgentDefinitionStore{db: db} }

var _ store.AgentDefinitionStore = (*AgentDefinitionStore)(nil)

// Create inserts a new agent definition row.
func (s *AgentDefinitionStore) Create(ctx context.Context, d *models.AgentDefinition) error {
	if d == nil {
		return errors.New("sqlite: nil agent definition")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO agent_definitions (id, actor_id, name, role, description, model, config, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                          COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		                          NULL)
	`, d.ID, d.ActorID, d.Name, d.Role, d.Description, d.Model, d.Config,
		formatTime(d.CreatedAt), formatTime(d.UpdatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: insert agent definition: %w", err)
	}
	return s.refreshTimestamps(ctx, d.ID, d)
}

// Get returns the agent definition with the given id.
func (s *AgentDefinitionStore) Get(ctx context.Context, id string) (*models.AgentDefinition, error) {
	row := s.db.QueryRowContext(ctx, agentDefSelect+` WHERE id = ?`, id)
	return scanAgentDef(row)
}

// List returns every agent definition, paginated.
func (s *AgentDefinitionStore) List(ctx context.Context, limit, offset int) ([]models.AgentDefinition, error) {
	rows, err := s.db.QueryContext(ctx, agentDefSelect+`
		ORDER BY created_at DESC
		LIMIT ? OFFSET ?
	`, clampLimit(limit), clampOffset(offset))
	if err != nil {
		return nil, fmt.Errorf("sqlite: list agent definitions: %w", err)
	}
	return collectAgentDefs(rows)
}

// Update overwrites mutable fields of the agent definition
// identified by d.ID.
func (s *AgentDefinitionStore) Update(ctx context.Context, d *models.AgentDefinition) error {
	if d == nil {
		return errors.New("sqlite: nil agent definition")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE agent_definitions SET actor_id = ?, name = ?, role = ?, description = ?, model = ?, config = ?
		WHERE id = ?
	`, d.ActorID, d.Name, d.Role, d.Description, d.Model, d.Config, d.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update agent definition: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: update agent definition rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return s.refreshTimestamps(ctx, d.ID, d)
}

// Archive soft-deletes the agent definition by setting archived_at.
func (s *AgentDefinitionStore) Archive(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE agent_definitions SET archived_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?
	`, id)
	if err != nil {
		return fmt.Errorf("sqlite: archive agent definition: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("sqlite: archive agent definition rows: %w", err)
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

const agentDefSelect = `
	SELECT id, actor_id, name, role, description, model, config, created_at, updated_at, archived_at
	FROM agent_definitions
`

func scanAgentDef(row interface {
	Scan(dest ...any) error
}) (*models.AgentDefinition, error) {
	var (
		d        models.AgentDefinition
		created  string
		updated  string
		archived sql.NullString
	)
	if err := row.Scan(&d.ID, &d.ActorID, &d.Name, &d.Role, &d.Description, &d.Model, &d.Config, &created, &updated, &archived); err != nil {
		return nil, wrapNotFound(err)
	}
	var err error
	if d.CreatedAt, err = asTime(created); err != nil {
		return nil, err
	}
	if d.UpdatedAt, err = asTime(updated); err != nil {
		return nil, err
	}
	if archived.Valid {
		t, _ := asTime(archived.String)
		d.ArchivedAt = &t
	}
	return &d, nil
}

func collectAgentDefs(rows *sql.Rows) ([]models.AgentDefinition, error) {
	defer rows.Close()
	var out []models.AgentDefinition
	for rows.Next() {
		d, err := scanAgentDef(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *AgentDefinitionStore) refreshTimestamps(ctx context.Context, id string, d *models.AgentDefinition) error {
	row := s.db.QueryRowContext(ctx, `SELECT created_at, updated_at FROM agent_definitions WHERE id = ?`, id)
	var created, updated string
	if err := row.Scan(&created, &updated); err != nil {
		return wrapNotFound(err)
	}
	var err error
	if d.CreatedAt, err = asTime(created); err != nil {
		return err
	}
	if d.UpdatedAt, err = asTime(updated); err != nil {
		return err
	}
	return nil
}
