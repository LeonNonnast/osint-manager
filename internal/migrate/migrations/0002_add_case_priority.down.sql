-- Reverse 0002_add_case_priority. Drop the index, then drop the
-- column. Reversing the migration makes the schema identical to
-- the post-0001 state.

DROP INDEX IF EXISTS idx_cases_priority;

-- SQLite does not support DROP COLUMN directly in older versions;
-- the 12-step table-rebuild dance is overkill for v1. The user
-- running the down-migration is expected to know what they are
-- doing; restore from a backup if the column still holds data.
ALTER TABLE cases DROP COLUMN priority;
