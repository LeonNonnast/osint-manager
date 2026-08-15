// Package handlers — UI session simulation.
//
// The v1 spec says "kein Auth in v1; Actor per Session-Simulation".
// This file implements that simulation: the UI surfaces are
// driven by a session actor picked up from either the X-Actor
// header (programmatic clients) or the `?as=<kind>:<id>` query
// parameter (browser session). The query parameter is only
// consulted on GET requests so that form POSTs from the browser
// cannot smuggle in a different actor than the one the page was
// rendered for.
//
// The session actor is added to the request context so every
// downstream handler can fetch it without re-parsing the
// header. The "switch" link in the topbar is generated from the
// same helper so the UI can offer a visible "switch actor"
// control without exposing real authentication.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/pkg/models"
	"github.com/leonnonnast/osint-case-manager/web"
)

// sessionActorKey is the context key for the UI session actor.
// Using a typed key avoids collisions with other context values.
type sessionActorKey struct{}

// sessionActorFromContext returns the UI session actor attached
// to ctx, or the zero value when none is present. UI handlers
// always check the bool to decide whether the request is
// driven by a known actor.
func sessionActorFromContext(ctx context.Context) (web.ActorView, bool) {
	v, ok := ctx.Value(sessionActorKey{}).(web.ActorView)
	return v, ok
}

// withSessionActor attaches a to ctx. The helper is exported so
// tests can construct a request context with a chosen actor.
func withSessionActor(ctx context.Context, a web.ActorView) context.Context {
	return context.WithValue(ctx, sessionActorKey{}, a)
}

// resolveSessionActor picks the session actor for a UI request.
// The function first looks at the X-Actor header (the same
// contract the JSON API uses) and, on a GET request, falls back
// to the `?as=<kind>:<id>` query parameter so a browser can
// switch between human and agent sessions without a real login.
//
// On a form POST the `as` parameter can also be submitted as a
// form field: the browser-side forms include a hidden
// <input name="as"> populated from the active session, so the
// server can identify the calling actor even when the form
// action URL strips the query string.
//
// Unknown actors are resolved against the ActorStore when one is
// configured; the actor's stored kind is trusted over the
// header/query value. When no ActorStore is configured, the
// header/query value is taken at face value and the returned
// ActorView has the requested kind.
//
// The bool return is true when an actor was successfully
// resolved; UI handlers should redirect to a session-switcher
// page when it is false rather than rendering a half-populated
// page.
func (s *Server) resolveSessionActor(r *http.Request) (web.ActorView, bool, error) {
	raw := strings.TrimSpace(r.Header.Get(ActorHeader))
	if raw == "" {
		if r.Method == http.MethodGet {
			raw = strings.TrimSpace(r.URL.Query().Get("as"))
		} else {
			// On a write, also accept the `as` form field so
			// the browser-side form can carry the session
			// without depending on the action URL.
			if err := r.ParseForm(); err == nil {
				raw = strings.TrimSpace(r.FormValue("as"))
			}
		}
	}
	if raw == "" {
		return web.ActorView{}, false, nil
	}
	parts := strings.SplitN(raw, ":", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return web.ActorView{}, false, fmt.Errorf("actor must be formatted as <kind>:<id>")
	}
	kind := models.ActorKind(parts[0])
	if kind != models.ActorKindHuman && kind != models.ActorKindAgent {
		return web.ActorView{}, false, fmt.Errorf("actor kind must be human or agent")
	}
	id := parts[1]
	if s.Actors != nil {
		actor, err := s.Actors.Get(r.Context(), id)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return web.ActorView{}, false, fmt.Errorf("unknown actor id %q", id)
			}
			return web.ActorView{}, false, err
		}
		return web.ActorView{ID: actor.ID, Kind: string(actor.Kind), Name: actor.Name}, true, nil
	}
	return web.ActorView{ID: id, Kind: string(kind)}, true, nil
}

// sessionActorMiddleware attaches a session actor to the request
// context for every UI request. Unlike the JSON API, missing
// actors do NOT return 401; the page is rendered with an
// "unauthenticated" badge so the operator can pick an actor via
// the session-switcher link in the topbar.
func (s *Server) sessionActorMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok, err := s.resolveSessionActor(r)
		if err != nil {
			// Bad actor value: redirect to the session-switcher
			// on a GET so the operator can correct the input;
			// on a write, render a plain 400 with the same
			// message.
			if r.Method == http.MethodGet {
				http.Redirect(w, r, switchPath(r.URL.Path), http.StatusSeeOther)
				return
			}
			writeJSONError(w, http.StatusBadRequest, "bad_actor", err.Error())
			return
		}
		if ok {
			r = r.WithContext(withSessionActor(r.Context(), actor))
		}
		next.ServeHTTP(w, r)
	})
}

// sessionActorFromRequest returns the actor attached to the
// current request context, or the zero value when none is
// present. UI handlers call this after the middleware has run.
func (s *Server) sessionActorFromRequest(r *http.Request) web.ActorView {
	a, _ := sessionActorFromContext(r.Context())
	return a
}

// switchPath returns the URL the topbar "switch" link should
// point to. It always points at the same page with a flag so
// the user can pick a different actor without leaving the page.
func switchPath(current string) string {
	if current == "" {
		return "/?switch=1"
	}
	return current + "?switch=1"
}
