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
- **Connection.** Shown when the app is already connected. Pick the connection to use again, with the permissions it has, or a new one: each has its own name, permissions, repositories and duration, so the same app can have a "Read only" and a "Work on code" side by side.
- **What it can do.** A ready-made choice for a new connection:
  - Read only: reads code, issues, pull requests and runs, and changes nothing.
  - Work on code: changes files, issues and pull requests, and starts workflows. Not workflow files, settings or secrets.
  - Everything I can do: every permission.
  - As last time: the choices of the connection you made or changed last.
  - Custom: you choose each area.
- **Custom.** For each area (code, issues, pull requests, checks, statuses, Actions, secrets, variables, repository settings, workflow files, deployments, and on the account side profile, notifications, to-dos, organizations) choose None, Read or Write. Write includes read. Instance administration appears only if you are an administrator. Without **Workflow files** the assistant cannot change anything in `.github/workflows` and `.ervisio/workflows` of a repository, whatever way it tries, nor make the repository follow an outside one that could. It can still merge what others wrote there, and fork or import a repository that has workflows. The scripts that the workflows run are code like any other: this permission does not cover them.
- **Repository access.** All your repositories (including future ones), or only selected ones: whole accounts and organizations (their future repositories count too) and single repositories.
- **Allow Git access.** Off by default. The assistant may ask for a temporary password to clone and push with Git (see [below](#clone-and-push-with-git)).
- **Allow destructive actions.** Off by default. When off, the assistant cannot delete repositories, branches, tags, files or releases (not even by merging a pull request with "delete branch"), rewrite the history of a branch, or weaken a branch protection, a tag rule or the approval of an Actions environment, or invite an owner of an organization, even where it has Write. It can still make a rule stricter.
- **Name and duration.** A connection can stop by itself after 1 hour, 1 day or 30 days, or never expire.
- **Summary.** A plain-language recap of the choices. Authorize applies them; Cancel sends the assistant a refusal.

## Review and revoke

Settings > AI connections lists every connection with its name, when it was made, when it was last used and its permissions. Edit changes the name, the permissions, the repositories or the duration without connecting again. Test tries a read of each area, as the assistant would, and shows what works. Revoke removes the connection at once; the assistant has to ask for your consent again.

An expired connection keeps its permissions for 90 days. The assistant says that it expired and gives the link to renew it: choose a new duration and it goes on at once, without signing in again.

Recent activity shows the calls of the last hour against the limit, those of the last day with the failed ones, and, when opened, each call: the tool, the repository, the outcome and the time. It also lists each Git password given, and each push with its branches and the reason when it was refused. What was asked and what was answered are never recorded.

Reconnect needed means that the sign-in of the assistant is no longer valid, because it expired or because an old sign-in was used again (a sign it may have been copied). Connect the assistant again from its own settings: the consent screen starts from the permissions it had.

Administrators can see all registered apps under Administration > AI connectors and delete one, which revokes every connection made through it. Administration > Settings > AI connections turns the MCP endpoint and automatic app registration on or off and sets how many calls per hour each connection may make (`mcp.calls_per_hour`, 10,000 by default, enough for several agents working at once on one connection). Changes apply after a restart.

## When the assistant lacks a permission

A refused call ends with a link. Open it: the page says what is missing, for example "Change: Issues" or the access to one repository, and Allow adds exactly that to the connection. The assistant can then try again. It can also ask in advance, for example at the start of a long task.

Nothing is ever added without your click. What the assistant writes to explain its request is shown apart, as text nobody has checked: decide by the list of what is added, not by that text. A request expires after a day, a connection can have ten waiting at most (they are also listed in Settings > AI connections), and after a refusal the assistant is told not to ask for the same again for an hour.

## Clone and push with Git

With Allow Git access on, the assistant can ask for a password for Git over HTTPS and Git LFS. This is useful for agents that work in a terminal, such as Claude Code.

- It works for one repository and about an hour, to read or to push according to the permissions of the connection. It opens nothing else: not the web pages, the API or other repositories, not even public ones.
- What the connection may not do is refused in a push too: without destructive actions no forced push, no deletion of branches and tags, no moved tag; without Workflow files no commit that changes them. A commit may still delete files, as in any work on code: the history keeps them. The protection rules of the repository apply as they do to you.
- It stops working when it expires, when the connection is revoked or expires, and when you change what the connection may do. Download links of LFS files already given last up to 15 minutes more, when files are kept on Object Storage.
- Only a fingerprint of it is stored. The assistant sees it in the conversation, like any answer: that is why it lasts so little.

## What the assistant can do

- **Read code quickly.** An overview of a repository in one call, the whole list of files filtered by name, up to 20 files or line ranges at once, search with the lines around each match, in one repository or in all of them at once, and images. Long files, patches and logs come in pages.
- **Change code.** Edits that replace only a piece of a file, moves of files and directories, and commits of many files at once, on an existing branch or a new one. It can also create branches and tags, and commit on a new branch and open the pull request in one step.
- **Work on pull requests.** Checks, reviews and comment threads, replies, and bringing a branch up to date with its base.
- **Follow Actions.** Wait for a run to end instead of asking again and again, read the failed steps with their last lines, see why a job waits, and run again only the failed jobs or a single one. For a failed run it can get in one call the error lines, the lines of the workflow concerned, what changed since the last run that passed and the similar failures. It can list the artifacts of a run and read the text files inside them.
- **Start from a ready request.** The apps that show prompts and resources offer "Review a pull request", "Fix the failed run" and "Prepare a release", and can attach the README, the agent instructions or any file of a repository.

## Good practice

- Start with Read and add Write only where you need it.
- Prefer selected repositories over all repositories.
- Keep destructive actions off unless a task needs them, and turn them off again afterwards.
- For a task with more permissions than usual, make a second connection that expires instead of widening the one you use every day.
- Revoke connections you no longer use.
