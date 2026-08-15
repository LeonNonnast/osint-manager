// Package web — Renderer tests.
//
// The test surface is intentionally narrow: it verifies that
// every embedded template parses cleanly and that the named
// page/fragment entry points execute without error against a
// fully-populated fixture. The fixture is built from real model
// values so any drift between the templates and the domain
// types is caught at test time.
package web

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// TestRendererParsesAllTemplates checks that NewRenderer
// succeeds — i.e. every embedded template is syntactically
// valid. A bad template must fail the binary at startup, not
// at request time.
func TestRendererParsesAllTemplates(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	if r.pages == nil {
		t.Fatal("pages template set is nil")
	}
	if r.fragments == nil {
		t.Fatal("fragments template set is nil")
	}
}

// TestRendererHasAllEntryPoints verifies that the named entry
// points the handler layer relies on are present in the parsed
// template sets. Adding a new entry point without registering
// it here is a wiring bug, not a feature.
func TestRendererHasAllEntryPoints(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	for _, name := range pageNames {
		if _, ok := r.pages[name]; !ok {
			t.Errorf("pages: missing template %q", name)
		}
	}
	for _, name := range pageNames {
		tmpl := r.pages[name]
		if tmpl == nil {
			continue
		}
		if tmpl.Lookup("layout.html") == nil {
			t.Errorf("page %q: missing layout.html", name)
		}
	}
	fragmentNames := []string{
		"fragments.html",
		"fragment_case_list",
		"fragment_case_detail",
		"fragment_issue_list",
		"fragment_issue_detail",
		"fragment_comment_list",
		"fragment_finding_list",
		"fragment_assignment_list",
		"fragment_error",
	}
	for _, n := range fragmentNames {
		if r.fragments.Lookup(n) == nil {
			t.Errorf("fragments: missing template %q", n)
		}
	}
}

// fixture returns a fully-populated pageContext ready to feed
// into the case-list page. The values are realistic enough to
// exercise the formatter helpers and the time-format directives.
func fixture() *PageContext {
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	return &PageContext{
		Title:     "Cases — OSINT Case Manager",
		ActiveNav: "cases",
		Actor: ActorView{
			ID:   "human-1",
			Kind: "human",
			Name: "Alice",
		},
		SwitchHref: "?as=switch",
		Cases: []models.Case{
			{ID: "case-1", Title: "Acme lookalike", Status: models.CaseStatusOpen,
				CreatedAt: now, UpdatedAt: now},
			{ID: "case-2", Title: "Suspicious tweets", Status: models.CaseStatusActive,
				CreatedAt: now, UpdatedAt: now},
		},
		Total:  2,
		Limit:  25,
		Offset: 0,
		Form:   CaseForm{Status: "open"},
		Errors: map[string]string{},
	}
}

func TestRenderCaseListPage(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	w := httptest.NewRecorder()
	if err := r.RenderPage(w, "cases.html", fixture()); err != nil {
		t.Fatalf("render: %v", err)
	}
	body := w.Body.String()
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, body)
	}
	if !strings.Contains(body, "<!doctype html>") {
		t.Errorf("body does not start with doctype; got: %.80s", body)
	}
	if !strings.Contains(body, "Acme lookalike") {
		t.Errorf("body missing case title; got: %.200s", body)
	}
	if !strings.Contains(body, "status-open") {
		t.Errorf("body missing status class; got: %.200s", body)
	}
	if !strings.Contains(body, "human-1") {
		t.Errorf("body missing actor badge; got: %.200s", body)
	}
	if !strings.Contains(body, "/static/css/app.css") {
		t.Errorf("body missing stylesheet link")
	}
	if !strings.Contains(body, "htmlx") && !strings.Contains(body, "htmx") {
		t.Errorf("body missing htmx reference; got: %.200s", body)
	}
}

// TestRenderFragmentsExercisesAll checks that every named
// fragment template executes against a small fixture so
// regressions in the data plumbing are caught.
func TestRenderFragmentsExerciseAll(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	caseID := "case-1"
	issueID := "issue-1"
	human := ActorView{ID: "human-1", Kind: "human", Name: "Alice"}
	agent := ActorView{ID: "agent-1", Kind: "agent", Name: "OSINT"}

	cases := []models.Case{{ID: caseID, Title: "Acme", Status: models.CaseStatusOpen,
		CreatedAt: now, UpdatedAt: now}}
	issues := []models.Issue{
		{ID: issueID, CaseID: caseID, Number: 1, Title: "Investigate", Status: models.IssueStatusTodo, CreatedAt: now},
	}
	comments := []models.Comment{
		{ID: "c1", IssueID: issueID, AuthorID: "agent-1", Kind: models.CommentKindAgent,
			Body: "Looking up WHOIS…", CreatedAt: now},
		{ID: "c2", IssueID: issueID, AuthorID: "human-1", Kind: models.CommentKindHuman,
			Body: "Thanks, let me know what you find.", CreatedAt: now.Add(time.Minute)},
	}
	findings := []models.Finding{
		{ID: "f1", CaseID: caseID, Source: "WHOIS", Content: "registered 2024-01-02", Confidence: 50, CreatedAt: now},
		{ID: "f2", CaseID: caseID, Source: "screenshot", Content: "visual match", Confidence: 100, CreatedAt: now},
	}
	assignments := []models.AssignmentRequest{
		{ID: "ar1", IssueID: issueID, ActorID: "agent-1", Status: models.AssignmentRequestStatusPending, Reason: "I'll do it", CreatedAt: now},
	}

	type fragTest struct {
		name string
		tpl  string
		data any
	}
	tests := []fragTest{
		{"case_list", "fragment_case_list", &PageContext{Cases: cases, Total: 1, Limit: 25, Offset: 0, Actor: human, Case: &models.Case{ID: caseID}}},
		{"case_detail", "fragment_case_detail", &PageContext{Case: &models.Case{ID: caseID, Title: "Acme", Status: models.CaseStatusOpen}, Actor: human}},
		{"issue_list", "fragment_issue_list", &PageContext{Case: &models.Case{ID: caseID}, Issue: &models.Issue{ID: issueID}, Issues: issues, Actor: human}},
		{"issue_detail", "fragment_issue_detail", &PageContext{Case: &models.Case{ID: caseID}, Issue: &models.Issue{ID: issueID, Number: 1, Status: models.IssueStatusTodo}, Actor: human}},
		{"comment_list", "fragment_comment_list", &PageContext{Case: &models.Case{ID: caseID}, Issue: &models.Issue{ID: issueID}, Comments: comments, Actor: human}},
		{"finding_list", "fragment_finding_list", &PageContext{Case: &models.Case{ID: caseID}, Findings: findings, Actor: human}},
		{"assignment_list_human", "fragment_assignment_list", &PageContext{
			Case: &models.Case{ID: caseID}, Issue: &models.Issue{ID: issueID},
			Assignments: assignments, Actor: human,
		}},
		{"assignment_list_agent", "fragment_assignment_list", &PageContext{
			Case: &models.Case{ID: caseID}, Issue: &models.Issue{ID: issueID},
			Assignments: assignments, Actor: agent,
		}},
		{"error", "fragment_error", &PageContext{Errors: map[string]string{"title": "must not be empty"}}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := r.fragments.ExecuteTemplate(&buf, tc.tpl, tc.data); err != nil {
				t.Fatalf("render: %v", err)
			}
			if buf.Len() == 0 {
				t.Fatalf("rendered empty body for %s", tc.name)
			}
		})
	}
}

// TestRenderXSSSafety checks that the templates' automatic
// HTML escaping defeats a malicious comment body. The text
// should appear escaped, not as raw markup.
func TestRenderXSSSafety(t *testing.T) {
	r, err := NewRenderer()
	if err != nil {
		t.Fatalf("NewRenderer: %v", err)
	}
	now := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	bad := `<script>alert("xss")</script>`
	data := &PageContext{
		Case:  &models.Case{ID: "c", Title: bad, Status: models.CaseStatusOpen},
		Issue: &models.Issue{ID: "i", CaseID: "c", Number: 1, Status: models.IssueStatusTodo},
		Comments: []models.Comment{
			{ID: "x", IssueID: "i", AuthorID: "h", Kind: models.CommentKindHuman, Body: bad, CreatedAt: now},
		},
		Actor:  ActorView{ID: "h", Kind: "human"},
		Errors: map[string]string{"title": bad},
		Cases:  []models.Case{{ID: "c", Title: bad, Status: models.CaseStatusOpen, CreatedAt: now, UpdatedAt: now}},
		Issues: []models.Issue{},
		Total:  1,
		Limit:  25,
		Offset: 0,
		Form:   CaseForm{},
	}
	var buf bytes.Buffer
	if err := r.fragments.ExecuteTemplate(&buf, "fragment_comment_list", data); err != nil {
		t.Fatalf("render: %v", err)
	}
	body := buf.String()
	if strings.Contains(body, "<script>alert") {
		t.Errorf("comment body not escaped: %s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;") {
		t.Errorf("expected escaped <script> in body, got: %.200s", body)
	}
}

// TestAssetsFSBakedIn verifies that the static asset FS contains
// the CSS, the JS, and a vendored htmx shim. The shim may be
// served from a CDN at runtime, but we ship a local copy so the
// UI is fully self-contained offline.
func TestAssetsFSBakedIn(t *testing.T) {
	fs := AssetsFS()
	for _, p := range []string{
		"static/css/app.css",
		"static/js/app.js",
		"static/js/htmx.min.js",
	} {
		if _, err := fs.ReadFile(p); err != nil {
			t.Errorf("missing asset %q: %v", p, err)
		}
	}
}
