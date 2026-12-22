-- +goose Up
-- Queue, retries and reporting of Ervisio Actions.
--
-- actions_runs
--   event_key      names the event occurrence that started the run: a
--                  redelivered event never starts the same workflow twice.
--   error, error_line  why a run failed before it had any job (an invalid
--                  workflow file), with the line in that file (0: unknown).
--   report_due_at  set when the checks of the run must be written again;
--                  the changes made until the report runs share it.
--   reported       the commit status last written.
ALTER TABLE actions_runs
    ADD COLUMN event_key     text        NOT NULL DEFAULT '' CHECK (length(event_key) <= 255),
    ADD COLUMN error         text        NOT NULL DEFAULT '',
    ADD COLUMN error_line    integer     NOT NULL DEFAULT 0,
    ADD COLUMN report_due_at timestamptz,
    ADD COLUMN reported      text        NOT NULL DEFAULT '';

CREATE UNIQUE INDEX actions_runs_event ON actions_runs (repo_id, workflow_path, event_key) WHERE event_key <> '';
CREATE INDEX actions_runs_report_due ON actions_runs (report_due_at) WHERE report_due_at IS NOT NULL;

-- actions_jobs
--   queued_at      when the jobs it needs were done: the start of its wait.
--   wait_reason, wait_job_id  why a waiting job waits, and the job that holds
--                  its concurrency group or max-parallel slot.
--   template       the job as planned, before its matrix and expressions
--                  were evaluated: a re-run evaluates it again.
--   origin_job_id  a job carried over by a partial re-run: its log and steps
--                  are those of the original.
--   retry_of       the job a runner lost, which this one repeats; the lost
--                  one is superseded and no longer counts for its run.
--   reported       the check run state last written.
ALTER TABLE actions_jobs
    ADD COLUMN queued_at     timestamptz,
    ADD COLUMN wait_reason   text        NOT NULL DEFAULT ''
                             CHECK (wait_reason IN ('', 'approval', 'concurrency', 'max_parallel')),
    ADD COLUMN wait_job_id   uuid,
    ADD COLUMN template      bytea,
    ADD COLUMN origin_job_id uuid        REFERENCES actions_jobs (id) ON DELETE SET NULL,
    ADD COLUMN retry_of      uuid        REFERENCES actions_jobs (id) ON DELETE SET NULL,
    ADD COLUMN superseded    boolean     NOT NULL DEFAULT false,
    ADD COLUMN reported      text        NOT NULL DEFAULT '';

CREATE INDEX actions_jobs_origin ON actions_jobs (origin_job_id) WHERE origin_job_id IS NOT NULL;
CREATE INDEX actions_jobs_retry ON actions_jobs (retry_of) WHERE retry_of IS NOT NULL;

UPDATE actions_jobs SET queued_at = updated_at WHERE status IN ('waiting', 'queued');
