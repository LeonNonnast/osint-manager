-- Reverse of 0001_initial.up.sql. Drops triggers first (so they do not
-- block table drops) and tables in reverse dependency order.

DROP TRIGGER IF EXISTS trg_assignment_requests_updated_at;
DROP TRIGGER IF EXISTS trg_comments_updated_at;
DROP TRIGGER IF EXISTS trg_issues_updated_at;
DROP TRIGGER IF EXISTS trg_cases_updated_at;
DROP TRIGGER IF EXISTS trg_agent_definitions_updated_at;
DROP TRIGGER IF EXISTS trg_actors_updated_at;

DROP TRIGGER IF EXISTS trg_audit_log_prevent_delete;
DROP TRIGGER IF EXISTS trg_audit_log_prevent_update;

DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS assignment_requests;
DROP TABLE IF EXISTS findings;
DROP TABLE IF EXISTS comments;
DROP TABLE IF EXISTS issues;
DROP TABLE IF EXISTS cases;
DROP TABLE IF EXISTS agent_definitions;
DROP TABLE IF EXISTS actors;
