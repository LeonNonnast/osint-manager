-- Initial schema for the OSINT Case Manager v1.
-- This migration creates every table from the epic data model along
-- with foreign keys, indices, uniqueness constraints, CHECK constraints,
-- updated_at triggers, and an append-only audit_log.
-- Down-migration drops everything in reverse dependency order.

PRAGMA foreign_keys = ON;

-- ---------------------------------------------------------------------------
-- actors
-- ---------------------------------------------------------------------------
CREATE TABLE actors (
    id          TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('human', 'agent')),
    name        TEXT NOT NULL,
    email       TEXT,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
CREATE INDEX idx_actors_kind ON actors(kind);
CREATE INDEX idx_actors_archived ON actors(archived_at);

-- ---------------------------------------------------------------------------
-- agent_definitions
-- ---------------------------------------------------------------------------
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
CREATE INDEX idx_agent_definitions_actor ON agent_definitions(actor_id);
CREATE INDEX idx_agent_definitions_archived ON agent_definitions(archived_at);

-- ---------------------------------------------------------------------------
-- cases
-- ---------------------------------------------------------------------------
CREATE TABLE cases (
    id          TEXT PRIMARY KEY,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'active', 'closed', 'archived')),
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
CREATE INDEX idx_cases_status ON cases(status);
CREATE INDEX idx_cases_archived ON cases(archived_at);

-- ---------------------------------------------------------------------------
-- issues
-- ---------------------------------------------------------------------------
CREATE TABLE issues (
    id          TEXT PRIMARY KEY,
    case_id     TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    parent_id   TEXT REFERENCES issues(id) ON DELETE SET NULL,
    number      INTEGER NOT NULL,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'backlog' CHECK (status IN ('backlog', 'todo', 'in_progress', 'in_review', 'done', 'blocked', 'cancelled')),
    priority    TEXT NOT NULL DEFAULT 'normal',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
CREATE INDEX idx_issues_case ON issues(case_id);
CREATE INDEX idx_issues_parent ON issues(parent_id);
CREATE INDEX idx_issues_status ON issues(status);
CREATE INDEX idx_issues_archived ON issues(archived_at);
CREATE UNIQUE INDEX uq_issues_case_number ON issues(case_id, number);

-- ---------------------------------------------------------------------------
-- comments
-- ---------------------------------------------------------------------------
CREATE TABLE comments (
    id          TEXT PRIMARY KEY,
    issue_id    TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author_id   TEXT NOT NULL REFERENCES actors(id) ON DELETE RESTRICT,
    kind        TEXT NOT NULL DEFAULT 'human' CHECK (kind IN ('human', 'agent', 'tool_call', 'system')),
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
CREATE INDEX idx_comments_issue ON comments(issue_id);
CREATE INDEX idx_comments_author ON comments(author_id);
CREATE INDEX idx_comments_kind ON comments(kind);
CREATE INDEX idx_comments_archived ON comments(archived_at);

-- ---------------------------------------------------------------------------
-- findings
-- ---------------------------------------------------------------------------
CREATE TABLE findings (
    id                   TEXT PRIMARY KEY,
    case_id              TEXT NOT NULL REFERENCES cases(id) ON DELETE CASCADE,
    source               TEXT NOT NULL,
    url                  TEXT NOT NULL DEFAULT '',
    content              TEXT NOT NULL,
    confidence           INTEGER NOT NULL DEFAULT 0 CHECK (confidence BETWEEN 0 AND 100),
    confidence_changed_by TEXT,
    created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at          TEXT
);
CREATE INDEX idx_findings_case ON findings(case_id);
CREATE INDEX idx_findings_source ON findings(source);
CREATE INDEX idx_findings_archived ON findings(archived_at);

-- ---------------------------------------------------------------------------
-- assignment_requests
-- ---------------------------------------------------------------------------
CREATE TABLE assignment_requests (
    id          TEXT PRIMARY KEY,
    issue_id    TEXT NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    actor_id    TEXT NOT NULL REFERENCES actors(id) ON DELETE CASCADE,
    status      TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'accepted', 'rejected', 'revoked')),
    reason      TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    archived_at TEXT
);
CREATE INDEX idx_assignment_requests_issue ON assignment_requests(issue_id);
CREATE INDEX idx_assignment_requests_actor ON assignment_requests(actor_id);
CREATE INDEX idx_assignment_requests_status ON assignment_requests(status);
CREATE INDEX idx_assignment_requests_archived ON assignment_requests(archived_at);

-- ---------------------------------------------------------------------------
-- audit_log  (append-only, enforced by trigger)
-- ---------------------------------------------------------------------------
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
CREATE INDEX idx_audit_log_table_record ON audit_log(table_name, record_id);
CREATE INDEX idx_audit_log_created ON audit_log(created_at);

CREATE TRIGGER trg_audit_log_prevent_update
BEFORE UPDATE ON audit_log
BEGIN
    SELECT RAISE(ABORT, 'audit_log is append-only');
END;

CREATE TRIGGER trg_audit_log_prevent_delete
BEFORE DELETE ON audit_log
BEGIN
    SELECT RAISE(ABORT, 'audit_log is append-only');
END;

-- ---------------------------------------------------------------------------
-- updated_at maintenance
-- Every mutable table gets a row-level trigger that bumps updated_at
-- to the current UTC timestamp on UPDATE.
-- ---------------------------------------------------------------------------
CREATE TRIGGER trg_actors_updated_at         AFTER UPDATE ON actors              BEGIN UPDATE actors              SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
CREATE TRIGGER trg_agent_definitions_updated_at AFTER UPDATE ON agent_definitions BEGIN UPDATE agent_definitions     SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
CREATE TRIGGER trg_cases_updated_at          AFTER UPDATE ON cases               BEGIN UPDATE cases               SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
CREATE TRIGGER trg_issues_updated_at         AFTER UPDATE ON issues              BEGIN UPDATE issues              SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
CREATE TRIGGER trg_comments_updated_at       AFTER UPDATE ON comments            BEGIN UPDATE comments            SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
CREATE TRIGGER trg_assignment_requests_updated_at AFTER UPDATE ON assignment_requests BEGIN UPDATE assignment_requests SET updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = NEW.id; END;
