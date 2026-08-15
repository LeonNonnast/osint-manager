// Package handlers wires the HTTP transport for the OSINT Case
// Manager. It is the layer between the chi router and the store
// interfaces defined in internal/store.
//
// The handlers expose a JSON API for programmatic clients and HTML
// form endpoints for the htmx-driven UI. Both surfaces share the
// same validation and store-error mapping; only the response
// rendering differs. JSON clients receive machine-readable error
// envelopes; form clients receive an HTTP 422 with the offending
// form re-rendered so the user can correct their input.
//
// The package is intentionally self-contained: it depends only on
// the store interfaces, the domain models, and chi. No template
// rendering or static-asset serving lives here — that belongs to
// the UI layer in a later slice.
package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// ActorHeader is the HTTP header used to identify the calling
// actor. It is the v1 stand-in for an authenticated session; later
// versions will replace it with a real session cookie or bearer
// token. Values are formatted as "<kind>:<id>" where <kind> is
// either "human" or "agent". Missing or malformed headers are
// rejected with 401.
const ActorHeader = "X-Actor"

// ContentTypeJSON is the canonical content type for JSON responses.
const ContentTypeJSON = "application/json; charset=utf-8"

// ContentTypeHTML is the canonical content type for HTML fragments
// and pages.
const ContentTypeHTML = "text/html; charset=utf-8"

// ErrorResponse is the canonical JSON error envelope.
type ErrorResponse struct {
	Error   string         `json:"error"`
	Code    string         `json:"code,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

// FieldError is a single field-level validation error.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// writeJSONError writes a JSON error envelope with the given status.
func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	writeJSONErrorWithDetails(w, status, code, message, nil)
}

// writeJSONErrorWithDetails writes a JSON error envelope that also
// carries per-field validation details (used for 422 responses).
func writeJSONErrorWithDetails(w http.ResponseWriter, status int, code, message string, fields []FieldError) {
	body := ErrorResponse{Error: message, Code: code}
	if len(fields) > 0 {
		body.Details = map[string]any{"fields": fields}
	}
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

// writeJSON serialises v as a JSON response with the given status.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", ContentTypeJSON)
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// At this point headers are already written; log and bail.
		log.Printf("handlers: encode response: %v", err)
	}
}

// writeStatus writes an empty response with the given status.
func writeStatus(w http.ResponseWriter, status int) {
	w.WriteHeader(status)
}

// mapStoreError converts a store error into the appropriate HTTP
// status code and machine-readable code string. Unknown errors
// become 500. The bool return value is true when a non-default
// status was chosen.
func mapStoreError(err error) (int, string) {
	switch {
	case err == nil:
		return http.StatusOK, ""
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound, "not_found"
	case errors.Is(err, store.ErrConflict):
		return http.StatusConflict, "conflict"
	case errors.Is(err, store.ErrPolicyViolation):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, store.ErrIdempotentReplay):
		return http.StatusConflict, "idempotent_replay"
	default:
		return http.StatusInternalServerError, "internal"
	}
}

// writeStoreError maps a store error to an HTTP response and
// writes it. Unknown errors are logged with the request path for
// diagnostics.
func writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	status, code := mapStoreError(err)
	if status == http.StatusInternalServerError {
		log.Printf("handlers: %s %s: %v", r.Method, r.URL.Path, err)
		writeJSONError(w, status, code, "internal server error")
		return
	}
	writeJSONError(w, status, code, err.Error())
}

// parseID extracts a path parameter as a non-empty string. Returns
// ("", false) when the parameter is missing or empty; the caller
// should respond with 404 in that case.
func parseID(r *http.Request, name string) (string, bool) {
	v := chiURLParam(r, name)
	if v == "" {
		return "", false
	}
	return v, true
}

// parseLimitOffset reads limit/offset query parameters with safe
// defaults. limit=0 means "no limit"; negative values are clamped
// to 0. offset < 0 is clamped to 0.
func parseLimitOffset(r *http.Request) (int, int) {
	limit := 0
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			limit = n
		}
	}
	offset := 0
	if s := r.URL.Query().Get("offset"); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			offset = n
		}
	}
	if limit < 0 {
		limit = 0
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// decodeJSON decodes the request body into v. Returns the list of
// field-level validation errors when the payload is malformed. On
// any other error, returns a 400-style HTTP status hint and a
// plain error.
func decodeJSON(r *http.Request, v any) ([]FieldError, error) {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		// Try to provide a field name when available.
		field := "body"
		msg := err.Error()
		if ute, ok := err.(*json.UnmarshalTypeError); ok {
			field = ute.Field
			msg = fmt.Sprintf("expected %s, got %s", ute.Type, ute.Value)
		} else if se, ok := err.(*json.SyntaxError); ok {
			field = "body"
			msg = fmt.Sprintf("invalid JSON at offset %d: %s", se.Offset, se.Error())
		}
		return []FieldError{{Field: field, Message: msg}}, err
	}
	return nil, nil
}

// nonEmpty returns a FieldError when s is empty.
func nonEmpty(field, s string) (FieldError, bool) {
	if strings.TrimSpace(s) == "" {
		return FieldError{Field: field, Message: "must not be empty"}, false
	}
	return FieldError{}, true
}

// oneOf returns a FieldError when v is not in allowed.
func oneOf(field, v string, allowed ...string) (FieldError, bool) {
	for _, a := range allowed {
		if v == a {
			return FieldError{}, true
		}
	}
	return FieldError{Field: field, Message: "must be one of: " + strings.Join(allowed, ", ")}, false
}

// confidenceToInt maps the API-level confidence label to the
// 0-100 integer stored in SQLite. The mapping is:
//
//	unverified → 0
//	probable   → 50
//	confirmed  → 100
//
// Any other value produces (0, error). Callers translate the error
// to a 422 response.
func confidenceToInt(label string) (int, error) {
	switch label {
	case "unverified":
		return 0, nil
	case "probable":
		return 50, nil
	case "confirmed":
		return 100, nil
	default:
		return 0, fmt.Errorf("unknown confidence %q", label)
	}
}

// confidenceFromInt maps the stored 0-100 integer back to the
// API-level label. Boundaries are inclusive at both ends; values
// between 0 and 99 collapse to either unverified/probable based
// on the closest bucket.
func confidenceFromInt(v int) string {
	switch {
	case v <= 0:
		return "unverified"
	case v >= 100:
		return "confirmed"
	default:
		return "probable"
	}
}

// parseConfidence reads the confidence field from a map[string]any
// (form or JSON body) and returns the validated 0-100 integer plus
// any field error. Empty strings are treated as 0 / unverified.
func parseConfidence(raw string) (int, FieldError, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if s == "" {
		return 0, FieldError{}, true
	}
	v, err := confidenceToInt(s)
	if err != nil {
		return 0, FieldError{Field: "confidence", Message: "must be unverified, probable, or confirmed"}, false
	}
	return v, FieldError{}, true
}

// readActor decodes the X-Actor header into a resolved Actor and
// populates a.Gated fields for downstream use. The header value
// must be of the form "human:<id>" or "agent:<id>". When the
// header is missing or malformed, the function writes a 401
// response and returns ok=false.
func (s *Server) readActor(w http.ResponseWriter, r *http.Request) (ActorContext, bool) {
	raw := strings.TrimSpace(r.Header.Get(ActorHeader))
	if raw == "" {
		writeJSONError(w, http.StatusUnauthorized, "missing_actor", "missing "+ActorHeader+" header")
		return ActorContext{}, false
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		writeJSONError(w, http.StatusUnauthorized, "malformed_actor",
			ActorHeader+" must be formatted as <kind>:<id>")
		return ActorContext{}, false
	}
	kind := models.ActorKind(parts[0])
	if kind != models.ActorKindHuman && kind != models.ActorKindAgent {
		writeJSONError(w, http.StatusUnauthorized, "malformed_actor",
			"actor kind must be human or agent")
		return ActorContext{}, false
	}
	id := parts[1]
	if s.Actors != nil {
		actor, err := s.Actors.Get(r.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeJSONError(w, http.StatusUnauthorized, "unknown_actor",
					"actor id not recognised")
				return ActorContext{}, false
			}
			writeStoreError(w, r, err)
			return ActorContext{}, false
		}
		// Trust the stored kind over the header — the header is a
		// hint, the database is the source of truth.
		return ActorContext{ID: actor.ID, Kind: actor.Kind, Name: actor.Name}, true
	}
	return ActorContext{ID: id, Kind: kind}, true
}

// ActorContext carries the resolved actor for the current request.
type ActorContext struct {
	ID   string
	Kind models.ActorKind
	Name string
}

// IsHuman reports whether the actor is a human.
func (a ActorContext) IsHuman() bool { return a.Kind == models.ActorKindHuman }

// IsAgent reports whether the actor is an agent.
func (a ActorContext) IsAgent() bool { return a.Kind == models.ActorKindAgent }
