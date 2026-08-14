// Package handlers — chi helpers.
//
// The chi router stores path parameters in a per-request context;
// this file isolates the small lookup helper so the rest of the
// package does not have to import chi directly.
package handlers

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// chiURLParam returns the URL parameter named name, or "" if no
// such parameter is present. It wraps chi.URLParam so tests can
// construct requests without a fully built chi context.
func chiURLParam(r *http.Request, name string) string {
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		return rctx.URLParam(name)
	}
	return ""
}
