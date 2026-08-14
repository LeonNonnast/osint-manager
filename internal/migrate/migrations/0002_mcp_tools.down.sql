-- 0002_mcp_tools: revert.
-- SQLite does not support DROP COLUMN for arbitrary tables in older
-- versions, so the down-migration recreates `cases` without the
-- governance columns. The migration copies rows whose tool_scope
-- and cost_limit_cents are NULL (the safe case) and drops the
-- non-NULL rows with a clear error if the data cannot be salvaged.

PRAGMA foreign_keys = OFF;

BEGIN;

-- Refuse to drop columns that carry data: it is not safely
-- representable in the original schema.
SELECT RAISE(ABORT, 'cannot downgrade: cases.tool_scope or cases.cost_limit_cents is non-empty')
WHERE EXISTS (SELECT 1 FROM cases WHERE tool_scope IS NOT NULL OR cost_limit_cents IS NOT NULL);

CREATE TABLE cases_down (
    id          TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'active', 'closed', 'archived')),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
INSERT INTO cases_down (id, title, description, status, created_at, updated_at, archived_at)
SELECT id, title, description, status, created_at, updated_at, archived_at FROM cases;
DROP TABLE cases;
ALTER TABLE cases_down RENAME TO cases;
CREATE INDEX idx_cases_status ON cases(status);
CREATE INDEX idx_cases_archived ON cases(archived_at);

DROP TABLE IF EXISTS tool_calls;
DROP TRIGGER IF EXISTS trg_secrets_updated_at;
DROP TABLE IF EXISTS secrets;

COMMIT;

PRAGMA foreign_keys = ON;
