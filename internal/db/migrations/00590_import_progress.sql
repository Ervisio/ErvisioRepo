-- +goose Up
-- Live progress of the running step of an import (internal/importprogress):
-- the phase, its counts, the bytes downloaded and a rate-limit wait. It is
-- kept apart from imports.state, which holds what a retry must not change:
-- progress is rewritten every few seconds and only read by the UI.
ALTER TABLE imports ADD COLUMN progress jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE github_imports ADD COLUMN progress jsonb NOT NULL DEFAULT '{}'::jsonb;
