> Scope: OSINT Case Manager project-specific context and conventions.
> Stand: 2026-08-13

# OSINT Case Manager — Project Skill

## Tech Stack

- **Language**: Go 1.25
- **Database**: SQLite via `modernc.org/sqlite` (pure Go, no CGO)
- **Migrations**: `golang-migrate/migrate/v4` with `embed.FS`
- **Storage**: Interface-driven (`internal/store`), backend-agnostic
- **Deployment**: Single binary, static linking

## Architecture Rules

1. **No CGO**: `CGO_ENABLED=0` always. Use `modernc.org/sqlite`.
2. **Interfaces over concretions**: Application code uses `internal/store` interfaces. SQLite impl lives in `internal/store/sqlite/`.
3. **Soft deletes only**: Use `Archive(ctx, id)` instead of `Delete`. Every table has `archived_at`.
4. **Append-only audit_log**: Enforced by SQLite triggers (`BEFORE UPDATE`/`DELETE` → `RAISE(ABORT)`).
5. **WAL mode**: SQLite DSN always includes `_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)`.
6. **foreign_keys=ON**: DSN always includes `_pragma=foreign_keys(1)`.
7. **Timestamps as UTC strings**: Schema uses `strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`. Go side parses with `asTime()`.
8. **Models have both `json` and `db` tags**: `pkg/models` structs carry both.

## Directory Layout

```
cmd/osint-case-manager/    # entry point
internal/config/           # flags + env
internal/migrate/          # embed.FS + golang-migrate wrapper
internal/store/            # interfaces + sentinel errors
internal/store/sqlite/     # SQLite implementations
pkg/models/                # domain types
docs/adr/                  # architecture decision records
```

## Build & Test

```sh
CGO_ENABLED=0 go build ./cmd/osint-case-manager
CGO_ENABLED=0 go test ./...
CGO_ENABLED=0 go test -race -cover ./...
```

## Configuration Precedence

Flags > Environment > Defaults

| Flag | ENV | Default |
|------|-----|---------|
| `--db` | `DATABASE_PATH` | `./data/osint.db` |
| `--port` | `PORT` | `8080` |
| `--ollama-url` | `OLLAMA_URL` | `http://127.0.0.1:11434` |

## Store Interface Vertrag

Every store implements:
- `Create(ctx, *Model) error`
- `Get(ctx, id) (*Model, error)`
- `List(ctx, limit, offset int) ([]Model, error)` (or `ListByCase`, `ListByIssue`)
- `Update(ctx, *Model) error`
- `Archive(ctx, id) error`

Sentinel errors: `store.ErrNotFound`, `store.ErrConflict`.

## Migration Naming

`NNNN_name.up.sql` / `NNNN_name.down.sql` inside `internal/migrate/migrations/`.

## Confidence Gating

`FindingStore.UpdateConfidence(ctx, findingID, confidence, changedBy)` is the hook for NON-39 enforcement. Signature exists now; policy logic comes later.
