// Package handlers — comment CRUD endpoints.
//
// Comments are flat and attached to an issue. The v1 spec accepts
// three kinds: tool_call, human, agent. A fourth kind (system) is
// reserved for internal bookkeeping and is rejected at the API
// edge; the SQLite CHECK constraint is the backstop.
//
// Every write requires an actor header (X-Actor). The actor is
// stored on the comment as the author.
package handlers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// allowedCommentKinds is the set of `kind` values accepted by the
// v1 API. The system kind is intentionally excluded — comments
// are only authored by humans and agents, never by the platform
// itself in the user-facing surface.
var allowedCommentKinds = []string{
	string(models.CommentKindToolCall),
	string(models.CommentKindHuman),
	string(models.CommentKindAgent),
}

// commentCreateRequest is the JSON payload accepted by POST
// /api/cases/{caseID}/issues/{issueID}/comments.
type commentCreateRequest struct {
	ID       string `json:"id,omitempty"`
	AuthorID string `json:"author_id,omitempty"`
	Kind     string `json:"kind"`
	Body     string `json:"body"`
}

// commentUpdateRequest is the JSON payload accepted by PUT
// /api/cases/{caseID}/issues/{issueID}/comments/{commentID}.
type commentUpdateRequest struct {
	Body string `json:"body"`
	Kind string `json:"kind"`
}

// listCommentsByIssueJSON returns the comments for an issue.
func (s *Server) listCommentsByIssueJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	if err := s.requireIssueInCase(r, caseID, issueID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	limit, offset := parseLimitOffset(r)
	comments, err := s.Comments.ListByIssue(r.Context(), issueID, limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue_id": issueID,
		"comments": comments,
		"limit":    limit,
		"offset":   offset,
	})
}

// createCommentJSON inserts a new comment on an issue.
func (s *Server) createCommentJSON(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.readActor(w, r)
	if !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	if err := s.requireIssueInCase(r, caseID, issueID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req commentCreateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateCommentCreate(&req, actor)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	// The actor on the comment is the calling actor unless the
	// caller (e.g. an orchestrator) explicitly authorises another
	// id. v1 keeps the override path but trusts the header.
	authorID := strings.TrimSpace(req.AuthorID)
	if authorID == "" {
		authorID = actor.ID
	}
	comment := &models.Comment{
		ID:       strings.TrimSpace(req.ID),
		IssueID:  issueID,
		AuthorID: authorID,
		Kind:     models.CommentKind(strings.ToLower(strings.TrimSpace(req.Kind))),
		Body:     req.Body,
	}
	if comment.ID == "" {
		comment.ID = s.NewID()
	}
	if err := s.Comments.Create(r.Context(), comment); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

// getCommentJSON returns one comment.
func (s *Server) getCommentJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	id, ok := parseID(r, "commentID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "comment not found")
		return
	}
	if err := s.requireIssueInCase(r, caseID, issueID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	comment, err := s.Comments.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if comment.IssueID != issueID {
		writeJSONError(w, http.StatusNotFound, "not_found", "comment not found on issue "+issueID)
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

// updateCommentJSON updates mutable fields of a comment. Only
// body and kind can be changed; author_id is immutable.
func (s *Server) updateCommentJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	id, ok := parseID(r, "commentID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "comment not found")
		return
	}
	if err := s.requireIssueInCase(r, caseID, issueID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	existing, err := s.Comments.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.IssueID != issueID {
		writeJSONError(w, http.StatusNotFound, "not_found", "comment not found on issue "+issueID)
		return
	}
	var req commentUpdateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateCommentUpdate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	existing.Body = req.Body
	if req.Kind != "" {
		existing.Kind = models.CommentKind(strings.ToLower(strings.TrimSpace(req.Kind)))
	}
	if err := s.Comments.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

// archiveCommentJSON soft-deletes a comment.
func (s *Server) archiveCommentJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	id, ok := parseID(r, "commentID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "comment not found")
		return
	}
	existing, err := s.Comments.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.Comments.Archive(r.Context(), existing.ID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeStatus(w, http.StatusNoContent)
}

// requireIssueInCase fetches the issue and verifies that it
// belongs to the case identified in the URL. Returns store.ErrNotFound
// when either lookup fails so the caller can write a 404.
func (s *Server) requireIssueInCase(r *http.Request, caseID, issueID string) error {
	issue, err := s.Issues.Get(r.Context(), issueID)
	if err != nil {
		return err
	}
	if issue.CaseID != caseID {
		return errIssueCaseMismatch
	}
	return nil
}

// errIssueCaseMismatch is returned when an issue is requested via
// a path that points to a different case. It is wrapped in
// store.ErrNotFound so the store-error mapper turns it into 404.
var errIssueCaseMismatch = fmt.Errorf("issue does not belong to case: %w", store.ErrNotFound)

// validateCommentCreate enforces the v1 invariants for a new
// comment. The kind must be in the allowed set; the body must
// be non-empty. The author is always derived from the actor
// header; explicit overrides go through author_id but the actor
// kind still has to match the comment kind (e.g. an agent actor
// cannot post a `human` comment).
func validateCommentCreate(req *commentCreateRequest, actor ActorContext) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("body", req.Body); !ok {
		fields = append(fields, e)
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if e, ok := oneOf("kind", kind, allowedCommentKinds...); !ok {
		fields = append(fields, e)
	}
	// kind/actor cross-check: a human actor must author a human
	// comment, an agent actor must author agent or tool_call.
	switch {
	case actor.IsHuman() && kind != "" && kind != string(models.CommentKindHuman):
		fields = append(fields, FieldError{Field: "kind",
			Message: "human actors may only author human comments"})
	case actor.IsAgent() && kind == string(models.CommentKindHuman):
		fields = append(fields, FieldError{Field: "kind",
			Message: "agent actors may not author human comments"})
	}
	return fields, len(fields) == 0
}

// validateCommentUpdate enforces the v1 invariants for a comment
// update. The body is required; the kind, when present, must
// remain within the allowed set.
func validateCommentUpdate(req *commentUpdateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("body", req.Body); !ok {
		fields = append(fields, e)
	}
	if req.Kind != "" {
		if e, ok := oneOf("kind", strings.ToLower(strings.TrimSpace(req.Kind)),
			allowedCommentKinds...); !ok {
			fields = append(fields, e)
		}
	}
	return fields, len(fields) == 0
}
