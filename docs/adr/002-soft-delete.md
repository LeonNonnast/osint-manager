# ADR-002: Soft Delete (Archive) Instead of Physical Delete

## Status
Accepted

## Context
Investigative data must remain auditable. Physical deletion of cases, issues, comments, or findings would break the audit trail and violate the "no action without evidence" principle.

## Decision
All store interfaces expose `Archive(ctx, id)` instead of `Delete`. The implementation sets `archived_at` to the current UTC timestamp. Physical `DELETE` is never used by application code in v1.

## Consequences

**Positive:**
- Complete audit trail: every row ever created remains in the database.
- Easy to implement "show archived" / "hide archived" filtering later.
- No risk of accidental data loss.

**Negative:**
- Database grows unbounded over time (mitigated by SQLite's compactness).
- Queries must explicitly filter `WHERE archived_at IS NULL` unless archived rows are desired.
- Cascading archive logic must be handled at application level (or via triggers in a future migration).

## Schema Impact

Every domain table receives an `archived_at TEXT` column (nullable, no default). The column is read by `scanX` functions and exposed as `*time.Time` in `pkg/models`.
