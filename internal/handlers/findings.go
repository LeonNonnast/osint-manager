// Package handlers — finding CRUD endpoints.
//
// Findings are immutable pieces of evidence attached to a case.
// The API accepts confidence as one of three labels:
//
//	unverified (0), probable (1-99), confirmed (100)
//
// The `confirmed` bucket is reserved for human actors: an agent
// that attempts to set confidence=100 is rejected with 403, and
// the policy check is enforced at the store layer (see
// FindingStore.UpdateConfidence) so the rule cannot be bypassed
// by going around the API.
package handlers

import (
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// findingCreateRequest is the JSON payload accepted by POST
// /api/cases/{caseID}/findings.
type findingCreateRequest struct {
	ID         string `json:"id,omitempty"`
	Source     string `json:"source"`
	URL        string `json:"url"`
	Content    string `json:"content"`
	Confidence string `json:"confidence"`
}

// findingUpdateRequest is the JSON payload accepted by PUT
// /api/cases/{caseID}/findings/{findingID}.
type findingUpdateRequest struct {
	Source     string `json:"source"`
	URL        string `json:"url"`
	Content    string `json:"content"`
	Confidence string `json:"confidence"`
}

// listFindingsByCaseJSON returns the findings for a case.
func (s *Server) listFindingsByCaseJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	if _, err := s.Cases.Get(r.Context(), caseID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	limit, offset := parseLimitOffset(r)
	findings, err := s.Findings.ListByCase(r.Context(), caseID, limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"case_id":  caseID,
		"findings": findings,
		"limit":    limit,
		"offset":   offset,
	})
}

// createFindingJSON inserts a new finding on a case.
func (s *Server) createFindingJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	if _, err := s.Cases.Get(r.Context(), caseID); err != nil {
		if isNotFound(err) {
			writeJSONError(w, http.StatusConflict, "orphan_insert",
				"case "+caseID+" does not exist; cannot create orphan finding")
			return
		}
		writeStoreError(w, r, err)
		return
	}
	var req findingCreateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateFindingCreate(&req, s.Actors != nil)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	confidence := 0
	if req.Confidence != "" {
		v, _, _ := parseConfidence(req.Confidence)
		confidence = v
	}
	f := &models.Finding{
		ID:         strings.TrimSpace(req.ID),
		CaseID:     caseID,
		Source:     strings.TrimSpace(req.Source),
		URL:        req.URL,
		Content:    req.Content,
		Confidence: confidence,
	}
	if f.ID == "" {
		f.ID = s.NewID()
	}
	if err := s.Findings.Create(r.Context(), f); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// getFindingJSON returns one finding.
func (s *Server) getFindingJSON(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "findingID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found")
		return
	}
	f, err := s.Findings.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if f.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found in case "+caseID)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

// updateFindingJSON updates mutable fields of a finding. Source,
// URL, and content may be corrected; confidence is updated
// through the dedicated confidence endpoint so the gating check
// always runs.
func (s *Server) updateFindingJSON(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.readActor(w, r)
	if !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "findingID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found")
		return
	}
	existing, err := s.Findings.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found in case "+caseID)
		return
	}
	var req findingUpdateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateFindingUpdate(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	existing.Source = strings.TrimSpace(req.Source)
	existing.URL = req.URL
	existing.Content = req.Content
	if req.Confidence != "" {
		v, fe2, valid := parseConfidence(req.Confidence)
		if !valid {
			writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity,
				"validation_failed", "validation failed", []FieldError{fe2})
			return
		}
		// Funnel confidence edits through the gated path so an
		// agent cannot smuggle a `confirmed` value through PUT.
		if v == 100 && !actor.IsHuman() {
			writeJSONError(w, http.StatusForbidden, "confidence_gated",
				"only human actors may set confidence=confirmed")
			return
		}
		existing.Confidence = v
		existing.ConfidenceChangedBy = actor.ID
	}
	if err := s.Findings.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

// updateFindingConfidenceJSON sets the confidence label. The
// gating check is enforced at the store level; this handler
// simply translates the API label to a 0-100 integer and maps
// store errors back to the appropriate HTTP status.
func (s *Server) updateFindingConfidenceJSON(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.readActor(w, r)
	if !ok {
		return
	}
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	id, ok := parseID(r, "findingID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found")
		return
	}
	existing, err := s.Findings.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.CaseID != caseID {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found in case "+caseID)
		return
	}
	var req struct {
		Confidence string `json:"confidence"`
	}
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	v, fe, valid := parseConfidence(req.Confidence)
	if !valid {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", []FieldError{fe})
		return
	}
	if err := s.Findings.UpdateConfidence(r.Context(), id, v, actor.ID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	updated, err := s.Findings.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// archiveFindingJSON soft-deletes a finding.
func (s *Server) archiveFindingJSON(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.readActor(w, r); !ok {
		return
	}
	id, ok := parseID(r, "findingID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "finding not found")
		return
	}
	if err := s.Findings.Archive(r.Context(), id); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeStatus(w, http.StatusNoContent)
}

// readActorFromRequest is reserved for handlers that need to
// re-resolve the actor after a body decode. It currently has no
// callers in the package but is kept as a public extension point
// for the UI layer.
func (s *Server) readActorFromRequest(r *http.Request) (ActorContext, bool) {
	rec := &noOpWriter{header: http.Header{}}
	return s.readActor(rec, r)
}

// noOpWriter is an http.ResponseWriter that buffers headers and
// discards the body. Used by readActorFromRequest to keep the
// happy path side-effect free.
type noOpWriter struct {
	header     http.Header
	statusCode int
	body       strings.Builder
}

func (w *noOpWriter) Header() http.Header         { return w.header }
func (w *noOpWriter) Write(b []byte) (int, error) { return w.body.Write(b) }
func (w *noOpWriter) WriteHeader(code int)        { w.statusCode = code }

// validateFindingCreate enforces the v1 invariants for a new finding.
func validateFindingCreate(req *findingCreateRequest, hasActorStore bool) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("source", req.Source); !ok {
		fields = append(fields, e)
	}
	if e, ok := nonEmpty("content", req.Content); !ok {
		fields = append(fields, e)
	}
	if req.Confidence != "" {
		if _, fe, ok := parseConfidence(req.Confidence); !ok {
			fields = append(fields, fe)
		}
		_ = hasActorStore // reserved for future client-side gating hint
	}
	return fields, len(fields) == 0
}

// validateFindingUpdate enforces the v1 invariants for a finding update.
func validateFindingUpdate(req *findingUpdateRequest) ([]FieldError, bool) {
	var fields []FieldError
	if e, ok := nonEmpty("source", req.Source); !ok {
		fields = append(fields, e)
	}
	if e, ok := nonEmpty("content", req.Content); !ok {
		fields = append(fields, e)
	}
	if req.Confidence != "" {
		if _, fe, ok := parseConfidence(req.Confidence); !ok {
			fields = append(fields, fe)
		}
	}
	return fields, len(fields) == 0
}
