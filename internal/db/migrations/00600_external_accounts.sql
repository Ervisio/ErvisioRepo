-- +goose Up
-- People known by their account on another forge (GitHub, GitLab,
-- Gitea/Forgejo/Codeberg, SourceForge): the authors of imported issues,
-- comments, reviews and releases who have no local account, and the
-- commit authors whose address a provider resolved. The importer stays
-- the local author (author_id) for permissions; external_author_id names
-- who wrote it.
CREATE TABLE external_accounts (
    id           uuid        PRIMARY KEY,
    provider     text        NOT NULL
        CHECK (provider IN ('github', 'gitlab', 'gitea', 'forgejo', 'codeberg', 'sourceforge', 'other')),
    -- host[:port] of the provider, lower case (github.com).
    host         text        NOT NULL CHECK (length(host) BETWEEN 1 AND 255 AND host = lower(host)),
    -- Numeric (or opaque) id on the provider; '' when only the login is known.
    external_id  text        NOT NULL DEFAULT '' CHECK (length(external_id) <= 64),
    login        text        NOT NULL CHECK (length(login) BETWEEN 1 AND 255),
    display_name text        NOT NULL DEFAULT '' CHECK (length(display_name) <= 255),
    avatar_url   text        NOT NULL DEFAULT '' CHECK (length(avatar_url) <= 2048),
    profile_url  text        NOT NULL DEFAULT '' CHECK (length(profile_url) <= 2048),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX external_accounts_host_id ON external_accounts (host, external_id) WHERE external_id <> '';
CREATE UNIQUE INDEX external_accounts_host_login ON external_accounts (host, lower(login));

-- Commit author addresses a provider resolved (or found no account for:
-- account_id NULL), so each one is asked once. Internal only: never
-- returned by the API.
CREATE TABLE external_account_emails (
    host        text        NOT NULL,
    email_lower text        NOT NULL CHECK (email_lower = lower(email_lower)),
    account_id  uuid        REFERENCES external_accounts (id) ON DELETE CASCADE,
    checked_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (host, email_lower)
);

CREATE INDEX external_account_emails_email ON external_account_emails (email_lower) WHERE account_id IS NOT NULL;

-- Last resolution of the commit authors of a repository imported from or
-- linked to GitHub.
CREATE TABLE repo_commit_author_scans (
    repo_id    uuid        PRIMARY KEY REFERENCES repos (id) ON DELETE CASCADE,
    scanned_at timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE issues ADD COLUMN external_author_id uuid REFERENCES external_accounts (id) ON DELETE SET NULL;
ALTER TABLE issue_comments ADD COLUMN external_author_id uuid REFERENCES external_accounts (id) ON DELETE SET NULL;
ALTER TABLE pull_reviews ADD COLUMN external_author_id uuid REFERENCES external_accounts (id) ON DELETE SET NULL;
ALTER TABLE pull_review_comments ADD COLUMN external_author_id uuid REFERENCES external_accounts (id) ON DELETE SET NULL;
ALTER TABLE releases ADD COLUMN external_author_id uuid REFERENCES external_accounts (id) ON DELETE SET NULL;
