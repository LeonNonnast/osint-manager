# ADR 005: Canonical Branch for v1 — internal/handlers/ vs internal/web/

## Status
Accepted

## Context
Two parallel implementations of the Web UI Foundation emerged:
- **Nora's branch** (`agent/nora-orchestrator/f6f5c380`): `internal/handlers/` with JSON API + UI + WebSocket mixed together; feature-complete (bootstrap + NON-39b + NON-39c + fixes).
- **artifact-maker's branch** (`agent/artifact-maker/b41dddaf`): `internal/web/` with cleaner separation (Router, Handler, Middleware, WebSocket in dedicated files); UI-only, missing JSON API and Assignment flow.

## Decision

**v1 ships from Nora's branch** (`internal/handlers/`). The package is feature-complete: bootstrap, JSON API (`/api/...`), CRUD handlers, Assignment flow, Confidence Gating, Comment/Findings CRUD, UI pages, htmx partials, WebSocket chat, and static assets.

**artifact-maker's `internal/web/` architecture is deferred to v2** as a refactoring epic. The cleaner separation (dedicated router.go, handler_case.go, handler_issue.go, middleware.go, websocket.go) is architecturally superior but would require porting the JSON-API handlers from `internal/handlers/` into the new structure — a non-trivial refactor that risks destabilizing v1.

## Consequences
- Positive: v1 ships on time with all required features.
- Positive: The JSON API (NON-39b) is preserved without migration risk.
- Negative: `internal/handlers/` mixes JSON API and UI concerns; tech debt accumulates until v2 refactor.
- Negative: Template naming (`layout.html` + `pages/*.html` vs `base.html` + `case_*.html`) is inconsistent; standardization deferred.

## Alternatives Considered
- **Merge both branches**: Rejected — would create massive merge conflicts and duplicate code paths.
- **Adopt artifact-maker's branch + port JSON API**: Rejected — porting ~3,000 lines of handler code into a new package structure is high-risk for v1.
- **Keep both packages side-by-side**: Rejected — duplicate routing logic, divergent middleware, and confusing import paths.

## Open Items for v2
- [ ] Create `internal/web/` package with artifact-maker's structure.
- [ ] Port JSON-API handlers from `internal/handlers/` into `internal/web/` or split into `internal/api/`.
- [ ] Standardize template naming (`base.html` + `case_list.html`, etc.).
- [ ] Adopt artifact-maker's `main.css` (Dieter-Rams style) over `app.css`.
