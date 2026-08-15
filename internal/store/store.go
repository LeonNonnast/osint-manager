// Package store defines the persistence interfaces for the OSINT Case
// Manager. Every domain entity exposed in pkg/models has a dedicated
// store interface with CRUD methods. Implementations (SQLite, in-memory
// test doubles, future backends) live in sub-packages and satisfy these
// interfaces; the rest of the application programs against the
// interfaces, not concrete types.
package store

import (
	"context"
	"errors"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// ErrNotFound is returned by store methods when a lookup by primary key
// yields no result. Implementations MUST wrap this sentinel so that
// callers can use errors.Is.
var ErrNotFound = errors.New("store: not found")

// ErrConflict is returned when a uniqueness constraint or version check
// rejects a write. Implementations MUST wrap this sentinel.
var ErrConflict = errors.New("store: conflict")

// ErrPolicyViolation is returned when a write is rejected by a
// domain rule that the store enforces (e.g. confidence-gating that
// disallows an agent actor from setting confidence=confirmed).
// Implementations MUST wrap this sentinel so that handlers can map
// it to HTTP 403 Forbidden.
var ErrPolicyViolation = errors.New("store: policy violation")

// ErrIdempotentReplay is returned when a write is rejected because
// the same logical request has already been applied (idempotency
// key collision with a non-pending outcome). Handlers map this to
// HTTP 409 Conflict or HTTP 200 with the prior result, depending
// on the operation.
var ErrIdempotentReplay = errors.New("store: idempotent replay")

// IsNotFound reports whether err is or wraps ErrNotFound. It is a
// thin convenience wrapper around errors.Is that keeps callers
// from importing "errors" just for the check.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// IsConflict reports whether err is or wraps ErrConflict.
func IsConflict(err error) bool { return errors.Is(err, ErrConflict) }

// IsPolicyViolation reports whether err is or wraps ErrPolicyViolation.
func IsPolicyViolation(err error) bool { return errors.Is(err, ErrPolicyViolation) }

// Lister is a small helper interface satisfied by every store that can
// return its full collection. Methods return at most `limit` items
// starting from `offset`; passing zero disables that bound.
type Lister[T any] interface {
	List(ctx context.Context, limit, offset int) ([]T, error)
}

// CaseStore persists Case aggregates.
//
// All methods are safe for concurrent use by multiple goroutines.
type CaseStore interface {
	// Create inserts a new Case. Implementations assign or honour the
	// ID and timestamps on the returned value.
	Create(ctx context.Context, c *models.Case) error

	// Get returns the Case with the given ID, or ErrNotFound.
	Get(ctx context.Context, id string) (*models.Case, error)

	// List returns cases ordered by created_at DESC.
	List(ctx context.Context, limit, offset int) ([]models.Case, error)

	// Update overwrites mutable fields of the case identified by c.ID.
	Update(ctx context.Context, c *models.Case) error

	// Archive soft-deletes the case by setting archived_at. Behaviour
	// with respect to child issues is implementation-defined; SQLite
	// cascades per the migration.
	Archive(ctx context.Context, id string) error
}

// IssueStore persists Issue rows. Issues are scoped to a Case and may
// reference a parent Issue for sub-task hierarchies.
type IssueStore interface {
	Create(ctx context.Context, i *models.Issue) error
	Get(ctx context.Context, id string) (*models.Issue, error)
	// ListByCase returns issues that belong to the given case,
	// ordered by number ASC.
	ListByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Issue, error)
	// List returns all issues, regardless of case.
	List(ctx context.Context, limit, offset int) ([]models.Issue, error)
	Update(ctx context.Context, i *models.Issue) error
	Archive(ctx context.Context, id string) error
}

// CommentStore persists flat comments attached to issues.
type CommentStore interface {
	Create(ctx context.Context, c *models.Comment) error
	Get(ctx context.Context, id string) (*models.Comment, error)
	// ListByIssue returns comments for an issue ordered by created_at ASC.
	ListByIssue(ctx context.Context, issueID string, limit, offset int) ([]models.Comment, error)
	Update(ctx context.Context, c *models.Comment) error
	Archive(ctx context.Context, id string) error
}

// FindingStore persists immutable OSINT findings.
type FindingStore interface {
	Create(ctx context.Context, f *models.Finding) error
	Get(ctx context.Context, id string) (*models.Finding, error)
	// ListByCase returns findings for a case, newest first.
	ListByCase(ctx context.Context, caseID string, limit, offset int) ([]models.Finding, error)
	Update(ctx context.Context, f *models.Finding) error
	// UpdateConfidence sets the confidence level and records who
	// changed it. Implementations should reject non-human actors in
	// the future (NON-39); the method signature reserves the hook.
	UpdateConfidence(ctx context.Context, findingID string, confidence int, changedBy string) error
	Archive(ctx context.Context, id string) error
}

// AssignmentRequestStore persists assignment requests that link issues
// to actors.
type AssignmentRequestStore interface {
	Create(ctx context.Context, a *models.AssignmentRequest) error
	Get(ctx context.Context, id string) (*models.AssignmentRequest, error)
	// ListByIssue returns assignment requests for an issue, newest first.
	ListByIssue(ctx context.Context, issueID string, limit, offset int) ([]models.AssignmentRequest, error)
	Update(ctx context.Context, a *models.AssignmentRequest) error
	Archive(ctx context.Context, id string) error
}

// ActorStore persists human and agent actors.
type ActorStore interface {
	Create(ctx context.Context, a *models.Actor) error
	Get(ctx context.Context, id string) (*models.Actor, error)
	List(ctx context.Context, limit, offset int) ([]models.Actor, error)
	Update(ctx context.Context, a *models.Actor) error
	Archive(ctx context.Context, id string) error
}

// AgentDefinitionStore persists agent capability definitions. Each
// agent definition is bound to exactly one actor.
type AgentDefinitionStore interface {
	Create(ctx context.Context, d *models.AgentDefinition) error
	Get(ctx context.Context, id string) (*models.AgentDefinition, error)
	List(ctx context.Context, limit, offset int) ([]models.AgentDefinition, error)
	Update(ctx context.Context, d *models.AgentDefinition) error
	Archive(ctx context.Context, id string) error
}
