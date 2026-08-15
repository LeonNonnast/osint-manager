// Package handlers — small UI helpers shared across page and
// form handlers. Kept in a separate file so the page handlers
// stay focused on their routing.
package handlers

import (
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/web"
)

// wantsHTML reports whether the request expects an HTML
// response. The heuristic is the URL path: routes under /api
// and /partials are always JSON/HTML fragment responses; the
// page surface (everything else) gets the HTML 404. This keeps
// the JSON API and the browser UI cleanly separated without
// depending on the Accept header, which the JSON test fixture
// does not set.
func wantsHTML(r *http.Request) bool {
	p := r.URL.Path
	if strings.HasPrefix(p, "/api/") || p == "/api" {
		return false
	}
	if strings.HasPrefix(p, "/partials/") || p == "/partials" {
		return false
	}
	return true
}

// uiNotFound renders a tiny HTML 404 page. When the renderer
// is available, the page uses the same layout shell as the
// rest of the UI; otherwise it falls back to a minimal plain
// response so the binary can still respond to misroutes.
func uiNotFound(w http.ResponseWriter, r *http.Request, rd *web.Renderer) {
	if rd == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>404</title><h1>Not found</h1><p>No route for ` + r.URL.Path + `</p>`))
		return
	}
	pc := &web.PageContext{
		Title:      "Not found — OSINT Case Manager",
		ActiveNav:  "",
		Actor:      web.ActorView{},
		SwitchHref: switchPath("/"),
		Errors:     map[string]string{},
		Form:       web.CaseForm{},
	}
	pc.Flash = &web.Flash{Kind: "error", Message: "No route for " + r.URL.Path}
	w.WriteHeader(http.StatusNotFound)
	_ = rd.RenderPage(w, "cases.html", pc)
}
