-- 0002_mcp_tools: NON-37 MCP Client & OSINT Tool Integration
--
-- Adds:
--   * cases.tool_scope       — JSON array of allowed tool names (NULL = all)
--   * cases.cost_limit_cents — soft cost cap in cents (NULL = unlimited)
--   * tool_calls             — append-only log of tool invocations
--   * secrets                — AES-GCM encrypted secret storage
--
-- The migration is idempotent at the table level: every CREATE uses
-- IF NOT EXISTS. Re-running the migration on a database that already
-- has these tables leaves the schema unchanged.

PRAGMA foreign_keys = ON;

-- ---------------------------------------------------------------------------
-- Extend cases with governance columns
-- ---------------------------------------------------------------------------
ALTER TABLE cases ADD COLUMN tool_scope TEXT;
ALTER TABLE cases ADD COLUMN cost_limit_cents INTEGER;

-- ---------------------------------------------------------------------------
-- tool_calls (NON-37 + NON-38)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS tool_calls (
    id          TEXT PRIMARY KEY,
    case_id     TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    tool_name   TEXT NOT NULL,
    params      TEXT NOT NULL DEFAULT '',
    result      TEXT NOT NULL DEFAULT '',
    cost_cents  INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_tool_calls_case ON tool_calls(case_id);
CREATE INDEX IF NOT EXISTS idx_tool_calls_tool ON tool_calls(tool_name);
CREATE INDEX IF NOT EXISTS idx_tool_calls_created ON tool_calls(created_at);

-- ---------------------------------------------------------------------------
-- secrets (NON-37)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS secrets (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL UNIQUE,
    encrypted_value BLOB NOT NULL,
    created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
);
CREATE INDEX IF NOT EXISTS idx_secrets_name ON secrets(name);

CREATE TRIGGER IF NOT EXISTS trg_secrets_updated_at
AFTER UPDATE ON secrets
BEGIN
    UPDATE secrets SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id;
END;
