-- +goose Up
-- Sign-in 1.38: sessions that end with the browser, trusted devices,
-- confirmation of sensitive changes and warnings before a personal access
-- token expires.

-- persistent: the browser stays signed in (auth.session_idle_timeout and
-- auth.session_max_age); false ends with the browser and after
-- auth.session_temporary_timeout. The sessions already open stay signed in.
-- confirmed_at: last time the user proved who they are, at sign-in or later.
-- name: given by the user to recognize the device.
ALTER TABLE sessions
    ADD COLUMN persistent   boolean     NOT NULL DEFAULT true,
    ADD COLUMN confirmed_at timestamptz,
    ADD COLUMN name         text        NOT NULL DEFAULT '' CHECK (length(name) <= 64);

-- The choice made on the sign-in page, kept until the sign-in completes.
ALTER TABLE mfa_challenges ADD COLUMN persistent boolean NOT NULL DEFAULT true;
ALTER TABLE oidc_flows ADD COLUMN persistent boolean NOT NULL DEFAULT true;

-- A passkey can also confirm an open session.
ALTER TABLE mfa_challenges DROP CONSTRAINT mfa_challenges_kind_check;
ALTER TABLE mfa_challenges ADD CONSTRAINT mfa_challenges_kind_check
    CHECK (kind IN ('login', 'webauthn_register', 'passkey_login', 'confirm'));

-- Browsers that skip the second factor of one account, never its password.
-- Only the SHA-256 of the cookie token is stored. They last
-- auth.trusted_device_ttl from created_at.
CREATE TABLE trusted_devices (
    id           uuid        PRIMARY KEY,
    token_hash   bytea       NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text        NOT NULL DEFAULT '' CHECK (length(name) <= 64),
    ip           text        NOT NULL DEFAULT '',
    user_agent   text        NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX trusted_devices_user ON trusted_devices (user_id);

-- Personal access tokens can be extended with the same secret. expiry_notice
-- is the last warning sent: 0 none, 7 a week before, 1 the day before.
ALTER TABLE tokens
    ADD COLUMN renewed_at            timestamptz,
    ADD COLUMN expiry_notice         smallint NOT NULL DEFAULT 0 CHECK (expiry_notice IN (0, 1, 7)),
    ADD COLUMN expiry_notice_at      timestamptz,
    ADD COLUMN expiry_notice_read_at timestamptz;
