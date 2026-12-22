-- +goose Up
-- The Markdown each step wrote to GITHUB_STEP_SUMMARY, at most 1 MiB. It is
-- deleted with the log of its job.
CREATE TABLE actions_step_summaries (
    job_id     uuid        NOT NULL REFERENCES actions_jobs (id) ON DELETE CASCADE,
    idx        integer     NOT NULL CHECK (idx >= 0),
    content    text        NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (job_id, idx)
);
