# ADR-001: SQLite as v1 Storage Backend

## Status
Accepted

## Context
The OSINT Case Manager v1 must be a single, portable binary with no external service dependencies. We need a relational database that supports:

- Foreign keys and CHECK constraints.
- Schema migrations.
- Static linking (no CGO).
- Small binary footprint.

## Decision
Use SQLite via `modernc.org/sqlite`, a pure-Go translation of the SQLite C library. Migrations are managed by `golang-migrate/migrate/v4` and embedded with `embed.FS`.

## Consequences

**Positive:**
- Zero external dependencies for the data path.
- Single binary deployment.
- Full SQL feature set (FKs, triggers, CHECK).
- Cross-compilation works out of the box.

**Negative:**
- SQLite concurrency is limited (single writer).
- Not suitable for multi-node deployments (future Postgres backend).
- Binary size grows by ~10 MB due to the pure-Go SQLite engine.

## Alternatives Considered

| Alternative | Reason Rejected |
|-------------|-----------------|
| `mattn/go-sqlite3` (CGO) | Requires CGO; complicates cross-compilation and static linking. |
| Badger / BoltDB (KV) | No built-in FK support; would need to reimplement relational logic. |
| Postgres (local) | Adds external dependency; contradicts single-binary goal. |
