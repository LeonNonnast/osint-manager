// Package handlers — case CRUD endpoints.
//
// Routes:
//
//	GET    /api/cases                       — list (paginated)
//	POST   /api/cases                       — create
//	GET    /api/cases/{caseID}              — read
//	PUT    /api/cases/{caseID}              — update
//	POST   /api/cases/{caseID}/archive      — soft-delete
//
// The same logic is exposed at /partials/cases and
// /partials/cases/{caseID} for the htmx UI. The partial surface
// accepts the same JSON input format and responds with HTML
// fragments (rendered by the templates in a later slice); for v1
// the partials return a tiny JSON wrapper so the wiring is
// exercised end-to-end without committing to a template engine.
package handlers

import (
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// caseCreateRequest is the JSON payload accepted by POST /api/cases.
type caseCreateRequest struct {
	ID          string `json:"id,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

// caseUpdateRequest is the JSON payload accepted by PUT /api/cases/{id}.
type caseUpdateRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

// listCasesJSON lists cases with limit/offset pagination.
func (s *Server) listCasesJSON(w http.ResponseWriter, r *http.Request) {
	limit, offset := parseLimitOffset(r)
	cases, err := s.Cases.List(r.Context(), limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if cases == nil {
		cases = []models.Case{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cases":  cases,
		"limit":  limit,
		"offset": offset,
	})
}

// createCaseJSON creates a new case.
func (s *Server) createCaseJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	var req caseCreateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateCaseCreate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	status := models.CaseStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	if status == "" {
		status = models.CaseStatusOpen
	}
	c := &models.Case{
		ID:          strings.TrimSpace(req.ID),
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Status:      status,
	}
	if c.ID == "" {
		c.ID = s.NewID()
	}
	if err := s.Cases.Create(r.Context(), c); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// getCaseJSON returns one case.
func (s *Server) getCaseJSON(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	c, err := s.Cases.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// updateCaseJSON updates mutable fields of a case.
func (s *Server) updateCaseJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	id, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	existing, err := s.Cases.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	var req caseUpdateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateCaseUpdate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	existing.Title = strings.TrimSpace(req.Title)
	existing.Description = req.Description
	if req.Status != "" {
		existing.Status = models.CaseStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	}
	if err := s.Cases.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

// archiveCaseJSON soft-deletes a case. The schema cascades the
// archive to child issues, comments, findings, and assignment
// requests.
func (s *Server) archiveCaseJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	id, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	if err := s.Cases.Archive(r.Context(), id); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeStatus(w, http.StatusNoContent)
}

// validateCaseCreate enforces the v1 invariants for a new case.
func validateCaseCreate(req *caseCreateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("title", req.Title); !ok {
		fields = append(fields, e)
	}
	if req.Status != "" {
		if _, ok := oneOf("status", strings.ToLower(strings.TrimSpace(req.Status)),
			"open", "active", "closed", "archived"); !ok {
			fields = append(fields, FieldError{Field: "status",
				Message: "must be one of: open, active, closed, archived"})
		}
	}
	return fields, len(fields) == 0
}

// validateCaseUpdate enforces the v1 invariants for a case update.
func validateCaseUpdate(req *caseUpdateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("title", req.Title); !ok {
		fields = append(fields, e)
	}
	if req.Status != "" {
		if _, ok := oneOf("status", strings.ToLower(strings.TrimSpace(req.Status)),
			"open", "active", "closed", "archived"); !ok {
			fields = append(fields, FieldError{Field: "status",
				Message: "must be one of: open, active, closed, archived"})
		}
	}
	return fields, len(fields) == 0
}
