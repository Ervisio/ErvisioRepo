-- +goose Up
-- What an AI connection asks its user for, on top of what it may do. Nothing
-- is granted until the user approves the request in the browser.
CREATE TABLE connector_access_requests (
    id          uuid        PRIMARY KEY,
    grant_id    uuid        NOT NULL REFERENCES connector_grants (id) ON DELETE CASCADE,
    permissions jsonb       NOT NULL DEFAULT '{}',
    -- "owner/name" as the app wrote them: resolved as the user on approval.
    repos       text[]      NOT NULL DEFAULT '{}',
    destructive boolean     NOT NULL DEFAULT false,
    git_access  boolean     NOT NULL DEFAULT false,
    -- Written by the app.
    reason      text        NOT NULL DEFAULT '',
    tool        text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    decided_at  timestamptz,
    approved    boolean
);
CREATE INDEX connector_access_requests_grant ON connector_access_requests (grant_id, created_at);
