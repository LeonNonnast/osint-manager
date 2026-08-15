package web

import (
	"bytes"
	"context"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/leonnonnast/osint-case-manager/internal/config"
	"github.com/leonnonnast/osint-case-manager/internal/store"
)

// Deps groups every dependency the web layer needs. Wiring them
// into a single struct keeps the router constructor readable as the
// surface grows.
type Deps struct {
	Config *config.Config
	DB     store.CaseStore // used only to type-check; concrete stores are constructed in main.
	Cases  store.CaseStore
	Issues store.IssueStore
}

// NewRouter constructs the chi router for the UI. The Hub is
// constructed and started by the caller so graceful shutdown can
// cancel its context.
func NewRouter(deps Deps, hub *Hub) (http.Handler, error) {
	r, err := newRenderer()
	if err != nil {
		return nil, err
	}
	caseH := newCaseHandlers(deps.Cases, r)
	issueH := newIssueHandlers(deps.Issues, deps.Cases, r)
	chatH := newChatHandlers(deps.Cases, hub, r)

	router := chi.NewRouter()
	router.Use(recoverPanic)
	router.Use(requestLogger)

	// Static assets: serve the embedded FS under /static/.
	router.Handle("/static/*", staticHandler("/static"))

	// Pages.
	router.Get("/", caseH.caseListPage)
	router.Get("/cases", caseH.caseListPage)
	router.Get("/cases/new", caseH.caseNewForm)
	router.Post("/cases", caseH.caseCreate)
	router.Get("/cases/{id}", caseH.caseDetailPage(deps.Issues))
	router.Get("/cases/{id}/edit", caseH.caseEditForm)
	router.Post("/cases/{id}", caseH.caseUpdate)
	router.Post("/cases/{id}/archive", caseH.caseArchive)
	router.Get("/cases/{id}/issues", issueH.issueListFragment)
	router.Get("/cases/{id}/issues/new", issueH.issueNewForm)
	router.Post("/cases/{id}/issues", issueH.issueCreate)
	router.Get("/cases/{id}/chat", chatH.chatPanel)
	router.Get("/issues/{id}", issueH.issueDetailPage)
	router.Get("/issues/{id}/edit", issueH.issueEditForm)
	router.Post("/issues/{id}", issueH.issueUpdate)
	router.Post("/issues/{id}/archive", issueH.issueArchive)

	// WebSocket.
	router.Get("/ws/cases/{caseID}/chat", chatH.wsChat)

	// Compatibility probes used by the bootstrap binary and
	// future liveness/readiness checks.
	router.Get("/healthz", healthz())
	router.Get("/version", version())
	router.Get("/config", configDump(deps.Config))

	// Fallback: render a friendly 404 page.
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		data := struct{ Path string }{Path: r.URL.Path}
		// Use a tiny inline page rather than a full template to
		// keep the failure path independent of template parsing.
		var buf bytes.Buffer
		buf.WriteString("<!DOCTYPE html><html><head><meta charset=\"utf-8\">")
		buf.WriteString("<title>Not Found</title></head><body>")
		buf.WriteString("<h1>Not Found</h1><p>The requested path ")
		buf.WriteString(htmlEscape(data.Path))
		buf.WriteString(" was not found on this server.</p></body></html>")
		_, _ = w.Write(buf.Bytes())
	})

	return router, nil
}

// healthz returns a tiny JSON response suitable for liveness probes.
func healthz() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
	}
}

// version returns the build version. The actual value is injected
// by main; here we just emit a placeholder that the caller can
// override via a header on the response if it needs to. v1 keeps
// the surface intentionally small.
func version() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("osint-case-manager 0.2.0-web\n"))
	}
}

// configDump serialises the loaded configuration as JSON so an
// operator can verify deployment without authenticating to the
// SQLite database.
func configDump(cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"database_path":`))
		_, _ = w.Write([]byte(quote(cfg.DatabasePath)))
		_, _ = w.Write([]byte(`,"port":`))
		_, _ = w.Write([]byte(itoa(cfg.Port)))
		_, _ = w.Write([]byte(`,"ollama_url":`))
		_, _ = w.Write([]byte(quote(cfg.OllamaURL)))
		_, _ = w.Write([]byte("}\n"))
	}
}

// isHTMX reports whether the request was made by htmx. htmx sets
// the HX-Request header on every request it makes.
func isHTMX(r *http.Request) bool {
	if r == nil {
		return false
	}
	return strings.EqualFold(r.Header.Get("HX-Request"), "true")
}

// trim trims surrounding whitespace from s. Centralised so every
// handler treats "empty" the same way.
func trim(s string) string { return strings.TrimSpace(s) }

// quote is a tiny JSON string quoter used by configDump to avoid
// pulling encoding/json for a single field set.
func quote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// itoa formats an int as base-10. Kept local to avoid an import
// dance for strconv's Itoa.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// htmlEscape escapes the few characters that matter for embedding
// arbitrary path strings inside HTML.
func htmlEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch r {
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '&':
			b.WriteString("&amp;")
		case '"':
			b.WriteString("&quot;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// HubContext exposes the hub's context for callers that need to
// cancel it on shutdown. Returning the context lets main wire the
// hub lifecycle without exposing the internal field.
func HubContext(ctx context.Context) context.Context { return ctx }
