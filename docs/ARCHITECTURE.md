# OSINT Case Manager — Architecture Overview

## Design Goals

- **Single binary**, statically linked, no CGO.
- **Local-first**: SQLite on disk, no external service dependencies for the data path.
- **Backend-agnostic store**: The application programs against Go interfaces; SQLite is the v1 implementation.
- **Auditability**: Every data mutation is traceable (soft deletes, append-only audit log).
- **Interruptible agent loop**: Every LLM-driven run can be stopped by a human operator at any time.

## Layer Diagram

```
┌─────────────────────────────────────┐
│  cmd/osint-case-manager (HTTP mux)  │
├─────────────────────────────────────┤
│  internal/config   (flags + env)    │
├─────────────────────────────────────┤
│  internal/agent    (loop, budget)   │
├─────────────────────────────────────┤
│  internal/store    (interfaces)     │
├─────────────────────────────────────┤
│  internal/store/sqlite (modernc)    │
├─────────────────────────────────────┤
│  internal/migrate  (embed + gomigrate)│
├─────────────────────────────────────┤
│  pkg/models        (domain types)   │
└─────────────────────────────────────┘
```

## Package Responsibilities

| Package | Responsibility |
|---------|---------------|
| `cmd/osint-case-manager` | Entry point: parses config, opens DB, runs migrations, starts HTTP server, handles graceful shutdown. |
| `internal/config` | Loads configuration from CLI flags and environment variables with precedence: Flags > ENV > Defaults. |
| `internal/agent` | Agent loop engine: state machine, budget controller, interruptible runner, planner interface, overview chat mode. |
| `internal/store` | Defines persistence interfaces (`CaseStore`, `IssueStore`, …) and sentinel errors (`ErrNotFound`, `ErrConflict`). |
| `internal/store/sqlite` | SQLite-backed implementations using `modernc.org/sqlite` (pure Go, no CGO). |
| `internal/migrate` | Wraps `golang-migrate/migrate/v4` over an `embed.FS` so migrations ship inside the binary. |
| `pkg/models` | Domain structs shared by every layer. JSON and `db` tags for serialization and documentation. |

## Agent Loop

The agent loop (`internal/agent`) is the core runtime for LLM-driven tool usage:

1. `Loop.Run` drives the state machine from `IDLE` to `DONE`.
2. `Planner.Plan` produces the next `ToolRequest`.
3. `ToolRunner.Execute` runs the tool sequentially.
4. `BudgetController` enforces hard limits before every call.
5. `InterruptibleContext` lets a human stop the run at any step boundary.
6. Every transition and tool call is written back as a `Comment` via `AgentStore`.

See ADR-005 for the full design rationale.

## Key Decisions

1. **No ORM**: Raw SQL with `database/sql` gives full control over queries, constraints, and triggers.
2. **Soft deletes**: All entities have `archived_at` instead of `DELETE`. Physical deletes are reserved for future admin tooling.
3. **WAL mode**: SQLite runs with `PRAGMA journal_mode = WAL` and `busy_timeout = 5000` to avoid "database is locked" in concurrent workloads.
4. **Connection pool**: `MaxOpenConns = 1` serialises writes, matching the single-binary solo-deployment assumption.
5. **No external agent frameworks**: The loop is custom-built in Go to keep the binary self-contained and the audit trail explicit.

## Data Flow

1. Operator starts binary with `--db /path/to/db.db`.
2. `main` loads `Config`, opens SQLite via `sqlite.Open`, runs `migrate.Run`.
3. HTTP server starts; handlers (future) will call store methods via interfaces.
4. When an agent run is triggered, `Loop.Run` queries the store, drives the state machine, and writes comments/findings back.

## Future Directions

- `internal/store/memory` for fast unit tests without SQLite.
- `internal/store/postgres` for multi-node deployments.
- REST/GraphQL handlers in `internal/api/`.
- WebSocket streaming for chat in v2.
- Real LLM-backed planner in `internal/ollama` (NON-35).
