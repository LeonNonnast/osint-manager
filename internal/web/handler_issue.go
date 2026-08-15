package web

import (
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// issueHandlers wires the issue CRUD handlers. It shares its
// renderer with the case handlers so the templates can be parsed
// exactly once.
type issueHandlers struct {
	issues store.IssueStore
	cases  store.CaseStore
	r      *renderer
}

// newIssueHandlers wires the issue CRUD handlers. The case store is
// only needed so the create/update handlers can verify that the
// parent case exists before they touch the issues table.
func newIssueHandlers(issues store.IssueStore, cases store.CaseStore, r *renderer) *issueHandlers {
	return &issueHandlers{issues: issues, cases: cases, r: r}
}

// issueListFragment renders the issues table without the base
// layout. It is the htmx target for refreshes triggered after
// create / update / archive actions.
func (h *issueHandlers) issueListFragment(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "id")
	iss, err := h.issues.ListByCase(r.Context(), caseID, 100, 0)
	if err != nil {
		log.Printf("web: list issues for %s: %v", caseID, err)
		http.Error(w, "could not load issues", http.StatusInternalServerError)
		return
	}
	data := struct {
		Issues []models.Issue
		CaseID string
	}{
		Issues: iss,
		CaseID: caseID,
	}
	h.r.renderFragment(w, r, "issue_list", data)
}

// issueNewForm renders a blank create form scoped to a case. The
// case ID is taken from the URL so the form action points to the
// correct POST endpoint.
func (h *issueHandlers) issueNewForm(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "id")
	c, err := h.cases.Get(r.Context(), caseID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load case", http.StatusInternalServerError)
		return
	}
	data := struct {
		Title     string
		Issue     *models.Issue
		CaseID    string
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "New Issue · OSINT Case Manager",
		Issue:     &models.Issue{Status: models.IssueStatusTodo, Priority: "medium"},
		CaseID:    caseID,
		FormTitle: "New Issue for " + c.Title,
		Action:    "/cases/" + caseID + "/issues",
	}
	h.r.renderPage(w, r, "issue_form", data)
}

// issueCreate validates the submitted form and inserts a new issue.
// The next issue number is computed by counting the existing rows
// for the parent case; the count is not transactional, but the
// schema does not require a unique number so duplicates are
// harmless.
func (h *issueHandlers) issueCreate(w http.ResponseWriter, r *http.Request) {
	caseID := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	// Verify case exists so we surface a clean 404 instead of a
	// foreign-key error from the store.
	if _, err := h.cases.Get(r.Context(), caseID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load case", http.StatusInternalServerError)
		return
	}
	title := trim(r.FormValue("title"))
	if title == "" {
		h.renderIssueFormError(w, r, "Title is required", &models.Issue{
			CaseID: caseID,
			Title:  title,
		})
		return
	}
	existing, err := h.issues.ListByCase(r.Context(), caseID, 1_000_000, 0)
	if err != nil {
		log.Printf("web: list issues for next number: %v", err)
		http.Error(w, "could not create issue", http.StatusInternalServerError)
		return
	}
	number := len(existing) + 1
	iss := &models.Issue{
		ID:          uuid.NewString(),
		CaseID:      caseID,
		Number:      number,
		Title:       title,
		Description: trim(r.FormValue("description")),
		Status:      models.IssueStatus(defaultStr(r.FormValue("status"), string(models.IssueStatusTodo))),
		Priority:    defaultStr(r.FormValue("priority"), "medium"),
	}
	if err := h.issues.Create(r.Context(), iss); err != nil {
		log.Printf("web: create issue: %v", err)
		http.Error(w, "could not create issue", http.StatusInternalServerError)
		return
	}
	// htmx gets a fragment it can swap into the issues table;
	// regular form posts land on the case detail page.
	if isHTMX(r) {
		issList, _ := h.issues.ListByCase(r.Context(), caseID, 100, 0)
		data := struct {
			Issues []models.Issue
			CaseID string
		}{Issues: issList, CaseID: caseID}
		h.r.renderFragment(w, r, "issue_list", data)
		return
	}
	http.Redirect(w, r, "/cases/"+caseID, http.StatusSeeOther)
}

// issueDetailPage renders the issue detail view. v1 is read-only
// beyond the existing CRUD actions, so comments are loaded but not
// displayed in their own panel.
func (h *issueHandlers) issueDetailPage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	iss, err := h.issues.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load issue", http.StatusInternalServerError)
		return
	}
	c, err := h.cases.Get(r.Context(), iss.CaseID)
	if err != nil {
		log.Printf("web: get parent case %s: %v", iss.CaseID, err)
		http.Error(w, "could not load parent case", http.StatusInternalServerError)
		return
	}
	data := struct {
		Title string
		Issue *models.Issue
		Case  *models.Case
	}{
		Title: fmt.Sprintf("#%d %s · OSINT Case Manager", iss.Number, iss.Title),
		Issue: iss,
		Case:  c,
	}
	h.r.renderPage(w, r, "issue_detail", data)
}

// issueEditForm prefills the shared form template with the existing
// issue values.
func (h *issueHandlers) issueEditForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	iss, err := h.issues.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load issue", http.StatusInternalServerError)
		return
	}
	data := struct {
		Title     string
		Issue     *models.Issue
		CaseID    string
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "Edit Issue · OSINT Case Manager",
		Issue:     iss,
		CaseID:    iss.CaseID,
		FormTitle: "Edit Issue",
		Action:    "/issues/" + iss.ID,
	}
	h.r.renderPage(w, r, "issue_form", data)
}

// issueUpdate validates and persists the edited issue.
func (h *issueHandlers) issueUpdate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	iss, err := h.issues.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load issue", http.StatusInternalServerError)
		return
	}
	iss.Title = trim(r.FormValue("title"))
	iss.Description = trim(r.FormValue("description"))
	iss.Status = models.IssueStatus(r.FormValue("status"))
	iss.Priority = r.FormValue("priority")
	if iss.Title == "" {
		h.renderIssueFormError(w, r, "Title is required", iss)
		return
	}
	if err := h.issues.Update(r.Context(), iss); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not update issue", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/issues/"+iss.ID, http.StatusSeeOther)
}

// issueArchive soft-deletes the issue. htmx requests are answered
// with a redirect header so the row simply vanishes.
func (h *issueHandlers) issueArchive(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	iss, err := h.issues.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load issue", http.StatusInternalServerError)
		return
	}
	if err := h.issues.Archive(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not archive issue", http.StatusInternalServerError)
		return
	}
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", "/cases/"+iss.CaseID)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/cases/"+iss.CaseID, http.StatusSeeOther)
}

// renderIssueFormError re-renders the issue form preserving the
// user's input.
func (h *issueHandlers) renderIssueFormError(w http.ResponseWriter, r *http.Request, msg string, iss *models.Issue) {
	data := struct {
		Title     string
		Issue     *models.Issue
		CaseID    string
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "Issue · OSINT Case Manager",
		Issue:     iss,
		CaseID:    iss.CaseID,
		FormTitle: "Edit Issue",
		Action:    "/cases/" + iss.CaseID + "/issues",
		Error:     msg,
	}
	if iss != nil && iss.ID != "" {
		data.Action = "/issues/" + iss.ID
	}
	h.r.renderPage(w, r, "issue_form", data)
}
