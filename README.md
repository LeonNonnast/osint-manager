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
- `GET /` and `GET /cases` — case list (full page or htmx fragment).
- `GET /cases/new` — new case form.
- `POST /cases` — create case (form-encoded). Returns 303 on success, 422 on validation error with the form re-rendered.
- `GET /cases/{id}` — case detail (issues + chat panel).
- `GET /cases/{id}/edit` and `POST /cases/{id}` — edit case.
- `POST /cases/{id}/archive` — soft-delete the case.
- `GET /cases/{id}/issues` — issue list (htmx fragment, no base layout).
- `GET /cases/{id}/issues/new` and `POST /cases/{id}/issues` — new issue form / create.
- `GET /issues/{id}` — issue detail.
- `GET /issues/{id}/edit` and `POST /issues/{id}` — edit issue.
- `POST /issues/{id}/archive` — soft-delete the issue.
- `GET /ws/cases/{caseID}/chat` — WebSocket chat stream (read-only in v1).
- `GET /static/*` — static assets (CSS, htmx) served from the embedded FS.

The single-binary, local-first delivery means the surface above is
available immediately after `migrate.Run` completes on first startup.

## Web UI (local walkthrough)

The UI is server-rendered with Go templates and htmx. There is no
SPA, no React, no client-side framework — the same binary that
serves the JSON probes also serves the HTML pages and the
WebSocket chat stream.

### Start it

```sh
# Build
CGO_ENABLED=0 go build ./cmd/osint-case-manager

# Run with a fresh local database
mkdir -p /tmp/osint-data
./osint-case-manager --db /tmp/osint-data/case.db --port 8080
```

On first start the binary creates the SQLite file, applies all
embedded migrations (initial schema + the `0002_add_case_priority`
column), and starts listening on `:8080`.

### Open it

Point a browser at `http://localhost:8080/`. The case list is the
landing page; the empty-state copy is in German (Mara's
`docs/ui-copy.md`) and the “Neuer Fall” button opens the create
form via htmx without a full-page reload.

### Walk through the surface

1. **Cases** — `http://localhost:8080/cases`. Toggle archived cases with `?include=archived`.
2. **Open a case** — click a title. The detail view loads the chat panel (read-only WebSocket) and the issue list (also via htmx).
3. **Create an issue** — `Issue anlegen` in the case detail. The new row appears without a full reload.
4. **Edit / archive** — every list row has `Öffnen` and `Archivieren` controls.
5. **Chat** — the chat panel opens a single WebSocket per tab. The server sends a single placeholder frame on connect: `{"kind":"system","body":"Connected to chat for case: <title> (<id>)", ...}`. The same-host Origin check rejects foreign origins with 403.
6. **Validation** — POST a case with an empty `title` to see the form re-render with an inline error banner (HTTP 422).

### Smoke checks (no browser needed)

```sh
curl -sf http://localhost:8080/healthz
curl -sf http://localhost:8080/cases
curl -sfI http://localhost:8080/static/css/main.css
curl -sfI http://localhost:8080/static/js/htmx.min.js
curl -i -X POST -d 'title=Smoke&priority=medium&status=open' http://localhost:8080/cases
curl -i -X POST -d 'title=' http://localhost:8080/cases  # expect 422
curl -sf http://localhost:8080/cases/nonexistent  # expect 404
```

For the WebSocket upgrade, a same-host Origin is required:

```sh
curl -i -N \
  -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
  -H 'Sec-WebSocket-Version: 13' \
  -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' \
  -H 'Origin: http://localhost:8080' \
  http://localhost:8080/ws/cases/<case-id>/chat
```

The first frame is the placeholder greeting. The full AC-by-AC
checklist lives in `docs/qa-checklist-web-ui.md`.

### Stopping it

`Ctrl+C` / `SIGTERM` triggers a graceful shutdown that drains
in-flight requests and closes the WebSocket hub within the 10s
timeout configured in `cmd/osint-case-manager/main.go`.

## Project layout

```
cmd/osint-case-manager/   binary entry-point (HTTP server bootstrap)
internal/config/          flag + env config loading and validation
internal/migrate/         golang-migrate wrapper over embedded SQL files
internal/store/           persistence interfaces (Case, Issue, Comment,
                          Finding, AssignmentRequest, Actor,
                          AgentDefinition)
internal/store/sqlite/    SQLite implementation backed by modernc.org/sqlite
pkg/models/               domain types shared by every layer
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
