# ADR 004: Web UI Foundation — Go Templates + htmx + WebSocket

## Status
Accepted

## Context
The OSINT Case Manager needs a human-facing web UI for v1. The epic mandates a local-first, single-binary deployment with no external runtime dependencies beyond the Go binary itself. We need case/issue CRUD views, a chat interface for case overview, and responsive (desktop-first) layout.

## Decision

### Server-Side Rendering with Go Templates
We use Go's `html/template` package for all page rendering. Templates live in `web/templates/` and are embedded at build time via `embed.FS`. This keeps the binary self-contained and avoids a JavaScript build step.

### htmx for Dynamic Interactions
We embed `htmx.min.js` (via `embed.FS`) and use it for:
- Inline form submissions (POST → partial HTML swap)
- Lazy-loading issue lists on case detail pages
- Triggering chat message sends without full-page reload

No other JavaScript framework is used. htmx gives us SPA-like UX with server-side rendering.

### WebSocket for Chat Streaming
A single WebSocket endpoint `/ws/cases/{caseID}/chat` handles the case-overview-chat (read-only in v1). The server streams agent responses chunk-wise to the client. The WebSocket hub is scoped per case and runs in-memory; no external message broker is needed for v1.

### Routing: chi
We adopt `go-chi/chi` v5 for HTTP routing. While stdlib `http.ServeMux` is sufficient for a handful of endpoints, chi gives us:
- Clean URL parameters (`/cases/{id}`)
- Composable middleware (logging, recovery)
- Minimal footprint (single dependency, no sub-dependencies)

### Asset Embedding
All static assets (CSS, JS, images) are served from an `embed.FS` rooted at `web/static/`. The `web/` directory is a sibling of `internal/` and `cmd/`.

### Template Structure
- `base.html` — common layout (head, nav, footer)
- `case_list.html`, `case_detail.html`, `case_form.html`
- `issue_list.html`, `issue_detail.html`, `issue_form.html`
- `chat.html` — chat panel (can be included as partial in case detail)
- `partials/` — reusable fragments for htmx swaps

### Handler Organization
All web handlers live in `internal/web/`:
- `router.go` — chi router setup and route registration
- `handler_case.go` — case CRUD
- `handler_issue.go` — issue CRUD
- `handler_chat.go` — WebSocket and chat HTTP handlers
- `template.go` — template parsing and rendering helpers
- `middleware.go` — logging, recovery, common headers
- `websocket.go` — WebSocket hub and client management

## Consequences
- Positive: Single binary, no Node.js build step, fast compile times, small memory footprint.
- Positive: htmx reduces JavaScript complexity to near zero.
- Negative: WebSocket hub is in-memory only; restarting the binary drops active connections (acceptable for solo v1).
- Negative: No offline support; requires network to the binary.

## Alternatives Considered
- **SPA with React/Vue**: Rejected per epic constraints; adds build toolchain and bundle size.
- **Alpine.js instead of htmx**: Considered but rejected; htmx aligns better with server-side rendering philosophy.
- **stdlib ServeMux instead of chi**: Rejected because URL parameters and middleware composition become verbose.
- **SSE instead of WebSocket for chat**: Considered; WebSocket chosen because it supports bidirectional communication if we later add human replies.
