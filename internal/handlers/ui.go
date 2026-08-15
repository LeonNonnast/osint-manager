// Package handlers — UI surface (HTML pages and form POSTs).
//
// This file is the entry point for the browser-driven workflow
// laid out in NON-39c. It registers three full pages
// (case list, case detail, issue detail) plus their
// corresponding form-POST handlers and an htmx-driven /partials
// surface that re-renders fragments in place.
//
// The form POSTs share validation logic with the JSON API but
// re-render the originating page with field-level errors on
// 422, and redirect with a flash notice on success. The htmx
// POSTs return a single HTML fragment that the page already
// loaded can swap in via outerHTML.
//
// The same store-error mapping used by the JSON API applies;
// only the response shape differs.
package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
	"github.com/leonnonnast/osint-case-manager/web"
)

// UI surface constants. The pages and fragments mount under
// these prefixes; the JSON API mounts under /api.
const (
	uiPrefix     = "/"
	casePath     = "/cases/"
	issuesPath   = "/issues/"
	commentsPath = "/comments/"
)

// formDecoder parses an application/x-www-form-urlencoded body
// into a map of field→first value. It is the form-POST analogue
// of decodeJSON: unknown fields are ignored, parse failures
// produce a single 400-style error.
func (s *Server) decodeForm(r *http.Request) (url.Values, error) {
	if err := r.ParseForm(); err != nil {
		return nil, fmt.Errorf("invalid form body: %w", err)
	}
	return r.Form, nil
}

// formErrors converts a slice of FieldError into the map
// shape the templates use to render inline messages.
func formErrors(fields []FieldError) map[string]string {
	out := make(map[string]string, len(fields))
	for _, f := range fields {
		out[f.Field] = f.Message
	}
	return out
}

// defaultListLimit is the page size used by the case list when
// the query string does not specify one.
const defaultListLimit = 25

// parseLimitOffsetForm is the form-friendly twin of
// parseLimitOffset: it clamps to a sane default when the value
// is missing or non-numeric.
func parseLimitOffsetForm(r *http.Request) (int, int) {
	limit := defaultListLimit
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	offset := 0
	if s := r.URL.Query().Get("offset"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 {
			offset = n
		}
	}
	return limit, offset
}

// ---------------------------------------------------------------------------
// GET /
// ---------------------------------------------------------------------------

// handleCasesPage renders the case list page. The handler
// supports both the full HTML response and an htmx-targeted
// "list only" response when the request was issued by htmx.
func (s *Server) handleCasesPage(w http.ResponseWriter, r *http.Request) {
	limit, offset := parseLimitOffsetForm(r)
	cases, total, err := s.listCasesPaged(r.Context(), limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	pc := &web.PageContext{
		Title:      "Cases — OSINT Case Manager",
		ActiveNav:  "cases",
		Actor:      s.sessionActorFromRequest(r),
		SwitchHref: switchPath("/"),
		Flash:      readFlash(r),
		Errors:     map[string]string{},
		Cases:      cases,
		Total:      total,
		Limit:      limit,
		Offset:     offset,
		Form:       web.CaseForm{Status: "open"},
	}
	if isHTMX(r) && r.Header.Get("HX-Target") == "case-list" {
		_ = s.Render.RenderFragment(w, "fragment_case_list", pc)
		return
	}
	if err := s.Render.RenderPage(w, "cases.html", pc); err != nil {
		writeStoreError(w, r, err)
	}
}

// listCasesPaged returns the requested slice plus the total
// number of cases so the pager can render "showing N of M".
// The store's List method does not return a count; we ask
// twice when offset > 0 so the pager never claims more rows
// than actually exist.
func (s *Server) listCasesPaged(ctx context.Context, limit, offset int) ([]models.Case, int, error) {
	all, err := s.Cases.List(ctx, 0, 0)
	if err != nil {
		return nil, 0, err
	}
	total := len(all)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if limit <= 0 || end > total {
		end = total
	}
	return all[offset:end], total, nil
}

// handleCreateCaseForm accepts a form-encoded POST and creates
// a case. On success it redirects to the new case's detail
// page; on validation failure it re-renders the case list
// page with inline errors and the user's input preserved.
func (s *Server) handleCreateCaseForm(w http.ResponseWriter, r *http.Request) {
	actor := s.sessionActorFromRequest(r)
	if actor.ID == "" {
		http.Redirect(w, r, "/?switch=1", http.StatusSeeOther)
		return
	}
	form, err := s.decodeForm(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req := caseCreateRequest{
		Title:       form.Get("title"),
		Description: form.Get("description"),
		Status:      strings.ToLower(strings.TrimSpace(form.Get("status"))),
	}
	fe, ok := validateCaseCreate(&req)
	if !ok {
		pc := s.caseListPageContext(r, form, formErrors(fe))
		pc.Flash = &web.Flash{Kind: "error", Message: "Please correct the highlighted fields."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		if isHTMX(r) {
			_ = s.Render.RenderFragment(w, "fragment_error", pc)
			return
		}
		_ = s.Render.RenderPage(w, "cases.html", pc)
		return
	}
	status := models.CaseStatus(strings.ToLower(strings.TrimSpace(req.Status)))
	if status == "" {
		status = models.CaseStatusOpen
	}
	c := &models.Case{
		ID:          s.NewID(),
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Status:      status,
	}
	if err := s.Cases.Create(r.Context(), c); err != nil {
		pc := s.caseListPageContext(r, form, map[string]string{"_": err.Error()})
		pc.Flash = &web.Flash{Kind: "error", Message: "Could not create case."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "cases.html", pc)
		return
	}
	redirect := "/cases/" + c.ID + "?flash=created"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// caseListPageContext builds a PageContext for re-rendering
// the case list with form state and error messages preserved.
func (s *Server) caseListPageContext(r *http.Request, form url.Values, errs map[string]string) *web.PageContext {
	limit, offset := parseLimitOffsetForm(r)
	cases, total, _ := s.listCasesPaged(r.Context(), limit, offset)
	return &web.PageContext{
		Title:      "Cases — OSINT Case Manager",
		ActiveNav:  "cases",
		Actor:      s.sessionActorFromRequest(r),
		SwitchHref: switchPath("/"),
		Errors:     errs,
		Cases:      cases,
		Total:      total,
		Limit:      limit,
		Offset:     offset,
		Form: web.CaseForm{
			Title:       form.Get("title"),
			Description: form.Get("description"),
			Status:      form.Get("status"),
		},
	}
}

// ---------------------------------------------------------------------------
// GET /cases/{id}
// ---------------------------------------------------------------------------

// handleCaseDetailPage renders the case detail page.
func (s *Server) handleCaseDetailPage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	pc, err := s.caseDetailContext(r, id, nil, nil)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.Render.RenderPage(w, "case_detail.html", pc); err != nil {
		writeStoreError(w, r, err)
	}
}

// handleArchiveCaseForm accepts the form-encoded archive POST.
func (s *Server) handleArchiveCaseForm(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	if err := s.Cases.Archive(r.Context(), id); err != nil {
		writeStoreError(w, r, err)
		return
	}
	http.Redirect(w, r, "/?flash=archived", http.StatusSeeOther)
}

// caseDetailContext loads everything a case-detail page needs.
// When form/errors are non-nil the page is being re-rendered
// after a failed POST.
func (s *Server) caseDetailContext(r *http.Request, id string, form *web.CaseForm, errs map[string]string) (*web.PageContext, error) {
	c, err := s.Cases.Get(r.Context(), id)
	if err != nil {
		return nil, err
	}
	issues, err := s.Issues.ListByCase(r.Context(), id, 0, 0)
	if err != nil {
		return nil, err
	}
	findings, err := s.Findings.ListByCase(r.Context(), id, 0, 0)
	if err != nil {
		return nil, err
	}
	pc := &web.PageContext{
		Title:      c.Title + " — OSINT Case Manager",
		ActiveNav:  "cases",
		Actor:      s.sessionActorFromRequest(r),
		SwitchHref: switchPath(r.URL.Path),
		Flash:      readFlash(r),
		Errors:     errs,
		Case:       c,
		Issues:     issues,
		Findings:   findings,
	}
	if form != nil {
		pc.Form = *form
	} else {
		pc.Form = web.CaseForm{IssuePriority: "normal", FindingConfidence: "unverified"}
	}
	return pc, nil
}

// ---------------------------------------------------------------------------
// POST /cases/{id}/issues
// ---------------------------------------------------------------------------

// handleCreateIssueForm creates an issue under a case. On
// success it redirects to the new issue's detail page.
func (s *Server) handleCreateIssueForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	actor := s.sessionActorFromRequest(r)
	if actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, err := s.decodeForm(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req := issueCreateRequest{
		Title:       form.Get("title"),
		Description: form.Get("description"),
		Status:      strings.ToLower(strings.TrimSpace(form.Get("status"))),
		Priority:    form.Get("priority"),
	}
	fe, ok := validateIssueCreate(&req)
	if !ok {
		pc, lerr := s.caseDetailContext(r, caseID, &web.CaseForm{
			IssueTitle:       form.Get("title"),
			IssueDescription: form.Get("description"),
			IssuePriority:    form.Get("priority"),
		}, formErrors(fe))
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Please correct the highlighted fields."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "case_detail.html", pc)
		return
	}
	priority := strings.TrimSpace(req.Priority)
	if priority == "" {
		priority = "normal"
	}
	number, err := s.nextIssueNumber(r, caseID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	issue := &models.Issue{
		ID:          s.NewID(),
		CaseID:      caseID,
		Number:      number,
		Title:       strings.TrimSpace(req.Title),
		Description: req.Description,
		Status:      models.IssueStatusBacklog,
		Priority:    priority,
	}
	if err := s.Issues.Create(r.Context(), issue); err != nil {
		writeStoreError(w, r, err)
		return
	}
	redirect := fmt.Sprintf("/cases/%s/issues/%s?flash=created", caseID, issue.ID)
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// ---------------------------------------------------------------------------
// POST /cases/{id}/findings
// ---------------------------------------------------------------------------

// handleCreateFindingForm creates a finding on a case. Agent
// sessions can only post unverified findings; humans may pick
// any of the three confidence labels.
func (s *Server) handleCreateFindingForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	actor := s.sessionActorFromRequest(r)
	if actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, err := s.decodeForm(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	req := findingCreateRequest{
		Source:     form.Get("source"),
		URL:        form.Get("url"),
		Content:    form.Get("content"),
		Confidence: strings.ToLower(strings.TrimSpace(form.Get("confidence"))),
	}
	// An agent session's confidence is forced to "unverified"
	// so the gated flow stays intact: an agent can record the
	// finding, but a human must promote it to "probable" or
	// "confirmed" through the dedicated /confidence endpoint.
	if actor.IsAgent() {
		req.Confidence = "unverified"
	}
	fe, ok := validateFindingCreate(&req, s.Actors != nil)
	if !ok {
		pc, lerr := s.caseDetailContext(r, caseID, &web.CaseForm{
			FindingSource:     form.Get("source"),
			FindingURL:        form.Get("url"),
			FindingContent:    form.Get("content"),
			FindingConfidence: form.Get("confidence"),
		}, formErrors(fe))
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Please correct the highlighted fields."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "case_detail.html", pc)
		return
	}
	confidence, _, _ := parseConfidence(req.Confidence)
	f := &models.Finding{
		ID:         s.NewID(),
		CaseID:     caseID,
		Source:     strings.TrimSpace(req.Source),
		URL:        req.URL,
		Content:    req.Content,
		Confidence: confidence,
	}
	if err := s.Findings.Create(r.Context(), f); err != nil {
		writeStoreError(w, r, err)
		return
	}
	redirect := "/cases/" + caseID + "?flash=created_finding"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// ---------------------------------------------------------------------------
// GET /cases/{cid}/issues/{iid}
// ---------------------------------------------------------------------------

// handleIssueDetailPage renders the issue detail page.
func (s *Server) handleIssueDetailPage(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	pc, err := s.issueDetailContext(r, caseID, issueID, nil, nil)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if err := s.Render.RenderPage(w, "issue_detail.html", pc); err != nil {
		writeStoreError(w, r, err)
	}
}

// handleArchiveIssueForm soft-deletes an issue.
func (s *Server) handleArchiveIssueForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	if err := s.Issues.Archive(r.Context(), issueID); err != nil {
		writeStoreError(w, r, err)
		return
	}
	http.Redirect(w, r, "/cases/"+caseID+"?flash=archived_issue", http.StatusSeeOther)
}

// handleUpdateIssueForm updates mutable fields of an issue.
// The v1 form only exposes status; deeper edits go through the
// JSON API.
func (s *Server) handleUpdateIssueForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	actor := s.sessionActorFromRequest(r)
	if actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, err := s.decodeForm(r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	status := strings.ToLower(strings.TrimSpace(form.Get("status")))
	if _, ok := oneOf("status", status,
		"backlog", "todo", "in_progress", "in_review", "done", "blocked", "cancelled"); !ok {
		pc, lerr := s.issueDetailContext(r, caseID, issueID, nil, map[string]string{
			"status": "must be one of: backlog, todo, in_progress, in_review, done, blocked, cancelled",
		})
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Invalid status."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "issue_detail.html", pc)
		return
	}
	existing, err := s.Issues.Get(r.Context(), issueID)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	if existing.CaseID != caseID {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	existing.Status = models.IssueStatus(status)
	if err := s.Issues.Update(r.Context(), existing); err != nil {
		writeStoreError(w, r, err)
		return
	}
	redirect := r.URL.Path + "?flash=updated"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// issueDetailContext loads everything the issue-detail page
// needs. The form/errors are used on re-render after a 422.
func (s *Server) issueDetailContext(r *http.Request, caseID, issueID string, form *web.CaseForm, errs map[string]string) (*web.PageContext, error) {
	c, err := s.Cases.Get(r.Context(), caseID)
	if err != nil {
		return nil, err
	}
	issue, err := s.Issues.Get(r.Context(), issueID)
	if err != nil {
		return nil, err
	}
	if issue.CaseID != caseID {
		return nil, errIssueCaseMismatchNotFound
	}
	comments, err := s.Comments.ListByIssue(r.Context(), issueID, 0, 0)
	if err != nil {
		return nil, err
	}
	assignments, err := s.Assignments.ListByIssue(r.Context(), issueID, 0, 0)
	if err != nil {
		return nil, err
	}
	pc := &web.PageContext{
		Title:       fmt.Sprintf("#%d %s", issue.Number, issue.Title),
		ActiveNav:   "cases",
		Actor:       s.sessionActorFromRequest(r),
		SwitchHref:  switchPath(r.URL.Path),
		Flash:       readFlash(r),
		Errors:      errs,
		Case:        c,
		Issue:       issue,
		Comments:    comments,
		Assignments: assignments,
	}
	if form != nil {
		pc.Form = *form
	} else {
		pc.Form = web.CaseForm{
			CommentKind: pickCommentKind(s.sessionActorFromRequest(r)),
		}
	}
	return pc, nil
}

// pickCommentKind chooses a sensible default for the comment
// kind select based on the session actor. Human sessions
// default to "human"; agent sessions default to "agent".
func pickCommentKind(a web.ActorView) string {
	if a.IsAgent() {
		return string(models.CommentKindAgent)
	}
	return string(models.CommentKindHuman)
}

// ---------------------------------------------------------------------------
// POST /cases/{cid}/issues/{iid}/comments
// ---------------------------------------------------------------------------

// handleCreateCommentForm appends a comment to an issue.
func (s *Server) handleCreateCommentForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	actor, okActor, err := s.resolveSessionActor(r)
	if err != nil || !okActor || actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, ferr := s.decodeForm(r)
	if ferr != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", ferr.Error())
		return
	}
	req := commentCreateRequest{Kind: strings.ToLower(strings.TrimSpace(form.Get("kind"))),
		Body: form.Get("body"),
	}
	actorCtx := ActorContext{ID: actor.ID, Kind: models.ActorKind(actor.Kind), Name: actor.Name}
	fe, ok := validateCommentCreate(&req, actorCtx)
	if !ok {
		pc, lerr := s.issueDetailContext(r, caseID, issueID, &web.CaseForm{
			CommentBody: form.Get("body"),
			CommentKind: form.Get("kind"),
		}, formErrors(fe))
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Please correct the highlighted fields."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "issue_detail.html", pc)
		return
	}
	comment := &models.Comment{
		ID:       s.NewID(),
		IssueID:  issueID,
		AuthorID: actor.ID,
		Kind:     models.CommentKind(strings.ToLower(strings.TrimSpace(req.Kind))),
		Body:     req.Body,
	}
	if err := s.Comments.Create(r.Context(), comment); err != nil {
		writeStoreError(w, r, err)
		return
	}
	redirect := r.URL.Path + "?flash=commented"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// ---------------------------------------------------------------------------
// POST /cases/{cid}/issues/{iid}/assignments
// ---------------------------------------------------------------------------

// handleCreateAssignmentForm files a new assignment request.
func (s *Server) handleCreateAssignmentForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	actor, okActor, err := s.resolveSessionActor(r)
	if err != nil || !okActor || actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, ferr := s.decodeForm(r)
	if ferr != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", ferr.Error())
		return
	}
	req := assignmentCreateRequest{
		Reason: form.Get("reason"),
	}
	actorCtx := ActorContext{ID: actor.ID, Kind: models.ActorKind(actor.Kind), Name: actor.Name}
	fe, ok := validateAssignmentCreate(&req, actorCtx)
	if !ok {
		pc, lerr := s.issueDetailContext(r, caseID, issueID, &web.CaseForm{
			AssignmentReason: form.Get("reason"),
		}, formErrors(fe))
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Please correct the highlighted fields."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "issue_detail.html", pc)
		return
	}
	subjectID := actor.ID
	ar := &models.AssignmentRequest{
		ID:      s.NewID(),
		IssueID: issueID,
		ActorID: subjectID,
		Status:  models.AssignmentRequestStatusPending,
		Reason:  req.Reason,
	}
	if err := s.Assignments.Create(r.Context(), ar); err != nil {
		writeStoreError(w, r, err)
		return
	}
	redirect := r.URL.Path + "?flash=requested"
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// handleAssignmentPatchForm transitions an assignment request.
// The form field `status` carries the new state; the body
// describes the full state machine (pending → accepted /
// rejected / revoked).
func (s *Server) handleAssignmentPatchForm(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		http.Error(w, "case not found", http.StatusNotFound)
		return
	}
	issueID, ok := parseID(r, "issueID")
	if !ok {
		http.Error(w, "issue not found", http.StatusNotFound)
		return
	}
	requestID, ok := parseID(r, "requestID")
	if !ok {
		http.Error(w, "assignment request not found", http.StatusNotFound)
		return
	}
	actor, okActor, err := s.resolveSessionActor(r)
	if err != nil || !okActor || actor.ID == "" {
		http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
		return
	}
	form, ferr := s.decodeForm(r)
	if ferr != nil {
		writeJSONError(w, http.StatusBadRequest, "bad_request", ferr.Error())
		return
	}
	req := assignmentPatchRequest{
		Status: strings.ToLower(strings.TrimSpace(form.Get("status"))),
		Reason: form.Get("reason"),
	}
	fe, ok := validateAssignmentPatch(&req)
	if !ok {
		pc, lerr := s.issueDetailContext(r, caseID, issueID, nil, formErrors(fe))
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Invalid status transition."}
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = s.Render.RenderPage(w, "issue_detail.html", pc)
		return
	}
	desired := models.AssignmentRequestStatus(req.Status)
	existing, gerr := s.Assignments.Get(r.Context(), requestID)
	if gerr != nil {
		writeStoreError(w, r, gerr)
		return
	}
	if existing.IssueID != issueID {
		http.Error(w, "assignment request not found", http.StatusNotFound)
		return
	}
	if existing.Status == desired {
		redirect := fmt.Sprintf("/cases/%s/issues/%s?flash=already", caseID, issueID)
		http.Redirect(w, r, redirect, http.StatusSeeOther)
		return
	}
	if !canTransition(existing.Status, desired) {
		pc, lerr := s.issueDetailContext(r, caseID, issueID, nil, map[string]string{
			"status": "cannot transition from " + string(existing.Status) + " to " + string(desired),
		})
		if lerr != nil {
			writeStoreError(w, r, lerr)
			return
		}
		pc.Flash = &web.Flash{Kind: "error", Message: "Invalid status transition."}
		w.WriteHeader(http.StatusConflict)
		_ = s.Render.RenderPage(w, "issue_detail.html", pc)
		return
	}
	if desired == models.AssignmentRequestStatusAccepted ||
		desired == models.AssignmentRequestStatusRejected {
		if !actor.IsHuman() {
			http.Error(w, "only human actors may accept or reject", http.StatusForbidden)
			return
		}
	}
	if desired == models.AssignmentRequestStatusRevoked {
		if !actor.IsAgent() || existing.ActorID != actor.ID {
			http.Error(w, "only the requesting agent may revoke", http.StatusForbidden)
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
	redirect := fmt.Sprintf("/cases/%s/issues/%s?flash=updated", caseID, issueID)
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", redirect)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

// errIssueCaseMismatchNotFound wraps the store.ErrNotFound
// sentinel so the issue-detail helper can signal that an issue
// does not belong to the case in the URL. The wrapping is
// performed at the call site so the standard errors.Is check
// in the store-error mapper turns it into a 404.
var errIssueCaseMismatchNotFound = fmt.Errorf("issue does not belong to case: %w", store.ErrNotFound)

// isHTMX reports whether the request was issued by htmx. The
// library sets the HX-Request header on every request; the UI
// uses this to decide between a fragment response and a
// redirect.
func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// readFlash decodes a one-shot flash notice from the query
// string. The supported keys are: created, created_finding,
// commented, requested, updated, archived, archived_issue,
// already. The mapping is local to the UI so a future change
// does not require a coordinated cross-package edit.
func readFlash(r *http.Request) *web.Flash {
	key := r.URL.Query().Get("flash")
	if key == "" {
		return nil
	}
	switch key {
	case "created":
		return &web.Flash{Kind: "success", Message: "Case created."}
	case "created_finding":
		return &web.Flash{Kind: "success", Message: "Finding recorded."}
	case "commented":
		return &web.Flash{Kind: "success", Message: "Comment posted."}
	case "requested":
		return &web.Flash{Kind: "success", Message: "Assignment request filed."}
	case "updated":
		return &web.Flash{Kind: "success", Message: "Updated."}
	case "archived":
		return &web.Flash{Kind: "notice", Message: "Case archived."}
	case "archived_issue":
		return &web.Flash{Kind: "notice", Message: "Issue archived."}
	case "already":
		return &web.Flash{Kind: "notice", Message: "No change — already in the requested state."}
	}
	return nil
}
