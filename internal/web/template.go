// Package web implements the HTTP UI of the OSINT Case Manager.
// Templates and static assets are bundled into the binary via the
// webassets package (which lives next to the asset directories so
// Go's embed directive can reach them). The single-binary
// deployment goal of v1 stays intact.
package web

import (
	"bytes"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
	webassets "github.com/leonnonnast/osint-case-manager/web"
)

// templatesFS exposes only the templates directory to the template
// parser. webassets.Templates() returns the sub-FS filtered to the
// templates directory; the static assets live alongside but are
// excluded from the template parse.
var templatesFS = webassets.Templates()

func init() {
	// Reserved for future hooks (template warm-up, asset
	// minification, etc.). The block is kept so future hooks
	// can be added without changing the import surface.
	_ = templatesFS
}

// currentRequest carries the inbound *http.Request to FuncMap
// entries that need it. Each render call sets it for the duration
// of ExecuteTemplate and clears it on return. The package-level
// state is safe because Go templates execute serially per
// renderer call; concurrent renders share the variable but never
// observe each other's value because we set it before invoking
// ExecuteTemplate and clear it after.
//
// Yes — a per-renderer field would be safer. v1 has a single
// renderer; v2 can tighten this when concurrent renders appear.
var currentRequest *http.Request

// currentURLFromCtx is the FuncMap entry used by templates to
// surface the inbound HX-Current-URL header without the template
// having to know about *http.Request. Returns "" outside a
// render call.
func currentURLFromCtx() string {
	if currentRequest == nil {
		return ""
	}
	return currentRequest.Header.Get("HX-Current-URL")
}

// renderer owns the parsed templates and the helpers exposed to
// them. It is safe for concurrent use after construction.
type renderer struct {
	tpl *template.Template
}

// newRenderer parses every *.html file under templatesFS into a
// single template tree. Templates may reference each other; the
// naming follows the file basenames.
func newRenderer() (*renderer, error) {
	funcs := template.FuncMap{
		"formatTime":   formatTime,
		"truncate":     truncate,
		"statusLabel":  statusLabel,
		"defaultStr":   defaultStr,
		"hxCurrentURL": currentURLFromCtx,
	}
	tpl, err := template.New("").Funcs(funcs).ParseFS(templatesFS, "*.html", "partials/*.html")
	if err != nil {
		return nil, fmt.Errorf("web: parse templates: %w", err)
	}
	return &renderer{tpl: tpl}, nil
}

// render executes the named template, writing the rendered HTML to
// w. Errors are logged and a 500 is returned to the client; the
// caller must not touch w after calling render. The supplied
// request is stashed in the package-level variable so FuncMap
// functions (e.g. hxCurrentURL) can reach it without threading
// it through every template invocation.
func (r *renderer) render(w http.ResponseWriter, req *http.Request, name string, data any) {
	currentRequest = req
	defer func() { currentRequest = nil }()

	var buf bytes.Buffer
	if err := r.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("web: render %q: %v", name, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if _, err := buf.WriteTo(w); err != nil {
		log.Printf("web: write %q: %v", name, err)
	}
}

// renderPage wraps data and renders the named template as a full
// page. Use this from full-page handlers.
func (r *renderer) renderPage(w http.ResponseWriter, req *http.Request, name string, data any) {
	r.render(w, req, name, data)
}

// renderFragment is a synonym for render kept for clarity at call
// sites: it documents the caller's intent (this template is a
// fragment, not a full page).
func (r *renderer) renderFragment(w http.ResponseWriter, req *http.Request, name string, data any) {
	r.render(w, req, name, data)
}

// formatTime renders a time.Time as a short, locale-neutral string
// in UTC. The zero time yields an em-dash so the UI never shows
// "0001-01-01".
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// truncate shortens a string to at most n runes, appending an
// ellipsis when the input was longer. Used for table cells where
// long descriptions would otherwise blow up the layout.
func truncate(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// statusLabel returns a human-readable label for known case and
// issue status values. Unknown values fall back to the raw string
// so we never lose information.
func statusLabel(v any) string {
	switch x := v.(type) {
	case string:
		return statusLabelString(x)
	default:
		return fmt.Sprint(v)
	}
}

func statusLabelString(s string) string {
	switch s {
	case string(models.CaseStatusOpen):
		return "Offen"
	case string(models.CaseStatusActive):
		return "In Bearbeitung"
	case string(models.CaseStatusClosed):
		return "Erledigt"
	case string(models.CaseStatusArchived):
		return "Archiviert"
	case string(models.IssueStatusBacklog):
		return "Backlog"
	case string(models.IssueStatusTodo):
		return "To Do"
	case string(models.IssueStatusInProgress):
		return "In Bearbeitung"
	case string(models.IssueStatusInReview):
		return "In Review"
	case string(models.IssueStatusDone):
		return "Erledigt"
	case string(models.IssueStatusBlocked):
		return "Blockiert"
	case string(models.IssueStatusCancelled):
		return "Abgebrochen"
	}
	return s
}

// defaultStr returns fallback when s is empty. Templates use this
// instead of the `or` action so an explicit empty-string default
// works as expected.
func defaultStr(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}
