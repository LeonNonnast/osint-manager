-- Reverse of 0002_case_model_fields.up.sql. SQLite ALTER TABLE does not
-- support DROP COLUMN on older versions, but the modernc driver ships
-- with a build that does (SQLite 3.35+). The columns are intentionally
-- declared without DEFAULT on the down migration to surface any
-- historical row that holds a non-empty value, forcing a deliberate
-- manual cleanup before the drop succeeds.

ALTER TABLE cases DROP COLUMN sensitivity;
ALTER TABLE cases DROP COLUMN allow_cloud;
ALTER TABLE cases DROP COLUMN model;
