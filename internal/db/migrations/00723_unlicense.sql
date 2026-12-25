-- +goose Up
ALTER TABLE users ADD COLUMN can_use_unlicense boolean NOT NULL DEFAULT false;

-- Only hashes cross the storage boundary. A browser grant never outlives its parent session.
CREATE TABLE unlicense_grants (
    session_id uuid PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    proof_hash bytea NOT NULL,
    code_hash bytea UNIQUE,
    code_until timestamptz NOT NULL,
    access_hash bytea UNIQUE
);

CREATE TABLE unlicense_settings (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    preferences jsonb,
    provider jsonb,
    claude_key bytea,
    sealed_key bytea
);
