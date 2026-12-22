# Connect ErvisioRepo to Claude or ChatGPT

ErvisioRepo speaks MCP (Model Context Protocol), so an AI assistant can work in your repositories on your behalf: browse code, read and write issues and pull requests, follow Actions runs and manage your account. You sign in with the usual ErvisioRepo login and choose, in a consent screen, what the assistant may do. Italian version: [connectors.it.md](connectors.it.md).

The assistant never gets more than your own account can do, and only what you allow on the consent screen.

## The MCP address

The address is your instance's public URL followed by `/mcp`:

```
https://<your-host>/mcp
```

It must be reachable from the internet by the AI service (Claude and ChatGPT connect from their own servers) and served over HTTPS. The apps register themselves, so you do not need to create an OAuth app by hand. An administrator can check what registered under Administration > AI connectors.

## Claude

1. Open Settings > Connectors and choose Add custom connector.
2. Enter a name (for example ErvisioRepo) and the address `https://<your-host>/mcp`. Leave the OAuth client fields empty.
3. Choose Connect. Your browser opens ErvisioRepo; sign in if needed.
4. Review the consent screen (below) and choose Authorize. You are sent back to Claude.

## ChatGPT

1. Open Settings > Apps and connectors > Advanced settings and turn on Developer mode (availability depends on your ChatGPT plan).
2. Back in Apps and connectors, choose Create and enter a name and the address `https://<your-host>/mcp`. Choose OAuth for authentication and leave the client fields empty.
3. Choose Create, then Connect. Sign in to ErvisioRepo and authorize as described below.

The menu names change now and then; look for the place that adds a custom MCP connector.

## The consent screen

- **The app.** Its name and the host you will be sent back to. An app that registered itself shows an Unverified badge: nobody has checked who runs it. Continue only if you started the connection yourself, and check the host.
- **What it can do.** For each area (code, issues, pull requests, checks, statuses, Actions, secrets, variables, repository settings, workflow files, deployments, and on the account side profile, notifications, to-dos, organizations) choose None, Read or Write. Write includes read. Instance administration appears only if you are an administrator.
- **Repository access.** All your repositories (including future ones), or only selected ones: whole accounts and organizations (their future repositories count too) and single repositories.
- **Allow destructive actions.** Off by default. When off, the assistant cannot delete repositories, branches, tags, files or releases (not even by merging a pull request with "delete branch"), rewrite the history of a branch or weaken a branch protection or tag rule, even where it has Write. It can still make a rule stricter.
- **Summary.** A plain-language recap of the choices. Authorize applies them; Cancel sends the assistant a refusal.

If the app is already connected, the screen starts from the current permissions, and authorizing replaces them.

## Review and revoke

Settings > AI connections lists every connected assistant with when it connected, when it was last used and its permissions. Edit changes the permissions or the repositories without connecting again. Revoke removes the connection at once; the assistant has to ask for your consent again.

Recent activity shows the calls of the last hour against the limit, those of the last day with the failed ones, and, when opened, each call: the tool, the repository, the outcome and the time. What was asked and what was answered are never recorded.

Reconnect needed means that the sign-in of the assistant is no longer valid, because it expired or because an old sign-in was used again (a sign it may have been copied). Connect the assistant again from its own settings: the consent screen starts from the permissions it had.

Administrators can see all registered apps under Administration > AI connectors and delete one, which revokes every connection made through it. Administration > Settings > AI connections turns the MCP endpoint and automatic app registration on or off and sets how many calls per hour each connection may make (`mcp.calls_per_hour`, 10,000 by default, enough for several agents working at once on one connection). Changes apply after a restart.

## What the assistant can do

- **Read code quickly.** An overview of a repository in one call, the whole list of files filtered by name, up to 20 files or line ranges at once, search with the lines around each match, and images. Long files, patches and logs come in pages.
- **Change code.** Edits that replace only a piece of a file, moves of files and directories, and commits of many files at once, on an existing branch or a new one. It can also create branches and tags.
- **Work on pull requests.** Checks, reviews and comment threads, replies, and bringing a branch up to date with its base.
- **Follow Actions.** Wait for a run to end instead of asking again and again, read the failed steps with their last lines, see why a job waits, and run again only the failed jobs or a single one.

## Good practice

- Start with Read and add Write only where you need it.
- Prefer selected repositories over all repositories.
- Keep destructive actions off unless a task needs them, and turn them off again afterwards.
- Revoke connections you no longer use.
