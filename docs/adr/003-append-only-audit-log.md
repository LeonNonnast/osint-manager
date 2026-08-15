# ADR-003: Append-Only Audit Log via SQLite Trigger

## Status
Accepted

## Context
The epic requires that every agent action is part of the evidence chain. An audit log table must be append-only: once written, entries cannot be modified or deleted, even by administrators.

## Decision
Create an `audit_log` table in the initial migration (`0001_initial.up.sql`) and enforce append-only semantics with `BEFORE UPDATE` and `BEFORE DELETE` triggers that raise `ABORT`.

## Schema

```sql
CREATE TABLE audit_log (
    id          TEXT PRIMARY KEY,
    table_name  TEXT NOT NULL,
    record_id   TEXT NOT NULL,
    action      TEXT NOT NULL CHECK (action IN ('INSERT', 'UPDATE', 'DELETE')),
    changed_by  TEXT,
    old_value   TEXT,
    new_value   TEXT,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
```

## Consequences

**Positive:**
- Database-level enforcement: impossible to tamper via SQL injection or manual DB access.
- Simple schema: no complex permission system needed.
- Ready for NON-38 (MCP Audit Proxy) to insert rows.

**Negative:**
- Cannot delete old audit entries (by design).
- `VACUUM` will not reclaim space from the audit_log table.
- Down-migration must drop triggers before dropping the table.
