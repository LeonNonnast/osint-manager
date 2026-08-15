# osint-case-manager

Local-first, single-binary OSINT case management service. v1 of the
Multica OSINT Case Manager is a Go HTTP server that persists
investigations, issues, comments, findings, assignment requests,
actors, and agent definitions in a SQLite database. No CGO, no
external service dependencies for the data path — the binary is
fully self-contained and ships the schema migration files inside the
executable.

## Build

```sh
CGO_ENABLED=0 go build ./cmd/osint-case-manager
```

The resulting `osint-case-manager` binary is statically linked and
ready to deploy. Cross-compilation is supported (e.g. for Linux/amd64
from an arm64 host) by setting `GOOS` and `GOARCH`.

## Run

```sh
./osint-case-manager --db /var/lib/osint/case.db --port 8080 \
    --ollama-url http://127.0.0.1:11434
```

The server applies pending schema migrations on startup. If the
database file does not exist it is created.

### Configuration

| Flag             | Environment variable | Default                        | Description                              |
|------------------|----------------------|--------------------------------|------------------------------------------|
| `--db`           | `DATABASE_PATH`      | `./osint-case-manager.db`      | Path to the SQLite database file         |
| `--port`         | `PORT`               | `8080`                         | HTTP server port (1-65535)               |
| `--ollama-url`   | `OLLAMA_URL`         | `http://127.0.0.1:11434`       | Base URL of the Ollama LLM service       |

Flags take precedence over environment variables, which take
precedence over the built-in defaults.

### Endpoints (v1)

- `GET /healthz` — liveness probe, returns `ok`.
- `GET /version` — build version string.
- `GET /config`  — JSON dump of the loaded configuration.

The full REST/GraphQL surface is added by subsequent issues.

### Browser UI (v1)

A htmx-driven UI ships in the same binary. Templates and
static assets are embedded via `embed.FS`, so the server is
fully self-contained and needs no host-side static directory.

- `GET /` — paginated case list with new-case form.
- `GET /cases/{id}` — case detail: description, issues,
  findings, archive action.
- `GET /cases/{cid}/issues/{iid}` — issue detail: status
  update, comment timeline, assignment approval, archive.
- `POST` to the same paths — form-encoded create / update
  handlers. 422 on validation failure re-renders the source
  page with inline field errors and the user's input
  preserved. 303 on success, with a `?flash=...` query
  parameter the page renders as a one-shot notice. htmx
  requests get an `HX-Redirect` header instead of a 303.
- `GET /partials/...` — htmx partials that re-render a
  single fragment without the layout shell.
- `GET /static/...` — CSS, JS, and any future assets.

The UI uses Go's standard `html/template` package, so every
text field is HTML-escaped automatically; XSS in titles,
descriptions, and comment bodies is impossible by construction.

Session simulation (no auth in v1): the UI picks the calling
actor from the `X-Actor` header or the `?as=<kind>:<id>` query
parameter on GET, and from the `as` form field on POST. The
topbar renders the current session as a coloured badge and
links to a session-switcher URL so the operator can flip
between human and agent perspectives.

## Project layout

```
cmd/osint-case-manager/   binary entry-point (HTTP server bootstrap)
internal/config/          flag + env config loading and validation
internal/handlers/        chi routes, JSON API, UI surface,
                          template-aware 404 handler
internal/migrate/         golang-migrate wrapper over embedded SQL files
internal/store/           persistence interfaces (Case, Issue, Comment,
                          Finding, AssignmentRequest, Actor,
                          AgentDefinition)
internal/store/sqlite/    SQLite implementation backed by modernc.org/sqlite
pkg/models/               domain types shared by every layer
web/                      Go-templates and static assets
  templates/              layout, pages, and partials (all parsed at
                          startup; bad templates fail the binary)
  static/                 CSS, JS, and any future assets (served
                          straight out of the embed.FS)
```

The `internal/store` interfaces are the contract between the
application and any backend. SQLite is the v1 backend; future issues
may add in-memory test doubles and additional drivers without
touching call sites.

## Tests

```sh
CGO_ENABLED=0 go test ./...
```

Tests cover migration application (idempotent), Case store CRUD,
and config loading precedence and validation.

## Schema

The initial migration creates the seven domain tables from the v1
epic data model (`cases`, `issues`, `comments`, `findings`,
`assignment_requests`, `actors`, `agent_definitions`) along with
foreign keys, indices, uniqueness constraints, and row-level
`updated_at` triggers. Subsequent migrations live as additional
`<version>_<name>.up.sql` / `<version>_<name>.down.sql` pairs under
`internal/migrate/migrations/`; they are picked up automatically via
`embed.FS` and applied by `golang-migrate`.
