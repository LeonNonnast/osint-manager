-- 0003_agent_budget.up.sql
--
-- Adds the per-agent budget and capability fields required by the
-- Agent Loop Engine (NON-34). The new columns are filled with safe
-- defaults so existing rows remain valid.

PRAGMA foreign_keys = ON;

ALTER TABLE agent_definitions
    ADD COLUMN max_tool_calls INTEGER NOT NULL DEFAULT 50
        CHECK (max_tool_calls > 0);

ALTER TABLE agent_definitions
    ADD COLUMN max_duration_minutes INTEGER NOT NULL DEFAULT 30
        CHECK (max_duration_minutes > 0);

ALTER TABLE agent_definitions
    ADD COLUMN tool_scope TEXT NOT NULL DEFAULT '';

ALTER TABLE agent_definitions
    ADD COLUMN allow_cloud INTEGER NOT NULL DEFAULT 0
        CHECK (allow_cloud IN (0, 1));

ALTER TABLE agent_definitions
    ADD COLUMN skills TEXT NOT NULL DEFAULT '';
