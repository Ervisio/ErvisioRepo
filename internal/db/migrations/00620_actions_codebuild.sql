-- +goose Up
-- AWS CodeBuild as a reserve of runners. The server starts one CodeBuild
-- build per job that waited too long for a self-hosted runner (overflow)
-- or that asked for a codebuild label; the build runs an ephemeral
-- ervisio-runner bound to that job (registration token and runner carry
-- job_id) and ends with it. One settings row; secret_key is sealed with
-- the master key.

CREATE TABLE actions_codebuild (
    id              smallint    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    enabled         boolean     NOT NULL DEFAULT false,
    region          text        NOT NULL DEFAULT '' CHECK (length(region) <= 32),
    project         text        NOT NULL DEFAULT '' CHECK (length(project) <= 255),
    access_key_id   text        NOT NULL DEFAULT '' CHECK (length(access_key_id) <= 128),
    secret_key      bytea,
    default_size    text        NOT NULL DEFAULT 'medium',
    sizes           text[]      NOT NULL DEFAULT '{small,medium,large}',
    overflow        boolean     NOT NULL DEFAULT true,
    overflow_after  integer     NOT NULL DEFAULT 120 CHECK (overflow_after BETWEEN 0 AND 3600),
    overflow_labels text[]      NOT NULL DEFAULT '{ubuntu-latest,ubuntu-24.04,ubuntu-22.04,self-hosted,linux,x64}',
    max_builds      integer     NOT NULL DEFAULT 4 CHECK (max_builds BETWEEN 1 AND 100),
    host_mode       boolean     NOT NULL DEFAULT false,
    image           text        NOT NULL DEFAULT '' CHECK (length(image) <= 255),
    runner_version  text        NOT NULL DEFAULT '' CHECK (length(runner_version) <= 32),
    paused_until    timestamptz,
    last_error      text        NOT NULL DEFAULT '',
    last_error_at   timestamptz,
    updated_by      uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE actions_codebuild_builds (
    id          uuid        PRIMARY KEY,
    job_id      uuid        NOT NULL REFERENCES actions_jobs (id) ON DELETE CASCADE,
    build_id    text        NOT NULL DEFAULT '',
    size        text        NOT NULL,
    reason      text        NOT NULL CHECK (reason IN ('overflow', 'label')),
    status      text        NOT NULL DEFAULT 'starting'
                            CHECK (status IN ('starting', 'running', 'succeeded', 'failed', 'stopped')),
    claimed     boolean     NOT NULL DEFAULT false,
    runner_id   uuid,
    error       text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

-- At most one live build per job.
CREATE UNIQUE INDEX actions_codebuild_builds_live ON actions_codebuild_builds (job_id)
    WHERE status IN ('starting', 'running');
CREATE INDEX actions_codebuild_builds_created ON actions_codebuild_builds (created_at DESC);

ALTER TABLE actions_registration_tokens ADD COLUMN job_id uuid REFERENCES actions_jobs (id) ON DELETE CASCADE;
ALTER TABLE actions_runners ADD COLUMN job_id uuid;

-- +goose Down
ALTER TABLE actions_runners DROP COLUMN job_id;
ALTER TABLE actions_registration_tokens DROP COLUMN job_id;
DROP TABLE actions_codebuild_builds;
DROP TABLE actions_codebuild;
