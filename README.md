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
