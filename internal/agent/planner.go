package agent

import (
	"context"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// Planner produces the next tool request during the PLANNING
// state of the agent loop. Implementations may be LLM-backed
// (NON-35), rule-based, or test stubs.
type Planner interface {
	// Plan returns the next tool request, a flag indicating
	// whether there is more work to do, and an error. When
	// more is false the loop moves to REPORTING and exits.
	Plan(ctx context.Context, def *models.AgentDefinition, c *models.Case, issues []models.Issue) (ToolRequest, bool, error)
}

// plannerFunc adapts a bare function to the Planner interface.
type plannerFunc struct {
	f func(ctx context.Context, def *models.AgentDefinition, c *models.Case, issues []models.Issue) (ToolRequest, bool, error)
}

func (p *plannerFunc) Plan(ctx context.Context, def *models.AgentDefinition, c *models.Case, issues []models.Issue) (ToolRequest, bool, error) {
	return p.f(ctx, def, c, issues)
}

// PlannerFunc wraps a function as a Planner so tests and
// callers can provide ad-hoc planning logic without defining
// a named type.
func PlannerFunc(f func(ctx context.Context, def *models.AgentDefinition, c *models.Case, issues []models.Issue) (ToolRequest, bool, error)) Planner {
	return &plannerFunc{f: f}
}

// noopPlanner never requests work. It is the default for
// NewLoop so that a freshly created loop runs through
// REPORTING and exits without invoking any tools.
type noopPlanner struct{}

func (p *noopPlanner) Plan(_ context.Context, _ *models.AgentDefinition, _ *models.Case, _ []models.Issue) (ToolRequest, bool, error) {
	return ToolRequest{}, false, nil
}

var defaultPlanner Planner = &noopPlanner{}
