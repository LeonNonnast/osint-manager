-- Add a Priority column to cases. v1 of the Web UI exposes
-- priority on the case form per AC-R3.
-- Existing rows default to 'medium'.

ALTER TABLE cases
    ADD COLUMN priority TEXT NOT NULL DEFAULT 'medium'
        CHECK (priority IN ('low', 'medium', 'high', 'urgent'));

CREATE INDEX idx_cases_priority ON cases(priority);
