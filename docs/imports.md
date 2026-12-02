# Imports

**New > Import** (or `POST /api/v1/imports`) copies a repository from another
server. The source is any Git URL (https or ssh); the provider is recognized
from the host (github.com, gitlab.com, codeberg.org, sourceforge.net) or, for
a self-hosted server, from its API. A private source needs a remote
credential (token, user and password, or an SSH key the server generates).

## Modes

- **new**: a plain repository.
- **fork**: a fork of a local repository that shares history with the source.
- **upstream**: the repository keeps following the source as its upstream
  (`refs/upstream/*`, sync on demand or on a schedule).

The **link** left to the source after the import is `none` (one-shot),
`mirror`, `backup` or `sync`, as for GitHub (see [GitHub sync](github-sync.md)).

## What is imported

The git data (branches, tags) always. The other kinds are chosen in
`include`; Git LFS objects with `lfs`.

| Provider | Labels | Milestones | Issues | Pull requests | Releases |
| --- | --- | --- | --- | --- | --- |
| GitHub (with a connection) | yes | yes | yes, comments, reactions | yes, reviews, review comments | yes, assets |
| GitLab | yes | yes | yes, notes, award emoji | merge requests, discussions, approvals | yes, links and uploads |
| Gitea, Forgejo, Codeberg | yes | yes | yes, comments, reactions | yes, reviews, review comments | yes, attachments |
| SourceForge | with the tickets | yes | tickets, discussion posts | no | no |
| Other Git servers | no | no | no | no | no |

The rules are the same for every provider:

- numbers and dates are kept;
- an author is matched to a local account when that account signs in with
  the provider (same OIDC issuer); otherwise the content is attributed to the
  user who started the import, with an "Originally by @login on Provider" line;
- reactions are kept only for users with a local account;
- nothing sends webhooks or notifications;
- a retried import skips what an earlier attempt imported;
- the heads of pull requests are kept as `refs/pull/N/head`, so closed pull
  requests and pull requests from forks still show their commits;
- a kind that fails becomes a note of the import and the other kinds go on;
  records left out (a number taken by a local issue, an asset too large for
  the quota) are counted in a note.

### GitLab

Issues keep their numbers. Merge requests come after the highest issue
number: merge request `!N` becomes `#(N + offset)`, and the offset is in the
import notes. `!N` references in the imported text are rewritten. The mapping
is chosen on the first attempt and kept on retries. Confidential issues and
system notes are not imported. Diff notes become review comments on their
line; notes that cannot be placed become comments naming the file. Each
approval becomes an approving review. Release links and files uploaded to
the project are imported as release assets.

### Gitea, Forgejo, Codeberg

Issues and pull requests share one sequence, so every number is kept.
Pending reviews and review requests are not imported.

### SourceForge

The tickets of the project trackers become issues (open or closed from the
tracker statuses, labels, milestone) and their discussion posts become
comments; attachments stay on SourceForge as links. The first tracker keeps
its numbers; the tickets of the next trackers come after the highest number
of the trackers before them, carry the tracker name as a label, and the
offsets are in the import notes. `[#N]` and `[tracker:#N]` links are
rewritten. Merge requests are not in the SourceForge API and the "Files"
area is not a Git release: neither is imported.

### GitHub and large repositories

With a GitHub connection or a saved credential the reviews of the pull
requests are read through the GraphQL API, a page of pull requests per
request, instead of one REST request per pull request; a pull request with
many reviews, or all of them if GraphQL fails, goes through REST with the
same result. Reactions are asked only when a local user signs in with
GitHub. Release assets are downloaded three at a time.

## Progress

While an import runs, the import page shows under the running step what it
is doing (labels, milestones, pull request branches, pull requests, reviews,
review comments, issues, comments, releases, release files, Actions data,
Git LFS objects), how many items are done out of how many when the provider
says it, the bytes of the release files and LFS objects, an estimate of the
time left from the rate so far, and the end of a wait for the rate limit of
the provider. **Your imports** and the banner of the repository show a
percentage. The same data is the `progress` field of `GET /imports`,
`GET /imports/{id}` and `GET /repos/{owner}/{name}/import`. It is saved
every few seconds, so it survives a restart; a retried import keeps the
counts it reached and goes on from there.

## Git LFS

With `lfs`, after the git data the server lists the LFS pointers reachable
from the imported refs, asks the batch API of the source for the objects the
repository does not have yet, and stores each one after checking its sha256
and size. Objects count towards the storage quota of the owner; the import
stops asking when the quota is full. The credential of the source goes only
to the source host unless the batch answer sets its own headers, and every
download address is checked against private networks. The outcome (imported,
already present, missing on the source, failed) is an import note. LFS needs
Git LFS enabled on this server; without it only the pointer files are
imported.
