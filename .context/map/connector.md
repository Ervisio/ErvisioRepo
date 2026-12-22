# connector
Purpose: the MCP connector for AI apps (Claude, ChatGPT, ErvisioCode): OAuth server, /mcp endpoint, tools, Settings > AI connections, Admin > AI connectors.
Entry points: internal/mcp/server.go (Handler, server, call), internal/mcp/catalog.go, internal/mcp/tool.go (tool, hints), internal/credentials/connector.go (OAuth), connections.go (grants, activity), connectorgit.go (temporary Git credentials), connectoraccess.go (requests for more access), internal/protection/connector.go (what a connection may do to refs), internal/auth/connector.go (ConnectorNeed, ConnectorCheck), internal/httpapi/connectoroauth.go, connectorapi.go, browsepages.go
Flow (call): /mcp → auth.RequireConnector → Server.Handler puts `caller` (principal, client, api) in the context → prebuilt sdk.Server for that set of tools → tool.parseArgs → limiter → tool.run → in-process /api/v1 requests on the root router (dispatch.go) → audit `connector.tool`.
Flow (OAuth): register → /oauth/authorize → SPA consent → code → token family (one per sign-in) → rotation with a one-minute grace.
Flow (Git): git_access → erg_ credential (hash in connector_git_credentials) → auth.Tokens.LookupGit → Principal with GitCredential and the grant narrowed to one repository → githttp/LFS → hooks → push recorded by cmd/ervisio-repo/hook.go.
Flow (access): refused call → call.explain records the need (RequestAccess) → link /oauth/access/{id} → the user approves in the SPA → changeGrant. Tools outside the list are answered by Server.explainUnlisted.
Files: tools_code.go (tree, files, search, commits, patches, overview), tools_repo.go (repos, commits of files, refs, protection), tools_pulls.go, tools_issues.go, tools_actions.go + tools_runs.go (runs, waits, logs), tools_explain.go, tools_artifacts.go, tools_ship.go, tools_git.go, search_all.go (search_code without repo), access.go (refusals, links, request_access), resources.go (resources and prompts), test.go (test of a connection), tools_account.go, apirequest.go (fallback with a fixed allowlist), args.go (validation and aliases), output.go (page sizes, raw text and data results).
Invariants:
- A tool never touches services or the database for data: only /api/v1 through call.do/get/scan, so permissions, coverage and errors stay those of the REST API. The one exception is mcp.Access: Git credentials and requests for access, which the REST API does not offer to a connection.
- The servers are shared between users: a tool reads the caller from the context, never from a closure.
- Raw text (code, patches, logs) goes out as *output without structuredContent: some clients show only structuredContent when there is one. Data goes out as text plus structuredContent.
- Every cut has a next: start_line, page, offset, from_line or next_cursor. Patch cursors name the commits and a checksum of paths and stat_only.
- Destructive: HTTP DELETE is refused by ConnectorCheck; what other methods destroy is checked in the handlers with destructiveAllowed (httpapi), in protection/weaken.go and in actions/secrets.go (environments). A new endpoint that deletes, rewrites history or relaxes a rule needs the same check.
- A connector error whose detail names the "connection" gets the hint to widen it (dispatch.go connectorRefusal). Refuse with auth.DeniedPermission or DeniedDestructive: their words tell what to ask for (auth.ConnectorLacks).
- Every ref update of a connection passes protection.Hooks.checkConnector, which reads the caller from the context of githooks Begin (Session.Caller): deletions, rewrites and moved tags need the destructive switch, commits that change workflow files the workflows permission. A new writer of refs must open a hook session with the request context; one without (release tags) calls CheckConnectorTag.
- Workflow files: only commits that no branch or tag has yet are looked at, and a merge counts for what differs from all its parents. Merges made by the server are left out, except those of workflow changes the connection wrote itself (connector_workflow_commits).
- A temporary Git credential never leaves the git transport: Lookup refuses it, LFS actions repeat it instead of minting an LFS token, and a change of the grant, its revocation or the one of its sign-in deletes it. A push checks again that it still stands once its objects are in.
- An expired grant covers and allows nothing (ConnectorGrant.Expired), but its sign-in and tool list stay, so that each call can say how to renew.
- A refusal for a repository the connection does not cover never says whether it exists; the name is resolved as the user, on the page of the request.
Gotchas:
- Several grants per user and app: never look one up by app and user only. A consent without connectionId and name updates the one used last (older clients).
- oauth_refresh_tokens.family_id and tokens.connector_family_id are the grant id for tokens issued before migration 00660.
- "Reconnect needed" is computed (no unused refresh token, no pending code), not stored.
- Rotating or revoking a refresh token locks the grant row first (lockRefreshToken): without it a rotation under way survives the revocation of its family.
- Redirects of renamed repositories may leave out the query: call.send puts it back, call.scan uses the new path.
- An image is sent only when its bytes are PNG, JPEG, GIF or WebP: a wrong type makes some clients refuse the conversation.
- mcp.* settings apply after a restart. The usage shown comes from the audit log, the limit is in memory.
- get_run and wait_run pass on the `wait` of the run and of its jobs; the notice about an approval comes from its reason ("approval"), never from the status "waiting", which max-parallel and concurrency use too. Failures carried over by a partial re-run do not end a wait.
- wait_run polls every 2 s besides the tasks notification: the end of a job that unblocks no other sends none.
Related: map/repo-core.md, map/actions.md, map/web.md, docs/MCP-PLAN.md, docs/connectors.md
