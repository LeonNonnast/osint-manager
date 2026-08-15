package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
	webassets "github.com/leonnonnast/osint-case-manager/web"
)

// TestEmbeddedAssets verifies that the embedded FS exposes both
// the templates and the static assets. This is the cheapest gate
// for AC-B4: if the embed ever drifts out of sync with the
// files, the test fails before the binary even starts.
func TestEmbeddedAssets(t *testing.T) {
	tplFS := webassets.Templates()
	staticFS := webassets.Static()

	for _, name := range []string{"base.html", "case_list.html", "case_detail.html", "case_form.html", "issue_list.html", "issue_form.html", "issue_detail.html", "chat.html"} {
		if _, err := tplFS.Open(name); err != nil {
			t.Errorf("templates FS missing %q: %v", name, err)
		}
	}
	for _, name := range []string{"css/main.css", "js/htmx.min.js"} {
		if _, err := staticFS.Open(name); err != nil {
			t.Errorf("static FS missing %q: %v", name, err)
		}
	}
}

// TestRendererCaseList ensures the case_list template renders
// without panicking and includes the "New Case" CTA — the
// minimum visible surface for AC-R1.
func TestRendererCaseList(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Fatalf("newRenderer: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/cases", nil)
	rec := httptest.NewRecorder()
	data := struct {
		Title             string
		Cases             []models.Case
		IncludeArchived   bool
		ToggleQueryString string
	}{
		Title:             "Cases · OSINT Case Manager",
		IncludeArchived:   false,
		ToggleQueryString: "?include=archived",
	}
	r.renderPage(rec, req, "case_list", data)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"<title>Cases · OSINT Case Manager</title>", "Neuer Fall", "Show archived cases"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

// TestRendererCaseListArchivedHidden asserts the toggle text
// flips when IncludeArchived is true (AC-R8).
func TestRendererCaseListArchivedHidden(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Fatalf("newRenderer: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/cases?include=archived", nil)
	rec := httptest.NewRecorder()
	data := struct {
		Title             string
		Cases             []models.Case
		IncludeArchived   bool
		ToggleQueryString string
	}{
		Title:             "Cases · OSINT Case Manager",
		IncludeArchived:   true,
		ToggleQueryString: "",
	}
	r.renderPage(rec, req, "case_list", data)
	body := rec.Body.String()
	if !strings.Contains(body, "Hide archived cases") {
		t.Errorf("body missing 'Hide archived cases' toggle text")
	}
	if strings.Contains(body, "Show archived cases") {
		t.Errorf("body still says 'Show archived cases' when archived are visible")
	}
}

// TestRendererFragment verifies that an htmx-style fragment does
// not include the base layout (no <html> wrapper). AC-R9.
func TestRendererFragment(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Fatalf("newRenderer: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/cases", nil)
	rec := httptest.NewRecorder()
	data := struct {
		Title             string
		Cases             []models.Case
		IncludeArchived   bool
		ToggleQueryString string
	}{
		Title:             "Cases",
		IncludeArchived:   false,
		ToggleQueryString: "?include=archived",
	}
	r.renderFragment(rec, req, "case_list_content", data)
	body := rec.Body.String()
	if strings.Contains(body, "<html") {
		t.Errorf("fragment contains <html> tag — should be a bare fragment")
	}
	if !strings.Contains(body, "Noch keine Fälle angelegt") {
		t.Errorf("empty-state copy missing")
	}
}

// TestStatusLabel makes sure the human-readable labels round-trip
// with the model constants. Labels are German per Mara's copy
// (NON-36 / docs/ui-copy.md); the underlying model values stay
// English so the store layer does not depend on locale.
func TestStatusLabel(t *testing.T) {
	cases := map[string]string{
		"open":          "Offen",
		"active":        "In Bearbeitung",
		"closed":        "Erledigt",
		"archived":      "Archiviert",
		"backlog":       "Backlog",
		"todo":          "To Do",
		"in_progress":   "In Bearbeitung",
		"in_review":     "In Review",
		"done":          "Erledigt",
		"blocked":       "Blockiert",
		"cancelled":     "Abgebrochen",
		"mystery-thing": "mystery-thing",
	}
	for k, want := range cases {
		if got := statusLabel(k); got != want {
			t.Errorf("statusLabel(%q) = %q, want %q", k, got, want)
		}
	}
}

// TestCheckSameOrigin verifies the WebSocket origin allow-list
// for AC-S3: same-host accepted, foreign origin rejected, empty
// origin accepted (non-browser clients).
func TestCheckSameOrigin(t *testing.T) {
	tests := []struct {
		name   string
		origin string
		host   string
		want   bool
	}{
		{"same host same port", "http://localhost:8080", "localhost:8080", true},
		{"same scheme but different host", "http://evil.example", "localhost:8080", false},
		{"empty origin (non-browser)", "", "localhost:8080", true},
		{"https vs http different port", "http://localhost:9090", "localhost:8080", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/ws/cases/x/chat", nil)
			r.Host = tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if got := checkSameOrigin(r); got != tc.want {
				t.Errorf("checkSameOrigin = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestStaticHandlerServesCSS confirms that the static handler
// reads from the embedded FS (AC-B4) — no file on disk needed.
func TestStaticHandlerServesCSS(t *testing.T) {
	h := staticHandler("/static")
	req := httptest.NewRequest(http.MethodGet, "/static/css/main.css", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "text/css") {
		t.Errorf("Content-Type = %q, want text/css…", ct)
	}
	if rec.Body.Len() == 0 {
		t.Errorf("body empty; expected embedded CSS")
	}
}
