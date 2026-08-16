-- 0003_agent_budget.down.sql
--
-- Reverts 0003_agent_budget.up.sql. Older SQLite versions do not
-- support ALTER TABLE ... DROP COLUMN, so we follow the canonical
-- "rename, recreate, copy, drop" pattern.

PRAGMA foreign_keys = OFF;
BEGIN TRANSACTION;

ALTER TABLE agent_definitions RENAME TO agent_definitions__0003_backup;

CREATE TABLE agent_definitions (
    id          TEXT PRIMARY KEY,
    actor_id    TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    role        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    model       TEXT NOT NULL,
    config      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);

INSERT INTO agent_definitions (
    id, actor_id, name, role, description, model, config,
    created_at, updated_at, archived_at
)
SELECT
    id, actor_id, name, role, description, model, config,
    created_at, updated_at, archived_at
FROM agent_definitions__0003_backup;

DROP TABLE agent_definitions__0003_backup;

CREATE INDEX idx_agent_definitions_actor ON agent_definitions(actor_id);
CREATE INDEX idx_agent_definitions_archived ON agent_definitions(archived_at);

COMMIT;
PRAGMA foreign_keys = ON;
