package agent

import (
	"context"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// AgentStore is the minimal store surface the agent loop
// requires. It exists so the loop can be unit-tested with
// hand-rolled fakes and so the package does not pull in the
// whole internal/store dependency tree.
//
// All methods are safe for concurrent use by the agent loop
// because the loop itself is single-threaded, but the
// implementation must satisfy the same guarantees as
// internal/store: ErrNotFound on missing rows, deterministic
// ordering, and no silent swallowing of errors.
type AgentStore interface {
	// GetCase returns the case the agent operates on. The loop
	// uses it at the start of every run to validate that the
	// case exists and to seed the planning step.
	GetCase(ctx context.Context, caseID string) (*models.Case, error)

	// ListIssuesByCase returns every (non-archived) issue for a
	// case, ordered by number ASC. The planner reads this list
	// to decide what work to attempt.
	ListIssuesByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Issue, error)

	// ListFindingsByCase returns every (non-archived) finding
	// for a case, newest first. The observer reads it to avoid
	// duplicating known evidence.
	ListFindingsByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Finding, error)

	// ListCommentsByIssue returns the comment thread of an
	// issue, oldest first. The planner and the overview mode
	// use it to follow the conversation.
	ListCommentsByIssue(ctx context.Context, issueID string, limit, offset int) ([]models.Comment, error)

	// CreateComment appends a new comment to the audit trail.
	// The loop calls it once per step (system, agent, or
	// tool_call kind) so the trail records every transition.
	CreateComment(ctx context.Context, c *models.Comment) error

	// CreateFinding records a new piece of OSINT evidence. The
	// loop only calls it from StateObserving when the agent
	// actually has something to report — never speculatively.
	CreateFinding(ctx context.Context, f *models.Finding) error

	// GetAgentDefinition returns the agent definition that
	// owns the loop run. Used to look up budget values that
	// the caller may not have passed explicitly.
	GetAgentDefinition(ctx context.Context, id string) (*models.AgentDefinition, error)
}
