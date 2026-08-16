package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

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

// Create inserts a new agent definition row. Budget fields
// left at their Go zero values fall back to the schema
// defaults (50 tool calls, 30 minutes) so callers that
// pre-date the budget columns keep working without having
// to set the fields explicitly.
func (s *AgentDefinitionStore) Create(ctx context.Context, d *models.AgentDefinition) error {
	if d == nil {
		return errors.New("sqlite: nil agent definition")
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO agent_definitions (
			id, actor_id, name, role, description, model, config,
			max_tool_calls, max_duration_minutes, tool_scope, allow_cloud, skills,
			created_at, updated_at, archived_at
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        COALESCE(NULLIF(?, ''), strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
		        NULL)
	`,
		d.ID, d.ActorID, d.Name, d.Role, d.Description, d.Model, d.Config,
		clampBudget(d.MaxToolCalls, defaultMaxToolCalls),
		clampBudget(d.MaxDurationMinutes, defaultMaxDurationMinutes),
		joinCSV(d.ToolScope), boolToInt(d.AllowCloud), joinCSV(d.Skills),
		formatTime(d.CreatedAt), formatTime(d.UpdatedAt),
	)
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
		UPDATE agent_definitions SET
			actor_id = ?, name = ?, role = ?, description = ?, model = ?, config = ?,
			max_tool_calls = ?, max_duration_minutes = ?,
			tool_scope = ?, allow_cloud = ?, skills = ?
		WHERE id = ?
	`,
		d.ActorID, d.Name, d.Role, d.Description, d.Model, d.Config,
		clampBudget(d.MaxToolCalls, defaultMaxToolCalls),
		clampBudget(d.MaxDurationMinutes, defaultMaxDurationMinutes),
		joinCSV(d.ToolScope), boolToInt(d.AllowCloud), joinCSV(d.Skills),
		d.ID,
	)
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
	SELECT id, actor_id, name, role, description, model, config,
	       max_tool_calls, max_duration_minutes, tool_scope, allow_cloud, skills,
	       created_at, updated_at, archived_at
	FROM agent_definitions
`

func scanAgentDef(row interface {
	Scan(dest ...any) error
}) (*models.AgentDefinition, error) {
	var (
		d          models.AgentDefinition
		created    string
		updated    string
		archived   sql.NullString
		toolScope  string
		allowCloud int
		skills     string
	)
	if err := row.Scan(
		&d.ID, &d.ActorID, &d.Name, &d.Role, &d.Description, &d.Model, &d.Config,
		&d.MaxToolCalls, &d.MaxDurationMinutes,
		&toolScope, &allowCloud, &skills,
		&created, &updated, &archived,
	); err != nil {
		return nil, wrapNotFound(err)
	}
	d.ToolScope = splitCSV(toolScope)
	d.Skills = splitCSV(skills)
	d.AllowCloud = allowCloud != 0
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

// joinCSV serialises a list of strings as a comma-separated value
// suitable for a TEXT column. Empty/nil slices map to the empty
// string so the round-trip yields an empty slice (not a
// single-element slice with the empty string).
func joinCSV(xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return strings.Join(xs, ",")
}

// splitCSV parses a comma-separated value into a slice. Empty
// input yields a nil slice so callers see "no entries" rather
// than "one empty entry". Whitespace around tokens is trimmed.
func splitCSV(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if t := strings.TrimSpace(p); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// boolToInt maps a Go bool to the 0/1 INTEGER representation the
// schema expects.
func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// defaultMaxToolCalls and defaultMaxDurationMinutes mirror the
// schema defaults in 0003_agent_budget.up.sql. They exist so
// the Go layer can apply them when a caller constructs an
// AgentDefinition without setting the fields.
const (
	defaultMaxToolCalls       = 50
	defaultMaxDurationMinutes = 30
)

// clampBudget replaces a Go zero value with the schema default
// so the CHECK constraint is satisfied. A non-zero value is
// passed through unchanged.
func clampBudget(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}
