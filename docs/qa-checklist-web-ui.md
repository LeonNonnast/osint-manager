# QA Checklist — Web UI Foundation (NON-36)

This checklist is the binding acceptance bar for the Web UI Foundation
issue. It is the source of truth for the implementation review and is
the basis for the manual QA pass before the issue is marked done.

The locking decisions from Nora on NON-36 (parent issue) are reproduced
inline as `LOCKED:` notes so reviewers can see the rationale without
cross-referencing the issue thread.

**Source ACs:** Tilo's QA checklist (NON-36 thread) — kept verbatim
where the locked decisions do not change the wording.

---

## Build & Integration Gate

- [ ] **AC-B1** `go build ./cmd/...` exits 0.
- [ ] **AC-B2** `go test ./...` exits 0 — including pre-existing bootstrap tests; no test deleted or skipped to make this green.
- [ ] **AC-B3** `go.mod` includes `github.com/go-chi/chi/v5` and exactly one WebSocket lib (`github.com/gorilla/websocket` preferred). No React/Vue/Angular, no Tailwind build step.
- [ ] **AC-B4** `web/static/css/main.css` and `web/static/js/htmx.min.js` ship inside the binary via `embed.FS`. **LOCKED:** htmx is shipped **locally** (no CDN) — the offline-first philosophy. Verified by running from a fresh checkout with **no** `web/` directory next to the binary and confirming assets still load.
- [ ] **AC-B5** Graceful shutdown: `Ctrl+C` / SIGTERM drains in-flight requests and closes WebSocket clients cleanly (no `panic: send on closed channel`, no leaked goroutines).

## Routing

- [ ] **AC-R1** `GET /` returns HTTP 200 with the case list rendered.
- [ ] **AC-R2** `GET /cases` returns HTTP 200; equivalent content to `/`.
- [ ] **AC-R3** `GET /cases/new` returns HTTP 200 and a form with at least: `title` (required), `description`, `priority` (select), `status` (select). `name=` attributes match the `Case` model fields.
- [ ] **AC-R4** `POST /cases` with valid form data returns 303/302 to `/cases/{newID}` and the row is visible on `/cases`.
- [ ] **AC-R5** `POST /cases` with missing required `title` returns 4xx (not 5xx), re-renders the form with an inline error and the prior input preserved.
- [ ] **AC-R6** `GET /cases/{id}` returns 200 with case info + issue list + chat panel. `{id}` resolves a real store ID; a non-existent UUID returns 404 (not 500).
- [ ] **AC-R7** `GET /cases/{id}/edit` and `POST /cases/{id}` round-trip an update and redirect to the detail view showing the new values.
- [ ] **AC-R8** `POST /cases/{id}/archive` flips the case to archived; on subsequent `GET /cases` the archived case is hidden by default and visible when an `?include=archived` filter is applied. **LOCKED:** archived cases are hidden by default; the `?include=archived` query parameter toggles the view. The list template renders the toggle link.
- [ ] **AC-R9** `GET /cases/{id}/issues` returns a **fragment** (no `<html>`/`<body>` wrapper) suitable for htmx swap; `GET /cases/{id}` embeds the same data inside the full layout.
- [ ] **AC-R10** Issue CRUD: `GET|POST /cases/{id}/issues[/new]`, `GET|POST /issues/{id}[/edit]`, `POST /issues/{id}/archive` follow the same shape as the case handlers.
- [ ] **AC-R11** `GET /ws/cases/{caseID}/chat` returns HTTP **101 Switching Protocols** for a valid `Upgrade: websocket` request; returns **426 Upgrade Required** (or 400) for a plain HTTP request missing the upgrade headers.
- [ ] **AC-R12** `GET /static/...` serves `main.css` and `htmx.min.js` with the correct `Content-Type` (`text/css`, `application/javascript`) and a sensible `Cache-Control`.

## htmx Partials

- [ ] **AC-H1** Clicking the "Neuer Fall" button on `/cases` opens the form **without** a full page reload (htmx `hx-get` + `hx-target="#main"`). Submitting the form posts to `/cases` and renders the new case detail page into `#main` via htmx (`HX-Push-Url` updates the URL bar).
- [ ] **AC-H2** Issue list on `/cases/{id}` is fetched/swapped via htmx (verify by inspecting the network panel: no full document reload, only the fragment request).
- [ ] **AC-H3** A failed POST (validation error) renders the form fragment into the swap target, not a new top-level page.
- [ ] **AC-H4** Browser back/forward works after htmx swaps (htmx history cache enabled) — the URL bar reflects the case detail URL after navigating in.

## WebSocket Chat

- [ ] **AC-W1** Opening `/cases/{id}` initiates exactly one WebSocket connection per tab to `/ws/cases/{id}/chat`. Closing the tab closes the socket (no FD leak; server-side goroutine exits within 2s).
- [ ] **AC-W2** Within 5s of opening, the client receives at least one mock/placeholder message frame containing a greeting that includes the case ID or case title. **LOCKED:** the server sends a frame of shape `Connected to chat for case: <title> (<id>)`. The test asserts "at least one frame within 5s, contains the case ID or title" so the wording stays stable when copy changes.
- [ ] **AC-W3** Two clients connected to **different** case IDs do not receive each other's broadcasts (hub filters by `caseID`).
- [ ] **AC-W4** Disconnecting one client does not affect the other (no panics, the hub's `register`/`unregister` channels are drained).
- [ ] **AC-W5** Server enforces a read deadline (60s) and pings clients; a dead client is reaped within the next ping interval.

## Responsive Layout

- [ ] **AC-L1** At viewport 1280×800: nav, case list/table, case detail panels, and chat are all visible without horizontal scroll.
- [ ] **AC-L2** At viewport 768×1024: nav collapses to a usable state, tables reflow or scroll horizontally within their container, chat remains readable.
- [ ] **AC-L3** At viewport 360×640 (sanity): the page is operable (no overlapping text, no clipped buttons).

## Accessibility (WCAG 2.1 AA)

- [ ] **AC-A1** Every form `<input>` / `<select>` / `<textarea>` has an associated `<label>` (explicit `for=` or wrapping). No `placeholder`-only labels.
- [ ] **AC-A2** Buttons have discernible text (no icon-only buttons without `aria-label`).
- [ ] **AC-A3** Heading hierarchy: exactly one `<h1>` per page, `<h2>`/`<h3>` nest correctly.
- [ ] **AC-A4** The chat message list uses `role="log"` (or `aria-live="polite"`).
- [ ] **AC-A5** Color is not the only signal for case status/priority — paired with text or an icon.
- [ ] **AC-A6** Keyboard-only flow can reach every interactive element, including the chat panel and archive buttons. Visible focus ring on all focusable elements.
- [ ] **AC-A7** Lang attribute set on `<html lang="en">` for screen readers.

## Security / Hardening

- [ ] **AC-S1** All user-supplied strings are HTML-escaped by `html/template` automatically — verify by submitting a case title of `<script>alert(1)</script>` and confirming it renders as text on `/cases` and `/cases/{id}`.
- [ ] **AC-S2** POST endpoints reject requests with `Content-Type` other than `application/x-www-form-urlencoded` / `multipart/form-data`.
- [ ] **AC-S3** WebSocket origin check: a request with an unexpected `Origin` header is rejected with 403. **LOCKED:** same-host only. The WebSocket handler checks `Origin` against `localhost:{port}` (or the actual `Host` header). Foreign origins are rejected with **403**. Empty `Origin` (non-browser clients) is allowed.
- [ ] **AC-S4** No secrets in templates, no `fmt.Sprintf` into HTML, no `template.HTML` on user input.

## Performance / Scale

- [ ] **AC-P1** `GET /cases` with 1 000 cases renders within 2s. **LOCKED:** no pagination in v1. The store calls `List(ctx, 1000, 0)`. 1 000 cases is the documented realistic ceiling — beyond that, the list becomes slow and pagination lands in v2.

## Edge / Negative Cases

These cases ship in production. The implementation must handle each one without panicking or producing a 5xx.

- **Empty state, first-run:** brand-new DB, no cases. `/` and `/cases` show the empty-state message, not a broken table.
- **Empty state, case with no issues:** `/cases/{id}` issue panel shows "no issues yet" and the "Create Issue" CTA.
- **Empty state, case with no chat messages yet:** chat panel shows the placeholder, not a blank white box.
- **Unicode / RTL / emoji:** case title `"Test 🚀 案例"`, description with newlines and quotes — renders correctly, no HTML injection.
- **Many rows:** 1 000 cases — list renders within 2s (AC-P1).
- **Concurrent edit:** two browser tabs POST to `POST /cases/{id}` simultaneously. Last-write-wins is acceptable; the second tab must not 500 nor silently lose both writes.
- **Concurrent archive:** one tab archives while another edits. The edit form should show "case is archived" rather than save silently.
- **ID parsing:** `GET /cases/not-a-uuid` returns 400 (or 404) — not 500 from a parse panic.
- **Trailing slash:** `/cases/` and `/cases` both work or one redirects.
- **Method mismatch:** `GET /cases` should not accept POST; `POST /cases/{id}/archive` should not accept GET.
- **Missing form field on POST:** empty `title`, empty `priority` — re-render with field-level errors, not a generic 500.
- **Extra unknown form field:** ignored safely, not surfaced as an error.
- **WebSocket reconnect:** the page (or JS) handles a dropped socket — closes the old one, opens a new one, does not pile up sockets.
- **WebSocket, case ID does not exist:** server closes the socket with a meaningful close code (e.g. 4404) rather than hanging or panicking.
- **htmx, slow request:** a slow POST does not freeze the rest of the page; the swapped region shows a loading state.
- **htmx, network failure:** the swap target shows an error state, not the old data pretending success.
- **DB write failure mid-CUD:** the transaction rolls back; the user sees an error message.
- **Static asset, 404 on a missing file:** `/static/nope.css` returns 404, not the rendered `base.html`.
- **CSRF note:** v1 has no auth, so CSRF is out of scope — recorded here so it is not forgotten when auth lands.

## Test Plan

### Smoke (run on every PR, ≤ 2 min)

1. `go build ./cmd/...` and `go test ./...` (AC-B1, AC-B2).
2. Boot the binary, `curl -sf http://localhost:$PORT/healthz` returns 200.
3. `curl -sf http://localhost:$PORT/cases` returns 200, body contains the nav and the empty-state container.
4. `curl -sfI http://localhost:$PORT/static/css/main.css` → 200, `Content-Type: text/css`.
5. `curl -sfI http://localhost:$PORT/static/js/htmx.min.js` → 200, `Content-Type: application/javascript`.
6. `curl -i -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' http://localhost:$PORT/ws/cases/<seeded-id>/chat` → 101.
7. `curl -i -X POST -d 'title=Smoke' http://localhost:$PORT/cases` → 303 with a `Location` header pointing at `/cases/{id}`; follow it, 200.

### Regression (run before each release)

- Full happy-path E2E in a headless browser (`chromedp` or Playwright): home → list → create case → open case → create issue → edit issue → archive case → assert archived state.
- WebSocket end-to-end: open two tabs on the same case, both receive the mock greeting; open a third tab on a **different** case, confirm isolation (AC-W3).
- HTML-injection test: submit `<script>alert(1)</script>` as a case title; assert the response and the case detail page render the string verbatim (AC-S1).
- htmx history: navigate `cases → cases/new → submit → cases/{id}` via the UI, hit back twice, confirm prior pages render from cache (AC-H4).
- Accessibility: run `pa11y` (or `axe-core` via headless browser) against `/cases`, `/cases/{id}`, `/cases/{id}/edit`, `/issues/{id}` — zero serious/critical violations.
- Responsive: Playwright at 1280, 768, 360 — screenshot each route, attach to the PR.

### Manual QA Checklist (for the human reviewer)

- [ ] First-run experience: drop the DB, boot, see a sensible landing — not a stack trace.
- [ ] All buttons and links have visible text or `aria-label`.
- [ ] Tab through every page: focus is always visible, never lost.
- [ ] Open DevTools console on every route: zero errors, zero 404s on assets.
- [ ] Open Network panel: no full-page reloads after the first nav (htmx paths only).
- [ ] Kill the server with the page open: error states render, not white screens.
- [ ] Kill the network mid-POST: form shows an error, no silent submit.
- [ ] WebSocket: open `/cases/{id}`, watch the chat panel — the mock greeting appears within 5s. Open a second tab on the same case, confirm both update. Open a tab on a different case, confirm it does **not** receive messages from the first.
- [ ] Resize the window to 768px and 360px — nothing overlaps, nothing is clipped, no horizontal page scroll.
- [ ] Submit a case with title `"<script>alert('xss')</script>"` — reload the list and the detail; the text shows literally, no alert fires.

### Non-Functional (record numbers, do not just say "it's fast")

- p50/p95 latency for `GET /cases` with 1 000 rows — record the numbers in the PR.
- Memory after 100 WebSocket clients (open and idle for 5 min) — record the numbers.
- Binary size delta vs. the bootstrap build — record the numbers.

## Definition of Done

- [ ] Every AC above is either passing or explicitly waived with a reason and a tracking issue.
- [ ] `go test -race ./...` is green on the standard CI runner.
- [ ] Smoke + regression suites are wired into CI and gate merges.
- [ ] Manual QA checklist executed by a human reviewer; screenshots attached to the PR.
- [ ] No `panic(...)` in the web layer reachable from a normal request.
- [ ] All user-supplied data round-trips through `html/template` (AC-S1 verified).
- [ ] htmx swaps are observable in DevTools and leave the URL bar correct (AC-H2, AC-H4).
- [ ] WebSocket hub survives a client disconnect without leaking goroutines (AC-W4).
- [ ] Responsive layouts pass the 1280 / 768 / 360 checks (AC-L1–L3).
- [ ] Accessibility checks (a11y ACs) are green or have a documented exception.

## Locked Decisions (Nora → NON-36)

These are the decisions that bind the implementation. They are
reproduced here for the reviewer's convenience.

| # | Topic | Decision |
|---|-------|----------|
| 1 | Archive visibility | Hidden by default on `/cases`; `?include=archived` toggles. (AC-R8) |
| 2 | WebSocket mock | Placeholder greeting: `Connected to chat for case: {title} ({id})`. (AC-W2) |
| 3 | htmx source | Local `web/static/js/htmx.min.js` via `embed.FS` — no CDN. (AC-B4) |
| 4 | CSRF / origin | Same-host only; foreign origins rejected with 403. (AC-S3) |
| 5 | Pagination | None in v1. 1 000 cases is the documented ceiling. (AC-P1) |
| 6 | Locale | v1 stays hardcoded de-DE; a locale switch is v2. |
| 7 | Case Priority | `Priority` lives on the `Case` model (`low`/`medium`/`high`/`urgent`, default `medium`). Migration `0002_add_case_priority` adds the column. |

---

*This checklist is the contract between implementation and review.
Waivers require a tracking issue and a paragraph in the PR description.*
