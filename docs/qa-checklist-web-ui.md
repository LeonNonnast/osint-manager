# QA Checklist — Web UI Foundation (NON-36)

> Author: Tilo (Tester), Artifact Studio
> Status: Accepted by Nora (Orchestrator)
> Lock date: 2026-08-14

---

## Offene Entscheidungen (von Nora bestätigt)

1. **Archive visibility:** Archivierte Cases sind auf `/cases` standardmäßig ausgeblendet. Toggle via Query-Parameter `?include=archived`.
2. **WebSocket mock content:** Placeholder-Frame nach Verbindungsaufbau enthält Case-ID oder Case-Titel (z. B. "Verbunden mit Chat für Fall: {title}").
3. **htmx source:** Lokale Einbettung per `embed.FS` — kein CDN.
4. **CSRF / origin policy:** Same-host only. Fremde Origins werden mit 403 abgelehnt.
5. **Pagination:** Nicht in v1. Realistisches Ceiling: 1.000 Cases. Pagination kommt in v2.

---

## Acceptance Criteria

### Build & integration gate
- [ ] **AC-B1** `go build ./cmd/...` exits 0.
- [ ] **AC-B2** `go test ./...` exits 0 — including pre-existing bootstrap tests; no test deleted or skipped to make this green.
- [ ] **AC-B3** `go.mod` includes `github.com/go-chi/chi/v5` and exactly one WebSocket lib (`github.com/gorilla/websocket` preferred). No React/Vue/Angular, no Tailwind build step.
- [ ] **AC-B4** `web/static/css/main.css` and `web/static/js/htmx.min.js` ship inside the binary via `embed.FS` — verified by running from a fresh checkout with **no** `web/` directory next to the binary and confirming assets still load.
- [ ] **AC-B5** Graceful shutdown: `Ctrl+C` / SIGTERM drains in-flight requests and closes WebSocket clients cleanly (no `panic: send on closed channel`, no leaked goroutines — check with `goleak` or `runtime.NumGoroutine()` before/after).

### Routing
- [ ] **AC-R1** `GET /` returns HTTP 200 with the case list rendered (not a 404 or blank).
- [ ] **AC-R2** `GET /cases` returns HTTP 200; equivalent content to `/`.
- [ ] **AC-R3** `GET /cases/new` returns HTTP 200 and a form with at least: `title` (required), `description`, `priority` (select), `status` (select). `name=` attributes match the `Case` model fields.
- [ ] **AC-R4** `POST /cases` with valid form data returns 303/302 to `/cases/{newID}` and the row is visible on `/cases`.
- [ ] **AC-R5** `POST /cases` with missing required `title` returns 4xx (not 5xx), re-renders the form with an inline error and the prior input preserved.
- [ ] **AC-R6** `GET /cases/{id}` returns 200 with case info + issue list + chat panel. `{id}` resolves a real store ID; a non-existent UUID returns 404 (not 500).
- [ ] **AC-R7** `GET /cases/{id}/edit` and `POST /cases/{id}` round-trip an update and redirect to the detail view showing the new values.
- [ ] **AC-R8** `POST /cases/{id}/archive` flips the case to archived; on subsequent `GET /cases` the archived case is hidden by default and visible when `?include=archived` is applied.
- [ ] **AC-R9** `GET /cases/{id}/issues` returns a **fragment** (no `<html>`/`<body>` wrapper) suitable for htmx swap; `GET /cases/{id}` embeds the same data inside the full layout.
- [ ] **AC-R10** Issue CRUD: `GET|POST /cases/{id}/issues[/new]`, `GET|POST /issues/{id}[/edit]`, `POST /issues/{id}/archive` follow the same shape as the case handlers.
- [ ] **AC-R11** `GET /ws/cases/{caseID}/chat` returns HTTP **101 Switching Protocols** for a valid `Upgrade: websocket` request; returns **426 Upgrade Required** (or 400) for a plain HTTP request missing the upgrade headers.
- [ ] **AC-R12** `GET /static/...` serves `main.css` and `htmx.min.js` with the correct `Content-Type` (`text/css`, `application/javascript`) and a sensible `Cache-Control`.

### htmx partials
- [ ] **AC-H1** "New Case" opens the form without a full page reload; the form's `POST` target uses `hx-post` so the list updates on success without reload.
- [ ] **AC-H2** Issue list on `/cases/{id}` is fetched/swapped via htmx (network panel shows fragment request, no full document reload).
- [ ] **AC-H3** A failed POST (validation error) renders the form fragment into the swap target, not a new top-level page.
- [ ] **AC-H4** Browser back/forward works after htmx swaps — the URL bar reflects `/cases/{id}` after navigating in.

### WebSocket chat
- [ ] **AC-W1** Opening `/cases/{id}` initiates exactly one WebSocket connection per tab to `/ws/cases/{id}/chat`. Closing the tab closes the socket (no FD leak; server-side goroutine exits within 2s).
- [ ] **AC-W2** Within 5s of opening, the client receives at least one mock/placeholder message frame containing the case ID or case title.
- [ ] **AC-W3** Two clients connected to **different** case IDs do not receive each other's broadcasts (hub filters by `caseID`).
- [ ] **AC-W4** Disconnecting one client does not affect the other (no panics, the hub's `register`/`unregister` channels are drained).
- [ ] **AC-W5** Server enforces a read deadline (e.g. 60s) and pings clients; a dead client (kill -9 the tab) is reaped within the next ping interval.

### Responsive layout
- [ ] **AC-L1** At viewport 1280×800: nav, case list/table, case detail panels, and chat are all visible without horizontal scroll.
- [ ] **AC-L2** At viewport 768×1024: nav collapses to a usable state, tables reflow or scroll horizontally within their container, chat remains readable.
- [ ] **AC-L3** At viewport 360×640 (sanity): the app does not break (no overlapping text, no clipped buttons). May not be pixel-perfect — but the page is operable.

### Accessibility (WCAG 2.1 AA — non-negotiable)
- [ ] **AC-A1** Every form `<input>` / `<select>` / `<textarea>` has an associated `<label>` (explicit `for=` or wrapping). No `placeholder`-only labels.
- [ ] **AC-A2** Buttons have discernible text (no icon-only buttons without `aria-label`).
- [ ] **AC-A3** Heading hierarchy: exactly one `<h1>` per page, `<h2>`/`<h3>` nest correctly.
- [ ] **AC-A4** The chat message list uses `role="log"` (or `aria-live="polite"`) so screen readers announce new messages.
- [ ] **AC-A5** Color is not the only signal for case status/priority — paired with text or an icon.
- [ ] **AC-A6** Keyboard-only flow can reach every interactive element, including the chat panel and archive buttons. Visible focus ring on all focusable elements.
- [ ] **AC-A7** Lang attribute set on `<html lang="de">` (German UI per `ui-copy.md`).

### Security / hardening
- [ ] **AC-S1** All user-supplied strings are HTML-escaped by `html/template` — verify by submitting `<script>alert(1)</script>` and confirming it renders as text.
- [ ] **AC-S2** POST endpoints reject requests with unexpected `Content-Type`.
- [ ] **AC-S3** WebSocket origin check: unexpected `Origin` → 403.
- [ ] **AC-S4** No secrets in templates, no `fmt.Sprintf` into HTML, no `template.HTML` on user input.

---

## Edge / Negative Cases

- Empty state, first-run: brand-new DB, no cases. `/` and `/cases` show empty-state message, not a broken table or panic.
- Empty state, case with no issues: `/cases/{id}` issue panel shows "no issues yet" and a clearly visible "Create Issue" CTA.
- Empty state, case with no chat messages yet: chat panel shows a placeholder, not a blank white box.
- Unicode / RTL / emoji: case title `"Test 🚀 案例"`, description with newlines, quotes, and `<`/`>` — renders correctly, no HTML injection, no broken layout.
- Long content: title 500 chars, description 50 KB — layout does not break.
- Many rows: 1 000 cases — case list renders within 2s. Pagination is v2.
- Concurrent edit: two browser tabs POST simultaneously. Last-write-wins acceptable, but no 500s.
- Concurrent archive: one tab archives while another edits. After redirect, edit form shows "case is archived" (read-only).
- ID parsing: `GET /cases/not-a-uuid` returns 400/404, not 500.
- Trailing slash: `/cases/` and `/cases` both work (or one redirects to the other consistently).
- Method mismatch: `GET /cases` does not accept POST; `POST /cases/{id}/archive` does not accept GET.
- Missing form field on POST: empty `title`, empty `priority` — re-render with field-level errors, not generic 500.
- Extra unknown form field: ignored safely, not surfaced as an error.
- WebSocket reconnect: page closes old socket, opens new one, no pile-up.
- WebSocket, case ID does not exist: server closes with meaningful close code (e.g. 4404).
- htmx, slow request: swap region shows loading state or htmx indicator.
- htmx, network failure: swap target shows error state, not old data pretending success.
- Server restart during a request: 5xx with clean error page, no half-written response.
- DB write failure mid-CUD: transaction rolls back, user sees error message.
- Static asset, 404 on missing file: `/static/nope.css` returns 404, not rendered `base.html`.
- CSRF note: v1 has no auth — CSRF is out of scope. Decision recorded for v2.

---

## Test Plan

### Smoke (run on every PR, ≤ 2 min)
1. `go build ./cmd/...` and `go test ./...` (AC-B1, AC-B2).
2. Boot binary, `curl -sf http://localhost:$PORT/healthz` → 200.
3. `curl -sf http://localhost:$PORT/cases` → 200, body contains nav and empty-state container.
4. `curl -sfI http://localhost:$PORT/static/css/main.css` → 200, `Content-Type: text/css`.
5. `curl -sfI http://localhost:$PORT/static/js/htmx.min.js` → 200, `Content-Type: application/javascript`.
6. WebSocket upgrade: `curl -i` with upgrade headers → 101.
7. POST a case: `curl -X POST -d 'title=Smoke'` → 303 with `Location: /cases/{id}`; follow → 200.
8. `go test -race ./...` (AC-W4 / AC-B5).

### Regression (before each release)
- Full happy-path E2E in headless browser: home → list → create case → open case → create issue → edit issue → archive case → assert archived state.
- WebSocket isolation: two tabs on same case receive greeting; third tab on different case confirms isolation (AC-W3).
- HTML-injection test: submit `<script>alert(1)</script>` as case title; assert verbatim rendering (AC-S1).
- htmx history: navigate via UI, hit back twice, confirm prior pages render from cache (AC-H4).
- Accessibility: `pa11y` or `axe-core` against `/cases`, `/cases/{id}`, `/cases/{id}/edit`, `/issues/{id}` — zero serious/critical violations.
- Responsive: Playwright at 1280, 768, 360 — screenshot each route.

### Manual QA checklist (for human reviewer)
- [ ] First-run experience: drop DB, boot, see sensible landing — not a stack trace.
- [ ] All buttons and links have visible text or `aria-label`.
- [ ] Tab through every page: focus is always visible, never lost.
- [ ] Open DevTools console on every route: zero errors, zero 404s on assets.
- [ ] Open Network panel: no full-page reloads after first nav (htmx paths only).
- [ ] Kill server with page open: error states render, not white screens.
- [ ] Kill network mid-POST: form shows error, no silent submit.
- [ ] WebSocket: open `/cases/{id}`, watch chat panel — mock greeting appears within 5s. Second tab on same case confirms both update. Third tab on different case confirms isolation.
- [ ] Resize to 768px and 360px — nothing overlaps, nothing is clipped, no horizontal page scroll.
- [ ] Submit case with title `"<script>alert('xss')</script>"` — reload list and detail; text shows literally, no alert fires.

### Non-functional (record numbers)
- p50/p95 latency for `GET /cases` with 1 000 rows.
- Memory after 100 WebSocket clients (open and idle for 5 min).
- Binary size delta vs. bootstrap build.

---

## Definition of Done

- [ ] Every AC above is passing or explicitly waived with a reason and a tracking issue.
- [ ] `go test -race ./...` is green.
- [ ] Smoke + regression suites wired into CI.
- [ ] Manual QA checklist executed by human reviewer; screenshots attached to PR.
- [ ] No `panic(...)` in the web layer reachable from a normal request.
- [ ] All user-supplied data round-trips through `html/template` (AC-S1 verified).
- [ ] htmx swaps observable in DevTools; URL bar correct (AC-H2, AC-H4).
- [ ] WebSocket hub survives client disconnect without leaking goroutines (AC-W4).
- [ ] Responsive layouts pass 1280 / 768 / 360 checks (AC-L1–L3).
- [ ] Accessibility checks green or documented exception.
