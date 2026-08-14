// Package handlers — assignment request flow.
//
// Lifecycle:
//
//	Agent:   POST /api/cases/{c}/issues/{i}/assignments          → pending
//	Human:   PATCH …/assignments/{requestID} {"status": "accepted"} → accepted
//	Human:   PATCH …/assignments/{requestID} {"status": "rejected"} → rejected
//	Agent:   PATCH …/assignments/{requestID} {"status": "revoked"}  → revoked
//
// Idempotency:
//   - PATCH with the same desired status against an already-terminal
//     request is a no-op success (200 + the stored state).
//   - PATCH that asks for a status transition not allowed by the
//     state machine (e.g. accepted → pending) is rejected with 409.
//   - POST that creates a request when one is already pending for
//     the same (issue, actor) pair returns 409 to make the
//     collision explicit.
//
// Policy:
//   - Only human actors can move a request to `accepted` or
//     `rejected` (the approval action).
//   - Agent actors can only `revoke` their own pending request.
package handlers

import (
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// assignmentCreateRequest is the JSON payload accepted by POST
// /api/cases/{c}/issues/{i}/assignments.
type assignmentCreateRequest struct {
	ID      string `json:"id,omitempty"`
	ActorID string `json:"actor_id"`
	Reason  string `json:"reason"`
}

// assignmentPatchRequest is the JSON payload accepted by PATCH
// /api/cases/{c}/issues/{i}/assignments/{requestID}.
type assignmentPatchRequest struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// listAssignmentsByIssueJSON returns the assignment requests for
// an issue.
func (s *Server) listAssignmentsByIssueJSON(w http.ResponseWriter, r *http.Request) {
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
	requests, err := s.Assignments.ListByIssue(r.Context(), issueID, limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issue_id": issueID,
		"requests": requests,
		"limit":    limit,
		"offset":   offset,
	})
}

// createAssignmentJSON creates a new pending assignment request.
// The actor defaults to the calling actor when not provided.
// When the same (issue, actor) pair already has a pending
// request, the call returns 409.
func (s *Server) createAssignmentJSON(w http.ResponseWriter, r *http.Request) {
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
	var req assignmentCreateRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateAssignmentCreate(&req, actor)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	subjectID := strings.TrimSpace(req.ActorID)
	if subjectID == "" {
		subjectID = actor.ID
	}
	// Idempotency: refuse to create a second pending request for
	// the same (issue, actor) pair. Other (terminal) requests are
	// not a collision.
	existing, err := s.Assignments.ListByIssue(r.Context(), issueID, 0, 0)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	for _, prior := range existing {
		if prior.ActorID == subjectID && prior.Status == models.AssignmentRequestStatusPending {
			writeJSONError(w, http.StatusConflict, "duplicate_request",
				"pending assignment request already exists for this issue+actor")
			return
		}
	}
	ar := &models.AssignmentRequest{
		ID:      strings.TrimSpace(req.ID),
		IssueID: issueID,
		ActorID: subjectID,
		Status:  models.AssignmentRequestStatusPending,
		Reason:  req.Reason,
	}
	if ar.ID == "" {
		ar.ID = s.NewID()
	}
	if err := s.Assignments.Create(r.Context(), ar); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ar)
}

// getAssignmentJSON returns one assignment request.
func (s *Server) getAssignmentJSON(w http.ResponseWriter, r *http.Request) {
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
	id, ok := parseID(r, "requestID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "assignment request not found")
		return
	}
	ar, err := s.Assignments.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if ar.IssueID != issueID {
		writeJSONError(w, http.StatusNotFound, "not_found", "assignment request not found on issue "+issueID)
		return
	}
	writeJSON(w, http.StatusOK, ar)
}

// updateAssignmentJSON transitions the request. The transition
// matrix is enforced here; PATCH is idempotent for transitions
// that do not change the state.
func (s *Server) updateAssignmentJSON(w http.ResponseWriter, r *http.Request) {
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
	id, ok := parseID(r, "requestID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "assignment request not found")
		return
	}
	var req assignmentPatchRequest
	fields, err := decodeJSON(r, &req)
	if err != nil {
		writeJSONErrorWithDetails(w, http.StatusBadRequest, "bad_request", "invalid request body", fields)
		return
	}
	fe, ok := validateAssignmentPatch(&req)
	if !ok {
		writeJSONErrorWithDetails(w, http.StatusUnprocessableEntity, "validation_failed", "validation failed", fe)
		return
	}
	desired := models.AssignmentRequestStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	existing, err := s.Assignments.Get(r.Context(), id)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.IssueID != issueID {
		writeJSONError(w, http.StatusNotFound, "not_found", "assignment request not found on issue "+issueID)
		return
	}
	// Idempotent re-application: if the desired state matches the
	// stored state, return 200 with the stored value.
	if existing.Status == desired {
		writeJSON(w, http.StatusOK, existing)
		return
	}
	if !canTransition(existing.Status, desired) {
		writeJSONError(w, http.StatusConflict, "invalid_transition",
			"cannot transition assignment request from "+string(existing.Status)+" to "+string(desired))
		return
	}
	// Policy: only humans may accept or reject; only the
	// requesting agent may revoke.
	if desired == models.AssignmentRequestStatusAccepted ||
		desired == models.AssignmentRequestStatusRejected {
		if !actor.IsHuman() {
			writeJSONError(w, http.StatusForbidden, "approval_required",
				"only human actors may accept or reject assignment requests")
			return
		}
	}
	if desired == models.AssignmentRequestStatusRevoked {
		if !actor.IsAgent() {
			writeJSONError(w, http.StatusForbidden, "revoke_requires_agent",
				"only the requesting agent may revoke an assignment request")
			return
		}
		if existing.ActorID != actor.ID {
			writeJSONError(w, http.StatusForbidden, "not_owner",
				"only the requesting agent may revoke this assignment request")
			return
		}
	}
	existing.Status = desired
	if req.Reason != "" {
		existing.Reason = req.Reason
	}
	if err := s.Assignments.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, existing)
}

// canTransition encodes the assignment-request state machine.
// Allowed transitions:
//
//	pending   → accepted | rejected | revoked
//	accepted  → revoked   (rare; agent declines after approval)
//	rejected  → (terminal)
//	revoked   → (terminal)
func canTransition(from, to models.AssignmentRequestStatus) bool {
	switch from {
	case models.AssignmentRequestStatusPending:
		return to == models.AssignmentRequestStatusAccepted ||
			to == models.AssignmentRequestStatusRejected ||
			to == models.AssignmentRequestStatusRevoked
	case models.AssignmentRequestStatusAccepted:
		return to == models.AssignmentRequestStatusRevoked
	}
	return false
}

// validateAssignmentCreate enforces the v1 invariants for a new
// assignment request.
func validateAssignmentCreate(req *assignmentCreateRequest, actor ActorContext) ([]FieldError, bool) {
	var fields []FieldError
	if strings.TrimSpace(req.ActorID) == "" {
		// The default is the calling actor — no error.
		_ = actor
	} else {
		// When a subject is named, only humans can request on
		// behalf of another actor (an orchestrator pattern). In
		// v1, agents are limited to self-assignment to keep the
		// approval loop tight.
		if actor.IsAgent() && req.ActorID != actor.ID {
			fields = append(fields, FieldError{Field: "actor_id",
				Message: "agent actors may only request assignment for themselves"})
		}
	}
	if len(req.Reason) > 4096 {
		fields = append(fields, FieldError{Field: "reason", Message: "must be <= 4096 characters"})
	}
	return fields, len(fields) == 0
}

// validateAssignmentPatch enforces the v1 invariants for an
// assignment-request patch.
func validateAssignmentPatch(req *assignmentPatchRequest) ([]FieldError, bool) {
	var fields []FieldError
	if _, ok := oneOf("status", strings.ToLower(strings.TrimSpace(req.Status)),
		"accepted", "rejected", "revoked", "pending"); !ok {
		fields = append(fields, FieldError{Field: "status",
			Message: "must be one of: accepted, rejected, revoked, pending"})
	}
	if len(req.Reason) > 4096 {
		fields = append(fields, FieldError{Field: "reason", Message: "must be <= 4096 characters"})
	}
	return fields, len(fields) == 0
}
