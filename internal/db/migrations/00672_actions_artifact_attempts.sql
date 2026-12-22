-- +goose Up
-- Artifacts belong to a run attempt: a re-run uploads its own under the same
-- names, and the newest attempt wins when they are listed or downloaded.
ALTER TABLE actions_artifacts ADD COLUMN attempt integer NOT NULL DEFAULT 1 CHECK (attempt > 0);

UPDATE actions_artifacts a SET attempt = j.attempt FROM actions_jobs j WHERE j.id = a.job_id AND j.attempt > 1;

ALTER TABLE actions_artifacts DROP CONSTRAINT actions_artifacts_run_id_name_key;
ALTER TABLE actions_artifacts ADD CONSTRAINT actions_artifacts_name UNIQUE (run_id, name, attempt);
