-- NON-35: model layer columns on cases.
--
-- Adds three opt-in fields to the cases table without disturbing the
-- existing schema:
--
--   * `model`        — case-specific model override; empty string falls
--                      back to the agent definition default. Optional.
--   * `allow_cloud`  — boolean (0/1) opt-in for cloud-backed models.
--                      Default 0 keeps the v1 "local Ollama only" stance.
--   * `sensitivity`  — three-level enum (normal | internal | confidential).
--                      confidential is enforced at the model resolver to
--                      refuse cloud endpoints regardless of allow_cloud.
--
-- All columns use safe defaults so the migration is a no-op for
-- pre-existing rows. The CHECK constraints are added with the columns
-- themselves; existing rows that already satisfy the constraints pass
-- without further work, and the constraint rejects future bad writes.

ALTER TABLE cases ADD COLUMN model        TEXT NOT NULL DEFAULT '';
ALTER TABLE cases ADD COLUMN allow_cloud  INTEGER NOT NULL DEFAULT 0 CHECK (allow_cloud IN (0, 1));
ALTER TABLE cases ADD COLUMN sensitivity  TEXT NOT NULL DEFAULT 'normal' CHECK (sensitivity IN ('normal', 'internal', 'confidential'));
