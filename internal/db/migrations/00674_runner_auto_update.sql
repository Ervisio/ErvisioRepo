-- +goose Up
-- Automatic runner updates (actions.runner_auto_update). A pinned runner is
-- left alone; a version that failed once on a runner is not tried again
-- there on its own.
ALTER TABLE actions_runners
    ADD COLUMN update_pinned         boolean NOT NULL DEFAULT false,
    ADD COLUMN update_failed_version text    NOT NULL DEFAULT '';
