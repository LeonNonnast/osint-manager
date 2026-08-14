// Package handlers — htmx partials.
//
// The htmx-driven UI in NON-39c fetches HTML fragments from
// /partials/... rather than full pages. The handlers in this file
// satisfy those routes. They return text/html and produce a small
// inline representation of the requested data so the routing,
// content-type, and acceptance-criteria plumbing is exercised
// end-to-end without committing to a template engine in this
// slice. The NON-39c slice replaces the inline rendering with
// real Go-template output.
package handlers

import (
	"fmt"
	"html"
	"net/http"
	"strings"
)

// listCasesPartial renders a list of cases as an HTML fragment.
func (s *Server) listCasesPartial(w http.ResponseWriter, r *http.Request) {
	limit, offset := parseLimitOffset(r)
	cases, err := s.Cases.List(r.Context(), limit, offset)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	b.WriteString(`<section class="cases" hx-target="this" hx-swap="outerHTML">`)
	if len(cases) == 0 {
		b.WriteString(`<p class="empty">No cases yet.</p>`)
	} else {
		b.WriteString(`<ul class="case-list">`)
		for _, c := range cases {
			fmt.Fprintf(&b,
				`<li><a href="/cases/%s" hx-get="/partials/cases/%s" hx-target="main">%s</a> <span class="status">%s</span></li>`,
				html.EscapeString(c.ID),
				html.EscapeString(c.ID),
				html.EscapeString(c.Title),
				html.EscapeString(string(c.Status)),
			)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	_, _ = w.Write([]byte(b.String()))
}

// caseDetailPartial renders one case as an HTML fragment.
func (s *Server) caseDetailPartial(w http.ResponseWriter, r *http.Request) {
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
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<article class="case" id="case-%s">`, html.EscapeString(c.ID))
	fmt.Fprintf(&b, `<h1>%s</h1>`, html.EscapeString(c.Title))
	fmt.Fprintf(&b, `<p class="status">%s</p>`, html.EscapeString(string(c.Status)))
	fmt.Fprintf(&b, `<p class="description">%s</p>`, html.EscapeString(c.Description))
	fmt.Fprintf(&b, `<div hx-get="/partials/cases/%s/issues" hx-trigger="load once" hx-swap="outerHTML"></div>`,
		html.EscapeString(c.ID))
	b.WriteString(`</article>`)
	_, _ = w.Write([]byte(b.String()))
}

// issuesByCasePartial renders a case's issues as an HTML fragment.
func (s *Server) issuesByCasePartial(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	issues, err := s.Issues.ListByCase(r.Context(), caseID, 0, 0)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="issues" data-case="%s">`, html.EscapeString(caseID))
	if len(issues) == 0 {
		b.WriteString(`<p class="empty">No issues yet.</p>`)
	} else {
		b.WriteString(`<ul class="issue-list">`)
		for _, i := range issues {
			fmt.Fprintf(&b,
				`<li><a href="/cases/%s/issues/%s" hx-get="/partials/cases/%s/issues/%s" hx-target="main">#%d %s</a> <span class="status">%s</span></li>`,
				html.EscapeString(caseID),
				html.EscapeString(i.ID),
				html.EscapeString(caseID),
				html.EscapeString(i.ID),
				i.Number,
				html.EscapeString(i.Title),
				html.EscapeString(string(i.Status)),
			)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	_, _ = w.Write([]byte(b.String()))
}

// issueDetailPartial renders one issue as an HTML fragment.
func (s *Server) issueDetailPartial(w http.ResponseWriter, r *http.Request) {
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
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<article class="issue" id="issue-%s">`, html.EscapeString(issue.ID))
	fmt.Fprintf(&b, `<h1>#%d %s</h1>`, issue.Number, html.EscapeString(issue.Title))
	fmt.Fprintf(&b, `<p class="status">%s</p>`, html.EscapeString(string(issue.Status)))
	fmt.Fprintf(&b, `<p class="description">%s</p>`, html.EscapeString(issue.Description))
	fmt.Fprintf(&b, `<div hx-get="/partials/cases/%s/issues/%s/comments" hx-trigger="load once" hx-swap="outerHTML"></div>`,
		html.EscapeString(caseID), html.EscapeString(issue.ID))
	b.WriteString(`</article>`)
	_, _ = w.Write([]byte(b.String()))
}

// commentsByIssuePartial renders an issue's comments as an HTML fragment.
func (s *Server) commentsByIssuePartial(w http.ResponseWriter, r *http.Request) {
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
	comments, err := s.Comments.ListByIssue(r.Context(), issueID, 0, 0)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="comments" data-issue="%s">`, html.EscapeString(issueID))
	if len(comments) == 0 {
		b.WriteString(`<p class="empty">No comments yet.</p>`)
	} else {
		b.WriteString(`<ol class="comment-list">`)
		for _, c := range comments {
			fmt.Fprintf(&b,
				`<li class="comment kind-%s"><span class="author">%s</span> <span class="kind">%s</span><p>%s</p></li>`,
				html.EscapeString(string(c.Kind)),
				html.EscapeString(c.AuthorID),
				html.EscapeString(string(c.Kind)),
				html.EscapeString(c.Body),
			)
		}
		b.WriteString(`</ol>`)
	}
	b.WriteString(`</section>`)
	_, _ = w.Write([]byte(b.String()))
}

// findingsByCasePartial renders a case's findings as an HTML fragment.
func (s *Server) findingsByCasePartial(w http.ResponseWriter, r *http.Request) {
	caseID, ok := parseID(r, "caseID")
	if !ok {
		writeJSONError(w, http.StatusNotFound, "not_found", "case not found")
		return
	}
	findings, err := s.Findings.ListByCase(r.Context(), caseID, 0, 0)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="findings" data-case="%s">`, html.EscapeString(caseID))
	if len(findings) == 0 {
		b.WriteString(`<p class="empty">No findings yet.</p>`)
	} else {
		b.WriteString(`<ul class="finding-list">`)
		for _, f := range findings {
			fmt.Fprintf(&b,
				`<li class="finding confidence-%s"><span class="source">%s</span> <span class="confidence">%s</span><p>%s</p></li>`,
				html.EscapeString(confidenceFromInt(f.Confidence)),
				html.EscapeString(f.Source),
				html.EscapeString(confidenceFromInt(f.Confidence)),
				html.EscapeString(f.Content),
			)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	_, _ = w.Write([]byte(b.String()))
}

// assignmentsByIssuePartial renders an issue's assignment requests
// as an HTML fragment.
func (s *Server) assignmentsByIssuePartial(w http.ResponseWriter, r *http.Request) {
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
	requests, err := s.Assignments.ListByIssue(r.Context(), issueID, 0, 0)
	if err != nil {
		writeStoreError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", ContentTypeHTML)
	w.WriteHeader(http.StatusOK)
	var b strings.Builder
	fmt.Fprintf(&b, `<section class="assignments" data-issue="%s">`, html.EscapeString(issueID))
	if len(requests) == 0 {
		b.WriteString(`<p class="empty">No assignment requests yet.</p>`)
	} else {
		b.WriteString(`<ul class="assignment-list">`)
		for _, a := range requests {
			fmt.Fprintf(&b,
				`<li class="assignment status-%s"><span class="actor">%s</span> <span class="status">%s</span><p>%s</p></li>`,
				html.EscapeString(string(a.Status)),
				html.EscapeString(a.ActorID),
				html.EscapeString(string(a.Status)),
				html.EscapeString(a.Reason),
			)
		}
		b.WriteString(`</ul>`)
	}
	b.WriteString(`</section>`)
	_, _ = w.Write([]byte(b.String()))
}
