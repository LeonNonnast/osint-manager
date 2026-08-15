# Store Interface Contract

## Overview

The `internal/store` package defines the persistence contract for the OSINT Case Manager. Every domain entity in `pkg/models` has a dedicated store interface. The application code programs against these interfaces, not concrete types, so backends can be swapped without touching call sites.

## Interfaces

### Common Patterns

Every store interface follows the same pattern:

- `Create(ctx, *Model) error` — inserts a new row. Timestamps are assigned by SQLite triggers if omitted.
- `Get(ctx, id string) (*Model, error)` — lookup by primary key. Returns `store.ErrNotFound` wrapped with `errors.Is` compatibility.
- `List(ctx, limit, offset int) ([]Model, error)` — paginated list. `limit=0` means "no limit".
- `Update(ctx, *Model) error` — overwrites mutable fields. The model must have a valid `ID`.
- `Archive(ctx, id string) error` — soft-delete by setting `archived_at` to the current UTC timestamp.

### CaseStore

`CaseStore` persists the top-level investigation container. In addition to the standard CRUD pattern, it supports three update helpers for the model-layer fields added in migration `0002`:

- `UpdateCaseModel(ctx, caseID, model string) error` — sets the case-specific model override. An empty string clears the override.
- `UpdateCaseSensitivity(ctx, caseID, sensitivity models.CaseSensitivity) error` — sets the data-handling classification. Rejects values outside the `normal` / `internal` / `confidential` enum.
- `UpdateCaseAllowCloud(ctx, caseID, allow bool) error` — flips the cloud opt-in flag. The resolver still refuses cloud endpoints when sensitivity is `confidential`, so this flag is not a back door.

The `Case` model carries three model-layer fields:

| Field | Type | Default | Meaning |
|---|---|---|---|
| `Model` | `string` | `""` | Case-specific model override. Empty = fall back to agent default. |
| `AllowCloud` | `bool` | `false` | Opt-in for cloud-backed models. |
| `Sensitivity` | `CaseSensitivity` | `"normal"` | Data-handling classification. `confidential` hard-blocks cloud regardless of `AllowCloud`. |

## Sentinel Errors

| Error | Meaning |
|-------|---------|
| `store.ErrNotFound` | Lookup by ID yielded no result. |
| `store.ErrConflict` | Uniqueness constraint or version check rejected the write. |

Always use `errors.Is(err, store.ErrNotFound)` for checks.

## SQLite Implementation Notes

- DSN: `file:PATH?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)`
- Timestamps stored as UTC ISO-8601 strings (`YYYY-MM-DDTHH:MM:SS.fffZ`).
- `NULL` in `archived_at` means "not archived".
- All stores share one `*sql.DB`; safe for concurrent use via SQLite's internal serialisation.

## Testing

Each store implementation is tested against a temp-file database with migrations applied. Tests cover:

- CRUD round-trips
- `Archive` semantics (soft delete, row still retrievable)
- Pagination with `limit` and `offset`
- `ErrNotFound` on missing IDs
- Concurrent inserts (concurrency tests in `concurrency_test.go`)
