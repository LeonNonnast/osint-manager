package web

import (
	"errors"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// caseHandlers groups the dependencies needed to serve case CRUD
// pages. A single value is constructed by NewRouter and shared by
// every handler so dependencies are wired exactly once.
type caseHandlers struct {
	cases store.CaseStore
	r     *renderer
}

// newCaseHandlers wires the case CRUD handlers around the supplied
// store and renderer. The renderer is reused across every web
// handler, so a single instance is sufficient.
func newCaseHandlers(cases store.CaseStore, r *renderer) *caseHandlers {
	return &caseHandlers{cases: cases, r: r}
}

// caseListPage renders the case list. The same handler backs both
// `/` and `/cases`; full pages render with base layout, htmx
// requests render only the list fragment. Archived cases are
// hidden by default per Nora's decision (NON-36 AC-R8); the
// `?include=archived` query parameter flips the toggle. The
// toggle link lives in the template and round-trips the flag.
func (h *caseHandlers) caseListPage(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("include") == "archived"
	all, err := h.cases.List(r.Context(), 1000, 0)
	if err != nil {
		log.Printf("web: list cases: %v", err)
		http.Error(w, "could not load cases", http.StatusInternalServerError)
		return
	}
	visible := make([]models.Case, 0, len(all))
	for _, c := range all {
		if !includeArchived && c.ArchivedAt != nil {
			continue
		}
		visible = append(visible, c)
	}
	data := struct {
		Title             string
		Cases             []models.Case
		IncludeArchived   bool
		ToggleQueryString string
	}{
		Title:             "Cases · OSINT Case Manager",
		Cases:             visible,
		IncludeArchived:   includeArchived,
		ToggleQueryString: toggleQueryString(includeArchived),
	}
	if isHTMX(r) {
		h.r.renderFragment(w, r, "case_list_content", struct {
			Cases             []models.Case
			IncludeArchived   bool
			ToggleQueryString string
		}{
			Cases:             visible,
			IncludeArchived:   includeArchived,
			ToggleQueryString: toggleQueryString(includeArchived),
		})
		return
	}
	h.r.renderPage(w, r, "case_list", data)
}

// toggleQueryString returns the canonical query-string fragment for
// the archive toggle link. When archived cases are currently
// hidden, the link enables them; when shown, it hides them again.
func toggleQueryString(includeArchived bool) string {
	if includeArchived {
		return "" // hide archived → strip the query parameter
	}
	return "?include=archived"
}

// caseNewForm renders the create form. The form template is shared
// between create and edit so a single render target covers both.
func (h *caseHandlers) caseNewForm(w http.ResponseWriter, r *http.Request) {
	data := struct {
		Title     string
		Case      *models.Case
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "New Case · OSINT Case Manager",
		Case:      &models.Case{Status: models.CaseStatusOpen, Priority: models.CasePriorityDefault},
		FormTitle: "New Case",
		Action:    "/cases",
	}
	if isHTMX(r) {
		// htmx swap: render the form's content block only — the
		// page header and the form fields, without the base
		// layout. The form's POST still returns a 303 redirect
		// (or HX-Redirect) so the case detail page loads after
		// a successful submit.
		h.r.renderFragment(w, r, "content_case_form", data)
		return
	}
	h.r.renderPage(w, r, "case_form", data)
}

// caseCreate validates the submitted form and inserts a new case.
// On success it redirects to the case detail view; on error it
// re-renders the form with the previously-entered values preserved.
func (h *caseHandlers) caseCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	title := trim(r.FormValue("title"))
	description := trim(r.FormValue("description"))
	status := models.CaseStatus(r.FormValue("status"))
	if status == "" {
		status = models.CaseStatusOpen
	}
	priority := models.CasePriority(r.FormValue("priority"))
	if priority == "" {
		priority = models.CasePriorityDefault
	}
	if title == "" {
		h.renderCaseFormError(w, r, "Title is required", &models.Case{
			Title:       title,
			Description: description,
			Status:      status,
			Priority:    priority,
		})
		return
	}
	c := &models.Case{
		ID:          uuid.NewString(),
		Title:       title,
		Description: description,
		Status:      status,
		Priority:    priority,
	}
	if err := h.cases.Create(r.Context(), c); err != nil {
		log.Printf("web: create case: %v", err)
		http.Error(w, "could not create case", http.StatusInternalServerError)
		return
	}
	if isHTMX(r) {
		// htmx POST: render the case detail page as a fragment
		// so it slots into #main without a full reload. The
		// HX-Push-Url header makes the browser URL bar reflect
		// the new case. We re-load the row so the timestamps
		// the template shows match the database.
		w.Header().Set("HX-Push-Url", "/cases/"+c.ID)
		fresh, _ := h.cases.Get(r.Context(), c.ID)
		if fresh == nil {
			fresh = c
		}
		fragmentData := struct {
			Title  string
			Case   *models.Case
			Issues []models.Issue
		}{
			Title:  fresh.Title + " · OSINT Case Manager",
			Case:   fresh,
			Issues: []models.Issue{},
		}
		h.r.renderFragment(w, r, "content_case_detail", fragmentData)
		return
	}
	http.Redirect(w, r, "/cases/"+c.ID, http.StatusSeeOther)
}

// caseDetailPage renders the detail view, including the embedded
// issue list and chat panel. Issues are loaded eagerly because the
// detail page is the primary workspace for a case.
func (h *caseHandlers) caseDetailPage(issues store.IssueStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := chi.URLParam(r, "id")
		c, err := h.cases.Get(r.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			log.Printf("web: get case %s: %v", id, err)
			http.Error(w, "could not load case", http.StatusInternalServerError)
			return
		}
		iss, err := issues.ListByCase(r.Context(), id, 100, 0)
		if err != nil {
			log.Printf("web: list issues for %s: %v", id, err)
			http.Error(w, "could not load issues", http.StatusInternalServerError)
			return
		}
		data := struct {
			Title     string
			Case      *models.Case
			Issues    []models.Issue
			FormTitle string
		}{
			Title:     c.Title + " · OSINT Case Manager",
			Case:      c,
			Issues:    iss,
			FormTitle: "Case " + c.ID,
		}
		if isHTMX(r) {
			// htmx swap: skip the base layout so the page
			// header plus panels drop into #main directly.
			h.r.renderFragment(w, r, "content_case_detail", data)
			return
		}
		h.r.renderPage(w, r, "case_detail", data)
	}
}

// caseEditForm reuses the create form with prefilled values.
func (h *caseHandlers) caseEditForm(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	c, err := h.cases.Get(r.Context(), id)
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
		Case      *models.Case
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "Edit Case · OSINT Case Manager",
		Case:      c,
		FormTitle: "Edit Case",
		Action:    "/cases/" + c.ID,
	}
	h.r.renderPage(w, r, "case_form", data)
}

// caseUpdate applies an edit. Same validation rules as create.
func (h *caseHandlers) caseUpdate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	c, err := h.cases.Get(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not load case", http.StatusInternalServerError)
		return
	}
	c.Title = trim(r.FormValue("title"))
	c.Description = trim(r.FormValue("description"))
	c.Status = models.CaseStatus(r.FormValue("status"))
	c.Priority = models.CasePriority(r.FormValue("priority"))
	if c.Priority == "" {
		c.Priority = models.CasePriorityDefault
	}
	if c.Title == "" {
		h.renderCaseFormError(w, r, "Title is required", c)
		return
	}
	if err := h.cases.Update(r.Context(), c); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not update case", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/cases/"+c.ID, http.StatusSeeOther)
}

// caseArchive soft-deletes the case. After archiving we redirect to
// the case list so the user lands somewhere sensible.
func (h *caseHandlers) caseArchive(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.cases.Archive(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "could not archive case", http.StatusInternalServerError)
		return
	}
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", "/cases")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/cases", http.StatusSeeOther)
}

// renderCaseFormError re-renders the case form with the supplied
// message and previously entered values. Used by create/update when
// validation fails. The HTTP status is 422 (Unprocessable Entity) so
// the AC-R5 contract — "4xx, not 5xx, with the form re-rendered" —
// holds for non-htmx callers; htmx callers still receive the form
// fragment for in-place swap.
func (h *caseHandlers) renderCaseFormError(w http.ResponseWriter, r *http.Request, msg string, c *models.Case) {
	data := struct {
		Title     string
		Case      *models.Case
		FormTitle string
		Action    string
		Error     string
	}{
		Title:     "Case · OSINT Case Manager",
		Case:      c,
		FormTitle: "Edit Case",
		Action:    "/cases",
		Error:     msg,
	}
	if c != nil && c.ID != "" {
		data.Action = "/cases/" + c.ID
	}
	if isHTMX(r) {
		// htmx validation error: return the form fragment so
		// it lands in #main without a full reload. The status
		// is left at 200 because htmx consumers use the
		// HX-Response header semantics, not the HTTP status;
		// returning 4xx here would cause htmx to fire the
		// response error handler.
		h.r.renderFragment(w, r, "content_case_form", data)
		return
	}
	// Non-htmx callers get 422 so the AC-R5 contract —
	// "4xx, not 5xx, with the form re-rendered" — holds.
	// WriteHeader must precede the first body write; the
	// renderer forwards Content-Type but no bytes yet.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusUnprocessableEntity)
	h.r.renderPage(w, r, "case_form", data)
}
