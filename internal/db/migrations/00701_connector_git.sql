-- +goose Up
-- Temporary Git credentials of the AI connections (erg_..., stored hashed):
-- one repository, about an hour, bounded by the connection at each use.
CREATE TABLE connector_git_credentials (
    id           uuid        PRIMARY KEY,
    grant_id     uuid        NOT NULL REFERENCES connector_grants (id) ON DELETE CASCADE,
    -- The sign-in that asked for it: revoked together.
    family_id    uuid        NOT NULL,
    repo_id      uuid        NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    write        boolean     NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    last_used_at timestamptz
);
CREATE INDEX connector_git_credentials_grant ON connector_git_credentials (grant_id);
CREATE INDEX connector_git_credentials_repo ON connector_git_credentials (repo_id);
CREATE INDEX connector_git_credentials_expires ON connector_git_credentials (expires_at);

-- Commits that change workflow files, by the connection that wrote them: a
-- connection without that permission does not merge its own ones.
CREATE TABLE connector_workflow_commits (
    grant_id   uuid  NOT NULL REFERENCES connector_grants (id) ON DELETE CASCADE,
    commit_sha text  NOT NULL,
    PRIMARY KEY (grant_id, commit_sha)
);
