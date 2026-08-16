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

// Case is the top-level investigation container. A case groups issues,
// findings, and actors that belong to the same line of inquiry.
//
// ToolScope and CostLimitCents are NON-37 governance fields: they
// cap what tools the agent loop can invoke and how much can be
// spent on paid APIs during the investigation. Both are optional;
// ToolScope=nil means "any tool is allowed" and CostLimitCents=nil
// means "no spending cap".
type Case struct {
	ID             string     `json:"id" db:"id"`
	Title          string     `json:"title" db:"title"`
	Description    string     `json:"description" db:"description"`
	Status         CaseStatus `json:"status" db:"status"`
	ToolScope      []string   `json:"tool_scope,omitempty" db:"tool_scope"`
	CostLimitCents *int64     `json:"cost_limit_cents,omitempty" db:"cost_limit_cents"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at" db:"updated_at"`
	ArchivedAt     *time.Time `json:"archived_at,omitempty" db:"archived_at"`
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
//
// Budget and capability fields (MaxToolCalls, MaxDurationMinutes,
// ToolScope, AllowCloud, Skills) live on the same struct so the
// store can persist them without changing its method signatures.
// The Agent Loop Engine reads these values on every Run to enforce
// the hard limits and route tools correctly.
type AgentDefinition struct {
	ID                 string     `json:"id" db:"id"`
	ActorID            string     `json:"actor_id" db:"actor_id"`
	Name               string     `json:"name" db:"name"`
	Role               string     `json:"role" db:"role"`
	Description        string     `json:"description" db:"description"`
	Model              string     `json:"model" db:"model"`
	Config             string     `json:"config,omitempty" db:"config"`
	MaxToolCalls       int        `json:"max_tool_calls" db:"max_tool_calls"`
	MaxDurationMinutes int        `json:"max_duration_minutes" db:"max_duration_minutes"`
	ToolScope          []string   `json:"tool_scope" db:"tool_scope"`
	AllowCloud         bool       `json:"allow_cloud" db:"allow_cloud"`
	Skills             []string   `json:"skills" db:"skills"`
	CreatedAt          time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at" db:"updated_at"`
	ArchivedAt         *time.Time `json:"archived_at,omitempty" db:"archived_at"`
}
