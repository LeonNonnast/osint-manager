// Package models holds the domain types persisted by the OSINT Case Manager.
//
// These structs are the canonical, store-agnostic representation of the
// entities described in the v1 epic data model. They are intentionally
// free of database, transport, and UI concerns so that any backend
// implementation (SQLite, in-memory test double, future Postgres) can
// reuse them without modification.
package models

import "time"

// CaseStatus represents the lifecycle state of an investigation case.
type CaseStatus string

const (
	CaseStatusOpen     CaseStatus = "open"
	CaseStatusActive   CaseStatus = "active"
	CaseStatusClosed   CaseStatus = "closed"
	CaseStatusArchived CaseStatus = "archived"
)

// CaseSensitivity classifies how strictly a case must remain local.
// The resolver in internal/llm uses this to refuse cloud endpoints
// even when the case has opt-in for them. The level maps 1:1 to the
// CHECK constraint in migration 0002.
type CaseSensitivity string

const (
	// CaseSensitivityNormal is the default. No special handling.
	CaseSensitivityNormal CaseSensitivity = "normal"
	// CaseSensitivityInternal flags a case as not for broad sharing
	// but still eligible for cloud models when allow_cloud is true.
	CaseSensitivityInternal CaseSensitivity = "internal"
	// CaseSensitivityConfidential forces the model layer to refuse
	// any cloud-backed model regardless of allow_cloud. The value is
	// hard-enforced; UI flags cannot override it.
	CaseSensitivityConfidential CaseSensitivity = "confidential"
)

// Valid reports whether s is one of the three documented sensitivity
// levels. Empty strings are treated as invalid so callers can detect
// missing values explicitly.
func (s CaseSensitivity) Valid() bool {
	switch s {
	case CaseSensitivityNormal, CaseSensitivityInternal, CaseSensitivityConfidential:
		return true
	}
	return false
}

// IsCloudForbidden reports whether this sensitivity level must never
// use a cloud endpoint. The resolver centralises the rule so the
// same logic is shared by every call site.
func (s CaseSensitivity) IsCloudForbidden() bool {
	return s == CaseSensitivityConfidential
}

// Case is the top-level investigation container. A case groups issues,
// findings, and actors that belong to the same line of inquiry.
type Case struct {
	ID          string     `json:"id" db:"id"`
	Title       string     `json:"title" db:"title"`
	Description string     `json:"description" db:"description"`
	Status      CaseStatus `json:"status" db:"status"`
	// Model overrides the agent's default model for this case. An
	// empty string means "use the agent definition default". The
	// model name follows Ollama's `<name>[:tag]` convention; the
	// `:cloud` tag routes to the configured cloud endpoint.
	Model string `json:"model" db:"model"`
	// AllowCloud opts the case in to cloud-backed models. Cloud
	// access is still refused when Sensitivity is Confidential.
	AllowCloud bool `json:"allow_cloud" db:"allow_cloud"`
	// Sensitivity sets the data-classification level for the case.
	// See CaseSensitivity for semantics.
	Sensitivity CaseSensitivity `json:"sensitivity" db:"sensitivity"`
	CreatedAt   time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at" db:"updated_at"`
	ArchivedAt  *time.Time      `json:"archived_at,omitempty" db:"archived_at"`
}

// IssueStatus mirrors the workflow values used by the issue tracker.
type IssueStatus string

const (
	IssueStatusBacklog    IssueStatus = "backlog"
	IssueStatusTodo       IssueStatus = "todo"
	IssueStatusInProgress IssueStatus = "in_progress"
	IssueStatusInReview   IssueStatus = "in_review"
	IssueStatusDone       IssueStatus = "done"
	IssueStatusBlocked    IssueStatus = "blocked"
	IssueStatusCancelled  IssueStatus = "cancelled"
)

// Issue is a unit of work tracked against a case. Issues can have a
// parent issue to form sub-task hierarchies and are addressed by
// AssignmentRequests.
type Issue struct {
	ID          string      `json:"id" db:"id"`
	CaseID      string      `json:"case_id" db:"case_id"`
	ParentID    *string     `json:"parent_id,omitempty" db:"parent_id"`
	Number      int         `json:"number" db:"number"`
	Title       string      `json:"title" db:"title"`
	Description string      `json:"description" db:"description"`
	Status      IssueStatus `json:"status" db:"status"`
	Priority    string      `json:"priority" db:"priority"`
	CreatedAt   time.Time   `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at" db:"updated_at"`
	ArchivedAt  *time.Time  `json:"archived_at,omitempty" db:"archived_at"`
}

// CommentKind discriminates the origin of a comment.
type CommentKind string

const (
	CommentKindHuman    CommentKind = "human"
	CommentKindAgent    CommentKind = "agent"
	CommentKindToolCall CommentKind = "tool_call"
	CommentKindSystem   CommentKind = "system"
)

// Comment is a free-form note attached to an issue. Comments form a
// flat list; threading is a presentation concern.
type Comment struct {
	ID         string      `json:"id" db:"id"`
	IssueID    string      `json:"issue_id" db:"issue_id"`
	AuthorID   string      `json:"author_id" db:"author_id"`
	Kind       CommentKind `json:"kind" db:"kind"`
	Body       string      `json:"body" db:"body"`
	CreatedAt  time.Time   `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time   `json:"updated_at" db:"updated_at"`
	ArchivedAt *time.Time  `json:"archived_at,omitempty" db:"archived_at"`
}

// Finding is a piece of OSINT evidence associated with a case. Findings
// are immutable once captured; corrections are recorded as new findings.
type Finding struct {
	ID                  string     `json:"id" db:"id"`
	CaseID              string     `json:"case_id" db:"case_id"`
	Source              string     `json:"source" db:"source"`
	URL                 string     `json:"url" db:"url"`
	Content             string     `json:"content" db:"content"`
	Confidence          int        `json:"confidence" db:"confidence"`
	ConfidenceChangedBy string     `json:"confidence_changed_by,omitempty" db:"confidence_changed_by"`
	CreatedAt           time.Time  `json:"created_at" db:"created_at"`
	ArchivedAt          *time.Time `json:"archived_at,omitempty" db:"archived_at"`
}

// AssignmentRequestStatus tracks the lifecycle of a request to assign
// an issue to an actor.
type AssignmentRequestStatus string

const (
	AssignmentRequestStatusPending  AssignmentRequestStatus = "pending"
	AssignmentRequestStatusAccepted AssignmentRequestStatus = "accepted"
	AssignmentRequestStatusRejected AssignmentRequestStatus = "rejected"
	AssignmentRequestStatusRevoked  AssignmentRequestStatus = "revoked"
)

// AssignmentRequest captures the intent and outcome of assigning work.
type AssignmentRequest struct {
	ID         string                  `json:"id" db:"id"`
	IssueID    string                  `json:"issue_id" db:"issue_id"`
	ActorID    string                  `json:"actor_id" db:"actor_id"`
	Status     AssignmentRequestStatus `json:"status" db:"status"`
	Reason     string                  `json:"reason" db:"reason"`
	CreatedAt  time.Time               `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time               `json:"updated_at" db:"updated_at"`
	ArchivedAt *time.Time              `json:"archived_at,omitempty" db:"archived_at"`
}

// ActorKind discriminates between human and agent actors.
type ActorKind string

const (
	ActorKindHuman ActorKind = "human"
	ActorKindAgent ActorKind = "agent"
)

// Actor is a participant in the system. Both human operators and
// software agents are modelled uniformly.
type Actor struct {
	ID         string     `json:"id" db:"id"`
	Kind       ActorKind  `json:"kind" db:"kind"`
	Name       string     `json:"name" db:"name"`
	Email      string     `json:"email,omitempty" db:"email"`
	CreatedAt  time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at" db:"updated_at"`
	ArchivedAt *time.Time `json:"archived_at,omitempty" db:"archived_at"`
}

// AgentDefinition describes a registered software agent — its role,
// capabilities, and the model that backs it. Used by the orchestrator
// to route work.
type AgentDefinition struct {
	ID          string     `json:"id" db:"id"`
	ActorID     string     `json:"actor_id" db:"actor_id"`
	Name        string     `json:"name" db:"name"`
	Role        string     `json:"role" db:"role"`
	Description string     `json:"description" db:"description"`
	Model       string     `json:"model" db:"model"`
	Config      string     `json:"config,omitempty" db:"config"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at" db:"updated_at"`
	ArchivedAt  *time.Time `json:"archived_at,omitempty" db:"archived_at"`
}
