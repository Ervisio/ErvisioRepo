# GitHub compatible REST API (`/api/v3`)

ErvisioRepo serves a subset of the GitHub REST API under `/api/v3`, the
path GitHub Enterprise Server uses. Scripts, `go-github`, `octokit` and
`gh api` can point at an ErvisioRepo instance as if it were a GitHub
Enterprise host. The native API stays at `/api/v1`; `/api/v3` is a
compatibility layer over the same services and the same permissions.

GraphQL is served at `/api/graphql` (and `/api/v3/graphql`) for the subset
that `gh` uses; see [GraphQL](#graphql-apigraphql).

## Conventions

- **Authentication**: `Authorization: token <pat>`, `Bearer <pat>`, or Basic
  with the access token as password. Anonymous requests see public
  repositories only. An invalid token is refused with `401 Bad credentials`.
  Token scopes are checked: reads need `repo:read`, writes need `repo:write`.
- **URLs**: every `url`, `html_url` and `*_url` field is built from
  `server.public_url`. API URLs point at `/api/v3`, HTML URLs at the web UI.
- **Ids**: GitHub clients expect numeric ids. ErvisioRepo gives every object a
  stable 64-bit id on first use (table `ghapi_ids`, migration 00175). Both the
  numeric id and the native UUID are accepted in paths. `node_id` is an opaque
  string.
- **Pagination**: `page` (from 1) and `per_page` (default 30, max 100), with a
  `Link` header (`next`, `prev`, `first`). There is no `last` link and no
  total count.
- **Errors**: `{"message": "...", "documentation_url": "...", "status": "..."}`
  with the GitHub status codes (`404` also for repositories the caller cannot
  see, `422` for validation errors, `409` for conflicts). This is the
  documented exception to the `application/problem+json` rule of the rest of
  the API. A renamed or transferred repository answers `301` to the new path.
- **Timestamps**: RFC 3339 in UTC.

## Compatibility table

Legend: **yes** supported; **partial** supported with the limits listed;
**stub** answers a fixed, valid response; **no** not available (`404`/`405`)
or `501`.

### Meta and users

| Endpoint | Status | Notes |
|---|---|---|
| `GET /` | yes | Root with the URL templates; `current_user_authorizations_html_url` is the token settings page (`/settings?section=tokens`). |
| `GET /meta` | stub | `verifiable_password_authentication: false`, empty IP lists. |
| `GET /rate_limit` | stub | Fixed 5000/5000; no rate limiting is applied. |
| `GET /user` | yes | Signed-in user. Needs a token. |
| `GET /user/orgs` | yes | |
| `GET /users/{username}` | yes | Users and organizations. |
| `GET /orgs/{org}` | yes | |

### Repositories

| Endpoint | Status | Notes |
|---|---|---|
| `GET /repos/{owner}/{repo}` | yes | `permissions` reflects the caller. `ssh_url` uses the host of the public URL. `fork`, `forks_count`, and on a fork `parent` and `source`. |
| `GET /user/repos` | yes | Repositories of the caller. |
| `GET /users/{username}/repos`, `GET /orgs/{org}/repos` | yes | |
| `POST /user/repos`, `POST /orgs/{org}/repos` | partial | `name`, `description`, `private`/`visibility`, `default_branch`, `auto_init`, `gitignore_template`, `license_template` (one "Initial commit" with README.md, .gitignore and LICENSE). `is_template`, `homepage` and the feature toggles are ignored. |
| `PATCH /repos/{owner}/{repo}` | partial | `name`, `description`, `private`/`visibility`, `default_branch`. Fields the server does not model (`homepage`, `has_*`, `allow_*`, `delete_branch_on_merge`, `archived`) are ignored, as GitHub ignores unknown fields. |
| `DELETE /repos/{owner}/{repo}` | yes | |
| `GET /repos/{owner}/{repo}/forks` | yes | Forks the caller can read. `sort` is ignored. |
| `POST /repos/{owner}/{repo}/forks` | yes | `organization`, `name`; `default_branch_only` is ignored (every branch is copied). Answers `202` with the fork, the existing one if it was already forked. |
| `POST /repos/{owner}/{repo}/merge-upstream` | partial | `branch` (default: the default branch). Fast-forward only: a branch that diverged from the parent answers `409`. |
| `PUT/GET/DELETE /repos/{owner}/{repo}/import` | partial | The retired Source Imports API. `PUT` imports the Git repository at `vcs_url` into the existing empty repository (admins); `vcs_username` and `vcs_password` are saved as a credential of the caller. Only Git: `vcs` `subversion`, `mercurial` and `tfvc` answer `422`. Only the git data is imported. `status` is `detecting`, `importing`, `complete`, `error` or `auth_failed`; author mapping, large files and `PATCH` are not available. `DELETE` cancels a running import. |
| `GET /gitignore/templates`, `GET /gitignore/templates/{name}` | yes | Embedded templates: C, Go, Java, macOS, Node, Python, Rust, Windows. |
| `GET /licenses`, `GET /licenses/{license}` | yes | Embedded: `mit`, `apache-2.0`, `gpl-3.0`, `bsd-3-clause`, `mpl-2.0`, `unlicense`. |
| `GET/PUT /repos/{owner}/{repo}/topics`, `POST .../generate` | no | Topics and template repositories are not modelled. |

Repository `size` in REST and `diskUsage` in GraphQL report the same total logical payload as the web interface, rounded down to KiB. See [total repository size](install.md#hot-cache).

### Search

| Endpoint | Status | Notes |
|---|---|---|
| `GET /search/repositories` | partial | Name and description text, `user:`/`org:`/`repo:`, `is:public`/`is:private`. `language:`, `stars:`, `topic:` give no results. `total_count` counts at most 1000 hits. |
| `GET /search/issues` | partial | Needs `repo:owner/name`. `is:issue`/`is:pr`, `is:open`/`closed`/`merged`, `state:`, `author:`, `assignee:`, `mentions:`, `label:`, `milestone:`, `base:`, `head:`, `review-requested:`, `no:`, `sort:` (`@me` works), as the GraphQL search. |
| `GET /search/code` | partial | Needs `repo:owner/name`; `path:` limits the directory. git grep (case-insensitive, fixed string) on the default branch, one item per file; `sha` is the commit searched. |
| `GET /search/users` | partial | Prefix of the user name or display name, within the user directory the caller may see; qualifiers are ignored. |

### Contents, commits, branches, refs

| Endpoint | Status | Notes |
|---|---|---|
| `GET /repos/{o}/{r}/contents/{path}` | yes | File (base64), directory listing, symlink. `ref` query. `Accept: application/vnd.github.raw` streams the raw file. Submodules are listed as `submodule`. |
| `PUT /repos/{o}/{r}/contents/{path}` | partial | Create (`201`) or update with `sha` (`200`), `branch`. `committer` and `author` are ignored: the commit is authored by the token owner. |
| `DELETE /repos/{o}/{r}/contents/{path}` | yes | `sha` required. |
| `GET /repos/{o}/{r}/readme[/{dir}]` | partial | The README of the directory (the one the code browser shows: first of `README.md`, `.markdown`, `.mdown`, `.rst`, `.adoc`, `.txt`, plain `README`, case-insensitive), answered like a contents file. `ref` query. `Accept: application/vnd.github.raw` streams it; `application/vnd.github.html` is not supported (JSON is returned). `404` when there is none. |
| `GET /repos/{o}/{r}/commits` | partial | `sha` and `path`; `author`, `since`, `until` are ignored. |
| `GET /repos/{o}/{r}/commits/{ref}` | partial | With `stats` and `files`. The ref may contain `/` (`feature/x`); a ref whose last segment is `status`, `statuses`, `check-runs` or `check-suites` selects that sub-resource, as on GitHub. `author`/`committer` users are `null`. Diff and patch media types are not supported. |
| `GET /repos/{o}/{r}/branches` | partial | `protected` is always `false`; branch protection is managed with `/api/v1`. |
| `GET /repos/{o}/{r}/branches/{branch}` | partial | As above. |
| `GET /repos/{o}/{r}/tags` | yes | |
| `GET /repos/{o}/{r}/git/ref/{ref}` | yes | |
| `GET /repos/{o}/{r}/git/refs[/{prefix}]` | yes | Exact match answers an object, a prefix a list. |
| `GET /repos/{o}/{r}/git/matching-refs/{prefix}` | yes | |
| `POST /repos/{o}/{r}/git/refs` | partial | `ref` and `sha` (full id); `201` with the ref. Only `refs/heads/` and `refs/tags/` (a tag may point to an annotated tag object). Existing ref or unknown object: `422`. |
| `PATCH /repos/{o}/{r}/git/refs/{ref}` | yes | `sha` and `force`. Not a fast-forward without `force`: `422 Update is not a fast forward`. |
| `DELETE /repos/{o}/{r}/git/refs/{ref}` | partial | `204`. Missing ref: `422`. The default branch cannot be deleted. |
| Ref writes | | Need push permission and the `repo:write` scope; they run through the same hooks as a push, so branch and tag protection, the journal, events and webhooks apply. A refused update answers `422`. |
| Git data (`git/blobs`, `git/trees`, `git/commits`, `git/tags`) | no | |

### Pull requests

| Endpoint | Status | Notes |
|---|---|---|
| `GET /repos/{o}/{r}/pulls` | yes | `state`, `head` (`user:branch`), `base`, `sort=created/updated`. |
| `POST /repos/{o}/{r}/pulls` | partial | `title`, `body`, `head` (`branch` or `owner:branch`), `head_repo`, `base`, `draft`. Converting an issue (`issue`) is not supported. |
| `GET /repos/{o}/{r}/pulls/{n}` | yes | With `mergeable`, `mergeable_state`, `commits`, `additions`, `deletions`, `changed_files`, `merged_by`. `Accept: application/vnd.github.diff` answers the unified diff from the merge base, `application/vnd.github.patch` the commits as a `format-patch` series (merge commits left out); `406` when the diff is over the limits or the series has more than 250 commits. |
| `PATCH /repos/{o}/{r}/pulls/{n}` | yes | `title`, `body`, `state`, `base`, `draft`. |
| `GET .../pulls/{n}/commits` | yes | |
| `GET .../pulls/{n}/files` | yes | Blob `sha` and `patch` from the merge base diff; `patch` is missing for binary files and over the diff limits. |
| `GET .../pulls/{n}/merge` | yes | `204` merged, `404` not merged. |
| `PUT .../pulls/{n}/merge` | yes | `merge_method` merge/squash/rebase, `commit_title`, `commit_message`, `sha`. Branch protection applies; a repository admin merges past the review and check requirements of a rule that has "admins bypass" set (auto-merge never bypasses). |
| `GET/POST .../pulls/{n}/reviews` | partial | Comments in a review need `line` (and `side`/`start_line`); the legacy `position` is refused. |
| `GET/DELETE .../pulls/{n}/reviews/{id}` | yes | Delete works on pending reviews only. |
| `POST .../pulls/{n}/reviews/{id}/events` | yes | Submit a pending review. |
| `PUT .../pulls/{n}/reviews/{id}/dismissals` | yes | |
| `GET .../pulls/{n}/reviews/{id}/comments` | yes | |
| `GET/POST .../pulls/{n}/comments` | partial | Same `line` rule; replies with `in_reply_to`. |
| `PATCH/DELETE .../pulls/comments/{id}` | yes | `pull_request_url` has no number in these answers. |
| `GET /repos/{o}/{r}/pulls/comments` | no | Repository-wide listing. |
| `GET/POST/DELETE .../pulls/{n}/requested_reviewers` | partial | Users only; `team_reviewers` is refused. |
| `PUT .../pulls/{n}/update-branch` | yes | Merges the base branch into the head branch as the caller (write access to the head repository, branch protection of the head applies); `expected_head_sha` is checked. Answers `202` when done, `422` when already up to date, conflicting or the head moved. |

### Issues, labels, milestones

| Endpoint | Status | Notes |
|---|---|---|
| `GET /repos/{o}/{r}/issues` | partial | `state`, `labels`, `milestone`, `assignee`, `creator`, `mentioned`, `sort`, `direction`. **Pull requests are not included** (GitHub includes them); use `/pulls`. `since` is ignored. |
| `GET /repos/{o}/{r}/issues/{n}` | yes | Also answers pull request numbers, with `pull_request`. |
| `POST /repos/{o}/{r}/issues` | yes | `title`, `body`, `labels`, `assignees`/`assignee`, `milestone`. |
| `PATCH /repos/{o}/{r}/issues/{n}` | yes | Also `state` and `state_reason`. |
| `GET/POST .../issues/{n}/comments` | yes | |
| `GET/PATCH/DELETE .../issues/comments/{id}` | yes | |
| `GET /repos/{o}/{r}/issues/comments` | no | Repository-wide listing. |
| `GET/POST/PUT/DELETE .../issues/{n}/labels`, `DELETE .../labels/{name}` | yes | |
| `POST/DELETE .../issues/{n}/assignees` | yes | |
| `GET /repos/{o}/{r}/assignees`, `GET .../assignees/{user}` | yes | Collaborators of the repository. |
| `GET/POST /repos/{o}/{r}/labels`, `GET/PATCH/DELETE .../labels/{name}` | yes | `new_name` renames. |
| `GET/POST /repos/{o}/{r}/milestones`, `GET/PATCH/DELETE .../milestones/{n}` | yes | The milestone `number` equals its numeric `id`. |
| `PUT/DELETE .../issues/{n}/lock` | yes | `lock_reason` `off-topic`, `too heated`, `resolved` or `spam`. Needs triage permission; also works on pull request numbers. `204`. |
| Issue events, timeline, reactions endpoints | no | Reaction counts are included in issue and comment objects. |

### Releases

| Endpoint | Status | Notes |
|---|---|---|
| `GET /repos/{o}/{r}/releases` | yes | Drafts only for users who can manage the repository. |
| `POST /repos/{o}/{r}/releases` | partial | `tag_name`, `target_commitish`, `name`, `body`, `draft`, `prerelease`. `generate_release_notes: true` fills an empty `name` and `body` from the generated notes; `make_latest` (`true`, `false`, `legacy`) pins or excludes the release from "latest". |
| `GET .../releases/latest`, `GET .../releases/tags/{tag}` | yes | `latest` honours `make_latest`: a pinned release wins, `make_latest: false` ones are skipped, otherwise the newest published non-prerelease. |
| `GET/PATCH/DELETE .../releases/{id}` | yes | |
| `GET .../releases/{id}/assets` | yes | |
| `POST {public_url}/api/uploads/repos/{o}/{r}/releases/{id}/assets?name=&label=` | yes | The `upload_url` of a release. Raw body, `Content-Length` required (`411`). Also accepted under `/api/v3`. |
| `GET .../releases/assets/{id}` | yes | JSON, or the file with `Accept: application/octet-stream` (single `Range` supported). |
| `PATCH/DELETE .../releases/assets/{id}` | yes | `name`, `label`. |
| `POST .../releases/generate-notes` | partial | `tag_name`, `target_commitish`, `previous_tag_name` (default: the previous tag by date) answer `{name, body}`: a "What's Changed" list (pull request title, `@author`, link) and a "Full Changelog" compare line. `configuration_file_path` is ignored. |
| `PATCH .../releases/{id}` `make_latest` | yes | As on create. |

### Statuses and checks

Commit statuses and check runs are stored per commit; the latest status of
each context and the latest run of each name count as required status
checks of branch protection (runs pass with `success`, `neutral` or
`skipped`) and re-evaluate auto-merge. A check suite groups the runs of a
commit by reporter (`app`, the caller's username): ErvisioRepo has no GitHub
Apps, so `app.slug` and `app.name` are that name.

| Endpoint | Status | Notes |
|---|---|---|
| `GET .../commits/{ref}/status` | yes | Latest status of each context; `state` is `failure`, `pending` (also with no statuses) or `success`. Check runs are not included, as on GitHub. |
| `GET .../commits/{ref}/statuses`, `GET .../statuses/{ref}` | yes | Newest first. |
| `POST .../statuses/{ref}` | yes | `state`, `target_url` (http/https), `description`, `context`. At most 1000 statuses per commit and context. Unknown commit: `422`. |
| `POST .../check-runs` | partial | `name`, `head_sha` (also a branch or tag), `status`, `conclusion`, `started_at`, `completed_at`, `details_url`, `external_id`, `output` (`title`, `summary`, `text`, `annotations`; `images` ignored). `actions` is ignored. |
| `GET/PATCH .../check-runs/{id}` | yes | `PATCH` keeps omitted fields and appends annotations (50 per request, 1000 per run). |
| `GET .../check-runs/{id}/annotations` | yes | |
| `GET .../commits/{ref}/check-runs` | yes | `check_name`, `status`, `filter` (`latest`, default, or `all`); `app_id` is ignored. |
| `GET .../commits/{ref}/check-suites` | yes | `app_slug` filter; `app_id` and `check_name` are ignored. |
| `GET .../check-suites/{id}`, `GET .../check-suites/{id}/check-runs` | yes | |
| `POST .../check-suites` | no | `501`: a suite is created with its first check run. Re-requests and the check suite preferences are not available. |

### Actions

Workflow runs of Ervisio Actions. Runs imported from GitHub (GitHub sync)
are listed read-only with `"external": true`: their `html_url` is the run on
GitHub and they have no jobs, logs or artifacts here. A workflow `id` is
derived from the repository and the workflow path; the file name works in
its place.

| Endpoint | Status | Notes |
|---|---|---|
| `GET .../actions/workflows`, `GET .../actions/workflows/{id}` | yes | Workflows of the default branch and of past runs; `state` is always `active`. |
| `PUT .../actions/workflows/{id}/enable`, `/disable` | no | Workflows cannot be disabled (`404`). |
| `POST .../actions/workflows/{id}/dispatches` | yes | `ref` (default: the default branch), `inputs`. `204`. |
| `GET .../actions/runs`, `GET .../actions/workflows/{id}/runs` | yes | `branch`, `event`, `status` (status or conclusion), `actor`, `head_sha`, `created` (`>=`, `<`, `a..b`, a date). `total_count` is exact. |
| `GET .../actions/runs/{id}`, `.../attempts/{n}` | yes | |
| `GET .../actions/runs/{id}/jobs`, `.../attempts/{n}/jobs` | yes | With steps (`number` from 1). Jobs waiting for their `needs` are `pending`. |
| `POST .../actions/runs/{id}/rerun`, `/cancel` | yes | `rerun` needs a completed run, `cancel` a running one (`409` otherwise). |
| `POST .../actions/runs/{id}/rerun-failed-jobs`, `POST .../actions/jobs/{id}/rerun` | yes | A new attempt with those jobs and the ones that need them; the others are carried over. The run must be completed, the job of its last attempt. |
| `DELETE .../actions/runs/{id}` | no | Runs cannot be deleted. |
| `GET .../actions/runs/{id}/logs` | yes | Zip of the latest attempt: `<n>_<job>.txt` and `<job>/<step>_<name>.txt`, as GitHub. Served directly (no redirect). |
| `GET .../actions/jobs/{id}`, `GET .../actions/jobs/{id}/logs` | yes | The log is plain text, served directly. |
| `GET .../actions/artifacts`, `GET .../actions/runs/{id}/artifacts` | yes | `name` filter. Empty when no actions storage policy is configured. |
| `GET/DELETE .../actions/artifacts/{id}`, `GET .../actions/artifacts/{id}/zip` | yes | `zip` redirects (`302`) to a signed download URL valid for one hour. |
| `GET .../actions/caches`, `GET .../actions/cache/usage` | yes | Maintainers only. `key` (prefix), `ref`, `sort`, `direction`. Empty when no actions storage policy is configured. |
| `DELETE .../actions/caches?key=&ref=`, `DELETE .../actions/caches/{id}` | yes | Maintainers only. Frees the stored objects and records the deletion in the audit log. |
| `GET .../actions/secrets/public-key` | yes | Curve25519 key derived from `security.master_key_file`; `503` without it. |
| `GET/PUT/DELETE .../actions/secrets[/{name}]` | yes | `PUT` takes `encrypted_value` (libsodium sealed box for the public key) and `key_id`. Needs the repository settings permission. |
| `GET/POST .../actions/variables`, `GET/PATCH/DELETE .../actions/variables/{name}` | yes | `PATCH` can rename. |

### Bot accounts

Bots are users whose login ends in `[bot]`: the system bots
`ervisio-sync[bot]` (GitHub sync) and `ervisio-actions[bot]` (workflow job
tokens), and later the bots of Apps. User objects of bots have
`"type": "Bot"` (webhook `sender` too) and GraphQL returns them as `Bot`
(an `Actor`). Commits made by a bot use the address
`<id>+<login>@users.noreply.<host>`, which the commit and contributor lists
map back to the bot. Bots cannot sign in, own no repositories, cannot be
collaborators and are left out of user search; the v1 `UserProfile` has
`kind` (`user` or `bot`) and `description`.

A workflow job token (`GITHUB_TOKEN`) can write on its own repository
through this API (issues, comments, pull requests, releases, statuses,
checks, contents) when the workflow has `contents: write`; the changes are
attributed to `ervisio-actions[bot]` and start no workflow.

### OAuth apps

These endpoints authenticate the app, not a user: HTTP Basic with
`client_id:client_secret` (the `client_id` must match the path). The body is
`{"access_token": "<token>"}`. Wrong client credentials and tokens of other
apps answer `404`, as on GitHub.

| Endpoint | Status | Notes |
|---|---|---|
| `POST /applications/{client_id}/token` | yes | Checks a token: authorization object with `scopes`, `token`, `token_last_eight`, `hashed_token`, `app`, `user`. |
| `PATCH /applications/{client_id}/token` | yes | Resets the token: the old one stops working, the answer holds the new one. |
| `DELETE /applications/{client_id}/token` | yes | Revokes the token. |
| `DELETE /applications/{client_id}/grant` | yes | Revokes the user's grant and every token of it. |

### GitHub Apps

See [GitHub Apps](#github-apps) below for the authentication.

| Endpoint | Status | Notes |
|---|---|---|
| `GET /app` | yes | App JWT. The App object (`id`, `slug`, `client_id`, `owner`, `permissions`, `events`, `installations_count`). |
| `GET /app/installations`, `GET/DELETE /app/installations/{installation_id}` | yes | App JWT. `DELETE` uninstalls. |
| `PUT/DELETE /app/installations/{installation_id}/suspended` | yes | App JWT. |
| `POST /app/installations/{installation_id}/access_tokens` | yes | App JWT. Optional `repositories` (names), `repository_ids` and `permissions` narrow the token; widening answers `422`. `403` on a suspended installation. |
| `GET /repos/{owner}/{repo}/installation`, `/orgs/{org}/installation`, `/users/{username}/installation` | yes | App JWT. |
| `GET /installation/repositories` | yes | Installation token: the repositories it reaches. |
| `DELETE /installation/token` | yes | Installation token: revokes itself. |
| `GET /user/installations`, `GET /user/installations/{installation_id}/repositories` | yes | User token: installations on the user and the organizations the user owns (a user-to-server token: only its App's). |
| `GET /apps/{slug}` | yes | Public Apps for everyone, private ones for their managers and the App itself. |

### Not available

Commit search, gists, notifications, events, packages, projects,
deployments, webhooks (use `/api/v1/.../hooks`), collaborators management,
teams, App manifests and the marketplace.

### Web addresses

The web UI also understands the addresses of GitHub's pages, so links in
READMEs, scripts and answers of AI assistants keep working when only the host
changes. Pages:

| Address | Opens |
|---|---|
| `/{owner}/{repo}/blob/{ref}/{path}`, `/tree/…`, `/blame/…`, `/edit/…`, `/commits/…` | the file, folder, blame, editor or history; branch and tag names may contain slashes or be written in full (`refs/heads/main`), the line in `#L10` is kept |
| `/{owner}/{repo}/pull/{n}`, `/pull/{n}/files`, `/commits`, `/checks` | the pull request and its tab |
| `/{owner}/{repo}/compare/{base}...{head}` | the comparison |
| `/{owner}/{repo}/releases/latest`, `/actions/workflows/{file}`, `/labels/{name}` | the latest release, the runs of a workflow, the issues with a label |
| `/{owner}` | the profile, or the organization |

Files, with the permissions of the session or access token that asks:

| Address | Answers |
|---|---|
| `/{owner}/{repo}/raw/{ref}/{path}` | redirect to the raw file |
| `/{owner}/{repo}/archive/{ref}.zip`, `.tar.gz` | redirect to the source archive |
| `/{owner}/{repo}/releases/download/{tag}/{file}`, `/releases/latest/download/{file}` | redirect to the release file |
| `/{owner}/{repo}/pull/{n}.diff`, `.patch` | the changes as text |

## GraphQL (`/api/graphql`)

`POST /api/graphql` and `POST /api/v3/graphql` serve the subset of the GitHub
GraphQL API that `gh` uses (`internal/ghapi/graphql`). The request is
`{"query", "variables", "operationName"}`; the answer is `{"data"}` and, when
something failed, `{"errors":[{"type","message","path"}]}` (`NOT_FOUND`,
`FORBIDDEN`, `UNPROCESSABLE`, ...) with partial data, as GitHub does. It uses
the same services and permission checks as `/api/v3`. Global ids are the
`node_id` values of the REST answers.

- **Queries**: `viewer`, `repository(owner, name)`, `repositoryOwner(login)`,
  `node(id)`, `nodes(ids)`, `search(query, type: ISSUE)` with the
  `repo:`, `is:`, `state:`, `author:`, `assignee:`, `mentions:`, `label:`,
  `milestone:`, `base:`, `head:`, `no:`, `sort:` and
  `review-requested:` qualifiers (`@me` works; `type: REPOSITORY` is limited),
  `__typename` and a minimal
  `__type`/`__schema` introspection (field names only, used by `gh` for
  feature detection).
- **Objects**: `User`, `Organization`, `Repository` (branches, `ref`, labels,
  milestones, releases, issues, pull requests, collaborators), `Issue`,
  `PullRequest` (commits with status check rollup, reviews, review requests,
  files, merge state), `IssueComment`, `Label`, `Milestone`, `Release`, `Ref`,
  `Commit`, connections with `first`, `last` and `after` cursors and
  `totalCount`.
- **Mutations**: `createIssue`, `updateIssue`, `closeIssue`, `reopenIssue`,
  `addComment`, `updateIssueComment`, `deleteIssueComment`,
  `createPullRequest`, `updatePullRequest`, `closePullRequest`,
  `reopenPullRequest`, `mergePullRequest`, `markPullRequestReadyForReview`,
  `convertPullRequestToDraft`, `requestReviews` (users only),
  `addPullRequestReview`, `enablePullRequestAutoMerge`,
  `disablePullRequestAutoMerge`, `addLabelsToLabelable`,
  `removeLabelsFromLabelable`, `addAssigneesToAssignable`,
  `removeAssigneesFromAssignable`, `lockLockable` and `unlockLockable` (with `LockReason`), `deleteIssue` (repository admins only).
- **Required checks**: `CheckRun.isRequired` and `StatusContext.isRequired` take `pullRequestNumber` and are true when the context is a required status check of the branch protection rule on the pull request base branch.

Reading needs a token with `repo:read`, mutations need `repo:write`. Every
authenticated answer under `/api` carries `X-OAuth-Scopes` with the classic
GitHub names of the token scopes (`repo:write` is `repo`, `user:read` is
`read:user, read:org`, `packages:read` is `read:packages`, `actions:write` is
`workflow`, `admin` is `admin:org`).

## Using `gh`

`gh` treats any host other than github.com as GitHub Enterprise and calls
`https://<host>/api/v3/` and `https://<host>/api/graphql`. `gh` checks that
the token has the `repo` and `read:org` scopes, so use a token with
`repo:write` and `user:read`.

```sh
gh auth login --hostname git.example.com --with-token < token.txt
gh auth status --hostname git.example.com
gh pr list -R git.example.com/alice/demo
```

`GH_HOST=git.example.com` and `GH_ENTERPRISE_TOKEN=<token>` in the
environment work as well. Inside a clone whose remote points at the host,
`-R` is not needed.

| Command | Expected to work | Notes |
|---|---|---|
| `gh auth login --hostname`, `gh auth status` | yes | `GET /api/v3/` with `X-OAuth-Scopes`, then `viewer { login }`. |
| `gh repo view` | yes | |
| `gh repo list` | yes | `repositoryOwner { repositories }`. |
| `gh repo clone` | yes | Plain git. |
| `gh repo create`, `edit`, `delete` | no | Not implemented over GraphQL. |
| `gh repo fork`, `gh repo sync` | yes | REST `POST /forks` and `POST /merge-upstream` (fast-forward only). |
| `gh pr list`, `view`, `status` | yes | `status` uses `search` with `author:@me` and `review-requested:@me`. |
| `gh pr create` (also `--draft`, `--label`, `--assignee`, `--reviewer` users) | yes | Team reviewers and projects are refused. |
| `gh pr checkout` | yes | Fetches the head branch from the base repository. |
| `gh pr merge` (`--merge`, `--squash`, `--rebase`, `--auto`) | yes | `--delete-branch` deletes the head branch with `DELETE /git/refs` (subject to branch protection). Merge queue not supported. |
| `gh pr comment`, `close`, `reopen`, `ready`, `edit`, `review` | yes | |
| `gh pr checks` | partial | Status check rollup from the statuses service; no workflow run links. |
| `gh pr diff` (also `--patch`, `--name-only`) | yes | Diff and patch media types of `GET /pulls/{number}`. |
| `gh issue list`, `view`, `create`, `close`, `reopen`, `comment`, `edit` | yes | Projects are ignored. |
| `gh issue status` | yes | `search` with `repo:`. |
| `gh release list` | yes | GraphQL `releases`. |
| `gh release view`, `create`, `upload`, `download`, `delete`, `delete-asset` | yes | REST. |
| `gh label list` | yes | GraphQL `labels`. |
| `gh label create`, `edit`, `delete`, `clone` | yes | REST. |
| `gh api <REST path>` (also `--paginate`), `gh api graphql` | yes | |
| `gh search repos`, `issues`, `prs`, `code` | partial | REST `/search/*`; `issues`, `prs` and `code` need `--repo`. `gh search commits` is not available. |
| `gh run list`, `view` (also `--log`), `watch`, `rerun`, `cancel`, `download` | yes | REST `/actions/*`. `rerun --failed` and `rerun --job` repeat only those jobs and the ones that need them. Imported GitHub runs show their GitHub link only. |
| `gh workflow list`, `view`, `run` | yes | `enable`/`disable` are not available. |
| `gh secret list`, `set`, `delete`; `gh variable list`, `get`, `set`, `delete` | yes | Repository scope only. |
| `gh gist`, `gh codespace`, `gh project` | no | Not implemented. |

These are expectations from the `gh` source and the endpoints implemented;
they have not been exercised in an automated test.

## OAuth device flow (`eg auth login`, `gh auth login`)

The server implements the OAuth 2.0 Device Authorization Grant
([RFC 8628](https://www.rfc-editor.org/rfc/rfc8628)) with GitHub's endpoints
and wire format, so command line clients can sign in through the browser:

1. `POST /login/device/code` with `client_id` and an optional `scope`
   (space or comma separated GitHub scopes). The answer holds
   `device_code`, `user_code` (`XXXX-XXXX`), `verification_uri`
   (`https://<host>/login/device`), `expires_in` (900) and `interval` (5).
   A non-standard `device_name` field names the token (for example the
   machine's host name).
2. The user opens `/login/device` (signed in, or after signing in), enters
   the code (`?user_code=` pre-fills it), checks the app and the scopes and
   clicks Authorize or Cancel.
3. The client polls `POST /login/oauth/access_token` with `client_id`,
   `device_code` and `grant_type=urn:ietf:params:oauth:grant-type:device_code`
   no faster than `interval`. It gets `access_token`, `token_type=bearer` and
   `scope`, or one of the errors `authorization_pending`, `slow_down` (the
   interval grows by 5 seconds, the new value is in `interval`),
   `expired_token`, `access_denied`, `incorrect_client_credentials`,
   `incorrect_device_code` or `unsupported_grant_type`. As on GitHub these
   errors come with HTTP 200.

Both endpoints take form-encoded or JSON bodies and answer JSON when the
`Accept` header contains `application/json`, form-encoded otherwise. Device
codes are stored hashed and live 15 minutes; wrong codes on the approval
page are rate limited per account and client IP, and each client IP may
request 60 device codes per hour.

Built-in clients (registered OAuth apps with "Enable device flow" use the
same endpoints with their own `client_id`):

| Client | `client_id` |
|---|---|
| `eg`, the ErvisioRepo CLI | `Ov23liErvisioEgCli01` |
| GitHub CLI (`gh auth login --hostname <host>`) | `178c6fc778ccc68e1d6a` |

A registered app receives a token of the user's grant, listed under
Settings > Applications (see below). A built-in client receives a
personal access token, listed under Settings > Tokens as `eg on <device or server host> (device)` (with `#2`,
`#3`... when the name is taken) and revocable there. It lasts the maximum
token lifetime (`auth.token_max_ttl`). GitHub scopes map to token scopes as
follows; an empty `scope` means gh's defaults `repo read:org workflow`, and
`user:read` is always granted:

| GitHub scope | Token scope |
|---|---|
| `repo`, `public_repo`, `repo:status`, `repo_deployment`, `delete_repo`, `admin:repo_hook`, `write:repo_hook` | `repo:write` |
| `read:repo_hook` | `repo:read` |
| `workflow` | `actions:write` |
| `read:org`, `read:user`, `user:email`, `read:public_key`, `read:gpg_key`, `read:discussion` | `user:read` |
| `user`, `user:follow`, `write:org`, `admin:org`, `admin:org_hook`, `write:public_key`, `admin:public_key`, `write:gpg_key`, `admin:gpg_key`, `notifications`, `write:discussion` | `user:write` |
| `read:packages` | `packages:read` |
| `write:packages`, `delete:packages` | `packages:write` |
| `gist`, `codespace`, `project`, others | none |

No GitHub scope grants the instance `admin` scope. With the default scopes
`GET /api/v3/user` answers `X-OAuth-Scopes: workflow, repo, read:user,
read:org`, which satisfies `gh auth status`. The API accepts the token as
`Authorization: token <t>` (what gh sends) or `Bearer <t>`.

## OAuth web application flow (registered OAuth apps)

Users and organizations register OAuth apps under Settings > Developer
settings > OAuth Apps (organization owners in the organization settings).
An app has a generated `client_id` (`Ov23li…`), one or more callback URLs,
and up to five client secrets, shown once and stored hashed. The instance
setting `security.app_registration` decides who may register apps:
`everyone` (default), `org_owners` (organization apps only) or `admins`.

The flow follows GitHub's
([docs](https://docs.github.com/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps)):

1. The app sends the browser to `GET /login/oauth/authorize` with
   `client_id`, `redirect_uri`, `scope`, `state` and, optionally, PKCE
   `code_challenge` + `code_challenge_method=S256` (`login` and
   `allow_signup` are accepted and ignored). A signed-out user signs in
   first. The consent page shows the app, its owner and the requested
   scopes in plain words; when the user already granted the same or
   narrower scopes it is skipped.
2. The browser returns to `redirect_uri` with `code` and `state`, or with
   `error=access_denied` when the user cancels. The code is single use and
   lives 10 minutes.
3. The app calls `POST /login/oauth/access_token` with `client_id`,
   `client_secret` (or HTTP Basic), `code` and `redirect_uri`. A public
   client (no secret) sends `code_verifier` instead, which needs a
   `code_challenge` in step 1. The answer is `access_token`,
   `token_type=bearer` and `scope` (comma separated), JSON or form-encoded by
   `Accept`; errors are `bad_verification_code`,
   `incorrect_client_credentials`, `redirect_uri_mismatch` and
   `unsupported_grant_type`, with HTTP 200 as on GitHub.

`redirect_uri` follows GitHub's rules: same scheme, host and port as a
registered callback URL (any port for `localhost`, `127.0.0.1` and `::1`),
and a path equal to the callback path or below it. Without `redirect_uri`
the first callback URL is used.

Tokens carry the scopes of the table above and last `auth.token_max_ttl`.
They are not personal access tokens: they belong to the user's grant and are
listed under Settings > Applications, with the scopes and the last
use; "Revoke" deletes the grant and all its tokens. An app keeps at most ten
live tokens per user (older ones are revoked). Deleting an app revokes every
grant, token and secret. App creation and deletion, secrets, grants and
revocations are recorded in the audit log.

## GitHub Apps

Users and organization owners register Apps under Settings > Developer
settings > Apps (organizations: settings tab "Apps"), subject to
`security.app_registration` like OAuth apps. An App has a name, a slug
(its bot is `<slug>[bot]`, the author of everything the App does), a
description, homepage and logo URLs, a visibility (private: installable
only on its owner; public: on any account), a permission set, the events
its webhook receives (only those its permissions cover), a webhook URL,
secret and on/off switch, a setup URL, and the callback URLs and client
secrets of its OAuth client (`client_id` `Iv23li…`).

Permissions (`read` or `write`, `metadata` is always `read`):

- repository: `contents`, `metadata`, `issues`, `pull_requests`, `checks`,
  `statuses`, `actions`, `secrets`, `variables`, `administration`,
  `workflows` (write only), `deployments`;
- organization: `members`, `organization_administration`;
- user: `email_addresses`.

### Installation

`/apps/{slug}/installations/new` lets a user install the App on the user
account or an organization they own, on all repositories or on selected
ones, after reviewing the permissions. The browser then goes to the setup
URL with `installation_id` and `setup_action=install`. Settings > Installed
Apps (and the organization tab of the same name) changes the repositories,
suspends, resumes or uninstalls. When the App asks for more permissions or
events, installations keep the accepted ones until an owner accepts the new
ones there; dropped permissions stop working at once.

### Authentication

- **App JWT**: an RS256 JWT signed with one of the App's private keys
  (Settings > App > Private keys: the key pair is generated on the server,
  the PEM is shown once and only the public key and its SHA-256 fingerprint
  are kept; an App can have up to ten keys, each revocable). Claims: `iss`
  the App id (numeric) or its `client_id`, `iat` and `exp` at most ten
  minutes apart; 60 seconds of clock skew are tolerated. The JWT only
  reaches the `/app…`, `.../installation` and `/apps/{slug}` endpoints.
  Libraries like Octokit's `createAppAuth` and go-github's `ghinstallation`
  work with `baseUrl` set to `https://<host>/api/v3`.
- **Installation token**: `POST /app/installations/{id}/access_tokens`
  returns an `erps_…` token valid one hour, acting as `<slug>[bot]` on the
  repositories of the installation with its permissions (or fewer). Every
  `/api/v3` route needs a permission: `metadata` for repository reads,
  `contents` for files, refs, commits and releases, `issues` or
  `pull_requests` for issues, labels and milestones, `pull_requests` for
  pull requests, `checks`, `statuses`, `actions`, `secrets`, `variables`,
  and `administration` to change or delete a repository; routes outside
  this map answer `403` "Resource not accessible by integration". Check
  runs created with it carry the App as `app`, and only that App can update
  them; branch protection can pin a required context to an App id
  (`requiredCheckApps` in `/api/v1`). Installation tokens are refused by
  `/api/v1` and GraphQL.
- **Git over HTTPS**: `https://x-access-token:<erps_token>@<host>/<owner>/<repo>.git`
  (any user name works); `contents: read` clones and fetches,
  `contents: write` pushes, LFS included.
- **User-to-server tokens**: the App's OAuth client runs the
  [web flow](#oauth-web-application-flow-registered-oauth-apps). The token
  acts as the user, limited to the repositories where the App is installed
  and to the permissions both the user and the App have.

Token creation, installations, suspensions, permission acceptances, keys
and App changes are recorded in the audit log.

### Webhooks

An App with an active webhook receives, for each installation, the events
it subscribed to on the repositories of the installation (filtered by the
accepted permissions), with an `installation` object (`id`, `node_id`) in
the payload, the usual `X-GitHub-Event`, `X-GitHub-Delivery` and
`X-Hub-Signature-256` headers, and `X-GitHub-Hook-Installation-Target-Type: integration`
plus `X-GitHub-Hook-Installation-Target-ID: <app id>`. It also receives
`installation` (`created`, `deleted`, `suspend`, `unsuspend`,
`new_permissions_accepted`) and `installation_repositories` (`added`,
`removed`). The App page lists the recent deliveries and can redeliver.
