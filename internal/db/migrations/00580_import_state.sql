-- +goose Up
-- Importers of other providers (docs/IMPORT-STORAGE-PLAN.md, phase D) keep
-- small choices of their first attempt here, so that a retried import
-- makes the same ones: the number given to the merge requests of GitLab
-- and SourceForge (their issues keep theirs) must not move between two
-- attempts.
ALTER TABLE imports ADD COLUMN state jsonb NOT NULL DEFAULT '{}'::jsonb;
