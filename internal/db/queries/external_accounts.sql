-- People known by their account on another forge (internal/extaccounts).

-- ---- accounts ----

-- name: ListExternalAccounts :many
SELECT * FROM external_accounts WHERE id = ANY(@ids::uuid[]);

-- name: GetExternalAccountByExternalID :one
SELECT * FROM external_accounts WHERE host = @host AND external_id = @external_id::text AND external_id <> '';

-- name: GetExternalAccountByLogin :one
SELECT * FROM external_accounts WHERE host = @host AND lower(login) = lower(@login::text);

-- name: InsertExternalAccount :one
INSERT INTO external_accounts (id, provider, host, external_id, login, display_name, avatar_url, profile_url)
VALUES (@id, @provider, @host, @external_id, @login, @display_name, @avatar_url, @profile_url)
RETURNING id;

-- name: UpdateExternalAccount :exec
-- Empty values keep what is known: a payload without the display name
-- (or an attribution line with only the login) does not erase it.
UPDATE external_accounts SET
  external_id  = CASE WHEN @external_id::text <> '' THEN @external_id::text ELSE external_id END,
  login        = @login,
  display_name = CASE WHEN @display_name::text <> '' THEN @display_name::text ELSE display_name END,
  avatar_url   = CASE WHEN @avatar_url::text <> '' THEN @avatar_url::text ELSE avatar_url END,
  profile_url  = CASE WHEN @profile_url::text <> '' THEN @profile_url::text ELSE profile_url END,
  updated_at   = now()
WHERE id = @id;

-- name: FreeExternalLogin :exec
-- The login moved to another account of the provider (renamed accounts):
-- the stale row keeps a suffixed login, so the login stays unique.
UPDATE external_accounts
SET login = left(login, 200) || '~' || left(id::text, 8), updated_at = now()
WHERE host = @host AND lower(login) = lower(@login::text) AND id <> @keep;

-- ---- commit author addresses ----

-- name: CheckedExternalAccountEmails :many
-- The addresses already asked to the provider at host.
SELECT email_lower FROM external_account_emails WHERE host = @host AND email_lower = ANY(@emails::text[]);

-- name: SetExternalAccountEmail :exec
INSERT INTO external_account_emails (host, email_lower, account_id)
VALUES (@host, @email_lower, @account_id)
ON CONFLICT (host, email_lower) DO UPDATE SET account_id = EXCLUDED.account_id, checked_at = now();

-- name: ExternalAccountsByEmails :many
-- The accounts resolved for commit addresses, github.com first, then the
-- most recent resolution.
SELECT e.email_lower, sqlc.embed(a) FROM external_account_emails e
JOIN external_accounts a ON a.id = e.account_id
WHERE e.email_lower = ANY(@emails::text[])
ORDER BY e.email_lower, (e.host = 'github.com') DESC, e.checked_at DESC;

-- ---- people shown as authors ----

-- name: UserCardsByIDs :many
SELECT n.id, n.name, u.display_name, u.avatar_url FROM namespaces n JOIN users u ON u.id = n.id
WHERE n.id = ANY(@ids::uuid[]);

-- ---- attribution backfill ----
-- Imported content written before external_author_id existed starts with
-- "_Originally by @login on <Source>._" and has no external author.

-- name: ListImportedRepos :many
-- Repositories that received an import, after the id after.
SELECT DISTINCT repo_id::uuid AS repo_id FROM (
  SELECT i.repo_id FROM imports i WHERE i.repo_id IS NOT NULL AND i.provider <> 'git'
  UNION ALL
  SELECT g.repo_id FROM github_imports g
) r
WHERE repo_id > @after::uuid
ORDER BY repo_id
LIMIT @lim;

-- name: ListRepoImportSources :many
-- The remote URL and provider of the imports of a repository.
SELECT i.url, i.provider FROM imports i WHERE i.repo_id = @repo_id
UNION ALL
SELECT coalesce(c.base_url, 'https://github.com') || '/' || g.remote_owner || '/' || g.remote_name, 'github'
FROM github_imports g LEFT JOIN github_connections c ON c.id = g.connection_id
WHERE g.repo_id = @repo_id;

-- name: ListAttributedIssues :many
SELECT id, body FROM issues
WHERE repo_id = @repo_id AND external_author_id IS NULL AND body LIKE '\_Originally by @%' AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: SetIssueExternalAuthor :exec
UPDATE issues SET external_author_id = @external_author_id, body = @body
WHERE id = @id AND external_author_id IS NULL;

-- name: ListAttributedIssueComments :many
SELECT id, body FROM issue_comments
WHERE repo_id = @repo_id AND external_author_id IS NULL AND body LIKE '\_Originally by @%' AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: SetIssueCommentExternalAuthor :exec
UPDATE issue_comments SET external_author_id = @external_author_id, body = @body
WHERE id = @id AND external_author_id IS NULL;

-- name: ListAttributedPullReviews :many
SELECT id, body FROM pull_reviews
WHERE repo_id = @repo_id AND external_author_id IS NULL AND body LIKE '\_Originally by @%' AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: SetPullReviewExternalAuthor :exec
UPDATE pull_reviews SET external_author_id = @external_author_id, body = @body
WHERE id = @id AND external_author_id IS NULL;

-- name: ListAttributedPullReviewComments :many
SELECT id, body FROM pull_review_comments
WHERE repo_id = @repo_id AND external_author_id IS NULL AND body LIKE '\_Originally by @%' AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: SetPullReviewCommentExternalAuthor :exec
UPDATE pull_review_comments SET external_author_id = @external_author_id, body = @body
WHERE id = @id AND external_author_id IS NULL;

-- name: ListAttributedReleases :many
SELECT id, body FROM releases
WHERE repo_id = @repo_id AND external_author_id IS NULL AND body LIKE '\_Originally by @%' AND id > @after::uuid
ORDER BY id LIMIT @lim;

-- name: SetReleaseExternalAuthor :exec
UPDATE releases SET external_author_id = @external_author_id, body = @body
WHERE id = @id AND external_author_id IS NULL;

-- ---- commit authors of GitHub repositories ----

-- name: ListRepoGitHubSources :many
-- Where a repository comes from on GitHub (import, upstream, links) and
-- what reads it: a GitHub connection, a saved credential or nothing.
SELECT i.url, i.credential_id, i.github_connection_id FROM imports i
WHERE i.repo_id = @repo_id AND i.provider = 'github'
UNION ALL
SELECT u.url, u.credential_id, u.github_connection_id FROM repo_upstreams u
WHERE u.repo_id = @repo_id AND u.provider = 'github'
UNION ALL
SELECT l.url, l.credential_id, NULL::uuid FROM remote_links l
WHERE l.repo_id = @repo_id AND l.provider = 'github'
UNION ALL
SELECT c.base_url || '/' || s.remote_owner || '/' || s.remote_name, NULL::uuid, s.connection_id FROM github_sync_links s
JOIN github_connections c ON c.id = s.connection_id
WHERE s.repo_id = @repo_id
UNION ALL
SELECT coalesce(c.base_url, 'https://github.com') || '/' || g.remote_owner || '/' || g.remote_name, NULL::uuid, g.connection_id
FROM github_imports g LEFT JOIN github_connections c ON c.id = g.connection_id
WHERE g.repo_id = @repo_id;

-- name: ListUnscannedGitHubRepos :many
-- Repositories from GitHub whose commit authors were never resolved.
SELECT DISTINCT r.repo_id::uuid AS repo_id FROM (
  SELECT i.repo_id FROM imports i WHERE i.repo_id IS NOT NULL AND i.provider = 'github' AND i.status = 'done'
  UNION ALL SELECT u.repo_id FROM repo_upstreams u WHERE u.provider = 'github'
  UNION ALL SELECT l.repo_id FROM remote_links l WHERE l.provider = 'github'
  UNION ALL SELECT s.repo_id FROM github_sync_links s
  UNION ALL SELECT g.repo_id FROM github_imports g WHERE g.status = 'done'
) r
WHERE NOT EXISTS (SELECT 1 FROM repo_commit_author_scans x WHERE x.repo_id = r.repo_id)
ORDER BY 1
LIMIT @lim;

-- name: MarkCommitAuthorScan :exec
INSERT INTO repo_commit_author_scans (repo_id) VALUES (@repo_id)
ON CONFLICT (repo_id) DO UPDATE SET scanned_at = now();

-- name: GetCommitAuthorScan :one
SELECT scanned_at FROM repo_commit_author_scans WHERE repo_id = @repo_id;
