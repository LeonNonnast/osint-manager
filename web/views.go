// Package web — view models.
//
// PageContext is the single struct every page template renders
// against. Adding fields here is the cheap way to expose more
// data to the views; the page handlers in internal/handlers/ui.go
// build a PageContext and pass it to the renderer.
//
// Splitting view models from domain models keeps the templates
// from pulling in store-internal types and lets us flatten
// shapes (e.g. an ActorView instead of *models.Actor) so the
// templates can call helpers like .IsHuman without nil checks.
package web

import (
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// ActorView is a flat actor projection used by the templates.
// The Kind field is a string so the template can use it as a
// CSS class suffix without converting from the typed enum.
type ActorView struct {
	ID   string
	Kind string // "human" or "agent"
	Name string
}

// IsHuman reports whether the view is a human actor. The
// templates use this to gate UI affordances (Approve buttons,
// editable confidence dropdown, etc.).
func (a ActorView) IsHuman() bool { return a.Kind == "human" }

// IsAgent reports whether the view is an agent actor.
func (a ActorView) IsAgent() bool { return a.Kind == "agent" }

// Flash is a one-shot notice rendered at the top of a page.
// The handler layer sets it before redirecting after a POST
// (e.g. ?flash=created) and clears it on the next request.
type Flash struct {
	Kind    string // "success", "error", or "notice"
	Message string
}

// PageContext is the single struct every page template renders
// against. Every field is optional; a page that does not need
// Issues simply leaves the slice nil.
type PageContext struct {
	// Title is the page title (rendered as <title> and h1 by
	// the layout).
	Title string
	// ActiveNav marks which top-nav entry is active. The
	// layout highlights the matching link.
	ActiveNav string
	// Actor is the session actor; nil means unauthenticated.
	Actor ActorView
	// SwitchHref is the link the topbar renders to switch
	// session actors (the v1 stand-in for login).
	SwitchHref string
	// Flash is an optional one-shot notice.
	Flash *Flash

	// Errors carries per-field validation errors. The form
	// templates look up the field name to render inline
	// messages; the layout's error partial uses the map for
	// a summary list.
	Errors map[string]string

	// --- Case list ---
	Cases  []models.Case
	Total  int
	Limit  int
	Offset int
	Form   CaseForm

	// --- Case detail ---
	Case     *models.Case
	Issues   []models.Issue
	Findings []models.Finding

	// --- Issue detail ---
	Issue       *models.Issue
	Comments    []models.Comment
	Assignments []models.AssignmentRequest
}

// CaseForm holds the case-create form state. The handlers
// re-populate the form on 422 to preserve the user's input.
type CaseForm struct {
	Title             string
	Description       string
	Status            string
	IssueTitle        string
	IssueDescription  string
	IssuePriority     string
	FindingSource     string
	FindingURL        string
	FindingContent    string
	FindingConfidence string
	CommentBody       string
	CommentKind       string
	AssignmentReason  string
}
