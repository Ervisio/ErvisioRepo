-- +goose Up
-- Result of the last check of a saved remote credential, kept so the UI can
-- show it after a reload: when it ran, whether the remote accepted the
-- credential and, when it did not, the message that is safe to show.
ALTER TABLE remote_credentials
    ADD COLUMN last_checked_at  timestamptz,
    ADD COLUMN last_check_ok    boolean,
    ADD COLUMN last_check_error text NOT NULL DEFAULT '' CHECK (length(last_check_error) <= 1000);
