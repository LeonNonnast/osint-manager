-- Add a Priority column to cases. v1 of the Web UI exposes
-- priority on the case form per AC-R3 (Tilo's QA checklist,
-- locked by Nora on NON-36). The vocabulary mirrors the
-- issue-priority set so case and issue surfaces read
-- consistently.
--
-- Existing rows default to 'medium' so the form never has to
-- special-case the empty case.

ALTER TABLE cases
    ADD COLUMN priority TEXT NOT NULL DEFAULT 'medium'
        CHECK (priority IN ('low', 'medium', 'high', 'urgent'));

CREATE INDEX idx_cases_priority ON cases(priority);
