// Package web holds the Go-template rendering layer for the
// OSINT Case Manager. It is intentionally small: the package
// exposes a single Renderer that loads every *.html file under
// web/templates/ via embed.FS, registers the template helpers
// the views need, and renders pages and fragments by name.
//
// The handlers call Renderer.RenderPage and
// Renderer.RenderFragment. The render path is hardened against
// template parse errors at startup so a single bad template
// fails the binary instead of returning 500s at request time.
//
// Page rendering uses the standard Go-template layout pattern:
// the layout defines the shell, each page template defines a
// "title" and "body" block, and the layout's {{block}} calls
// pick up the page's overrides. To keep the per-page override
// scoped, the renderer clones the base template set per page
// before parsing the page file — otherwise a later page's
// "title" block would clobber an earlier one's.
package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/leonnonnast/osint-case-manager/pkg/models"
)

// assetsFS bundles the static assets that ship in the binary.
// web/static/css, web/static/js, and any future assets under
// web/static are served by the handler layer at /static/...
//
//go:embed static
var assetsFS embed.FS

// templatesFS bundles every Go-template the UI layer renders.
//
//go:embed templates
var templatesFS embed.FS

// AssetsFS returns the embedded static-asset tree. The handler
// layer uses it to serve CSS, JS, and (later) images without
// touching the host filesystem.
func AssetsFS() embed.FS { return assetsFS }

// pageNames is the canonical list of top-level page templates.
// Each page is parsed into its own clone of the base template
// set so that page-specific block definitions (e.g. "title",
// "body") do not leak into sibling pages.
var pageNames = []string{
	"cases.html",
	"case_detail.html",
	"issue_detail.html",
}

// Renderer is the template-rendering façade. It is safe for
// concurrent use: the underlying template sets are built once
// at construction and only read after that.
type Renderer struct {
	// pages is keyed by page file name (e.g. "cases.html").
	// Each value is a template set ready to be executed as
	// "layout" with the appropriate page data.
	pages map[string]*template.Template
	// fragments is the shared template set for htmx swaps.
	// Fragments do not include the layout shell.
	fragments *template.Template
	// funcs is the helper function map applied to every set.
	funcs template.FuncMap
}

// NewRenderer builds a Renderer. It parses the layout, the
// shared fragment set, and one clone per page at startup; any
// parse error is returned wrapped so the binary fails fast on
// a bad template.
func NewRenderer() (*Renderer, error) {
	funcs := defaultFuncs()
	layoutBytes, err := templatesFS.ReadFile("templates/layout.html")
	if err != nil {
		return nil, fmt.Errorf("web: read layout: %w", err)
	}
	partialsBytes, err := readTree("templates/partials")
	if err != nil {
		return nil, err
	}
	// Build the base template set: layout + every partial. The
	// per-page clones add the page file on top of this base.
	base := template.New("web").Funcs(funcs)
	if _, err := base.New("layout.html").Parse(string(layoutBytes)); err != nil {
		return nil, fmt.Errorf("web: parse layout: %w", err)
	}
	for name, b := range partialsBytes {
		if _, err := base.New(name).Parse(string(b)); err != nil {
			return nil, fmt.Errorf("web: parse partial %q: %w", name, err)
		}
	}
	pages := make(map[string]*template.Template, len(pageNames))
	for _, name := range pageNames {
		b, err := templatesFS.ReadFile("templates/pages/" + name)
		if err != nil {
			return nil, fmt.Errorf("web: read page %q: %w", name, err)
		}
		// Clone the base so the page's "title" / "body" block
		// definitions only affect this clone. Use a new name for
		// the cloned set so its template file is the page file.
		clone, err := base.Clone()
		if err != nil {
			return nil, fmt.Errorf("web: clone base for %q: %w", name, err)
		}
		if _, err := clone.New(name).Parse(string(b)); err != nil {
			return nil, fmt.Errorf("web: parse page %q: %w", name, err)
		}
		pages[name] = clone
	}
	return &Renderer{
		pages:     pages,
		fragments: base,
		funcs:     funcs,
	}, nil
}

// readTree reads every *.html file under dir and returns a
// map of file name to file content.
func readTree(dir string) (map[string][]byte, error) {
	entries, err := templatesFS.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("web: read template dir %q: %w", dir, err)
	}
	out := make(map[string][]byte, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasSuffix(e.Name(), ".html") {
			continue
		}
		b, err := templatesFS.ReadFile(path.Join(dir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("web: read %q: %w", e.Name(), err)
		}
		out[e.Name()] = b
	}
	return out, nil
}

// defaultFuncs returns the helper functions every template can
// use. New helpers should be added here so they are available
// everywhere consistently.
func defaultFuncs() template.FuncMap {
	return template.FuncMap{
		// add returns a+b. The templates use it for the pager
		// arithmetic; subtraction is exposed as sub.
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		// confidenceLabel maps a 0-100 confidence score to the
		// same "unverified/probable/confirmed" labels the JSON
		// API uses. Templates need the human label for the
		// badge text and CSS class.
		"confidenceLabel": func(v int) string {
			switch {
			case v <= 0:
				return "unverified"
			case v >= 100:
				return "confirmed"
			default:
				return "probable"
			}
		},
		// statusClass returns the CSS class suffix for a status
		// value. Templates use it to build the class list of the
		// status badge; the function is forgiving of unknown
		// values by returning an empty string.
		"statusClass": func(s string) string {
			switch s {
			case string(models.CaseStatusOpen), string(models.CaseStatusActive),
				string(models.CaseStatusClosed), string(models.CaseStatusArchived):
				return "status-" + s
			case string(models.IssueStatusBacklog), string(models.IssueStatusTodo),
				string(models.IssueStatusInProgress), string(models.IssueStatusInReview),
				string(models.IssueStatusDone), string(models.IssueStatusBlocked),
				string(models.IssueStatusCancelled):
				return "status-" + s
			}
			return ""
		},
		// truncate shortens a string to n runes with an
		// ellipsis. Used for compact previews in lists.
		"truncate": func(n int, s string) string {
			if n <= 0 {
				return ""
			}
			r := []rune(s)
			if len(r) <= n {
				return s
			}
			if n <= 1 {
				return "…"
			}
			return string(r[:n-1]) + "…"
		},
	}
}

// PageNames returns the names of the page templates the
// renderer is serving. The slice is in load order and is
// useful for boot-time logging.
func (r *Renderer) PageNames() []string {
	out := make([]string, 0, len(r.pages))
	for _, n := range pageNames {
		if _, ok := r.pages[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// RenderPage writes the named page (e.g. "cases.html") with
// the given data to w. The renderer wraps the page in the
// layout shell. The data is passed verbatim to the template.
func (r *Renderer) RenderPage(w http.ResponseWriter, name string, data any) error {
	t, ok := r.pages[name]
	if !ok {
		http.Error(w, "unknown page template: "+name, http.StatusInternalServerError)
		return fmt.Errorf("web: unknown page %q", name)
	}
	return render(w, t, ContentTypeHTML, "layout", data)
}

// RenderFragment writes a single named fragment template (no
// layout) to w.
func (r *Renderer) RenderFragment(w http.ResponseWriter, name string, data any) error {
	return render(w, r.fragments, ContentTypeHTML, name, data)
}

// render executes the named template against data and writes the
// output to w. Errors after the response has been started cannot
// be communicated to the client; in that case the function
// logs the error and stops writing.
func render(w http.ResponseWriter, t *template.Template, contentType, name string, data any) error {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		w.Header().Set("Content-Type", ContentTypeHTML)
		http.Error(w, "template render error: "+err.Error(), http.StatusInternalServerError)
		return err
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(http.StatusOK)
	_, err := io.Copy(w, &buf)
	return err
}

// ContentTypeHTML is the canonical content type for rendered
// pages and fragments.
const ContentTypeHTML = "text/html; charset=utf-8"
