// Package handlers — issue CRUD endpoints.
//
// Issues are scoped to a case. The API enforces that constraint:
// an orphan POST (no valid case) returns 409 Conflict rather than
// silently inserting. The schema's foreign key is the backstop;
// the explicit check gives clients a clear error path.
package handlers

import (
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// issueCreateRequest is the JSON payload accepted by POST
// /api/cases/{caseID}/issues.
type issueCreateRequest struct {
	ID          string  `json:"id,omitempty"`
	ParentID    *string `json:"parent_id,omitempty"`
	Number      *int    `json:"number,omitempty"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
}

// issueUpdateRequest is the JSON payload accepted by PUT
// /api/cases/{caseID}/issues/{issueID}.
type issueUpdateRequest struct {
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Status      string  `json:"status"`
	Priority    string  `json:"priority"`
	ParentID    *string `json:"parent_id,omitempty"`
	Number      int     `json:"number"`
}

// listIssuesByCaseJSON returns the issues for a case.
func (s *Server) listIssuesByCaseJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	// Verify the case exists so we can distinguish "no issues"
	// from "no such case".
	if _, err := s.Cases.Get(r.Context(), caseID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	limit, offset := parseLimitOffset(r)
	issues, err := s.Issues.ListByCase(r.Context(), caseID, limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"case_id": caseID,
		"issues":  issues,
		"limit":   limit,
		"offset":  offset,
	})
}

// createIssueJSON inserts a new issue under a case. Orphan
// inserts (case not found) become 409 Conflict per the spec.
func (s *Server) createIssueJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	// Ensure the case exists. This also prevents an orphan insert
	// from leaking past the foreign-key check as a 500.
	if _, err := s.Cases.Get(r.Context(), caseID); err != nil {
		if isNotFound(err) {
			writeJSONError(w, http.StatusConflict, "orphan_insert",
				"case "+caseID+" does not exist; cannot create orphan issue")
			return
		}
		writeStoreError(w, r, err)
		return
	}
	var req issueCreateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateIssueCreate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	number := 0
	if req.Number != nil {
		number = *req.Number
	}
	if number == 0 {
		// Auto-assign the next number for the case.
		next, err := s.nextIssueNumber(r, caseID)
		if err != nil {
			writeStoreError(w, r, err)
			return
		}
		number = next
	}
	status := models.IssueStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	if status == "" {
		status = models.IssueStatusBacklog
	}
	priority := strings.TrimSpace(req.Priority)
	if priority == "" {
		priority = "normal"
	}
	issue := &models.Issue{
		ID:          strings.TrimSpace(req.ID),
		CaseID:      caseID,
		ParentID:    req.ParentID,
		Number:      number,
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Status:      status,
		Priority:    priority,
	}
	if issue.ID == "" {
		issue.ID = s.NewID()
	}
	if err := s.Issues.Create(r.Context(), issue); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, issue)
}

// getIssueJSON returns one issue.
func (s *Server) getIssueJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	issue, err := s.Issues.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if issue.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found in case "+caseID)
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

// updateIssueJSON updates mutable fields of an issue.
func (s *Server) updateIssueJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	existing, err := s.Issues.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found in case "+caseID)
		return
	}
	var req issueUpdateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateIssueUpdate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	existing.Title = strings.TrimSpace(req.Title)
	existing.Description = req.Description
	if req.Status != "" {
		existing.Status = models.IssueStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	}
	if req.Priority != "" {
		existing.Priority = strings.TrimSpace(req.Priority)
	}
	if req.ParentID != nil {
		existing.ParentID = req.ParentID
	}
	if req.Number != 0 {
		existing.Number = req.Number
	}
	if err := s.Issues.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

// archiveIssueJSON soft-deletes an issue.
func (s *Server) archiveIssueJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "issueID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found")
		return
	}
	existing, err := s.Issues.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "issue not found in case "+caseID)
		return
	}
	if err := s.Issues.Archive(r.Context(), id); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeStatus(w, http.StatusNoContent)
}

// nextIssueNumber returns the next available issue number for the
// case (max + 1, or 1 if the case has no issues yet).
func (s *Server) nextIssueNumber(r *http.Request, caseID string) (int, error) {
	issues, err := s.Issues.ListByCase(r.Context(), caseID, 0, 0)
	if err != nil {
		return 0, err
	}
	max := 0
	for _, i := range issues {
		if i.Number > max {
			max = i.Number
		}
	}
	return max + 1, nil
}

// isNotFound reports whether err is a store.ErrNotFound.
func isNotFound(err error) bool { return store.IsNotFound(err) }

// validateIssueCreate enforces v1 invariants for a new issue.
func validateIssueCreate(req *issueCreateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("title", req.Title); !ok {
		fields = append(fields, e)
	}
	if req.Status != "" {
		if _, ok := oneOf("status", strings.ToLower(strings.TrimSpace(req.Status)),
			"backlog", "todo", "in_progress", "in_review", "done", "blocked", "cancelled"); !ok {
			fields = append(fields, FieldError{Field: "status",
				Message: "must be one of: backlog, todo, in_progress, in_review, done, blocked, cancelled"})
		}
	}
	return fields, len(fields) == 0
}

// validateIssueUpdate enforces v1 invariants for an issue update.
func validateIssueUpdate(req *issueUpdateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("title", req.Title); !ok {
		fields = append(fields, e)
	}
	if req.Status != "" {
		if _, ok := oneOf("status", strings.ToLower(strings.TrimSpace(req.Status)),
			"backlog", "todo", "in_progress", "in_review", "done", "blocked", "cancelled"); !ok {
			fields = append(fields, FieldError{Field: "status",
				Message: "must be one of: backlog, todo, in_progress, in_review, done, blocked, cancelled"})
		}
	}
	if req.Number < 0 {
		fields = append(fields, FieldError{Field: "number", Message: "must be >= 0"})
	}
	return fields, len(fields) == 0
}
