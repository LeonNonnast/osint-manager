// Package handlers — server struct and route wiring.
//
// The Server type holds references to every store the handlers
// need. Routes are registered through Register, which mounts the
// full v1 HTTP surface on a chi router: a JSON API, an HTML form
// surface, and a /partials/ tree for htmx-driven updates.
package handlers

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/leonnonnast/osint-case-manager/internal/store"
	"github.com/leonnonnast/osint-case-manager/web"
)

// Server is the HTTP-side application object. It carries store
// references but no request-scoped state; the per-request actor and
// path parameters are extracted by the handlers themselves.
type Server struct {
	// Cases persists Case aggregates. Required.
	Cases store.CaseStore
	// Issues persists Issue rows. Required.
	Issues store.IssueStore
	// Comments persists Comment rows. Required.
	Comments store.CommentStore
	// Findings persists Finding rows. Required.
	Findings store.FindingStore
	// Assignments persists AssignmentRequest rows. Required.
	Assignments store.AssignmentRequestStore
	// Actors resolves actor identities from header values. When
	// nil, the actor middleware accepts the header value at face
	// value and skips the database lookup.
	Actors store.ActorStore

	// Render is the Go-template renderer used by the UI surface.
	// When nil, the UI routes return 503 — the binary can run as
	// a pure JSON API by leaving Render unset.
	Render *web.Renderer

	// hub is the WebSocket hub for case-overview chat. Created
	// lazily on the first WebSocket connection.
	hub *hub

	// Now is overridable for tests; defaults to time.Now.
	Now func() time.Time
	// NewID is overridable for tests; defaults to a random UUID v4.
	NewID func() string
}

// New returns a Server with sensible defaults applied. Pass the
// resulting Server to Register to mount the v1 routes.
func New(
	cases store.CaseStore,
	issues store.IssueStore,
	comments store.CommentStore,
	findings store.FindingStore,
	assignments store.AssignmentRequestStore,
	actors store.ActorStore,
) *Server {
	return &Server{
		Cases:       cases,
		Issues:      issues,
		Comments:    comments,
		Findings:    findings,
		Assignments: assignments,
		Actors:      actors,
	}
}

// Register mounts the v1 HTTP surface on r. The caller owns r and
// is responsible for adding any global middleware (e.g. request
// logging) that should run before the handlers.
func (s *Server) Register(r chi.Router) {
	if s.Now == nil {
		s.Now = time.Now
	}
	if s.NewID == nil {
		s.NewID = defaultNewID
	}

	// Sensible defaults for a local-first JSON+HTML service.
	r.Use(middleware.RealIP)
	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)

	// JSON 404/405 handlers — the spec requires machine-readable
	// error envelopes for every failure. UI requests get a small
	// HTML 404 instead so the browser shows a sensible page.
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if wantsHTML(r) {
			uiNotFound(w, r, s.Render)
			return
		}
		writeJSONError(w, http.StatusNotFound, "not_found", "no route for "+r.URL.Path)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if wantsHTML(r) {
			uiNotFound(w, r, s.Render)
			return
		}
		writeJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed",
			"method "+r.Method+" not allowed for "+r.URL.Path)
	})

	// Liveness / introspection (no actor required).
	r.Get("/healthz", s.handleHealthz)
	r.Get("/version", s.handleVersion)

	// JSON API surface. Every write requires an actor header; the
	// middleware enforces that.
	r.Route("/api", func(api chi.Router) {
		api.Route("/cases", func(cases chi.Router) {
			cases.Get("/", s.listCasesJSON)
			cases.Post("/", s.createCaseJSON)

			cases.Route("/{caseID}", func(c chi.Router) {
				c.Get("/", s.getCaseJSON)
				c.Put("/", s.updateCaseJSON)
				c.Post("/archive", s.archiveCaseJSON)
				c.Delete("/", s.methodNotAllowed)
			})

			cases.Route("/{caseID}/issues", func(c chi.Router) {
				c.Get("/", s.listIssuesByCaseJSON)
				c.Post("/", s.createIssueJSON)
			})

			cases.Route("/{caseID}/issues/{issueID}", func(c chi.Router) {
				c.Get("/", s.getIssueJSON)
				c.Put("/", s.updateIssueJSON)
				c.Post("/archive", s.archiveIssueJSON)
			})

			cases.Route("/{caseID}/issues/{issueID}/comments", func(c chi.Router) {
				c.Get("/", s.listCommentsByIssueJSON)
				c.Post("/", s.createCommentJSON)
			})

			cases.Route("/{caseID}/issues/{issueID}/comments/{commentID}", func(c chi.Router) {
				c.Get("/", s.getCommentJSON)
				c.Put("/", s.updateCommentJSON)
				c.Post("/archive", s.archiveCommentJSON)
			})

			cases.Route("/{caseID}/findings", func(c chi.Router) {
				c.Get("/", s.listFindingsByCaseJSON)
				c.Post("/", s.createFindingJSON)
			})

			cases.Route("/{caseID}/findings/{findingID}", func(c chi.Router) {
				c.Get("/", s.getFindingJSON)
				c.Put("/", s.updateFindingJSON)
				c.Post("/confidence", s.updateFindingConfidenceJSON)
				c.Post("/archive", s.archiveFindingJSON)
			})

			cases.Route("/{caseID}/issues/{issueID}/assignments", func(c chi.Router) {
				c.Get("/", s.listAssignmentsByIssueJSON)
				c.Post("/", s.createAssignmentJSON)
			})

			cases.Route("/{caseID}/issues/{issueID}/assignments/{requestID}", func(c chi.Router) {
				c.Get("/", s.getAssignmentJSON)
				c.Patch("/", s.updateAssignmentJSON)
			})
		})
	})

	// HTML form surface. The same handlers respond with rendered
	// fragments; UI templates live outside this package and are
	// wired in a later slice.
	r.Route("/partials", func(p chi.Router) {
		p.Get("/cases", s.listCasesPartial)
		p.Get("/cases/{caseID}", s.caseDetailPartial)
		p.Get("/cases/{caseID}/issues", s.issuesByCasePartial)
		p.Get("/cases/{caseID}/issues/{issueID}", s.issueDetailPartial)
		p.Get("/cases/{caseID}/issues/{issueID}/comments", s.commentsByIssuePartial)
		p.Get("/cases/{caseID}/findings", s.findingsByCasePartial)
		p.Get("/cases/{caseID}/issues/{issueID}/assignments", s.assignmentsByIssuePartial)
	})

	// Browser UI: full HTML pages plus form-POST handlers. The
	// surface is registered only when a renderer is configured;
	// binaries that ship only the JSON API can leave Render nil.
	if s.Render != nil {
		r.Group(func(ui chi.Router) {
			ui.Use(s.sessionActorMiddleware)

			// Pages.
			ui.Get("/", s.handleCasesPage)
			ui.Get("/cases", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "/", http.StatusMovedPermanently)
			})
			ui.Get("/cases/{caseID}", s.handleCaseDetailPage)
			ui.Get("/cases/{caseID}/issues/{issueID}", s.handleIssueDetailPage)

			// WebSocket chat (read-only in v1).
			ui.Get("/ws/cases/{caseID}/chat", s.wsChat)

			// Form POSTs (graceful degradation: no JS required).
			ui.Post("/cases", s.handleCreateCaseForm)
			ui.Post("/cases/{caseID}/archive", s.handleArchiveCaseForm)
			ui.Post("/cases/{caseID}/issues", s.handleCreateIssueForm)
			ui.Post("/cases/{caseID}/findings", s.handleCreateFindingForm)
			ui.Post("/cases/{caseID}/issues/{issueID}", s.handleUpdateIssueForm)
			ui.Post("/cases/{caseID}/issues/{issueID}/archive", s.handleArchiveIssueForm)
			ui.Post("/cases/{caseID}/issues/{issueID}/comments", s.handleCreateCommentForm)
			ui.Post("/cases/{caseID}/issues/{issueID}/assignments", s.handleCreateAssignmentForm)
			ui.Post("/cases/{caseID}/issues/{issueID}/assignments/{requestID}", s.handleAssignmentPatchForm)

			// Static assets served from the embedded FS. The
			// embed pattern keeps the `static/` prefix on each
			// file path so the FileServer at the request root
			// can resolve /static/css/app.css directly.
			ui.Handle("/static/*", http.FileServer(http.FS(web.AssetsFS())))
		})
	}
}

// defaultNewID returns a fresh, lowercase, hyphenless identifier.
// The bootstrap uses UUIDs internally; we mimic that for the v1
// handler surface. Tests can override NewID to produce stable
// identifiers.
func defaultNewID() string {
	return "id-" + randomHex(16)
}

// handleHealthz is the liveness probe.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// handleVersion is a tiny diagnostic endpoint.
func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"service": "osint-case-manager"})
}

// methodNotAllowed responds with 405 JSON.
func (s *Server) methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	writeJSONError(w, http.StatusMethodNotAllowed, "method_not_allowed",
		"method "+r.Method+" not allowed for this resource")
}
