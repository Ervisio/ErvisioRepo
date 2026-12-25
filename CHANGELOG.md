# Changelog

All notable changes to this project are documented here.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- **Unlicense integration** with explicit per-user access in Admin, shared session and appearance, encrypted provider credentials, private imports and revision-checked commits. See `docs/unlicense.md` and `docs/unlicense.it.md`.

- **Android app** (`android/`, Kotlin and Jetpack Compose, Android 8 and later): projects, code with branch and tag switch, highlighted files, READMEs, commits and diffs, ToDo, issues, pull requests with review of the changes and merge, Actions with live logs, start, rerun and cancel, releases with downloads, notifications, project and code search. Each project has its own bottom tabs (Code, ToDo, Pulls, Actions, More). Sign-in goes through the browser with the device flow and the token is encrypted with the Android Keystore. English and Italian, dark and light. Guide: `docs/android.md`, `docs/android.it.md`.
- **Edit code from the Android app** (0.2.0): change, create and delete text files with highlighting, line numbers, undo and a row of code keys, then commit on the branch or on a new one and open the pull request. Edits not committed stay on the phone as drafts, and a file changed by someone else in the meantime is never overwritten without asking.
- **The Android app updates itself** (0.2.0): when it opens it looks for a newer APK in the releases of ErvisioRepo on GitHub, says so, downloads it and hands it to Android's installer. Every release published on GitHub gets the signed APK from the workflow `release-android.yml`.

## [1.38.0] - 2026-12-22

### Added

- **A sidebar takes the place of the top bar.** Home, Notifications and My ToDo at the top; the open repository in a block of its own, always in the same place, with its sections one click away and the state of its latest run; then the pinned and the recent repositories, each with its build mark (green, red, or pulsing while a run is in progress). `B` reduces it to icons with labels; files, diffs and runs get the reduced sidebar by themselves, and the two choices are remembered separately. Under 1280 pixels the sidebar opens over the page. On phones there is one strip at the bottom, and menus come up from the bottom.
- **Switch repository with `R`** (or the arrows beside its name) and stay in the same section: from the Actions of one repository to the Actions of another. The list filters as you type, with pins, build marks and the repositories of every owner.
- **Ctrl+K (or `/`) finds everything**: pages, sections, repositories, files of the open repository, single settings, and commands such as "New release", "Run a workflow" or "Theme: Black".
- **More shortcuts**: `J` and `K` move through a list, and from one run, commit, release, issue or pull request to the next once it is open; `?` lists them all. The ones made of a single key can be turned off in Settings > Appearance.
- **Appearance**: a black theme for OLED screens, five accent colours, comfortable or compact density, centred or full page width, and how the sidebar behaves. They follow the account on every device. API: `accent`, `density`, `width`, `sidebarNav`, `sidebarReading`, `splitView` and `singleKeys` in `GET` and `PATCH /user/preferences`.
- **Hide the sections a repository does not use** (Settings > General > Visible sections): Actions, Releases, ToDo, Pull requests and Issues can leave the navigation, for everyone. Nothing is disabled: they stay under "Other sections" with the number of open items, in the search and at their address. API: `hiddenSections` on repositories and in `PATCH /repos/{owner}/{name}`.
- **Settings search finds single options**, in the settings of the account, of repositories, of organizations and of the instance, and takes you to the option.
- **New** also offers a pull request, a release, a file and "Run a workflow" inside a repository, and an invitation or a team inside an organization. The workflow can be chosen in the dialog.
- Runs, ToDo and notifications update by themselves while the tab is visible, through one event stream (over HTTP/2 or HTTP/3; otherwise they are read every 30 or 60 seconds). API: `GET /user/repos/runs-state` answers the latest run of up to 200 repositories, and `GET /user/events` takes `events=runs,todos,notifications` beside `refs`, which stays the default.
- **List and detail side by side.** `V` (or the button in the toolbar, or Settings > Appearance) puts the runs beside the open run and the commits beside the open commit, on windows at least 1000 pixels wide. `J` and `K` move through the list. It starts switched off, and the choice follows the account.
- **Search the runs of a repository** by title, branch, tag, commit or `#number`, while you type. API: `q` in `GET /repos/{owner}/{name}/actions/runs`.
- **The summary of a run draws its jobs on one time line**, so it is clear what waited for what and where the time went.
- **An empty repository helps to begin**: create the first file in the browser, import from another server, or copy the commands ready for a new folder or an existing one.
- **Keep me signed in**: a choice on the sign-in page, also for passkeys and external providers. On, the session lasts while it is used, up to 90 days (30 days without use); off, it ends with the browser, after 2 hours without use (`auth.session_temporary_timeout`) and in any case after 24 hours. Sessions already open stay signed in. API: `remember` in `POST /auth/login` and `POST /auth/mfa/passkey`, `remember=false` in the address of an external provider; leaving it out means yes, as before.
- **Trusted devices**: at the second factor step people can choose not to be asked for the code on that device for 30 days (`auth.trusted_device_ttl`, 0 switches it off). The password is always asked. A change of the password or of the second factors forgets them all; so can their owner in Settings > Sessions and an administrator in Admin > Users. API: `trustDevice` in the second factor endpoints, `/user/trusted-devices`, `DELETE /admin/users/{login}/trusted-devices`.
- **Sensitive changes ask who is there**: access tokens, SSH and GPG keys, email addresses, password, second factors, linked accounts, deleting or transferring a repository, deleting an organization, naming or inviting an owner, making a repository internal or public, creating, changing or installing an app, programs that ask to write, AI connections with destructive actions or Git access, a build cache kept for longer than 7 days, administration settings and runner registration need the password, a passkey or a code. A dialog over the page asks for it and the change goes on by itself, with nothing to type again. One answer, or the sign-in itself, is good for 15 minutes (`auth.confirm_ttl`). Access tokens, the command line, AI connections and apps are not asked. API: `403` with the code `confirmation_required`, `GET` and `POST /user/confirmation`.
- **Warnings before an access token expires**, 7 days and 1 day before, in the notifications and by email, with **Renew**: the same token gets its lifetime again and nothing has to change where it is used. Renew is also in Settings > Tokens. API: `POST /user/tokens/{id}/renew`, `GET` and `PUT /user/notices`, `accountNotices` in `GET /notifications/count`.
- **Settings > Sessions says which device it is**: "Chrome on Windows" with its icon, when it was active, this device first, a name of your choice, and the trusted devices. The name lasts as long as the session or the trust. API: `PATCH /user/sessions/{id}`, `name` and `remembered` in the sessions.
- **Agents can clone and push with Git, for an hour and one repository at a time.** With the new switch **Allow Git access** on (off for every connection until you turn it on), the `git_access` tool gives a temporary password for Git over HTTPS and LFS, with the commands to use it from the environment. It opens no other repository, page or API, and ends with its connection or when you change what the connection may do. What the connection may not do is refused in a push too: forced pushes, deletions and moved tags without destructive actions, commits that change workflow files without **Workflow files**. Each password and push is in the activity of the connection.
- **Several connections of the same app**, each with a name, its own permissions and repositories, and a duration (1 hour, 1 day, 30 days, no expiry). The consent page offers ready-made choices (Read only, Work on code, Everything I can do, As last time, Custom) or one of the connections you have; Settings > AI connections renames, changes, renews and removes them. An expired connection tells the agent where you can renew it, and goes on without signing in again.
- **Permissions from the chat**: a call refused for a missing permission or repository answers with a link that adds exactly that, with one click of yours; `request_access` asks in advance. The words of the agent are shown apart, as text nobody checked. Requests expire after a day, ten at most for each connection. API: `/user/connector-requests`.
- **`explain_run`** says why a workflow run failed in one call: failed steps with their error lines, the lines of the workflow, what changed since the last green run and similar failures.
- **`ship_change`** commits on a new branch and opens the pull request in one call, with the checks of `edit_files`.
- **`search_code` without a repository** searches all the repositories the connection covers, for up to 25 seconds per page.
- **`run_artifacts`** lists the artifacts of a run, reads the text files inside them and gives a download link. API: `GET /repos/{owner}/{name}/actions/artifacts/{id}/files` and `/file`.
- The AI connector offers resources (README, agent instructions, any file) and the prompts "Review a pull request", "Fix the failed run" and "Prepare a release" to the apps that show them.
- **Test** in Settings > AI connections tries a read of each area as the connection would and shows what works (`POST /user/connections/{id}/test`).
- **Builds start from where the last one ended.** Each runner keeps, on its own disk, what the jobs of a repository download and compile: Cargo, npm, Yarn, Bun, Go, pip, uv, Gradle, ccache, sccache and cargo-xwin, plus Rust's `target` folder, also with `actions/checkout`. It is on for every repository, workflows need no change, and it needs a runner from this version. In our trials the job of a small Rust service went from 117 to 6 seconds and the Go build of ErvisioRepo from 105 to 7; a job that is mostly `npm ci` on a fast network gained little. The code of the repository is always compiled again, so an old folder cannot change the result.
- **Repository settings > Actions > Build cache**: on or off, 1 to 7 days after the last use (7 by default), and more folders to keep. Only the staff of the instance (its administrators) can keep it longer or without a time limit. API: `GET`, `PUT` and `DELETE /repos/{owner}/{name}/actions/build-cache`.
- **Actions > Caches lists what each runner keeps**, with size, last use and the run that saved it. Maintainers delete an entry (`DELETE .../actions/build-cache/{runnerId}/{entry}`) or everything; a runner that is offline does it when it comes back.
- The top of each job says from which run its build cache came, or why it started without one (`buildCache` in `ActionsJob`). Admin > Runners shows the space used (`buildCache` in `ActionsRunner`).
- Settings for the space, in Admin > Settings > Actions: `actions.build_cache` (on), `actions.build_cache_repo_size` (20 GiB per repository on each runner) and `actions.build_cache_runner_size` (0: a quarter of the disk). When the disk is nearly full a runner removes more, never what a running job uses. `[build_cache]` in the runner configuration has `enabled` and `max_size`. A runner tries once whether Docker can mount the caches on its disk; where it cannot, jobs go on without and say why.
- A cache belongs to one repository. Every branch and pull request saves its own and starts from the default or base branch. Pull requests from forks only read, and get nothing while the repository is not public. A cancelled or killed job saves nothing. A job that deletes, moves or creates the folder of a tool itself (`rm -rf ~/.npm`) runs without the cache of that tool.

### Changed

- **Before the update, keep a copy of the database.** Version 1.37 cannot save the consent of an AI connection on a database that 1.38 has used, so going back needs the copy. The Docker updater makes one by itself in `backups/`; with the packages, dump it by hand.
- **Flat pages.** Code, Actions, commits, branches, search, ToDo, notifications, releases, organizations, repositories, issues, pull requests and runners share one layout: one toolbar with the search, the views and the main action, then rows on the page instead of boxes inside boxes. Repository lists show the state of the latest run. Searches answer while you type.
- **ToDo and notifications open beside the list** instead of inside it or in a separate preview; `Esc` closes the panel. A notification can be marked as read or archived from its row.
- **Files have their folder tree on the left edge**, already scrolled to the open file, and the file name, its actions and its last commit in one line above the code.
- **Diffs choose their layout by themselves**: side by side when there is room, one column otherwise. "Unified" and "Split" are still there and are kept.
- **Releases start from the downloads**: a button per platform under the title, yours first, then the files, the source and the checks.
- Runners show jobs, CPU, memory and disk in one row each.
- Signing out also clears from the browser the list of recently opened repositories, so the next person on the same computer does not see it.
- `GET /user/events` ends a stream after 30 minutes, so that rights are checked again. Browsers and other `EventSource` clients reconnect by themselves.
- Live streams (events, job logs, presence) end within half a minute when the session or token they were opened with ends, or its account is suspended: they went on, for a job log until the end of the job.
- **Settings have one menu**: the sections of the settings take the place of the navigation in the sidebar, with a way back and the other sections in a row of icons. Under 1000 pixels the menu is a select at the top of the page.
- Pin, Watch, Fork and Star are in the header of every page of a repository. Where a fork comes from is in the "About" column.
- The title of a page is in the header, and pages use the room beside the sidebar: a column of 1280 pixels, or the whole width for files, diffs and runs.
- The **OLED** theme is now **Black** and **Soft light** is **Light**. Stored preferences are converted, and clients that still send the old names keep working. `layout` in `/user/preferences` is accepted, ignored and always empty.
- Visitors without an account who open the home page land on Explore instead of the sign-in form.
- The list of your repositories is complete and counted beyond 100, also in the ToDo dialog and on the home page.
- `N` opens the quick ToDo dialog on the Code page too: the floating ToDo panel is gone, as the ToDo entry is always in sight.
- **After a few wrong passwords the website no longer makes people wait.** The browser proves by itself, in about a second while you type, that it is not a program trying passwords. The limits per account and per address still hold, so an attacker gets practically as many guesses a day as before (balanced: 1,397 instead of 1,394 on an account from one address, 12,868 instead of 12,865 from thousands of addresses; table in `docs/install.md`). Git over HTTPS and SSH, programs that use the REST API and browsers that cannot compute the proof wait as in 1.37. Admin > Authentication can go back to the waits (`auth.login_challenge = "wait"`). API: `POST /auth/login/proof` and `proof` in `POST /auth/login`.
- **Sessions last longer by default**: up to 90 days instead of 30, and 30 days without use instead of 14, unless the instance set its own values. This applies to the sessions already open too.
- Settings > Security no longer asks for the password at every single change, and the password change no longer has a field for the current one: the confirmation takes their place. The API still accepts the password or code in the request.
- `currentPassword` can be left out of `PUT /user/password` when the session was confirmed; accounts without a password need a recent sign-in to set the first one.
- **The "Workflow files" permission is now enforced.** Until now it was on the consent page but nothing checked it. Without it a connection cannot change `.github/workflows` and `.ervisio/workflows` with commits, edits, moves, merges, tags or pushes, merge workflow changes it made itself, or set an outside upstream for a repository; it can merge the changes of others. Existing connections with Code: Write or Repository settings: Write get it with the upgrade, so what works today goes on working; new ones follow the switch.
- Without destructive actions a connection can no longer drop the approval of an Actions environment, add people who may approve, or invite an owner of an organization.
- A tool that a connection may not use answers what is missing instead of "unknown tool". The tool list is 44.2 KB for 79 tools (it was 40.4 KB for 74).
- Administration > AI connectors counts users and connections apart.
- An auto-merge no longer goes through when a rename, or a line of `.gitattributes`, carries the changes of the pull request into a workflow file: that merge is left to a person.
- A job goes first to a free runner that has the build cache of its repository; the others wait for it 3 seconds at most.
- In the repository settings, **Caches** is now **Workflow caches**: the entries of `actions/cache`, which work as before and keep their own limits.

### Fixed

- Closing a dialog opened with a shortcut or from a menu gives the focus back to where it was.
- The history link of the file list had no name for screen readers on phones, and the status of users in Administration broke onto a second line.
- A damaged copy of the interface data in the browser no longer leaves the page empty.
- A repository that cannot be opened says why it may be so and leads back to your repositories.
- The Ervisio Console plugin refused 0 where it means "off", as in the log and artifact retention.
- A new password, a reset or an administrator's change also ends the sign-ins that were waiting for the second factor: they had been started with the old password.
- Authorizing an OAuth app that asks for no scope, or only for unknown ones, failed with an internal error.
- The consent page and the settings offered "Read" for Workflow files, which the server refused.
- **A push or fetch over HTTPS no longer fails now and then with "transfer closed with outstanding read data remaining".** The end of an answer was cut when Git had finished before the server noticed that its input had ended, more often on a busy machine.
- Cancelling a job in host mode on Linux and macOS stops the programs it started, not only the shell of the step.
- In the steps of a reusable workflow `inputs` was always empty, and a boolean input of a workflow started by hand was always false. Both work once the runner is updated.
- Runs with many short jobs could leave every runner idle for up to 25 seconds with jobs still in the queue: a runner that asked while another job of the run was ending found nothing.
- A runner could keep alive, in its reports, jobs that were not its own.
- A cancelled job whose runner disappears ends as cancelled, not as failed, and is not queued again.
- `container.docker_host` in the runner configuration was ignored.
- The page of an earlier attempt of a run showed the badge of the latest one.
- On phones the caches page could be scrolled sideways.
- **Leaving a page with text that is not saved asks first**: the file editor, a new issue, a release and a comment lost it without a word. The settings already asked.
- The notes of a ToDo opened from the Kanban or from the page of an organization were lost when its window was closed with Esc.
- The list of the jobs of a run shows the failed ones in red, and on phones the open job is always in sight.
- The name of a reviewer was cut to one letter, or to none, beside a pull request, and long labels were cut without dots.
- On phones the page of an issue says whether it is open or closed without opening the details.

## [1.37.0] - 2026-12-22

### Added

- **Sign-in protection you can choose and see**: Admin > Authentication groups its settings (sign-in protection, sessions, passwords, two-factor, links) with plain labels, presets (Relaxed, Balanced, Strict, Custom, Off) and a readable preview of the waits. **Waiting now** lists the accounts and addresses slowed down on the website, over Git HTTPS and over SSH, with the last mistake (start of a token, SSH key fingerprint, client program, never a secret), the time left and an **Unlock** button. Locks and unlocks are audited (`auth.locked`, `admin.auth_unlocked`). API: `GET /admin/sign-in`, `DELETE /admin/sign-in/locks/{id}`. New settings `auth.login_protection` (on) and `auth.login_free_failures_account_all` (100).
- **Account recovery without email**: an administrator can create a one-time password reset link and mark an address as verified (Admin > Users; `POST /admin/users/{login}/reset-link`, `POST /admin/users/{login}/verify-email`). On the server, `ervisio-repo user reset-password | unlock | reset-2fa | make-admin | verify-email` works also when nobody can sign in; a running server applies it at once.
- **Sign in again without losing the page**: when a session expires, a dialog over the page asks for the password (or passkey, and the second factor) and repeats the action that failed. What you were writing stays, also in the web editor, on private repositories and in other tabs, which go on by themselves. A server error in a background refresh no longer replaces a repository, organization or settings page.
- **Re-run only what failed**: a finished run has **Re-run failed jobs**, and each job **Re-run job**. Only those jobs and the ones that need them run again; the others are carried over with their outputs, artifacts and log. Also `POST /repos/{owner}/{name}/actions/runs/{runId}/rerun-failed`, `POST .../actions/jobs/{jobId}/rerun`, `failed_only` and `job_id` in the `rerun` tool of the AI connector and, in `/api/v3`, `rerun-failed-jobs` (it answered 422) and `jobs/{id}/rerun`, so `gh run rerun --failed` works. The run page has an attempt menu to read earlier attempts.
- **Why a job waits**: the run page says that no runner has the labels (and which one is missing), that every runner is busy (with the place in the queue), that the runners are offline, or that another job holds the concurrency group or the `max-parallel` slot, with a link to it. Finished jobs show how long they waited (`wait` and `queuedAt` in `ActionsJob`, `wait` in `ActionsRun`, also in the answers of `get_run` and `wait_run`). A job held by its concurrency group no longer reads "Waiting for approval".
- **Artifacts and job summaries on the run page**: size, expiry, download and delete of each artifact (`GET .../actions/runs/{runId}/artifacts`, `GET .../actions/artifacts/{id}/download`, `DELETE .../actions/artifacts/{id}`), and what the steps write to `GITHUB_STEP_SUMMARY`, thrown away before, as sanitised Markdown up to 1 MiB per step and 8 MiB per job (`GET .../actions/runs/{runId}/summaries`; needs a runner of this version).
- **Automatic runner updates** (`actions.runner_auto_update`, on by default, Admin > Settings > Actions): idle instance runners follow the version of the server, one at a time, and the next only after the previous is back. Left out are runners pinned with ⋯ > **Keep this version**, versions that already failed on that runner, and Windows runners. Runners that cannot update themselves (older than 1.16) show **Needs manual update** with the command to copy. `install.sh --upgrade` points out the old limits of 2 CPUs and 4 GB per job, and `install.ps1` upgrades a registered host-mode runner without asking for Docker.
- **Invalid workflow files are visible**: a push with a workflow file that cannot be read creates a failed run and a failed commit status with the message and a link to the line, instead of nothing at all. That includes files that are not UTF-8 text (PowerShell writes UTF-16 with `>`), empty or over 512 KiB.
- **Job log retention** (`actions.log_retention`, 90 days by default, 0 keeps them): job logs no longer follow `actions.unreleased_retention`, which now covers artifacts only.
- **Agents read code with far fewer calls.** The AI connector has `repo_overview` (details, languages, directories, README, agent instructions, latest runs and release in one call), `read_files` (up to 20 files or line ranges at once) and a recursive `list_tree` with glob and depth; `search_code` takes a glob (`*.{ts,tsx},!vendor`), context lines and an offset. The REST API has the matching `GET /repos/{owner}/{name}/tree/files` and `GET /repos/{owner}/{name}/blobs`.
- **Agents change a piece of a file instead of rewriting it.** `edit_files` replaces exact text, checked against the blob sha, and moves files and directories, all in one commit; `write_files` and `edit_files` return the new sha of each file. `POST /repos/{owner}/{name}/commits` accepts the operations `edit` and `move`.
- **Agents wait for a run instead of polling it**: `wait_run` answers when a run ends or a job fails, up to 55 seconds per call, with the failed steps and their last error lines (`GET .../actions/runs/{runId}/wait`). `get_run` reports the same failures.
- **Branches and tags can be created and deleted** through `POST /repos/{owner}/{name}/branches` and `/tags` and `DELETE .../branches/{branch}` and `.../tags/{tag}`, with protection rules and events as for a push, and through the tools `create_ref` and `delete_ref`.
- Pull request tools: `get_pull` can include checks, reviews, line comment threads, commits and files; `review_thread` replies to a thread, resolves or reopens it; `update_pull` brings the head branch up to date with its base.
- `read_file` returns PNG, JPEG, GIF and WebP images up to 2 MiB as images, also from Git LFS.
- **Settings › AI connections shows what each connection does**: its recent calls with tool, repository and outcome, and how much of its hourly limit it uses. The connector settings have their own section in Administration › Settings › AI connections, with the new `mcp.calls_per_hour`.
- **GitHub style addresses**: links written for GitHub open the right page when only the host changes: `/blob/<ref>/<path>`, `/tree`, `/blame`, `/edit` and `/commits` (branch names may contain slashes or be written in full as `refs/heads/main`, `#L10` is kept), `/pull/N` with its tabs, `/compare/a...b`, `/releases/latest`, `/actions/workflows/<file>`, `/labels/<name>`, `/<organization>`. `/raw/<ref>/<path>`, `/archive/<ref>.zip` or `.tar.gz`, `/releases/download/<tag>/<file>`, `/releases/latest/download/<file>` and `/pull/N.diff` or `.patch` answer the file, also after the repository was renamed. Listed in `docs/api-v3.md`.
- **Documents of a repository in tabs**: README, CHANGELOG, LICENSE, CLAUDE.md and AGENTS.md, the ones that exist, under the file list.
- **"Go to file" finds every file**: `t` works on all pages of a repository and searches the whole branch, with fuzzy matching (`GET /api/v1/repos/{owner}/{name}/files`).
- **Link previews**: public repositories, releases and profiles send their own title, description, canonical address and Open Graph tags. What a signed-out visitor cannot see never appears there.
- The browser tab says what the page shows (issue, pull request, commit, file, release; a workflow run with its state), and there is a "Skip to content" link.
- Passkeys are suggested inside the user name field in the browsers that support it.
- A warning on the administration pages when a reverse proxy on a private address forwards visitors without being trusted, with a button that trusts it.
- Push payloads (webhooks and `github.event`) list the newest 20 commits with their files, `head_commit` and `forced`.
- API: errors carry a stable `code` (`invalid_credentials`, `otp_invalid`, `session_expired`...) in `application/problem+json`, which the web interface translates; `GET /meta` returns `mailEnabled`, `passwordMinLength` and `passwordMaxBytes`; answers to browsers carry `X-Session: active` or `none`; `GET /repos/{owner}/{name}/tree/levels` (every directory down to a path in one call) and `GET /repos/{owner}/{name}/refs/split` (tells the ref from the path); `pull` on issues; `from`, `to`, `reviewer` and `detail` on timeline events; `?s=48|96|192` on `/avatars/<hash>.png`.

### Changed

- **The longest wait after wrong passwords is now 2 minutes instead of 15**, unless the instance set its own value (`auth.login_backoff_max`). Two-factor codes keep a limit of their own whatever the choice: at most 5 wrong codes, then waits up to 15 minutes.
- **The `auth.*` settings apply as soon as they are saved**, without a restart: limits, session lifetimes (a shorter maximum also ends open sessions), password length, two-factor policy, link and token lifetimes.
- Wrong passwords count per account and address (IPv6 by /64 network), with a much higher limit per account from every address: a stranger can no longer keep the owner out. Mistakes fade with time and a good sign-in lowers the count of the address. Wrong passwords typed in Settings count the same way.
- `setup.sh`, `setup.bat`, new deb/rpm installs and `ervisio-repo caddy setup` (new `--config` option) set `server.trusted_proxies`. Re-running `./setup.sh` adds it to an older `config.toml`. `deploy/install.sh` keeps an edited `/etc/ervisio-repo/config.toml` without asking.
- `POST /auth/password/reset` and `POST /auth/email/resend` answer 409 `mail_disabled` when the instance does not send email, instead of accepting a request nobody would receive; the page says to ask an administrator.
- Rate limits show a live countdown; authentication codes can be pasted as "123 456" and are sent at the sixth digit; registration and password pages state the minimum length.
- **Pages load faster.** Each page downloads only its own script and one language: scripts and styles of a first visit went from 528 KB to about 255-300 KB on most pages (350 KB for a source file). The server announces the scripts and the first data of a page in the HTML, and sends assets already compressed (Brotli, or gzip on plain HTTP).
- **The README is flat**, without a frame, and close to the top: the repository page shows 12 files and folders, with "Show all" for the rest. Files appear at once; their last commits follow.
- **The Foglio and Corsie layouts are gone.** Everyone uses the Console. Stored preferences, `ui.default_layout` in configuration files and API clients that still send the old values keep working and mean `console`.
- The repository header with Pin, Watch, Fork and Star is only on the Code page, no longer on Actions and Releases. The blue button is called "Clone". The floating ToDo pill shows only where the ToDo tab is out of sight, as on phones; `N` still opens the panel.
- The side by side diff gives half the width to each side and wraps long lines, so the new code is always visible. Files over 1,500 rows are shown unified. Large commits and pull requests scroll and open without freezing: files outside the window are not drawn.
- Going back to a page or to the tab within 30 seconds no longer downloads everything again, and commits are kept as they never change. A comment, an edit or a label change is on screen as soon as the server has saved it. Avatars are sent in the size they are shown.
- An address with nothing behind it, or that the visitor may not see, answers 404 instead of 200 (the page is the same in both cases).
- **The job log opens on the error**: a failed step opens at its end, however long the log is. The output of the runner before and after the steps is in "Set up job" and "Complete job", `::group::` blocks are folded, `::error`, `::warning` and `::notice` stand out, terminal colours are shown, every line has a link that keeps pointing at its job and attempt (`#L123`), and search covers the whole log on the server (`logs?q=`). A deleted log, a log still loading and a step without output are told apart.
- Runs without a title of their own (pushes, manual and scheduled runs) use the subject of their commit instead of the workflow name, and the run list shows the short commit id.
- **Job images are prepared in the background**: the runner builds them when it starts and refreshes them once a day while no job runs, and jobs use the image that is there. The daily prune spares the images of the runner's labels and the ones used by a job in the last 7 days. (Run `install.sh --upgrade` once to get the new prune script.)
- Event delivery and the Actions reports, and the bulk storage work (replication, compaction, collections, imports), have job queues of their own, so that long storage jobs never delay the start of a workflow.
- **Answers of the AI connector are lighter.** Code, patches and logs arrive as plain text after a short header instead of escaped JSON, in pages of about 48 KiB that name the argument of the next one; other tools return structured content too. A patch is exactly what Git writes and can be read to the end whatever its size. The tool list is smaller (40.4 KB for 74 tools, it was 44.2 KB for 67), and clients may keep it for five minutes.
- A connection may make 10,000 calls per hour, adjustable, instead of a fixed 1,800, so several agents can share it.
- Unknown arguments of a tool are refused with a suggestion instead of being ignored, and common other names (`offset`/`limit`, `perPage`, `owner` with `repo`, `pull_number`...) are accepted. What a tool creates or opens (repository, commit, issue, pull request, run, release) comes with the link to its web page.
- Commits of many files from the API, the web editor and the connector are much faster: the tree is built once (100 files went from about 4.1 s to 0.3 s on a test machine).

### Fixed

- **A bad credential no longer locks everyone behind its address**: the website, Git over HTTPS/LFS and SSH have separate counters, and a valid token, Actions job token, SSH key or passkey is never refused because of its address. CI checkouts no longer wait for the lock left by another client. The same dead token retried by a program counts once; an expired token, or one issued for an AI connector, says so and does not count.
- **Jobs start at once**: an idle runner noticed most jobs only when its poll expired, up to 25 s later, again at every `needs` level; it is now woken for every job that becomes available, also when a `max-parallel` or concurrency slot frees up. Runners of this version no longer pause between two polls.
- **A lost machine no longer fails the job**: a job whose runner disappears, or cannot start it because Docker is down or the image cannot be downloaded, is queued again once, on another runner first. Never for jobs with an environment or with write access to contents or packages. After a restart of the server the runners get time to come back before their jobs count as lost, and a runner waits up to 5 minutes for the server to deliver the result of a job.
- **An AI app is no longer disconnected when two of its sessions refresh together or an answer is lost.** A used refresh token keeps working for a minute. If it comes back later, only the sign-in it belongs to is revoked: the connection keeps its permissions and shows "Reconnect needed".
- **The "destructive actions" switch of an AI connection now covers every way to delete.** With the switch off a connection could still delete a branch by merging with `delete_branch` (or by enabling auto-merge with it), delete files through the commit endpoints and drop ToDo items and categories by replacing the list. These are refused now, as is rebasing a pull request branch.
- `set_branch_protection` keeps the settings it is not given: before, it silently reset them. Weakening a branch protection or tag rule, also with a more specific rule that takes over, needs the destructive switch.
- **Merging a pull request right after a push no longer leaves the last commits out.** The merge used the head recorded before the push and closed the pull request without them, and the head branch was not deleted; agents that edit and then merge hit this almost every time.
- **`git push --delete` works**: a push that only deletes branches or tags was always refused with "push quarantine missing".
- Parallel attempts could test more passwords than allowed and jump straight to the longest wait.
- Resetting or changing a forgotten password lifts every lock of the account.
- An SSH connection refused after many unknown keys, or with a user other than `git`, tells the client why.
- A wrong two-factor code, a refused passkey and an expired session no longer say "Wrong username or password"; an expired two-factor step goes back to the password.
- After signing in you return to the page you came from, also through registration, password reset and failed external sign-ins; Back no longer shows the sign-in form, and signed-in users skip it.
- Starting a passkey sign-in is no longer limited to 20 per hour per address.
- `auth.require_2fa` is a choice in the web admin instead of a free text field.
- **`max-parallel` is respected**: runners that asked for work at the same instant started more jobs than allowed.
- **Commit statuses stuck on "pending"**: Actions wrote a status every few seconds, and after 1000 of them the final result was refused. Overlapping reports also made extra check runs that stayed queued, hid the real result on pull requests and could hold a merge. Statuses and check runs are written only when something changes, a final state always lands, and the upgrade removes the duplicates and corrects the finished runs left pending.
- **Re-running a workflow with artifacts** failed with 409 "an artifact with this name already exists": artifacts now belong to the attempt, and the newest one wins.
- A burst of more than 5,000 log lines, or a NUL byte in the output, made the server refuse the rest of the log. A job output that is not valid UTF-8 or holds a NUL byte lost the result of the whole job.
- An event delivered twice no longer starts its workflows twice, and a workflow that cannot be started no longer holds back the others of the same push.
- The summary view of a run went on showing its jobs as running after the run had ended.
- Actions pinned to a full commit id are not fetched again in every job, and when GitHub cannot be reached the copy on the runner is used.
- A matrix combination that could not be planned (for example without `runs-on`) was planned again as the whole matrix, or, for a reusable workflow, ignored; it now fails on its own.
- The page of a job linked from check runs and the GitHub API (`/actions/runs/{id}/jobs/{job}`) did not exist.
- `get_job_log` returned the start of long logs, without status and conclusion. It now returns the end, the steps, one step, a range of lines or the lines that match a pattern, and the failed steps of a whole run.
- `read_file` reported text files over 1 MiB as binary and could not read their lines.
- The tools on a repository that was renamed keep their page, filters and line range, and can search its job logs.
- AI apps that listen on a random loopback port, or that do not send `resource`, can connect.
- **Reloading or sharing a release page** (`/releases/tag/v1.36.0`), or any address that ends like a file name such as a repository called `some.js`, no longer answers "404 page not found".
- Notification e-mails about pull requests link to the pull request. The addresses in webhooks, `/api/v3` and GraphQL that led to missing pages now work; the `compare` address of a push that creates or deletes a branch or tag is the commit.
- A missing issue, pull request or run says so at once instead of loading for 7 seconds, and a file that does not exist on a branch says so in your language instead of showing the raw error of the server.
- Unknown addresses and pages that fail to load show a translated page with a way out. After an upgrade, a tab left open reloads by itself when it needs a script of the old release.
- The text of the README and other rules of the code pages were overridden by the kit because of the order of the style sheets.
- On phones the home page no longer scrolls sideways when you have several repositories, the buttons of the top bar reach the right edge, and the current tab of a repository, and of a pull request, is visible.
- Pull requests highlight one tab only, and their timeline says "pushed 3 times, see the changes" instead of `head_updated`.
- The language of the page is declared to screen readers, and small grey, green and amber text has enough contrast.
- The `.patch` of a pull request in `/api/v3` lists the commits oldest first, so `git am` can apply it.

## [1.36.0] - 2026-12-15

### Added

- **OAuth server for AI connectors** (MCP connector, phases M1–M2 of `docs/MCP-PLAN.md`, backend only): discovery at `/.well-known/oauth-protected-resource[/mcp]` (RFC 9728) and `/.well-known/oauth-authorization-server` (RFC 8414); dynamic client registration at `POST /oauth/register` (RFC 7591, public clients only, https or loopback redirect URIs, rate-limited per IP); `GET /oauth/authorize` with PKCE S256 and `resource=<base>/mcp` required, which sends the browser to the consent page `/oauth/consent`; `POST /oauth/token` (authorization code and refresh token; access tokens last one hour, refresh tokens rotate on every use and a reused one revokes the connection); `POST /oauth/revoke` (RFC 7009). Connector tokens are only valid for `/mcp`: the REST API, the GitHub-compatible API and Git refuse them. The GitHub-style `/login/oauth/*` endpoints are unchanged.
- **Connector grants**: the consent API (`GET/POST /api/v1/user/connector-consent`) records per-area permissions (repository permissions plus profile, notifications, ToDo, organizations and admin for instance admins), all repositories or selected repositories and owners (future repositories of a selected owner included), and a destructive flag, off by default, required for every `DELETE` and for deleting, transferring or changing the visibility of a repository. `GET/PATCH/DELETE /api/v1/user/connections[/{id}]` manage the connections; `GET/DELETE /api/v1/admin/connectors[/{clientId}]` list and remove registered clients. Grants, registrations and revocations are audited. New settings `mcp.enabled` and `mcp.dynamic_registration` (both on by default). Clients never used are removed after 30 days.
- **MCP server** at `/mcp` (phases M3–M4 of `docs/MCP-PLAN.md`): Streamable HTTP in stateless mode with the official Go SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1), behind the connector token (401 with the RFC 9728 `resource_metadata` challenge). 67 tools covering account, organizations, repositories, code, branches, issues, pull requests, Actions, releases and admin, plus `api_request` on `/api/v1` with a fixed allowlist (no credentials, account security, secret values, webhooks, downloads or streams; `DELETE` needs the destructive flag). Tools run their REST calls in-process with the connector principal, so authorization, validation and audit stay those of the REST API; `tools/list` only shows what the grant allows, with `readOnlyHint`/`destructiveHint`/`idempotentHint`. User-wide lists (repositories, searches, notifications, ToDo) are filtered by the repositories the connection covers. Output limits (file content 256 KiB, last 2000 log lines, paginated lists), a rate limit per connection and a `connector.tool` audit event per call (tool, repository, outcome; no arguments or content). Off with `mcp.enabled = false`.
- **AI connector pages**: the consent page `/oauth/consent` (client with an «unverified» badge and its redirect host, per-area permission matrix, all or selected repositories and organizations, destructive actions switch off by default), Settings › AI connections to edit or revoke a connection, and Admin › AI connectors to list and remove registered clients. User guide in English and Italian: `docs/connectors.md`, `docs/connectors.it.md`.
- `POST /api/v1/repos/{owner}/{name}/commits` creates, replaces or deletes several files in one commit (`write` creates or replaces).

### Changed

- Access tokens with the matching scope are now accepted by `PATCH /user/profile`, `GET /orgs`, `GET /orgs/{org}`, `GET /orgs/{org}/members`, `POST /orgs/{org}/invites`, `DELETE /orgs/{org}/members/{username}` and `PATCH /orgs/{org}/todo/items/{itemId}` (`user:read`/`user:write`), and `GET /admin/overview` and `GET /admin/users` (`admin`).

## [1.35.2] - 2026-12-09

### Fixed

- Organization profiles are visible without a membership or account. The profile only lists repositories the viewer can access; member-only sections and settings remain protected.
- Explore only highlights the selected tab instead of always highlighting Repositories.
- Form fields in repository creation and other dialogs remain visible without hovering.

## [1.35.1] - 2026-12-09

### Fixed

- The personal dashboard lists and counts failed workflow runs only for repositories you own or can access through collaboration or organization membership. Public visibility alone no longer includes a repository.
- An organization page stops loading as soon as the server says it is missing or inaccessible, and links back to your organizations without retrying.

## [1.35.0] - 2026-12-09

### Added

- **macOS jobs on Linux runners**: Linux runners with Docker also take the jobs of GitHub's macOS runners (`macos-latest`, `macos-26`, `macos-15`, `macos-14`, `macos-13`, `macos-15-intel`, `macos-latest-xlarge`, `macos-latest-large`) and run them in a container that builds for macOS by default: cargo and maturin target `aarch64-apple-darwin` (`x86_64-apple-darwin` for the Intel names) and link with zig through cargo-zigbuild, the cc crate and Go (`GOOS=darwin`) follow, and `lipo`, `otool`, `install_name_tool` and `rcodesign` handle Mach-O files. The image is built once per machine (a few minutes, about 1.5 GB). Steps that run what the job built (`cargo test`, `go test`, the macOS wheel) fail with an error that says why, and Apple frameworks cannot be linked without Apple's SDK; `runner.os` stays `Linux` and `ERVISIO_MACOS_TARGET` holds the target. `container.macos = false` turns it off. Details in `deploy/runner-images/README.md`.

## [1.34.0] - 2026-12-09

### Added

- **Runner jobs get GitHub's system libraries**: `ervisio-runner` builds once per machine, from each label image, a local image with about 200 packages of GitHub's hosted Ubuntu images (OpenGL/EGL, X11 and XCB, GTK, Xvfb, fonts, libfuse2 for AppImage, cmake, ninja, clang, the common `-dev` libraries) and runs the job in it. Jobs no longer fail on `libGL.so.1: cannot open shared object file` and the like. 2-3 minutes and about 1 GB the first time; `container.extend_image = false` turns it off; if the build fails the job runs in the base image and its log says why.
- **Queue time limit**: a job no runner picks up within `actions.max_queue_time` (default 24 h, as on GitHub; 0 turns it off, editable in Admin > Settings) fails with a log line naming the labels nobody serves. Jobs asking for labels no runner has (for example `macos-latest` without a Mac runner) no longer keep their run in progress forever.
- **GitHub API for self-hosted runners**: `GET /repos/{owner}/{repo}/actions/runners`, `GET /orgs/{org}/actions/runners`, the single runner, `DELETE` and `POST .../runners/registration-token` under `/api/v3`, so `gh`, `eg` and octokit scripts can list and manage runners.
- New Windows runners also get the `windows-latest` label, new macOS runners `macos-latest`, new arm64 Linux runners `ubuntu-24.04-arm` and `ubuntu-22.04-arm`.

### Changed

- New runner configurations default to `cpus = "auto"` and `memory = "auto"`: a job gets the whole machine as on GitHub (no CPU limit, the memory less 1 GiB or an eighth for the runner and Docker) instead of 2 CPUs and 4 GB, which killed large Go, Rust and Gradle builds. Existing configurations keep their values; set `auto` there to switch.

### Fixed

- **Parallel jobs breaking each other's tools**: each runner slot now has its own tool cache. `actions/setup-go` (and the other setup actions) delete and rewrite a tool while caching it, so a job of another slot using the same version lost files mid-build (`package crypto/mlkem is not in std`).
- **`shell: bash` on Windows runners** finds Git Bash (next to the `git` on PATH or in the usual install folders) when `bash` is not on PATH or is WSL's launcher, as on GitHub's Windows images; composite actions such as `dtolnay/rust-toolchain` failed with `Cannot find: bash in PATH`. `shell: pwsh` falls back to Windows PowerShell when PowerShell 7 is not installed.
- Calls to ErvisioRepo's own `/api/v1` made with a job token (`GITHUB_TOKEN`) reach that API again: they were all rewritten to the GitHub-compatible `/api/v3`, so for example `POST /api/v1/repos/{owner}/{repo}/releases` with `tag` answered 422 "tag_name is required". The rewrite now applies only to jobs of runners older than 1.14.2, whose act sends GitHub API calls to `/api/v1`.
- The release image workflow logs in to ghcr.io with the `GHCR_TOKEN` secret and `GHCR_USER` variable when they exist, since the job token of ErvisioRepo cannot push there.

## [1.33.0] - 2026-12-08

### Added

- **Media in diffs**: commits, compare and pull request files show the old and new version of images, audio, video and PDF files side by side (Git LFS objects included); SVG files have a Code / Preview switch.
- **SVG and PDF previews** on file pages. SVG is drawn as an image, so its scripts never run; PDF uses the browser's viewer, with a link to open the file where the browser has none.
- **Floating ToDo dock on the repository code page** (Console layout): a pill at the bottom right shows the open and late items of the repository list and opens a small panel (a bottom sheet on phones) to add items with `@user !high tomorrow`, check them off and jump to the full list. `N` opens it, `Escape` closes it, and it remembers whether it was open.
- **Copy button on code blocks**: every code block rendered from Markdown (READMEs, file preview, issue and pull request comments, release notes, update notes) has a copy button in its top-right corner, shown on hover or keyboard focus and always on touch screens.

### Changed

- **New home page, repositories first**: a greeting with a one-line summary of what is waiting (each figure is a link), a strip with the contributions of the last 20 weeks and a large "Jump to repository" field; pinned repositories as cards with activity sparkline (the latest updated ones when nothing is pinned) and recent ones as chips; three columns for reviews and mentions, your work (due ToDo items, assigned issues, your pull requests) and what to keep an eye on (failed runs of the last 7 days, plus runners, jobs and storage for administrators); activity grouped by day. Someone with no repository and nothing pending gets first steps, push commands and the popular repositories instead.

### Fixed

- Long lines in the code blocks of release notes scroll inside the block instead of overflowing it.

## [1.32.1] - 2026-12-08

### Added

- `ervisio-repo lfs relink --all | <owner>/<repo> [--dry-run]`: makes repositories reference again the stored Git LFS objects their pointers name and no repository references, the links the LFS GC dropped (see Fixed). Objects referenced by other repositories are left to a normal upload. Run it once after upgrading, before the unreferenced content is old enough for the GC to delete it (14 days after its last storage change).

### Fixed

- **Git journal on Hetzner Object Storage (Ceph RGW)**: the manifest compare-and-swap always failed with 412, because Ceph compares `If-Match` without the quotes HTTP puts around the ETag. No push reached the journal after the git primary moved there, and every retry uploaded a new pack that nothing referenced, so the bucket and its replicas grew by hundreds of GB. The S3 driver now checks the current ETag first and, when a write is refused although the ETag still matches, retries once with the bare ETag and keeps using the form that worked.
- Git journal: a flush that loses the manifest compare-and-swap reuses the pack it uploaded instead of packing and uploading a new one.
- Git journal jobs no longer pile up: at most one sweep sync per repository and one sweep and GC job wait in the queue (tens of thousands of them blocked webhooks, Actions reports and replication).
- Git journal sync, compaction, maintenance and GC jobs get time limits that fit their work (2 h, 6 h, 4 h, 2 h) instead of River's one minute, which cut short the compaction of any large repository and the GC of a long journal; the GC deletes 8 objects at a time.
- **Git LFS downloads failing with 404 "object does not exist"**: the LFS GC did not see the pointers in a repository (`git cat-file` looked up the whole `rev-list` line, path included), so it dropped every object link 14 days after the upload and would have deleted the content 14 days later. The scan reads the object ids correctly, and a scan that finds no pointer in a repository with LFS objects now leaves the repository alone.

## [1.32.0] - 2026-12-04

### Added

- **Runner labels set by the admin**: Admin > Runners > ⋯ > Edit labels sets custom labels on an instance runner (for example `emulator`), kept across restarts and matched like the labels the runner declares. API: `PUT /admin/actions/runners/{runnerId}/labels`; audit action `actions.runner_labels_set`. Migration 00630.
- **Automatic runner labels** from the latest resource report: `size-small`, `size-medium`, `size-large`, `size-xlarge` (each size the machine reaches in CPUs and memory), `gpu` and `kvm` (job containers get `/dev/kvm`; runner.proto `RunnerMetrics.kvm`). `ActionsRunner` gains `customLabels` and `autoLabels`.
- `ervisio-runner`: a job matched through a label the runner does not declare runs on its first Docker label or, on a runner with only host labels (Windows), on the host.

## [1.31.1] - 2026-12-04

### Fixed

- A job that a runner stops at its `timeout-minutes` now ends as **timed out** (clock icon, "Timed out after …") instead of failed: the runner protocol has no timed out result, so the server recognises a failure reported after the whole timeout.
- `ervisio-runner`: when a job reaches its timeout, an error row in the log of the running step says so before the errors of the step cut short (such as `docker.sock … context deadline exceeded`).
- `ervisio-runner`: job containers get an open files limit of 65536 (`container.nofile`, as on GitHub-hosted runners). Docker 25 and later give containers a soft limit of 1024, which made the zig linker (cargo-zigbuild) fail with `ProcessFdQuotaExceeded`.
- `ervisio-runner`: `/dev/kvm` is passed to job containers when the machine has it and Docker runs locally (`container.kvm`, on by default), so Android emulators can use hardware acceleration as on GitHub-hosted runners.

## [1.31.0] - 2026-12-04

### Added

- **AWS CodeBuild as a reserve of runners** (Admin > Runners > AWS CodeBuild): when a queued job waits longer than a set time (default 120 s) for a self-hosted runner and all its `runs-on` labels are among the overflow labels, or when it asks for `runs-on: codebuild` / `codebuild-<size>` (small, medium, large, xlarge, 2xlarge), the server starts one CodeBuild build that runs an ephemeral `ervisio-runner` bound to that job only. Builds whose job went to another runner or was cancelled are stopped, failed starts are retried once, parallel builds are capped, and the latest builds are listed with a link to the AWS console. Setup in the install guide. API: `GET`/`PUT`/`DELETE /admin/actions/codebuild`, `POST /admin/actions/codebuild/test`, `GET /admin/actions/codebuild/builds`.
- `ervisio-runner`: `ERVISIO_RUNNER_IDLE_SHUTDOWN` sets `runner.idle_shutdown` in the generated configuration; an ephemeral runner that gets no job within it exits.

### Fixed

- `ervisio-runner` builds for Windows again (`internal/sys` used Unix-only process groups), so `/runner/install.ps1` has a binary to download. On Windows a cancelled command is killed without its child processes.

## [1.30.0] - 2026-12-04

### Added

- ToDo items carry a status (to do, in progress, done), an assignee, a due day, a priority, Markdown notes and up to 8 links to issues, pull requests, branches or commits; the server keeps who created and completed each one and when.
- **ToDo** tab in repositories (`/owner/name/todo`) with the open count, shown only to people who can open the list: list or Kanban, tabs Open · Mine · Overdue · Done, category filter, quick add line, inline detail, drag and drop to reorder or change status, and keyboard moves in the row menu.
- **My ToDo** (`/todo`, in the site menu): what is assigned to you, and what you wrote for nobody, across every list you can open, grouped by repository or organization.
- Quick add from anywhere with `N` or **New ▸ New ToDo**: title and list, with `@user`, `!high`/`!medium`/`!low` and a day (today, tomorrow, `YYYY-MM-DD`, `DD/MM`) understood in the title.
- API: `POST /repos/{owner}/{name}/todo/items`, `PATCH` and `DELETE /repos/{owner}/{name}/todo/items/{itemId}`, `GET /repos/{owner}/{name}/todo/people` and the same under `/orgs/{org}/todo`; `GET /user/todos?state=open|done|all`; `Repo.openTodoCount` from `GET /repos/{owner}/{name}`. `TodoItem` gains `status`, `assigneeId`/`assignee`, `due`, `priority`, `notes`, `links`, `createdBy`, `createdAt`, `updatedAt`.

### Changed

- The ToDo button and dialog in the Code toolbar are replaced by the repository tab; the organization panel uses the same compact rows and opens the detail in a dialog.
- A whole-list `PUT` whose items have no `status` (older clients) keeps the stored status, assignee, due day, priority, notes and links of each item and changes only title, completion and category.
- `todo` is a reserved name for new users and organizations.

## [1.29.0] - 2026-12-04

### Changed

- Release pages redesigned around platforms and file types. The list opens on the latest release with a **Quick download** card (a button for the visitor's platform, the preferred file of the other platforms, or "not available"), then section links, the files grouped by macOS, Windows, Linux and Other with the extension as a coloured label, names truncated in the middle so the extension stays visible, architecture, size, downloads and a short SHA256 with copy, and **Copy SHA256SUMS**. **Source code** (archives, browse at the tag, `git clone --branch` command) and **Verification** (checksum and signature files, `shasum` command when a SHA256SUMS file is attached) have their own sections; the previous releases show their file types and a ⋯ menu with Edit and Delete for writers. A release page has the same shape, with a breadcrumb, a notice and link when a newer latest release exists, and the subscribe, edit, delete and upload actions.

## [1.28.0] - 2026-12-04

### Added

- Actions build caches can be deleted per repository. **Actions > Caches** (in the workflow sidebar, for maintainers and admins) and **Settings > Actions > Caches** list the actions/cache entries with key, branch, size and last use, filter them by key and branch, sort them, and delete one entry or all of them after a confirmation.
- API: `GET /repos/{owner}/{name}/actions/caches` (filters `key`, `ref`, `sort`, `direction`, with the usage, limit and refs of the repository), `DELETE /repos/{owner}/{name}/actions/caches` (exact `key` and/or `ref`, or `all=true`) and `DELETE /repos/{owner}/{name}/actions/caches/{cacheId}`, for maintainers and admins. Deleting frees the stored objects at once, the repository sizes drop accordingly, and each deletion is recorded in the audit log (`actions.cache_deleted`, `actions.caches_deleted`). The GitHub-compatible `/api/v3` gains `GET /repos/{owner}/{repo}/actions/caches`, `DELETE /repos/{owner}/{repo}/actions/caches?key=&ref=`, `DELETE /repos/{owner}/{repo}/actions/caches/{cache_id}` and `GET /repos/{owner}/{repo}/actions/cache/usage`.
- API: `Repo` and the admin `HotRepo` gain `sizes` (`git`, `lfs`, `releases`, `attachments`, `actionsArtifacts`, `actionsLogs`, `actionsCache`), computed like `totalSizeBytes`, which stays for compatibility as their sum.

### Changed

- The repository size is Git + LFS: the repository home, the header badge and the repository lists show it with a hint giving both figures. The Actions cache is shown beside it (**Actions cache: X**) when it holds data or the viewer maintains the repository, and links maintainers to the caches. **Settings > General** shows the full breakdown (Git, LFS, release assets, attachments, Actions artifacts, logs and cache, and the total) with a link to the caches. **Admin > Storage** lists Git + LFS as the size and keeps the total in its own column.
- The GitHub-compatible repository `size` (REST) and `diskUsage` (GraphQL) count Git and LFS only, as on GitHub, instead of the total.

## [1.27.0] - 2026-12-02

### Added

- Imported content shows its real authors. Issues, pull requests, comments, reviews, review comments and releases imported from GitHub, GitLab, Gitea, Forgejo, Codeberg or SourceForge show the author's login, name and photo from the provider, link to the profile there and carry a small provider icon; local people carry a small Ervisio icon and link to their Ervisio profile. A local account that signs in with the provider still wins, and the user who started the import still owns the content for permissions. Imports no longer write an "_Originally by @login on Provider._" line: a background job (at startup, daily and after every import) turns the lines of earlier imports into the same attribution and removes them, without calling any provider.
- Commit authors of repositories from GitHub are recognised. Commits, the commit page, blame, pull request commits and contributors show a local account for an address it verified, the account named by a GitHub, GitLab or Codeberg noreply address, and otherwise the GitHub account of the address, asked once per address after the Git step of an import, after upstream and mirror syncs, and through a daily pass over older repositories (50 addresses per GraphQL request with the import's or link's credential, else 50 anonymous requests an hour). The answers are stored and reused; pages never call a provider and e-mail addresses are never exposed.
- API: `UserSummary`, commit users and contributors gain optional `source` and `profileUrl`; issues, comments, pull request review comments and releases gain `authorUser`, reviews `reviewerUser`. The GitHub-compatible `/api/v3` returns the provider login, avatar and `html_url` for external authors. Migration `00600_external_accounts` adds the `external_accounts` table and an `external_author_id` column to imported content.

## [1.26.0] - 2026-12-02

### Added

- Imports show their live progress. Under the running step the import page shows the phase (labels, milestones, pull request branches, pull requests, reviews, review comments, issues, comments, releases, release files, Actions data, Git LFS objects), a bar with "N of M" (and the bytes of release files and LFS objects), the end of a wait for the rate limit of the provider, and an estimate of the time left from the rate so far; **Your imports** and the repository banner show a percentage, and the Git LFS step appears among the steps. The progress is the new `progress` field of `GET /imports`, `GET /imports/{id}`, `GET /repos/{owner}/{name}/import` and the GitHub import endpoints. It is saved with the import every few seconds, so it survives a restart, and a retried import keeps the counts it reached. An import already running when the server is upgraded resumes as before and shows its progress from its next phase.

### Changed

- Faster import of GitHub pull requests when the import is authenticated (a GitHub connection or a saved credential): the reviews are read through the GraphQL API, a page of 100 pull requests with their reviews per request, instead of one REST request per pull request (about 260 requests instead of 26,000 for 26,000 pull requests, against a limit of 5,000 an hour). A pull request with more than 25 reviews, or whose reviews GraphQL cannot describe as REST does, and all of them if GraphQL fails, still go through REST; the imported rows are the same. Anonymous imports keep the REST path.
- GitHub imports no longer ask the reactions of each issue and comment when no local user signs in with GitHub (only their reactions are kept), and never for items without reactions. Release assets are downloaded three at a time, with the same quota checks.

## [1.25.0] - 2026-12-02

### Added

- Any branch can be made the default branch: **Settings > General > Default branch** (a branch picker with **Update**) and **Make default** on each branch of the **Branches** list for maintainers and admins, with a confirmation. The code view, clones and new pull requests follow the new default at once.

### Fixed

- A repository whose default branch does not exist no longer opens on a missing `main`. When a push (HTTP or SSH), a web edit, a merge, a mirror sync or an import leaves the default branch missing while other branches exist, the default becomes the only branch, else `main`, else `master`, else the first branch by name; HEAD of the git repository and of the journal follow, so clones check out that branch. Existing repositories are repaired by a background sweep at startup and then daily: it reads the journal snapshot without bringing repositories back to the local disk and hydrates only those that need a repair. The sweep also points HEAD at the default branch where an earlier settings change had only updated the record.
- Changing the default branch (`PATCH /repos/{owner}/{name}` `defaultBranch`, and the GitHub-compatible `PATCH /api/v3/repos/{owner}/{repo}` `default_branch`) now requires an existing branch (any valid name while the repository has none) and moves HEAD of the git repository and of the journal with the record. A repository busy being prepared answers 503 with `Retry-After`.

## [1.24.1] - 2026-12-02

### Fixed

- **Make primary** no longer empties a remote old primary. A remote target (S3, SFTP, WebDAV) that was the primary, such as a Storage Box holding LFS, becomes a replica at once (objects written during and after the move are replicated to it) and the relocation moves its rows without deleting its copies; when the move ends it stays a plain replica. A local old primary is still emptied, with non-git data kept as hot cache when it fits. The choice is stored with the promotion (`keepDraining` in the storage overlay, `keep` in `GET /admin/storage/relocation`); promotions saved by 1.24.0 keep emptying their old primary unless it is ticked again as a replica in the policy dialog.
- The storage policy dialog no longer says that the primary of a data type with objects cannot change: it points to promotion and opens **Make primary** with a choice among the replicas of that data type. During a promotion it says that the move waits for the restart or is running.
- A target that is both a replica and the old primary of a move is counted once in the objects it holds, and verification and reads no longer try it twice.

### Changed

- **Make primary** is in the **⋯** menu of each target that is a replica (the menu also shows or hides the details). The promotion dialog says, for each selected data type, what happens to its current primary: a local disk is emptied and freed and stays as cache, a remote target stays a replica.
- The policy chain shows an old primary kept as a replica as "replica · moving from" during the move, and the relocation card says whether the old primary is emptied or stays a replica. `ervisio-repo storage promote`, `storage relocation` (new OLD PRIMARY column) and `storage overlay show` say the same.
- **Admin > Storage > Hot cache** warns when the automatic hot cache is off (or turns off at the next restart) while Git has remote storage: every repository then leaves the local disk 2 minutes after its last use and is rebuilt at the next access.
- The promotion procedure in `docs/install.md` covers remote old primaries and asks to turn the automatic hot cache on when Git leaves the local disk.

## [1.24.0] - 2026-12-02

### Added

- Import a repository from any Git host: GitHub (with or without a connection), GitLab (gitlab.com and self-hosted), Gitea, Forgejo, Codeberg, SourceForge (git only; SVN and Mercurial are refused) and any https or ssh URL. **New > Import repository** (`/new/import`) previews the source first (provider, visibility, default branch, supported data, fork parent), then imports in the background with progress and cancel. New endpoints `POST /imports/preview`, `GET|POST /imports`, `GET|DELETE /imports/{importId}`, `GET /repos/{owner}/{name}/import`. Migrations 00550, 00580.
- Three import modes: a new repository; a **fork of a repository already here** (shared history checked, same fork network and object pool as a fork made here); a repository **linked to its external upstream** ("fork of <url>", **Sync** fast-forwards branches, optional automatic sync, ahead/behind compare, **Import upstream** turns it into a local fork). When the source is itself a fork whose original is already here, the preview proposes the fork link. Upstream refs live in `refs/upstream/*`, hidden from clients and closed to pushes. Endpoints under `/repos/{owner}/{name}/upstream`.
- Metadata from GitLab, Gitea/Forgejo/Codeberg and SourceForge: labels, milestones, issues with comments and reactions, pull/merge requests with reviews and `refs/pull/N/head`, releases with assets (SourceForge: tickets and their discussions). Numbers and dates are kept; GitLab merge requests are numbered after the issues and `!N` references are rewritten. Git LFS objects are now imported for every source through the remote's LFS batch API, within the owner's quota. Details in `docs/imports.md`.
- Saved remote credentials for users and organizations (token, user and password, or an SSH key generated by the server with the host key pinned at first use), sealed with the master key: **Settings > Remote credentials** and the organization settings, endpoints under `/remote-credentials`. Migration 00560.
- Mirror, backup and sync links for any Git remote, next to the GitHub links (**Settings > Remote link**, `/repos/{owner}/{name}/remote-link`).
- Compatibility endpoints: Gitea/Forgejo `POST /api/v1/repos/migrate` and the retired GitHub Source Imports `PUT|GET|DELETE /api/v3/repos/{owner}/{repo}/import`.
- Imports and remote links refuse private and internal addresses unless `[imports] allow_private` or `allowed_cidrs` allow them.
- `GET /repos/{owner}/{name}/refs-state` (ETag, 304), `POST /user/repos/refs-state` (up to 200 repositories) and the `GET /user/events` stream of ref updates (Postgres channel `erepo_refs`), so clients such as ErvisioGit Desktop fetch only when something changed. `POST /repos/{owner}/{name}/prewarm` brings a repository back to the local disk in the background. Migration 00530.
- **Admin > Storage > Make primary** (and `ervisio-repo storage promote --policy <name|all> --to <target>`): a replica becomes the primary of data types that already hold objects. After one restart (git manifests are copied before the server accepts connections) a background job moves the objects, frees the old copies (non-git data stays as hot cache when it fits) and shows its progress (`GET /admin/storage/relocation`, `ervisio-repo storage relocation`). Procedure in `docs/install.md`. Migration 00540.

### Changed

- Fetching a repository that is only on remote storage no longer brings it back to the local disk: the refs come from the journal snapshot (HTTP protocol v0, v1 and v2, SSH v2) without touching the idle timer, and a client a few pushes behind gets the packs of those pushes straight from the journal (up to 16 packs, 256 MiB). Other fetches hydrate as before.
- Hydration downloads the packs together with their indexes (8 at a time, `storage.hydrate_parallel`) instead of re-indexing every pack; `index-pack` only runs when an index is missing or wrong.
- Opening a cold repository's pages as a signed-in user starts its hydration in the background (at most once every 10 minutes per repository).
- The GitHub sync engine runs on any Git remote; GitHub links behave as before.
- `getRepo` returns the fork parent (when readable), the external upstream and the pending, running or recently failed import of the repository, so the repository header and the import banner need no extra requests.
- The result of a remote credential check is stored (`lastCheckedAt`, `lastCheckOk`, `lastCheckError`) and shown in the credentials list after a reload.
- Git over HTTP no longer fails now and then with "transfer closed with outstanding read data remaining": the transfer watchdog could set the connection deadlines in the past right after a response had been written, mostly on answers served from the journal of a cold repository.
- Imports from Gitea, Forgejo and Codeberg keep the pull requests whose base branch was deleted (their base is the merge base the remote reports) instead of skipping them.
- GitLab imports and links accept the project URL copied from the browser (without `.git`): git no longer stops on the redirect GitLab answers with.
- GitLab imports without a credential bring in the issues and merge requests even when gitlab.com refuses their comments to anonymous clients; a note says the comments were left out.
- An import with an empty `include` (git only) no longer fails with an internal error, and an import that cannot be recorded no longer leaves an empty repository behind.
- SourceForge imports suggest the project name for the new repository instead of the mount point of its Git tool (`code`).
- An upstream sync that leaves a branch diverged sets the upstream status to `diverged` instead of `ok`.
- The REST API accepts personal access tokens in `Authorization: token …` as well as `Bearer`, so Gitea clients can call the Gitea-compatible `POST /api/v1/repos/migrate` (they were refused with a CSRF error).
- `/api/v1` accepts access tokens with the `Authorization: token …` scheme too, as Gitea clients send them.

### Fixed

- Git fetches over HTTP could end with "transfer closed with outstanding read data remaining" because of a race in the transfer watchdog.

## [1.23.1] - 2026-11-22

### Changed

- Matched the browser favicon to the original horizontal logo and reduced the top-bar logo slightly without shrinking its click target.
- The repository Code page keeps its original file layout and opens the shared Todo from a compact progress button. Organization Todo sits below languages. Completed tasks show who checked them, with an avatar when available.

### Fixed

- Audio, video and image previews now open the actual Git LFS object, when available to the viewer, rather than the pointer. Expanded media format detection; decoding still depends on the browser.

## [1.23.0] - 2026-11-22

### Added

- Repository and organization members can manage a shared Todo from their overview: add and reorder categories and tasks, mark tasks done and collapse the panel without affecting other viewers.
- Repository file pages preview browser-supported images, GIFs, audio and video. Playback uses native controls; Git LFS files keep their existing download flow.
- Storage backups: **Admin > Storage** has **Sync now** on each data type with replicas (queues every object for a new copy; complete copies are only re-hashed) and **Verify everything** (re-hashes every object on the primary and every replica in the background, repairing bad copies). New endpoints `POST /admin/storage/policies/{policy}/resync` and `POST /admin/storage/verify`. A replica added to a data type that already holds objects now gets them copied at the next start (before, only new objects reached it). Git repository manifests are now copied to the replicas after every push, so a replica such as a Storage Box holds a complete, restorable copy of the git journal; the existing manifests are copied by **Sync now** on `git` or when a replica is added. Recommended setup: an S3 bucket as primary of every data type, the Storage Box (SFTP) as replica.
- **Admin > Updates**: the running version, the releases published on GitHub since (checked every 6 hours, `updates.check` turns it off, `updates.repository` and `updates.dir` in `[updates]`), release notes, and on Docker an **Update** button and an **Automatic updates** switch (a new release is installed an hour after it is published). New endpoints `GET /admin/updates`, `POST /admin/updates/check`, `PUT /admin/updates/auto`, `POST /admin/updates/apply`. The Ervisio Console plugin is no longer needed to update; it stays available as an option.
- Optional compose service `updater` (`docker:28-cli`, profile `updater`, `./setup.sh --updater yes`, default yes): the only container besides the runner with the Docker socket. The server hands it the version through `run/updater/request.json` and never gets the socket.
- `deploy/docker/update.sh`, also usable as one command on the host (`curl -fsSL https://raw.githubusercontent.com/Ervisio/ErvisioRepo/main/deploy/docker/update.sh | sudo sh`): backup of `.env`, `compose.yaml`, `config.toml` and a database dump, the new release's compose files, `ERVISIO_VERSION` in `.env`, pull and `up --wait`, rollback of `.env` and `compose.yaml` on failure. `master.key` and every other `.env` key are kept.
- `actions.unreleased_retention` (default `24h`, editable in Admin > Settings > Actions): artifacts and job logs of runs not tied to a release are deleted after that time. A run counts as released when a release triggered it, it ran on a tag, or a release points at its commit; those keep the normal `artifact_retention`. `0` turns it off. A deleted log shows a notice on the run page (`logExpired` on `ActionsJob`). Migration 00470.

### Changed

- The sign-in page and all application layouts use the new, larger transparent ErvisioRepo mark, also used as the browser icon.
- Code pages of a repository that is only on remote storage (cold) no longer wait for the whole hydration. Branches and tags come from the refs snapshot of the journal, file lists and READMEs from a new metadata cache (`git_browse_*` tables, keyed by object id, filled while the repository is on disk, pruned after 30 days, migration 00480) and, for repositories linked to or imported from GitHub, from the GitHub git API addressed by object id. Hydration starts in the background; other code reads wait at most 8 seconds and then answer 503 with `Retry-After: 10`, and the page shows the hydration progress (the existing `/hydration` stream) and reloads when it ends.
- Re-running `setup.sh` no longer rewrites `.env` from scratch: `ERVISIO_VERSION`, the ports, `RUNNER_*`, extra profiles and custom keys are kept, and the earlier `--ervisio`, `--runner` and `--updater` answers are the defaults. It also writes `ERVISIO_DEPLOY_DIR`.
- After upgrading, artifacts and logs older than 24 hours of runs not tied to a release are deleted within the hour. Set `actions.unreleased_retention = "0"` before upgrading to keep them.

### Fixed

- The admin user list shows saved profile avatars and links active accounts to their profiles. The management action is still available for each account.
- On `git.ervisio.app`, Git authors and co-authors matching Claude’s canonical commit address link to the existing Claude profile, with a local fallback avatar. This is display-only; commits and permissions are unchanged.
- Repository pages and lists show the total size of Git data, linked LFS objects, release assets, issue attachments and retained Actions logs, artifacts and caches. Replicas and temporary copies are excluded. Admin Storage still reports the Git-only aggregate, including cold repositories; Git sizes reconcile at startup and periodically.

## [1.22.1] - 2026-11-20

### Changed

- Collaborator chats work with ErvisioCode 0.9.5 or later without any setting on the PC; sharing a chat as Collaborator is the owner's consent.

## [1.22.0] - 2026-11-20

### Added

- A Collaborator role for full-history chats on compatible ErvisioCode hosts that opt in. Owner and collaborators write in one group chat with attributed messages, and the PC's agent works on every prompt with the owner's tools and permission prompts.
- `/code` shows the agent's current todo list above the composer, in the owner's chat and in shared chats, refreshed while the agent works.

## [1.21.0] - 2026-11-20

### Added

- On-demand runners: an admin can give an instance runner a start URL (for example an AWS Lambda function URL that starts an EC2 instance), a token header and a token stored encrypted. While the runner is offline and a queued job needs it, the server POSTs to the URL at most once per cooldown and shows the outcome on the runner row; **Start now** calls it by hand. New endpoints `PUT`/`DELETE`/`POST /admin/actions/runners/{runnerId}/wake`, migration 00450.
- `ervisio-runner` option `runner.idle_shutdown` and installer flag `--idle-shutdown 15m`: after that long without jobs the runner drains and the machine is powered off by the root unit `ervisio-runner-poweroff.path`.
- `deploy/runner-images/cross`: image for a runner label that cross-compiles Windows (mingw-w64, zig, NSIS, osslsigncode, wine) and macOS (zig, clang) binaries on a Linux runner. Build it on the runner machine and map a label to it, e.g. `highpriority-cross=docker://ervisio/runner-cross:24.04`.
- In `/code`, accepted shared chats appear above personal Recents. Sharing has a pending invitation count, titled invitations with accept and decline, a shortcut to share an online chat, and type-ahead search for people and organizations.
- The `/code` composer suggests workspace commands as you type `/`. It supports `/help`, `/new`, `/share`, and `/stop` without granting shell access.

### Changed

- The daily Docker cleanup of the runner installer keeps images labelled `dev.ervisio.runner.keep=true`, so images built on the machine survive.
- Paused proposals in `/code` and revoked old proposer grants. Reader access is unchanged; direct collaboration remains disabled.

### Fixed

- The Android Code workspace shows the linked account's profile photo and display name, just like the browser workspace.

## [1.20.0] - 2026-11-20

### Added

- Android can open the `/code` hub with its existing ErvisioCode device login. The hub session expires after at most 15 minutes, stops working when that device is revoked, and cannot sign in to ErvisioRepo.
- The personal ErvisioCode Remote API lists explicitly published sessions and relays transcript reads, plain-text prompts, and interrupts to linked hosts over HTTPS. It keeps offline recent titles and last activity until a host unpublishes those sessions or the account revokes the device; prompts and transcripts are not stored.
- Live linked ErvisioCode hosts can advertise locally approved projects and create a session on request. Project advertisements are not persisted and may include the Git provider, repository name, and checkout mode, but not paths or URLs. The relay waits up to 45 seconds for a separate Git checkout and 10 seconds otherwise.
- The `/code` repository catalog lists account repositories from ErvisioRepo and the account's personal GitHub.com connections. Catalog entries can be used for a new session only when a live linked host advertises a matching approved checkout.
- Repository-backed session creation rechecks linked provider access before the host receives a create request. Local-only creation is unchanged.
- ErvisioCode session owners can invite accounts or grant current organization members reader or proposer access. Offline proposals expire after seven days. Approval records a decision and never executes a prompt.

### Limitations

- The PC workspace requires a compatible ErvisioCode host with account linking enabled. Direct collaboration is disabled; private GitHub checkout has not been verified end to end.

## [1.19.0] - 2026-11-20

### Added

- Signed-in ErvisioCode devices can report Remote Control presence. The account device list shows whether the device is online; status clears when stopped or after 45 seconds without a heartbeat. Presence does not expose the device or open a tunnel.

- Reserved `code` as a user and organization name, regardless of capitalization, for the ErvisioCode web hub.
- The signed-in `/code` hub links devices with the existing verification code flow, manages linked devices, and shows when a linked PC has ErvisioCode Remote enabled.

## [1.18.0] - 2026-11-19

### Added

- Opt-in ErvisioCode account sign-in uses the existing OAuth device approval page with the `ErvisioCodeRemote` client and only the `ervisiocode:device` scope. The account API returns a stable account ID and supports listing and revoking registered devices without exposing credentials or opening a tunnel.

## [1.17.0] - 2026-11-19

### Added

- Presence and file locks (per repository, off by default; repository admins turn it on in the settings or with `PUT /api/v1/repos/{owner}/{name}/presence/enabled`, recorded in the audit log as `repo.presence_changed`). Members with write access, and organization members on the organization's public repositories, share through ErvisioGit Desktop the branch, head, uncommitted tracked files (paths only) and unpushed commits of each client: `GET /presence`, `PUT`/`DELETE /presence/heartbeat` (live for 90 s, every 30 s), and a server-sent event stream `GET /presence/stream` (`snapshot`, `presence`, `gone`, `lock`, `unlock`, `disabled`, ping every 25 s) that works across instances through Postgres `LISTEN/NOTIFY`. Personal access tokens need `repo:read` to read and `repo:write` to change.
- File locks per branch: `POST /presence/locks` and `DELETE /presence/locks/{id}` (force for maintainers, admins and organization owners). On repositories with the feature on, a push (or a web edit or merge) that changes a file locked on that branch by another user is refused with `error: <path> is locked on <branch> by <login> since <date>`. Deleting a branch releases its locks.
- Existing bidirectional GitHub links also synchronize published releases and missing assets for matching tags.
- Hot cache size limit: **Admin > Storage > Hot cache** sets the maximum local disk used by hot repositories and cached files together (`maxBytes` in `PUT /admin/storage/hot-cache`, `[storage.hot_cache] max_size` in `config.toml`; default 20 GiB, or the hot target's own `budget`). Above it the least recently used repositories and files are evicted automatically and fetched again from the remote storage when needed. Applies after a restart.
- Large repositories are not kept in the hot cache: above `largeRepoBytes` (`[storage.hot_cache] large_repo`, default 2 GiB) a repository with a remote journal is hydrated for its use and evicted about 2 minutes after its last lease is released (same safety checks as any eviction; the periodic eviction pass catches the ones still busy or with pushes not yet journaled). With the hot cache off every such repository is handled this way.
- Admin > Storage: a lookup shows where a repository is stored right now (search owner/name or paste its web, HTTPS or SSH URL): state, size, whether it is cached, the journal primary and replicas. `GET /admin/storage/hot-repos` returns `ephemeral` per repository and `primary`, `replicas`, `cacheEnabled`, `largeRepoBytes` in the summary.

### Changed

- Organizations: `/orgs` shows one card per organization (role, description, repository and team counts, member faces, a card to create a new one); the organization page moves its identity, people, languages and teams into a sticky left column next to the tabs, like the user profile.
- The hot cache is never unlimited: when no size limit is set the hot target gets 20 GiB instead of the whole disk. Turning the hot cache off now also stops object caching for every data type with a remote primary (including caches set explicitly in a policy).
- Admin > Storage no longer lists repositories with pin, unpin and evict buttons: placement is automatic. The REST endpoints `/admin/repos/{owner}/{name}/pin` and `/evict` remain for scripts.
- Git LFS locks hold per branch: the same path may be locked once per ref. A lock created without a ref belongs to the default branch (existing locks were moved there), `GET locks` honors `refspec` and `locks/verify` honors `ref` (migration 00410).
- References to the server manager now use its new name, **Ervisio Console** (formerly "Ervisio" or "the Ervisio core"): docs, plugin comments, the Caddyfile hint written by the plugin and the plugin test mail. "Ervisio" stays the name of the ecosystem; ErvisioRepo's own names, binaries and formats are unchanged.
- Downloads go straight to object storage when the primary can presign (S3 without client-side encryption): Git LFS batch downloads always get a presigned URL, even when the object is in the hot cache, and release asset downloads (REST and GitHub-compatible API) and Actions cache downloads answer `302` to a 5-minute presigned URL. Download counts are unchanged. Presigned release downloads keep the asset name and type (S3 response header overrides). HEAD requests, Actions artifacts (whose served name and type matter) and local, SFTP or encrypted primaries keep streaming through the server.

### Fixed

- Profile: the README has no box around it (only its header line), only the current tab is underlined (Overview no longer stays active next to Repositories or Stars), and instance administrators show a "STAFF" label.
- Multi-line text fields (bio, descriptions, keys) grow with their rows and use the same text inset as single-line fields instead of a fixed, clipped height.
- Repository lists: "Updated" now moves on every push (`updated_at` is set when a push is recorded), not only on settings changes.

## [1.16.3] - 2026-11-18

### Fixed

- Release pages and GitHub-compatible API links now use `/releases/tag/<tag>` in every repository. Existing release ID links still work.

## [1.16.2] - 2026-11-17

### Added

- Hovercards: hovering or focusing any link to a user, an organization or a repository shows a card (avatar, name, bio, place, organizations; organization description; repository image, description, stars, last update).
- Organization members carry `avatarUrl` (GET /orgs/{org}/members) and the people list shows their avatars.

### Changed

- Profile activity is a timeline grouped by month: published releases, opened or merged pull requests and opened issues get a large card, the rest stays one line; "Show more activity" loads the next page.
- Organization tiles (profile, Explore, organizations list, settings, repository header) use a neutral surface with a thin border instead of the accent colour, so transparent logos and initials read as on GitHub.

### Fixed

- The avatar button in the Console header is square, so its focus and open ring is a circle.

## [1.16.1] - 2026-11-17

### Added

- Images open in a lightbox (fit or actual size, open original, Esc to close): Markdown images outside links in READMEs, issues, pull requests and releases, and the profile, organization and repository images.

## [1.16.0] - 2026-11-17

### Added

- Runner self-update from the admin panel: Admin > Runners shows "Update available" on runners older than the server, an Update item in the ⋯ menu and Update all in the header (POST /admin/actions/runners/{runnerId}/update, POST /admin/actions/runners/update, audit action `actions.runner_update`, migration 00370). The request travels in the Declare/Heartbeat answers (runner.proto `RunnerUpdate`); the runner stops taking jobs, lets the running ones finish, downloads `ervisio-runner_<ver>_<os>_<arch>` from the GitHub release, checks it against the release checksums file like install.sh and restarts on it (unix: staged in `<data dir>/bin` and exec'd, also at every start, since `/usr/local/bin` is read-only for the service; Windows: replaces the executable and exits so the scheduled task restarts it). Failures come back in the heartbeat and show as "Update failed". The built-in runner, runners in containers, ephemeral runners and runners older than this release are not updated this way (they need one `install.sh --upgrade` or a new image). Organization and repository runner pages show the indicator only.
- Profile cards: `GET /users/{username}/cards/{stats|languages|streak|activity|hours}.svg` (themes `dark`, `light`, `neon`, `hideBorder`), self-contained SVGs of public data for profile READMEs; docs in `docs/profile-cards.md` / `.it.md`.
- Organization avatars: `PUT`/`DELETE /orgs/{org}/avatar` (owners and admins), `avatarUrl` on organizations, upload in organization settings and shown wherever organizations appear (migration 00390).
- Repository images: `PUT`/`DELETE /repos/{owner}/{name}/avatar` (repository admins), `avatarUrl` and `ownerAvatarUrl` on repositories, an Image row in Settings › General, shown in the repository header and lists (migration 00390).
- Profile: users choose the order of their organizations (`orgOrder` on profile details, drag and drop in Settings › Profile, migration 00400).
- Commit authors are linked to accounts by verified email or the no-reply address: avatar and profile link in commit lists, commit page, compare, pull request commits, last-commit lines and blame; `user` on commit author/committer, `authorUser` on commit summaries, `login`/`avatar_url` in the GitHub-compatible API. Only username and avatar are exposed.
- Profile social links show a brand icon and a handle (X, Instagram, YouTube, TikTok, Twitch, Discord, GitHub, GitLab, LinkedIn, Facebook, Reddit, Telegram, Spotify, Bluesky, Threads, Patreon, Ko-fi, Steam).
- Commit rows get a "…" toggle that shows the commit description.

### Changed

- Markdown (READMEs, issues, pull requests, releases) renders GitHub-style raw HTML through a strict allowlist: `align`/`valign`, sized images, linked badges, tables, `<details>`, `<picture>`, `<sub>`/`<sup>`, entities; external `https:` images load with no referrer.
- Search palette: wider, opens near the top, search icon, ellipsized results and key hints.
- Time zone picker shows the current GMT offset of each zone.

### Fixed

- Icons lost their size when a page passed an extra class (huge icons in the pull request views).
- Long select menus (time zones) could not scroll: they are capped to the available height with scroll buttons.

## [1.15.0] - 2026-11-17

### Changed

- Sign-in pages (round 029): no app header, centred 400 px column (460 px for runner approval and OAuth consent) with logo, title, soft card, a box for the secondary link and the version footer. Login shows "Forgot password?" next to the password, an "or" divider and passkey / provider buttons; two-factor uses a six-box one-time code (one real input underneath, so autofill and paste work) and an "Other methods" block; device and runner codes are drawn as boxes, the runner scope is a segmented control, OAuth consent lists each scope with an icon, area and description.
- Web, Console layout (redesign phase 1, soft surfaces): two-row header with site menu, owner / repository breadcrumb, centred search pill (⌘K), New, notification dot and avatar; repository and organization tabs with icons on a second row (Releases and Settings promoted to tabs, the rest under More). Kit controls and containers use layered surfaces instead of rings.
- Dashboard: four tiles (review requests, assigned issues, your open pull requests, failed runs) that pick the queue below, activity feed, repositories and an instance block for admins.
- Notifications: mail-style list (Inbox / Review / Assigned / All, text filter) with a preview of the issue or pull request (state, description) and Done, Unsubscribe, Open.
- Actions: workflow sidebar with a Management link to runners, runs in a soft box with event/status filters; run page with a job column (Summary, jobs, workflow file), job card with expandable steps, one log search and timestamps toggle for the whole job, dark log with groups and errors highlighted.
- Runners (admin, organization, repository): summary pills (online, jobs running, offline, free slots) and a dense table with status chips, label chips, CPU / RAM / GPU values over bars (warn above 70 %, error above 90 %); the expanded row shows version, disk, load, heartbeat, system and the jobs running now.
- Releases: Releases / Tags switch, the latest release as a hero with its assets, source archives and a download button for the visitor's platform, other releases in a table; detail with a sticky panel (tag, commit with copy, branch, compare with the previous release, subscribe, assets, upload, delete); new/edit form in two columns with Write / Preview notes, drag-and-drop assets uploaded after saving, Publish release and Save draft.
- Code and history: folders, files and the editor get a file tree sidebar (branch picker, Go to file with `t`, lazy folders, hideable); file view with the latest commit, Code / Blame, copy, download and edit in one toolbar; the editor saves through a commit dialog (message, description, direct commit or new branch then compare) and previews changes as a diff; commits as a day timeline with refs, message and author filters and Load more; commit detail and compare in a full-height diff layout (file column grouped by folder, big header, side by side by default, word highlight); branches and tags as tables (All / Yours / Stale, pull request per branch); code search with filters by file type and folder.
- Issues and pull requests: lists with saved views (open, assigned, created, mentions, merged, closed), label shortcuts, search and filter chips, one-line rows grouped by milestone and review-requested / draft chips; detail with a 30 px title, posts without cards, grouped events and a sticky Properties panel (state, reviewers, assignees, labels, milestone, development, opened by, participants, subscribe and copy link); pull requests get a full-width header with branch refs and a Code menu, tabs with counts (Conversation, Commits, the new Checks tab, Files changed), a status card with the merge split button, and Files changed in the shared diff layout; new issue is a centred composer with chips and Create another. Composer gains a formatting toolbar. Repository tabs show open issue and pull request counts (`openIssuesCount` / `openPullsCount` on GET /repos/{owner}/{name}).
- Profile, organization, Explore and Your repositories (round 025): profile column with bio, instance role, company, location, local time, website, public email, social links, join date and organizations; Overview / Repositories / Stars tabs, pinned (or popular) repository cards, a contribution calendar by year and recent activity. Organization header with members and Settings / New repository, popular cards, rows with language, star button and a 16-week activity sparkline, side column with people, top languages (split bar with percentages) and teams. Explore switches between repositories, organizations and people with a most-starred column; Your repositories splits All / Personal / Organizations / Stars. New public profile fields in account settings (GET/PUT /user/profile/details, migration 00350) and endpoints GET /users/{username}/pins, /activity, /contributions, GET /orgs/{org}/languages, GET /explore/activity.
- Settings (round 026) and administration (round 028): settings pages get a header (avatar, name, scope, link to the profile or organization), a 250 px grouped menu with counts, a 780 px content column with 22 px section titles, a two-column field grid, the save button at the end of each section (no sticky bar), visibility as option cards and a red-ringed danger zone. Admin menu regrouped (Overview, Users, Invitations | Infrastructure: Storage, Runners | Instance: Settings, Authentication, Email, Audit). The overview shows a 24 h / 7 d range, requests per minute, Actions jobs (failures in red) and local disk charts, a services table (server, database, storage, hot cache, runners, email, background jobs) and the latest audit entries; users get filter pills with counts, search and bulk suspend / reactivate; storage shows each policy as a primary → replicas → cache chain with Add replica and the targets as a table with disk usage. Backend: GET /admin/overview (in-memory request and disk history, job buckets from actions_jobs, migration 00360), `counts` plus `twoFactor` / `bot` filters on GET /admin/users, `disk` on local storage targets.

## [1.14.4] - 2026-11-16

### Fixed

- Release assets, LFS objects and issue attachments: without `[storage.policy.releases]`/`[storage.policy.lfs]` (shipped configs only set `git` and `actions`) uploads answered 503. Both policies now default to the targets of the `git` policy.
- Releases: users and tokens with write access (including Actions jobs with `permissions: contents: write`) can create and edit releases, as on GitHub; maintain is no longer required.

## [1.14.3] - 2026-11-16

### Fixed

- S3 storage: an endpoint entered as a bucket URL (`https://<bucket>.s3.<region>.amazonaws.com` or `https://<host>/<bucket>`) no longer doubles the bucket; listing failed with `NoSuchKey` (404) in the connection test. The bucket is stripped from such endpoints.

## [1.14.2] - 2026-11-16

### Fixed

- Actions runner: steps now get `GITHUB_API_URL=<server>/api/v3` and `GITHUB_GRAPHQL_URL=<server>/api/graphql` (the act library forced Gitea's `/api/v1` and an empty GraphQL URL), so octokit, `gh` and similar tools reach the GitHub-compatible API directly.
- Actions runner: a step's own `env:` now overrides `GITHUB_SERVER_URL`, `GITHUB_API_URL` and `GITHUB_GRAPHQL_URL` instead of being overwritten.
- Actions runner: `actions/upload-artifact` and `actions/download-artifact` v4+ work out of the box; their steps see `GITHUB_SERVER_URL=https://github.com` so `@actions/artifact` passes its GHES check, while the upload still goes to ErvisioRepo through `ACTIONS_RESULTS_URL`.
- The act library is now a patched copy in `third_party/gitea-runner` (v1.0.8, see `PATCHES.md`), wired with a `replace` in `go.mod`.

## [1.14.1] - 2026-11-16

### Fixed

- Actions check runs: the in-process system principal (Actions reports, issue and pull request automation) was treated as anonymous in repository permissions, so creating check runs failed with "you do not have permission to do this" and the report jobs retried in a loop. It now has admin access to every repository.
- Admin › Storage: the policy table no longer squeezes the cache column into one letter per line; size and object count share a column, pending replicas and errors become one status badge, and Edit is an icon button at the end of the row.
- Runner pages show label names (`ubuntu-latest`) instead of the raw `name:docker://image` entries; the full entry is in the tooltip.

## [1.14.0] - 2026-11-16

### Added

- Runner resource metrics: `ervisio-runner` reports CPU usage (Linux), CPU count, load average, memory, disk of its data directory and NVIDIA GPUs (`nvidia-smi`, when installed) on Declare and every Heartbeat (`RunnerMetrics` in the runner protocol). macOS reports load, memory and disk; Windows only CPU count, OS and hostname. Unmeasured values are omitted, and metrics never fail a heartbeat. The server keeps the latest report per runner (migration 00330, no history).
- Runner lists (`/admin`, org and repo runner endpoints) return `metrics` (with `reportedAt`) and `jobs`, the jobs running on each runner with run number, workflow and repository; repository details appear only when the caller can read the repository (`visible: false` otherwise).

### Changed

- Runner pages (Admin › Runners, org and repository settings) use one dense table (round 014 A): summary line (runners, online, slots in use), compact built-in runner row, CPU/RAM/GPU bars (warn from 75 %, error from 90 %), jobs, last seen and a ⋯ menu for Pause/Resume and Remove. A row expands to its running jobs (linked to the run, private ones hidden) and details (RAM, cores and load, disk, GPU, labels, version and scope). New "Registration token" action opens the new-runner dialog on the token section; the empty state shows the install one-liner. GPU and last seen are hidden under 720 px.

## [1.13.2] - 2026-11-16

### Fixed

- Actions: every job failed at planning with "Error in the job condition: … Context '' must be one of 'job' or 'step'". The server's expression interpreter now runs in the job context, so the implied `success()` and explicit `success()`/`failure()` job conditions work.

## [1.13.1] - 2026-11-16

### Fixed

- Runner device registration: the device code was hex while `PollDevice` only accepted the base64 token shape, so the first poll answered "the server no longer knows this code" and `install.sh` stopped before the approval. Device codes now use the same shape as the other secret tokens.

## [1.13.0] - 2026-11-16

### Added

- One-command runner install with device approval: `curl -fsSL https://<host>/runner/install.sh | sudo sh` on a Linux server installs Docker Engine when missing (official `download.docker.com` repositories, apt on Debian/Ubuntu, dnf on Fedora/RHEL/Rocky/Alma; `--no-docker` runs jobs on the host), downloads and verifies `ervisio-runner`, prints a code to approve at `/runner/approve` (also `?code=`), creates the `ervisio-runner` user in the `docker` group, enables the systemd service and prints a summary. Works when piped to `sudo sh` (questions only through `/dev/tty`, never blocks without a terminal); re-runs offer upgrade or `--reconfigure`; `--uninstall` removes service, user and files and deregisters the runner. `--token` keeps the non-interactive path; the server URL is embedded so `--url` is optional. `install.ps1` uses the same approval (`irm https://<host>/runner/install.ps1 | iex`).
- Runner device registration: runner protocol RPCs `RequestDevice` (machine facts: host name, OS, arch, CPUs, memory, Docker, version; requested name, labels, capacity; 20 codes per IP per hour, 15-minute codes) and `PollDevice` (`pending`, `slow_down`, `approved`, `denied`, `expired`); approval returns a single-use registration token (never a user token) for the scope chosen on the SPA page `/runner/approve`: instance (admins), `org:<name>` (owners) or `repo:<owner>/<name>` (repository admins), with editable name, labels and capacity. v1 API `GET|POST /actions/runner-devices/{userCode}`; approvals and denials are audited. `ervisio-runner register` without a token runs this flow; `ervisio-runner deregister` (RPC `Deregister`) removes the runner from the server.
- Docker cleanup on runner hosts: `install.sh` installs `ervisio-runner-prune.timer` (daily, `RandomizedDelaySec=1h`, `Persistent=true`): Docker objects unused for 7 days (`docker system prune -af --filter until=168h`), unused volumes, runner caches/workspaces untouched for 14 days, and every unused image when the Docker data root drops below 15% free; logs in the journal; not installed with `--no-docker`, removed on `--uninstall`.
- Runner pause and load: `PUT …/actions/runners/{id}/paused` at instance, org and repository scope (audited); a paused runner finishes its jobs and gets no new ones. Runners report their capacity on Declare and Heartbeat; `ActionsRunner` gains `paused`, `status` (offline, paused, idle, online, busy), `running` and `capacity`. Runner lists show status, running/capacity, labels, version and last seen with Pause/Resume/Remove. Migration 00320 adds `actions_runners.paused`/`capacity`, `actions_registration_tokens.single_use` and `actions_runner_devices`.
- "New runner" dialog leads with the one-line install and the approval link; token commands for Linux, macOS, Windows and Docker moved under "Advanced / non-interactive" (the token is created only when opened).
- `setup.bat --runner yes|no` (default yes) enables the built-in runner like `setup.sh`.

## [1.12.0] - 2026-11-16

### Added

- Actions runners made easy to set up. The instance pool (Admin > Runners) is the default for every repository; org and repository runners stay as an optional extra. `ervisio-runner daemon` registers itself on first start from `ERVISIO_RUNNER_URL`, `ERVISIO_RUNNER_TOKEN` (or `_TOKEN_FILE`, or a `registration-token` file next to the state file, deleted after use), `_NAME`, `_LABELS`, `_CAPACITY`, and writes a default config when none exists; `register` also creates the config (`--capacity`, `--host`, `--data-dir`) and accepts bare extra labels. Default labels: `ubuntu-latest`, `ubuntu-24.04`, `ubuntu-22.04`, `self-hosted`, `linux`, `x64`/`arm64` on the act images; default capacity is half the CPUs.
- Built-in runner: `ervisio-repo actions runner-token [--scope instance|org/<o>|repo/<o>/<n>]` prints a registration token from the server shell; `ervisio-repo actions runner-setup` registers the `builtin` runner of a native install, writes `/etc/ervisio-repo/runner.toml` and starts `ervisio-runner.service`. Docker: `setup.sh --runner yes|no` (default yes) enables the compose `runner` profile (`COMPOSE_PROFILES`), mints the token and the runner registers itself; Admin > Runners shows its status.
- Remote runners: Admin/Org/Repo > Runners > "New runner" dialog with Linux, macOS, Windows and Docker commands (server URL, fresh token and expiry, name, extra labels, capacity). The server serves `/runner/install.sh` (systemd unit with a dedicated `ervisio-runner` user or user unit, launchd agent on macOS, `--host`, `--docker`, `--uninstall [--purge]`) and `/runner/install.ps1` (scheduled task at boot as SYSTEM); both download `ervisio-runner_<ver>_<os>_<arch>` release assets and verify their SHA-256. `scripts/release/runner-assets.sh` builds those assets (linux, darwin, windows; amd64, arm64) and the checksums file.

- Automatic hot cache: when a data type's primary is remote (S3, SFTP, WebDAV), recently read or written data stays on the local disk and moves back to the remote storage after inactivity, with no cache to configure per data type. LFS, releases, registry and Actions data get the local hot target as cache with a share of its budget (15%, 5%, 10%, 5%) unless their policy sets one or says `cache = "none"`; idle TTL defaults: 14 days for git repositories, 7 for LFS, release assets and registry blobs, 3 for Actions data. `[storage.hot_cache] enabled` (default true) and `ttl` (one value for every data type) in `config.toml`, also editable in Admin > Storage > Hot cache (stored in the storage overlay, applies after a restart); per data type override of the TTL in the policy dialog. `storage.hot_path` now defaults to `<first local target>/.hot` when the git policy has no local target.
- Admin > Storage "Hot cache" card: on/off and idle days, disk used by repositories and cached files against the budget, watermarks, and the repositories on the local disk (size, last use, when they move to remote, pinned) with pin, unpin and evict, paged and searchable. v1 API: `GET /admin/storage/hot-repos`, `PUT /admin/storage/hot-cache`; `StorageConfig.hotCache` and `StoragePolicyConfig.effectiveCache`, `cacheAuto`, `cacheTtlSeconds`, `cacheTtlOverrideSeconds`; `StoragePolicyInput.cacheTtlSeconds`.
- The last use of a cached object is saved as the file time of its local copy (at most once a minute per object), so idle TTLs survive restarts; re-uploading an object already stored counts as a use.

- GitHub-style Apps (apps plan A2). Users and organization owners register Apps under Settings > Developer settings > Apps (organizations: tab "Apps"), following `security.app_registration`: name, slug (bot `<slug>[bot]`, linked to the App), description, homepage, logo URL, private or public, a permission matrix (repository `contents`, `metadata` always read, `issues`, `pull_requests`, `checks`, `statuses`, `actions`, `secrets`, `variables`, `administration`, `workflows`, `deployments`; organization `members`, `organization_administration`; user `email_addresses`), events limited to what the permissions cover, webhook URL/secret/active, setup URL, OAuth callback URLs and client secrets (`client_id` `Iv23li…`). Private keys are RSA 2048 pairs generated on the server: the PEM is shown once, only the public key and its SHA-256 fingerprint are stored, up to ten per App, revocable. Migration 00310 adds `apps`, `app_keys`, `app_installations`, `app_installation_repos`, `app_installation_tokens`, `webhooks.app_id`, `check_suites.app_id` and `branch_protections.required_check_apps`.
- App installation: `/apps/{slug}/installations/new` (account, all or selected repositories, permissions in plain words) redirects to the setup URL with `installation_id` and `setup_action=install`. Settings > Installed Apps (user and organization) changes the repositories, suspends, resumes and uninstalls, and shows the permission upgrades waiting for approval; until accepted, installations keep the permissions they had, while removed permissions stop working at once.
- App authentication on `/api/v3`: App JWT (RS256, `iss` = App id or `client_id`, at most 10 minutes, 60 s skew) on `/app…`; installation tokens `erps_…` (one hour, optionally narrowed with `repositories`, `repository_ids` and `permissions`) that act as the App's bot on the installation's repositories, through `/api/v3` (every route mapped to an App permission, others `403` "Resource not accessible by integration") and git over HTTPS (`x-access-token:<token>`, LFS included), refused by `/api/v1` and GraphQL. User-to-server tokens of an App's OAuth client are limited to the repositories where the App is installed and to the App's permissions. Token creation and every installation change are audited.
- GitHub-compatible App endpoints: `GET /app`, `GET /app/installations`, `GET|DELETE /app/installations/{id}`, `PUT|DELETE /app/installations/{id}/suspended`, `POST /app/installations/{id}/access_tokens`, `GET /repos/{owner}/{repo}/installation`, `/orgs/{org}/installation`, `/users/{username}/installation`, `GET /installation/repositories`, `DELETE /installation/token`, `GET /user/installations`, `GET /user/installations/{id}/repositories` and `GET /apps/{slug}`.
- Check runs created with an installation token carry the App as `app` and only that App can update them; App slugs cannot be used as reporter names by others. Branch protection can pin a required check to an App (`requiredCheckApps` in `/api/v1`).
- App webhooks: the subscribed events of the installed repositories, filtered by the accepted permissions, with the `installation` object and the `X-GitHub-Hook-Installation-Target-Type`/`-ID` headers, plus `installation` (`created`, `deleted`, `suspend`, `unsuspend`, `new_permissions_accepted`) and `installation_repositories` (`added`, `removed`) events; recent deliveries and redelivery on the App page.
- v1 API: `/app-catalog`, `/user/apps`, `/orgs/{org}/apps`, `/apps/{slug}` (+ `/keys`, `/installations`, `/install-targets`, `/deliveries`), `/user/app-installations`, `/orgs/{org}/app-installations`, `/app-installations/{id}` (+ `/suspended`, `/permissions`).

### Changed

- Repository storage controls moved from repository settings to Admin > Storage, inside the new "Hot cache" card (search, pin, unpin, evict).
- `storageState` of the public `Repo` schema is the real state only for instance admins; every other caller gets `hot` (storage is instance infrastructure). `sizeBytes` stays public.
- The hot tier budget of git repositories is the local target budget less the cache shares of every data type cached on it (before: less the git `cache_share` only).

### Fixed

- Git push over HTTPS and SSH failed on every repository ("the remote end hung up unexpectedly"): the server passed `--strict`, which only `git upload-pack` accepts, to `git receive-pack`. A git command that fails before writing anything now answers 500 instead of an empty 200.

## [1.11.0] - 2026-11-16

### Added

- System bot accounts (apps plan A0): users whose namespace kind is `bot` and whose login ends in `[bot]` (a suffix normal names cannot have), with a `bots` table (`description`, nullable `app_id` for the App bots of phase A2). Migration 00290 creates `ervisio-sync[bot]` ("Ervisio Sync") and `ervisio-actions[bot]` ("Ervisio Actions"); `ervisio-sync` and `ervisio-actions` become reserved names. Bots cannot sign in (password, SSO, passkeys and sessions all refuse them), do not count as users for the first-admin rule and the instance counts, are left out of user search, own no repositories and cannot be collaborators. Admin > Users lists them with a "bot" badge, read-only (changes answer 409).
- The GitHub sync writes as `ervisio-sync[bot]` instead of an empty actor: activity, notifications and webhook senders show the bot. Synced pushes still start workflows only with "Run Actions on synced pushes", as before.
- Workflow job tokens act as `ervisio-actions[bot]`: they can now write on their own repository through `/api/v3` (issues, comments, pull requests, releases, statuses, check runs, contents and refs, with `contents: write`), and their pushes, comments, releases and statuses are attributed to the bot. Events of the bot never start workflows (loop protection unchanged).
- Bots in the APIs: REST v3 and webhook user objects have `"type": "Bot"`, GraphQL returns `Bot` (implements `Actor`), v1 `UserProfile` has `kind` (`user` | `bot`) and `description`, `AdminUser` has `isBot`. Bot commits use `<id>+<login>@users.noreply.<host>`, mapped back to the bot in contributor lists.
- UI: "bot" badge next to bot names in the activity feed, issue and pull request timelines and comments, workflow run actors, Admin > Users and the profile page, which shows the bot description instead of repositories. Old activity rows without an actor still show "ErvisioSync".
- OAuth apps (apps plan A1): users and organization owners register OAuth apps under Settings > Developer settings > OAuth Apps (organizations: settings tab "OAuth Apps"): name, description, homepage, optional logo URL, up to 10 callback URLs and "Enable device flow". The `client_id` is generated (`Ov23li…`); up to five client secrets are shown once, stored hashed, and list who created them and when they were last used. Editing, revoking secrets and deleting an app (which revokes every grant and token) are audited. Migration 00300 adds `oauth_apps`, `oauth_app_secrets`, `oauth_grants`, `oauth_codes` and `tokens.grant_id`; the built-in clients `eg` and `gh` become system rows of `oauth_apps` with unchanged behaviour.
- OAuth web application flow with GitHub's wire format: `GET /login/oauth/authorize` (SPA consent page; `client_id`, `redirect_uri` with GitHub's matching rules, `scope`, `state`, PKCE `S256`), skipped when the same or narrower scopes are already granted; single-use 10-minute codes; `POST /login/oauth/access_token` now also takes `code` with `client_secret` (form or HTTP Basic) or a PKCE `code_verifier`, answering `bad_verification_code`, `incorrect_client_credentials` or `redirect_uri_mismatch` like GitHub. Registered apps with the device flow enabled can use `/login/device/code`.
- Tokens issued to registered apps belong to the user's grant (at most ten live per app and user) and are listed under Settings > Applications with scopes and last use, not among the personal access tokens; "Revoke" deletes the grant and all its tokens.
- GitHub-compatible `/api/v3/applications/{client_id}/token` (`POST` check, `PATCH` reset, `DELETE`) and `DELETE /api/v3/applications/{client_id}/grant`, authenticated with the client id and secret.
- Instance setting `security.app_registration` (`everyone`, `org_owners`, `admins`) decides who may register OAuth apps (and the Apps of phase A2); exposed as `appRegistration` in `/api/v1/meta`.
- v1 API: `/user/oauth-apps`, `/orgs/{org}/oauth-apps`, `/oauth-apps/{clientId}` (+ `/secrets`), `/user/oauth-authorizations`, `/user/oauth/authorize`.

## [1.10.1] - 2026-11-16

### Fixed

- Web editor: committing a change to an existing branch failed with "invalid branch: reserved name" (the page sent the full ref `refs/heads/…`); the API now also accepts the full name.

## [1.10.0] - 2026-11-16

### Added

- Issue lock and delete over the API: `PUT`/`DELETE /repos/{owner}/{repo}/issues/{n}/lock` (`lock_reason`), GraphQL `lockLockable`, `unlockLockable` and `deleteIssue`, and a v1 `DELETE /repos/{owner}/{name}/issues/{number}` for repository admins (audited, issues only). The issue page has a "Delete issue" menu item with a confirmation dialog.
- Releases in the GitHub-compatible API: `POST /repos/{owner}/{repo}/releases/generate-notes` ("What's Changed" with pull request titles, authors and links, plus a "Full Changelog" line), `generate_release_notes` on create, and `make_latest` (`true`, `false`, `legacy`) on create and update; `GET .../releases/latest` honours it (new `releases.make_latest` column, migration 00280).
- Pull request merge: a repository admin can merge past the review and status check requirements of a branch protection rule that has "admins bypass" set; auto-merge never bypasses. `PUT .../pulls/{n}/merge` already took `merge_method`, `commit_title`, `commit_message` and `sha`.
- GraphQL `CheckRun.isRequired` and `StatusContext.isRequired` (`pullRequestNumber` argument), true for the required status checks of the base branch protection rule.
- Repository stars: `PUT`/`DELETE /repos/{owner}/{name}/star`, `GET /repos/{owner}/{name}/stargazers` and `GET /users/{username}/starred` (only repositories the caller can read). Every `Repo` now carries `starsCount` and `starred` (false when signed out), and explore accepts `sort=stars`. The GitHub-compatible API fills `stargazers_count`/`watchers_count` and serves `PUT`/`DELETE`/`GET /user/starred/{owner}/{repo}`, `GET /user/starred`, `GET /users/{username}/starred` and `GET /repos/{owner}/{repo}/stargazers` (with `application/vnd.github.star+json` support).
- Repository header on every repository page: owner avatar, owner / name, visibility, and Pin, Watch (notification level), Fork and Star (with the star count) buttons; signed out they lead to sign-in. On narrow screens the labels hide and icons and counts stay.
- "Code" drop-down on the repository home: HTTPS / SSH / CLI clone URL with copy, Download ZIP and Download tar.gz. It replaces the Clone dialog and the archive entries of the ⋯ menu. The About sidebar shows the star count.
- Profile README: the README of the public repository `username/username` appears above the repositories on the profile, with an edit pencil for the owner; owners without one get a card that creates the repository and its README.md.
- Avatar upload: `PUT /user/avatar` takes a PNG, JPEG or GIF (up to 2 MiB, 4096x4096), crops it to a centred square, scales it to 460x460 and stores a metadata-free PNG under `avatars/<sha256>.png`; `DELETE /user/avatar` clears the avatar. Images are served publicly and immutably at `/avatars/<sha256>.png`. The profile settings show a preview with Upload and Remove; the external URL field stays as an alternative.
- Avatar storage in Admin > Storage (`GET`/`PUT /admin/storage/avatars`): local storage or any running target (S3, SFTP), and an optional public base URL for a CDN. Applies at once to new uploads; existing avatars are not moved and stay reachable from any running target.
- OAuth device flow for command line clients (RFC 8628, GitHub compatible): `POST /login/device/code` and `POST /login/oauth/access_token` (form or JSON, JSON or form-encoded answers, GitHub error codes with `slow_down` backoff), an approval page at `/login/device` (`?user_code=` pre-fills the code) backed by `GET`/`POST /user/device/{userCode}`. Built-in clients: `eg` (`Ov23liErvisioEgCli01`) and the GitHub CLI. The device gets a personal access token named `eg on <host> (device)` with the requested GitHub scopes mapped to token scopes (default `repo read:org workflow`); expired codes are purged by the hourly identity cleanup. See docs/api-v3.md.
- GitHub sync: "Run Actions on synced pushes" (`runActions` on the sync link, off by default, mirror and sync modes). Commits arriving from GitHub start the workflows like a push, as `ervisio-sync[bot]`; pushes of workflow tokens and of Ervisio to GitHub still start nothing. See docs/github-sync.md.
- Import of GitHub Actions: `POST /repos/{owner}/{name}/actions/github/import` and the "Import from GitHub" card in the repository secrets and variables settings read the repository and environment variables (existing ones kept unless asked), the secret names (listed as "secrets to fill in" until set) and the latest 100 workflow runs. The repository import has a new `actions` kind doing the same. A missing permission is reported, not fatal.
- GitHub run history: imported runs are stored read-only (`actions_external_runs`, at most 500 per repository), refreshed after every sync run, and listed in the Actions run list with a GitHub badge linking to their logs on GitHub.
- GitHub-compatible API (`/api/v3`) for the `eg` CLI: forks (`GET`/`POST /repos/{owner}/{repo}/forks`, answering the existing fork on a repeat), `POST /repos/{owner}/{repo}/merge-upstream` (fast-forward only, `409` when the branch diverged), `fork`, `forks_count`, `parent` and `source` on repository objects (also `isFork`, `parent` and `forkCount` in GraphQL), `auto_init`, `gitignore_template` and `license_template` on repository creation, `GET /gitignore/templates[/{name}]` and `GET /licenses[/{license}]`, and `GET /search/repositories`, `/search/issues`, `/search/code` (`repo:` required) and `/search/users`. See docs/api-v3.md.
- Repository creation with a first commit: `autoInit`, `gitignoreTemplate` and `licenseTemplate` on `POST /user/repos` and `/orgs/{org}/repos` write one "Initial commit" with README.md, a .gitignore and a LICENSE from embedded templates (gitignore: C, Go, Java, macOS, Node, Python, Rust, Windows; licenses: MIT, Apache-2.0, GPL-3.0, BSD-3-Clause, MPL-2.0, Unlicense). The new repository dialog has an "Add a README file" box.
- `POST /repos/{owner}/{name}/merge-upstream`: fast-forwards a fork branch to its parent.
- GitHub-compatible Actions API (`/api/v3`) for `eg run`, `eg workflow`, `eg secret` and `eg variable` (and `gh`): workflows (list, get, `dispatches`), runs (filters `branch`, `event`, `status`, `actor`, `head_sha`, `created`; attempts, jobs with steps, `rerun`, `cancel`), run logs as a zip in GitHub's layout and job logs as text, artifacts (list, get, zip download through a signed URL, delete), repository secrets with `GET .../actions/secrets/public-key` and libsodium sealed-box uploads (key derived from the master key), and variables. Runs imported from GitHub are listed with `"external": true` and their GitHub `html_url`. Not available: workflow enable/disable, `rerun-failed-jobs`, run deletion.

### Fixed

- `/api/v3/`: the token settings link is `current_user_authorizations_html_url` and points at `/settings?section=tokens` (it was `/settings/tokens`, which the web UI does not serve).
- SFTP: a failed directory creation names the remote directory, and the form explains that a relative remote folder starts from the login directory (an absolute one such as `/erepo` fails on a Hetzner Storage Box, whose writable space is `/home`).
- Avatars set to an external https URL load: the Content-Security-Policy allowed only same-origin images.
- Repository tabs: Code no longer stays highlighted on Issues, Pull requests or Actions.
- Contributors in the repository sidebar link to their profile.
- An avatar URL that does not load shows the initials instead of a broken image.
- Home activity: events with no user behind them (GitHub sync, imports) show "ErvisioSync" with a bot badge instead of "Someone".
- Actions: workflows of repositories imported or synced from GitHub are listed. The workflow list came only from past runs, and the import (quiet) and the sync (no actor) never start one, so the list stayed empty; it now reads the workflow files of the default branch too.

## [1.9.0] - 2026-11-16

### Added

- Admin > Storage: **Fetch from the server** fills the known hosts of an SFTP target with the host keys the server offers (ed25519, ECDSA, RSA) and shows their SHA256 fingerprints, so no `ssh-keyscan` is needed. New endpoint `POST /admin/storage/host-keys`; it connects without signing in and refuses the same addresses as storage targets.

### Fixed

- Admin > Storage: a failed connection test now marks the wrong fields (for example an upper-case name or missing known hosts) instead of showing only "invalid storage configuration".

## [1.8.0] - 2026-11-16

### Added

- SFTP storage targets can sign in with a password instead of a private key. In Admin > Storage the form has a **Sign-in method** choice (private key or password); the password is sealed with the master key like the other credentials, and saving one method replaces the credential of the other. In `config.toml` an `sftp` target accepts `password_file`, alone or together with `key_file`. The server key is still always verified against the known hosts.

## [1.7.0] - 2026-11-16

### Added

- Public user profiles at `/{username}` (also reachable signed out) with the user's repositories, and a "Your profile" entry in the user menu. New endpoint `GET /users/{username}` (`UserProfile`: username, display name, avatar, join date); unknown, organization and suspended names answer 404.

### Changed

- Repository lists (organization, my repositories, profile, Explore) follow GitHub: filter bar with find, type and sort, and rows with visibility, description, last update and size. The organization page gets a GitHub-style header and a side column with people and teams.
- Settings pages (account, repository, organization, instance admin) follow GitHub's layout: grouped side menu with an accent bar, open sections titled on a rule, stacked fields, bordered lists and tables, and a danger zone in a red-bordered box.

### Fixed

- Public repositories can be browsed without signing in: code, history, branches, tags, compare, code search, releases, issues, pull requests and Actions runs no longer redirect anonymous visitors to the login page. A missing or private repository asks them to sign in instead. Write pages (edit, new file, new issue, release form, settings) still require a session.

## [1.6.0] - 2026-11-16

### Added

- External storage from the web admin: Admin > Storage can add, edit and delete S3-compatible and SFTP targets and change replicas, cache and (while a policy is empty) the primary of each policy. Credentials are typed in the form, sealed in the database with the master key and never returned by the API (only `hasSecretKey`-style flags). A connection test works on an unsaved form. Changes apply after a restart; targets of `config.toml` stay read-only. New endpoints: `GET /admin/storage/config`, `PUT` and `DELETE /admin/storage/targets/{name}`, `PUT /admin/storage/policies/{policy}`, `POST /admin/storage/test`. Safeguards: the primary of a policy with objects cannot change; a target that holds objects cannot be deleted and keeps its location locked (credentials can still be rotated); changing an address requires typing the credentials again; the server refuses link-local, cloud metadata, unspecified and multicast addresses; saves are one transaction with an advisory lock; at start objects are counted and a stored configuration that would hide them is not applied (the page shows the cause). CLI: `ervisio-repo storage overlay show` and `clear [--force]` for recovery.
- Repository home sidebar: language breakdown of the current ref, computed from
  file sizes (`GET /repos/{owner}/{name}/languages`). Vendored, generated and
  documentation files are left out.

## [1.5.0] - 2026-11-15

### Added

- Web: in the Console layout the repository home has a sidebar on the right with About (description, visibility, default branch, link to the README), Releases (the latest one and a link to the others) and Contributors (avatars and count). The description moves there, and the repository home uses a wider 1216 px column. Below 1000 px the sidebar sits under the README.
- API: `GET /repos/{owner}/{name}/contributors` lists the authors of a ref by number of commits, over the newest 50,000 commits. It never returns e-mail addresses; an author is linked to an account only through a verified address.

### Changed

- Release: the Docker image and the native packages are built for amd64 only for now, which removes the emulated arm64 build from the release. `install.sh` stops with a clear message on arm64. The image workflow can also be started by hand for an existing tag.

## [1.4.0] - 2026-11-15

### Changed

- Web: the default theme now uses GitHub colours, light and dark, with visible borders on inputs, cards and menus and tighter corners (6, 8 and 12 px). System, Light and Dark use this palette. The previous palettes stay available under Settings, Appearance as OLED (dark) and Soft (light). Accounts keep the theme they had saved: Light and Dark switch to the new colours, and you pick OLED or Soft to get the old ones back.
- Web: Home has two columns. Your repositories sit on the left with a filter, pinned ones first and a New button. On the right, Waiting for you groups assigned issues, review requests and failed runs in tabs, and recent activity is listed by day. The instance health card is gone: administrators see one warning line, linked to Administration, only when storage reports warnings or no runner is online.
- Web: in the GitHub palette, selected items in side menus use the blue accent in every section, comment headers are plain grey, settings pages share the width of the other repository pages and failed jobs have a red border. Comment counts and the diff Comment button use a speech-bubble icon. The run page no longer shows the layout switch.
- Web: in the Console layout the repository pages drop the tall header. The Private or Public label sits next to the repository name in the top bar and the description shows only on the repository home. Files are a table with fixed columns under the latest commit, the README has its own box and reads as a document, and the file view keeps Code, Blame, Raw and History in the toolbar with Edit, Download and Delete in a ⋯ menu. Repository pages use a 1060 px column.
- Web: the Actions run page lists the jobs in a column on the left and shows the steps of the selected job on the right. Each step opens on its own log, and the failed or running step starts open. The summary card becomes one line under the title, log timestamps are hidden until you choose Show timestamps, each step log has a search field and lines marked as errors are highlighted. The job graph, the compact graph and the time-bar view are gone.
- Web: issue and pull request pages have two columns. The conversation is on the left. On the right a Status box holds the state and the main action, with assignees, labels, milestone, reviewers and notifications under it, each with one edit button. For a pull request the Status box lists what blocks the merge and contains the merge button, auto-merge and Update branch; the merge box at the end of the conversation is gone. Edit and delete on a comment, and Lock conversation, moved into ⋯ menus. The new issue form uses the same two columns. On small screens Status comes first and the details open from one row.
- Web: settings and administration pages have a compact one-line title, a left menu with the same style everywhere and sections in bordered boxes with one row per setting. The danger zone has a red border and no fill. Administration no longer repeats its sections in the top bar, and the settings search shows only on menus with 13 or more items. These pages share the 1060 px column of the repository pages.
- API: `theme` in the user preferences accepts `oled` and `soft` (migration 00240).

## [1.3.0] - 2026-11-11

### Changed

- Web: the Console layout drops the acrylic rail and channel column for a single top bar. The first row holds the logo, the owner / repository switcher, search, notifications, New and the account menu; the second row holds the tabs of the current context. In a repository you see Code, Issues, Pull requests and Actions, and More opens Commits, Branches, Tags, Releases, Search and Settings. Pages sit in a centred 920 px column on a flat background, body text is set at 1.65 line height and code keeps its own tighter spacing.
- Web: in the Console layout the repository home shows only the repository name and description. The bar under it has the branch switcher, Clone and a ⋯ menu with History, Add file, the source archives, Pin, Fork and Settings. Files sit in a borderless list and the README reads as a page of its own. Foglio and Corsie are unchanged.

## [1.2.0] - 2026-11-06

### Changed

- Web: the Console layout has a new acrylic look. A rail of rounded tiles (home, you and your organizations, New, Explore; notifications, Administration, account) sits next to a 248 px channel column that follows the context: global navigation with pinned and recent repositories, repository sections grouped as Code, Collaboration, Automation and Manage, organization tabs or the administration pages, with the account card at the bottom. The page sits on a glass panel over slowly moving accent shapes (still with reduced motion); text weights are lighter. Below 720 px a bottom bar (Home, Explore, Notifications, Menu) replaces rail and column, which opens as a drawer. Foglio and Corsie are unchanged.

## [1.1.0] - 2026-11-06

### Changed

- Web: the Console shell now has a 264 px sidebar with an owner / repository switcher, grouped navigation (global, repository or organization), recent repositories and an admin-only Administration block. A top bar adds a search field (repository scope, `/` shortcut), a New menu (repository, organization), the notifications count and a user menu, which now holds Sign out. Below 900 px the sidebar opens as a drawer.
- Web: Home is a dashboard (needs your attention, activity, recent repositories, instance health for admins). The instance details moved to the new `/admin` overview. New `/orgs` page; `/_ui` is no longer linked from the navigation.
- Web: account, repository and organization settings share one layout: grouped sub-navigation with search, two-column rows with a changed marker, a sticky save bar that warns before leaving with unsaved changes, and a danger zone. Organization webhooks, secrets, variables and runners moved under Settings.
- Web: in the Console layout the repository pages no longer repeat their tab bar; Commits, Branches, Tags and Search joined the Repository group in the sidebar.

### Added

- Web: instance administration area at `/admin`, sharing the settings layout with a sub-navigation: Overview, Users (search, role and suspended filters, paging; a detail page to change the role, suspend or restore, and reset two-factor, each behind a confirmation with a clear message when the server refuses the change to yourself or the last admin), Invitations (create a single-use link shown once, list with status, revoke; replaces the old invite form on the overview), Instance settings in eight sections (Authentication, Registration, Email, Git & SSH, Actions, Webhooks, Appearance, Server) with a source badge, locked keys, per-key errors and a restart-required notice, and the existing Storage, Runners and Audit pages.
- Web: Home reads the dashboard endpoints: Needs your attention (assigned issues, review requests, failed runs, in tabs), the Activity feed and pinned repositories first in Recent repositories. New public `/explore` page (search, sort, paging; works signed out) with an Explore entry in the navigation. A pin toggle sits on the repository header and on repository list rows (a toast explains the 12-pin limit). Account settings gain an Appearance section (theme and layout); the effective layout is the user preference, then the instance default from `/meta`, then Console, and the theme is applied from the server. localStorage only caches the last values to avoid a flash on load.
- API: dashboard endpoints. `GET /user/issues` (assigned, created, mentioned or review-requested issues and pull requests), `GET /user/actions/runs` (recent runs, filter by status or conclusion), `GET /user/activity` (pushes, issues and pull requests opened, closed or merged, releases and comments), `GET /explore/repos` (public repositories, anonymous allowed, sort by updated or name, search), `GET /user/pins`, `PUT` and `DELETE /user/pins/{owner}/{name}` (at most 12 ordered pins) and `GET` and `PATCH /user/preferences` (theme and layout). All of them only cover repositories the caller can read. Migration 00230 adds `activity_events`, `user_pinned_repos`, `user_preferences` and the `repo_readable` SQL function.
- API: instance admin endpoints. `GET /admin/users` (search, role and suspended filters, paginated), `GET` and `PATCH /admin/users/{login}` (role, suspend; suspending signs the user out everywhere and revokes their tokens; an admin cannot demote or suspend themselves or the last active admin, 409), `DELETE /admin/users/{login}/2fa` (audited), `GET /admin/invites` (without tokens) and `DELETE /admin/invites/{id}`.
- API: `GET` and `PUT /admin/settings`. Instance settings edited from the web are stored in the database (migration 00220, `instance_settings`) and override `config.toml` at the next start; each key reports its value, the file value, the source, whether it is locked and whether a restart is pending. Keys listed in `[settings] locked` or set by an `EREPO_` variable cannot be overridden. An invalid stored override is skipped with a warning and never blocks the start.
- Config: `ui.default_layout` (`console`, `foglio` or `corsie`), exposed as `defaultLayout` in `GET /meta`.
- Plugin API: settings now show the effective values with the web overrides applied; saving a key from the plugin writes `config.toml` and removes its web override.
- Plugin: the Access page gains a Web interface card with the default layout (`ui.default_layout`).
- Web: repository Collaborators page, label and milestone editing and deletion, team editing and team members, organization deletion, a Fork button on repository pages, single-use sign-up invitations on the admin overview, and a Storage page (state, size, pin, unpin, evict) for instance admins in repository settings.

### Fixed

- Plugin: the settings pages crashed with "Cannot use 'in' operator … in undefined" against a server older than 1.0.4, whose `GET /settings` has no `values`; they now say the server must be updated.
- Plugin: the save bar and row hovers were transparent because `--raise` is not a core token; the plugin now defines it.

## [1.0.5] - 2026-11-04

### Fixed

- Plugin: the page failed to load with "React is not ready" because the settings context was created at import time, before `activate()` set React.

## [1.0.4] - 2026-11-04

### Added

- Plugin: new layout with an overview (service, repositories, space, runners, containers, access), a maintenance page (update to the plugin's version, start, stop, restart, configuration check, live logs) and settings pages for access, mail, Git and SSH, Actions, webhooks, logs and address.
- Plugin API: every common setting is editable (`GET`/`PUT /api/plugin/settings` with flat `section.key` values and per-field 422 errors), `POST /api/plugin/config/check`, `POST /api/plugin/mail/test`, `POST /api/plugin/runners/token`, `DELETE /api/plugin/runners/{id}`, and instance counts in `/status`.

### Fixed

- Plugin: a stopped server shows its last log lines and a start button instead of the install wizard; the dashboard widget no longer asks for the admin unlock; client checks match the server (durations with `d`/`w`, sizes with a unit).
- Plugin API: `configWritable` reflects whether the file can actually be written; a config file that does not parse is reported instead of silently showing the running values; settings writes are serialized; `public_url` accepts any http(s) URL.
- Sizes print in the unit that gives the smallest whole number (`2GiB` instead of `2147483648B`).
- `setup.sh` keeps an existing `BIND_ADDRESS` on re-run.

## [1.0.3] - 2026-11-04

### Fixed

- The server no longer exits at startup when Actions is enabled and no `actions` storage policy exists: the actions cache and artifacts are disabled with a warning. The generated and packaged configs now include `[storage.policy.actions]`.
- `setup.sh` and `setup.bat` build the app image from the checkout when the published image cannot be pulled, instead of starting whatever image is already tagged locally.

## [1.0.2] - 2026-11-04

### Fixed

- The Docker image build copies `web/.npmrc`, so `npm ci` in the web stage keeps `legacy-peer-deps` and no longer fails on the `openapi-typescript` peer range. v1.0.1 was tagged but never published because of this.

## [1.0.1] - 2026-11-04

### Added

- The Docker image is published as `ghcr.io/ervisio/ervisio-repo` (linux/amd64 and linux/arm64). `deploy/docker/compose.yaml` uses it, tagged with the release it ships with (`ERVISIO_VERSION`), and `setup.sh`/`setup.bat` pull it before starting; when the pull fails, compose builds the image from the checkout.
- The Ervisio core plugin (`repo`) is released as `repo-<version>.tar.gz` with its `.sha256` next to the server packages, and its version follows the server release.

### Fixed

- `scripts/release/build.sh` renders the nfpm config before packaging, since nfpm does not expand environment variables in `contents` paths.

## [1.0.0] - 2026-11-04

### Added

Phase 0, foundations (see `docs/PLAN.md` section 11):

- Monorepo scaffold, `Makefile`, `CLAUDE.md`, MIT license, English and Italian README.
- TOML configuration with `EREPO_*` environment overrides and validation.
- `ervisio-repo serve` with `/healthz`, `/readyz`, `/metrics` (localhost only) and `GET /api/v1/meta`; `migrate` and `version` commands.
- Go 1.26 minimum (`go.mod`).
- PostgreSQL pool (pgx), embedded goose migrations, sqlc queries, River job queue.
- OpenAPI pipeline: `api/openapi.yaml` to a Go strict server (oapi-codegen) and a TypeScript client (openapi-typescript).
- Empty React SPA (Vite, TanStack Router and Query, i18n en/it) embedded in the server binary.
- Development environment in `deploy/docker/compose.dev.yaml`: PostgreSQL, MinIO (`bitnamilegacy/minio`, since the official images are no longer published), SFTP, Mailpit.
- GitHub Actions CI: gofmt, go vet, golangci-lint, govulncheck, race tests, ESLint, web tests, generated-code drift check.

Phase 1, storage layer:

- `blob.Store` interface with `local`, `s3` (AWS SDK v2, conditional writes, presigned URLs) and `sftp` (connection pool, lock-file conditional writes) drivers, plus a shared conformance suite run against local, MinIO and OpenSSH (`atmoz/sftp`) in testcontainers; `EREPO_STORAGE_BIG=1` raises the large object to 5 GiB.
- Wrappers: `crypt` (chunked AES-256-GCM with range reads on ciphertext), `retry` (backoff on transient errors), `metered` (Prometheus metrics; several targets share one registry).
- `tier` engine for content-addressed objects: per-data-type policies, primary-first writes with SHA-256 verification, LRU cache with budget, shares and TTL, fallback to the primary when the cache loses an object, replication and verification jobs (River), `storage_objects` table (migration 00010).
- Storage configuration keys: `prefix` (s3), `root` and `known_hosts_file` (sftp, required: host keys are always verified). Credential, key and known-hosts files must not be readable by group or others. The master key file accepts 32 bytes as hex or base64.
- `ervisio-repo storage test <target>`: write, stat, read, range read, list and delete probe on one target.
- Admin API `GET /api/v1/admin/storage` and `POST /api/v1/admin/storage/{target}/test`, reachable only through direct loopback requests with a loopback `Host` header (against DNS rebinding), and rejecting cross-site writes, until authentication lands in phase 2.
- Admin page `/admin/storage` with targets, policies, caches, warnings and the connection test result.

UI phase, design kit:

- Design tokens, three switchable layouts (console, sheet, lanes) and the app shell.
- Components on Radix primitives: Button, Badge, Card, Dialog, EmptyState, Icon, Input, Menu, Select, Table, Tabs, Toast; component catalog at `/_ui`.
- Playwright visual reference tests at 1280x800 and 390x844 (`npm --prefix web run test:visual`).

Phase 2 foundation, identity and organizations:

- Migration 00020: `namespaces` (one case-insensitive namespace for users and orgs), `users`, `emails`, `passwords`, `sessions`, `one_time_tokens`, `invites`, `orgs`, `org_members`, `audit_log`; sqlc queries in `identity.sql`, `sessions.sql`, `audit.sql`.
- `internal/auth`: argon2id hashing (parameters from `[auth]`, bounded concurrency, rehash on parameter change), 256-bit opaque tokens stored as SHA-256, database sessions with idle and absolute expiry, `__Host-` cookies (HttpOnly, Secure, SameSite=Lax) rotated at login, CSRF protection, per-account and per-IP backoff, `Principal` in the request context, `RequireUser`/`RequireAdmin` middleware and OpenAPI scope enforcement. Test helpers in `internal/auth/authtest`.
- `internal/identity`: registration with `open`, `invite` or `closed` policy (the first account becomes instance admin), reserved names, login, logout, email verification, password reset and invites, all audited; mail and cleanup jobs on River. Test helpers in `internal/identity/identitytest`.
- `internal/mail`: SMTP sender (`[mail]` section, STARTTLS, implicit TLS, or none for Mailpit) with English and Italian templates.
- `internal/audit`: append-only audit log of authentication events.
- REST: `POST /api/v1/auth/register`, `/auth/login`, `/auth/logout`, `/auth/email/verify`, `/auth/email/resend`, `/auth/password/reset`, `/auth/password/reset/confirm`, `GET /api/v1/user`, `POST /api/v1/admin/invites`.
- Web API client sends the CSRF header on unsafe requests.
- Development config sends mail to Mailpit.

Phase 2, organizations and teams:

- Migration 00050: organization roles `owner`, `admin`, `member`, `billing` and a base repository permission; `teams`, `team_members`, `team_repos` (repository foreign key arrives in phase 3), `org_invites`, `quota_defaults`, `quotas`, `usage_counters`, and the organization scope of `audit_log`. Queries in `orgs.sql`, `teams.sql`, `invites.sql`, `quotas.sql`.
- `internal/authz`: organization and team role checks and the effective repository permission (`read`, `triage`, `write`, `maintain`, `admin`), with table and fuzz tests.
- `internal/orgs`: create, configure and delete organizations; members and roles (only owners grant ownership, the last owner cannot leave); teams and team members; email invitations with single-use expiring tokens, mailed by a River job (en/it template) or returned once when mail is disabled; all changes audited.
- `internal/quota`: repository and storage limits per user and organization, with instance defaults and a reusable check.
- REST: `/api/v1/orgs/*` (organizations, members, teams, invitations, quota, organization audit log) and `GET /api/v1/admin/audit` (paginated instance audit log for instance admins).

Phase 2, two-factor authentication:

- Migration 00030: `mfa_totp`, `mfa_recovery_codes`, `webauthn_handles`, `webauthn_credentials`, `mfa_challenges` and `orgs.require_2fa`; queries in `mfa.sql`.
- `internal/auth/mfa`: TOTP (RFC 6238, standard library, secrets sealed with a key derived from `security.master_key_file` when set), WebAuthn credentials and passkeys (go-webauthn v0.18.2) for passwordless login and as a second factor, ten single-use recovery codes stored as SHA-256, and the two-step login: a password login of an account with a factor answers 202 with an `mfa_pending` challenge (HttpOnly `__Host-erepo_mfa` cookie, 5 minutes, 5 attempts) and no session.
- `[auth] require_2fa = "off" | "admins" | "all"` and the organization `require_2fa` flag: an account that must have a factor and has none enrolls an authenticator app during login; its last factor cannot be removed.
- REST: `/api/v1/auth/mfa/*` (challenge, TOTP, recovery code, WebAuthn, enrollment, passkey login) and `/api/v1/user/security/*` (status, TOTP setup and removal, recovery codes, passkeys). Adding or removing a factor needs the password or a code.

Phase 2, OIDC sign-in, access tokens and keys:

- OIDC providers (`[[auth.oidc]]`, go-oidc v3 and x/oauth2) with PKCE, state and nonce; browser flow at `/auth/oidc/{provider}/login` and `/callback`, errors reported to the SPA as `?oidc_error=`.
- Account linking only from a signed-in session, never by matching email (`sec_auth_oidc_takeover` test); `GET /user/oidc`, `POST /user/oidc/{provider}/link`, `DELETE /user/oidc/{id}` (the last sign-in method cannot be removed); `GET /auth/oidc/providers`.
- Personal access tokens (`erp_` prefix, SHA-256 hash only, scopes, mandatory expiry) at `/user/tokens`, accepted as `Authorization: Bearer` on operations that declare token scopes; token callers skip the CSRF check and never reach admin endpoints.
- SSH keys (x/crypto/ssh, unique SHA256 fingerprint, RSA at least 3072 bits) and armored GPG keys (ProtonMail/go-crypto, key id, subkeys, emails) at `/user/keys/ssh` and `/user/keys/gpg`.
- Migration `00040_oidc_tokens_keys`, integration test against Dex in testcontainers.

Phase 2, web interface:

- Sign-in pages (login, registration, email verification, password reset, second factor with TOTP, recovery code or security key, TOTP enrollment when 2FA is required, passkey login, OIDC buttons and error messages) and the account settings (profile with organizations, security with re-authentication, tokens, SSH and GPG keys, linked accounts).
- Organization pages: members, teams, invitations with the invite link, settings (owners: display name, description, base permission, `require2fa`), and `/org-invite?token=` to accept an invitation. Instance audit page at `/admin/audit`.
- `require2fa` in `Org` and `OrgUpdate` (owners only).
- The Vite dev server proxies `/auth/oidc` to the backend.
- Playwright visual baselines for every new page at 1280x800 and 390x844.

Phase 3, Git hosting:

- Repositories with CRUD, visibility, rename redirects and transfer; Git wrapper over `internal/sys`.
- Smart HTTP (protocol v2, PAT or session auth, gzip, rate limits) and SSH server on port 2222 (user `git`, ed25519 and RSA host keys).
- Pack journal: managed hooks over a unix socket, self-contained push segments, sync or async durability, compaction, orphan GC, git maintenance, 100 MiB file limit outside LFS.
- Hydration with progress (SSE and SSH stderr), eviction by TTL and watermarks with a 1 hour trash, admin pin/unpin/evict.
- `prewarm`, `restore` and `recovery-kit export/import` commands; daily pg_dump backup to storage, wal-g docs.
- Account API and screens for profile, password, sessions and emails; OIDC start rate limit; per-provider `require_local_2fa`.
- Self-hosted Figtree and JetBrains Mono fonts; repository list, creation, empty page with clone instructions and settings.

Phase 4, Git LFS:

- Batch API at `/<owner>/<repo>.git/info/lfs/objects/batch` (upload, download, verify) with the basic transfer: presigned S3 URLs when the primary supports them and is not encrypted, otherwise a streaming proxy that checks sha256 and size.
- Content-addressed, instance-wide deduplicated objects under `lfs/sha256/ab/cd/<oid>`; per-repository references in `lfs_objects` (migration 00100), charged to the owner's storage quota. A repository gains an object only by proving possession of its content.
- Locks API (create, list, verify, unlock; force unlock for repository admins), also over SSH.
- `git-lfs-authenticate` with short-lived `RemoteAuth` tokens (1 hour, stored hashed) and `git-lfs-transfer` (pure SSH protocol).
- Conservative GC job every 6 hours: expired tokens, rows of deleted repositories, quota moves after transfers, objects no longer referenced by any reachable pointer after a 14 day grace, unreferenced stored content.

Phase 4, code browsing:

- `internal/gitbrowse` on `internal/git`, always under the tier Read lease: ref resolution, trees with the last commit of each entry (time budget and cache), blobs (binary detection, size limit, safe content type, LFS pointers), README, blame, paginated history (optionally per path), commits with a parsed and truncated diff, branches with ahead/behind, tags, compare from the merge base, `git grep` with a timeout and a result limit.
- REST endpoints (tag `code`) under `/api/v1/repos/{owner}/{name}/`: `refs/resolve`, `tree`, `blob`, `readme`, `blame`, `commits`, `commits/{sha}`, `branches`, `tags`, `compare`, `search/code`, `POST contents`; plus `GET /api/v1/search/repos`, a name search that respects visibility.
- Streaming downloads outside the request timeout: `raw?ref=&path=` (nosniff, sandbox CSP, text always as `text/plain`) and `archive?ref=&format=zip|tar.gz` (`git archive`).
- Web edit (create, update, delete a file) without a working tree: `hash-object`, `mktree`, `commit-tree` and a compare-and-swap `update-ref` under the Write lease and inside a hook session, so the journal records it like a push; push permission, quota and stale `sha` (409) checked.

Phase 4, releases:

- Releases and assets (migration 00110) under `/api/v1/repos/{owner}/{name}/releases`: list, create, latest, update, delete; drafts visible only to writers; a missing tag is created at publish and kept when the release is deleted.
- Asset upload (raw body) and download (single Range, download counter) as streaming routes outside the request timeout; bytes stored with the `releases` storage policy (fallback `lfs`) and charged to the owner's quota.
- `releases_cleanup` job removes orphaned asset objects older than 2 hours.

Phase 4, web UI:

- Code view: repository sub-navigation, tree with last commit per entry, branch/tag switcher, breadcrumb, clone dialog, archive menu (zip, tar.gz) and README rendered by an in-house safe Markdown renderer (no raw HTML, same-ref relative links, images from `/raw`).
- File view: Shiki highlighting with the JavaScript regex engine (no WASM, CSP-safe) mapped to the `--syn-*` tokens, lazy-loaded per language; line links (`#L`), blame, Markdown preview, raw, download, image/LFS/binary notes; virtualized rows above 1500 lines.
- History (paginated, optionally per path), commit page with message and diff, branches with ahead/behind, tags, compare with swap.
- Own diff renderer: unified on narrow screens, unified or split on desktop, file list, collapsible files, `--ok-s`/`--err-s` rows, virtualized per file.
- In-repo code search (regexp, case, path) and a global repository search palette (Ctrl/Cmd+K) in all three shells.
- Web edit with lazy-loaded CodeMirror 6 (CSP nonce): create, edit and delete a file, commit to the branch or to a new branch, conflict dialog on a stale `sha` (409).
- Releases: list, detail with notes and assets, create/edit form, asset upload with progress and cancel, download, delete.
- New dependencies: `shiki`, the `@codemirror/*` packages needed for the editor and `@lezer/highlight` (previously transitive).

Phase 5, branch protection:

- Branch protection rules and tag rules (migration 00130) under `/api/v1/repos/{owner}/{name}/branch-protections` and `/tag-rules`: CRUD for repository admins, glob patterns (`*`, `**`, `?`, `[...]`) with the most specific rule winning, and `POST .../branch-protections/evaluate` to dry-run a ref update.
- Branch rules: restrict pushes to users and teams, block force pushes and deletions, require linear history, require signed commits (GPG and SSH signatures checked against the pusher's verified keys), required approvals, CODEOWNERS reviews, stale review dismissal and required status checks (strict mode: up to date with the base); admins may bypass.
- Tag rules: minimum permission (write, maintain, admin, none) to create, move and delete matching tags, plus allowed users and teams.
- Enforcement in the git hooks for SSH and HTTP pushes (pre-receive) and for server-side ref updates such as web edits (reference-transaction `prepared`); a rule that cannot be checked refuses the update, and the refusal is shown to the git client and returned as 403 by the web edit API.
- CODEOWNERS parser (`CODEOWNERS`, `.github/`, `docs/`) with `@user`, `@org/team` and verified email owners; `PullRequestStatus` reports approvals, missing checks and code owner groups for the pull request merge.
- The hook server now also runs without a remote storage tier, so the rules apply on every installation.

Phase 5, GitHub sync:

- GitHub connections (migration 00140, `/api/v1/github/connections`) owned by a user or an organization: GitHub App installations (JWT RS256 signed with the standard library, cached installation tokens) or fine-grained tokens, for github.com or a GitHub Enterprise Server (instance admins only). Private keys, tokens and webhook secrets are sealed with AES-256-GCM under a key derived from the master key; without `security.master_key_file` connections cannot be created. `POST .../check` tests the credentials.
- One-off import of the git data of a GitHub repository (`POST /api/v1/github/imports`, status at `/repos/{owner}/{name}/github/import`): a background job fetches all branches and tags into a new repository. The `ghsync.Importer` interface is the extension point for issues, pull requests and releases.
- Per-repository link (`/repos/{owner}/{name}/github/sync`) in one of three modes: pull mirror (read-only, pushes are refused in the git hooks), backup to GitHub (push after every local push, nightly check, optional repository creation) and bidirectional sync (fast-forwards in both directions, divergent branches kept at `refs/heads/sync-conflict/github/<branch>` and resolved with keep Ervisio, keep GitHub or merge request; `trustGithub` patterns let GitHub win). Deletions propagate only with `prune`; Git LFS objects are not sent and the link reports it.
- Scheduled runs (interval of 10 minutes to 7 days) with exponential backoff on failures, per-ref state and errors (`.../github/sync/refs`), manual run (`.../github/sync/run`) and debounced runs after local pushes.
- Webhook receiver `POST /api/v1/github/webhook/{connectionId}` with `X-Hub-Signature-256` verification (constant-time compare); a push schedules the mirror and sync links of the pushed repository.

Phase 5, issues:

- Issues (migration 00120) under `/api/v1/repos/{owner}/{name}/issues`: list with filters (state, labels, milestone, assignee, author, mentioned, text search, sort), create, edit, open/close with reason (completed, not planned, duplicate), lock/unlock, body edit history. Issues and pull requests share one number sequence per repository (`issues.NextNumber`).
- Comments with edit history and deletion, reactions (`+1`, `-1`, `laugh`, `hooray`, `confused`, `heart`, `rocket`, `eyes`) on issues and comments, timeline of events (labels, assignees, milestones, renames, state changes, locks, references).
- Labels and milestones (with due date and open/closed counts) per repository, managed by triagers.
- References in Markdown: `@user` mentions, `#N` and `owner/repo#N` cross-references and commit ids, outside code; references from repositories the viewer cannot read are redacted on the timeline.
- Closing keywords (`close`, `fix`, `resolve` and their forms) in commits pushed to the default branch close the referenced issues (`issues.CloseFromText`, also usable for merged pull requests).
- Issue templates and forms from `.github/ISSUE_TEMPLATE` of the default branch, with `config.yml` (blank issues, contact links).
- Issue attachments: upload (`POST .../issues/attachments?name=`, raw body, 25 MiB by default, charged to the owner quota), download (`GET .../issues/attachments/{id}/download`, range requests, images inline and everything else as a download with a sandboxed CSP) and deletion; a periodic job removes orphaned objects.
- Transactional event outbox (`internal/events`): producers emit events in the transaction of the change, a River job delivers them to the registered handlers with retries. Pushes (transports and web edits) publish `push` events through the hook server.

Phase 5, pull requests:

- Pull requests (migration 00150) under `/api/v1/repos/{owner}/{name}/pulls`: an issue of kind `pull` plus head and base refs, from the same repository or a fork (`headRepo`); list with state, base, head (`owner:branch`), author and sort filters; create (draft or ready), edit title, body, base, draft and open/closed state; commits, changed files and diff against the merge base.
- Test merge on every push to the head or base branch (`git merge-tree`), kept in `refs/pull/<n>/head` and `refs/pull/<n>/merge`, with the mergeable state and the conflicting files; a push to the head records a `head_updated` timeline event and a `synchronize` event.
- `GET .../mergeability` combines the conflict check with the branch protection requirements (approvals, code owners, required checks, up-to-date base). `POST .../merge` merges with the `merge`, `squash` or `rebase` method, through the managed hooks, optionally checking the expected head and deleting the head branch; unmet requirements answer 405. Auto-merge (`PUT`/`DELETE .../auto-merge`) merges as soon as a push, status or review completes the requirements.
- Reviews: pending reviews with draft comments, submit as approve, request changes or comment, delete a pending review, dismiss (writers); requested reviewers. Reviews feed the branch protection approvals and code owner checks.
- Inline review comments on the diff (single or multi-line, left or right side), replies, edit, delete, resolve and unresolve threads; comments are re-anchored on new pushes or marked outdated. Suggestions (```` ```suggestion ```` blocks) can be applied as a commit on the head branch.
- Forks (`/api/v1/repos/{owner}/{name}/forks`): create a fork with the branches and tags of the parent under the caller or an organization, list the forks of a repository.

Phase 5, webhooks and notifications:

- Outgoing webhooks (migration 00160) per repository (`/api/v1/repos/{owner}/{name}/hooks`, repository admins) and per organization (`/api/v1/orgs/{org}/hooks`, owners and instance admins): GitHub format (`X-GitHub-Event`, `X-GitHub-Delivery`, `X-Hub-Signature-256`, GitHub-shaped payloads) or the native `ervisio` envelope; events from the outbox (push, issues, comments, pull requests, releases) plus `ping`.
- Deliveries run as River jobs with exponential backoff; the delivery history keeps truncated request and response, with redelivery and ping endpoints. Secrets are sealed with the master key (AES-GCM, like the GitHub sync tokens) and never returned or logged.
- SSRF guard at dial time: loopback, private, link-local and other non-public addresses are refused unless the hook allows private targets or the address is in the `webhooks` CIDR allowlist; redirects are not followed.
- Releases publish `release` events (published, edited, deleted) through the outbox.
- Notifications (`internal/notify`) under `/api/v1/notifications`: one thread per user and subject (issue, pull request, release) with a reason (review requested, assigned, mentioned, author, comment, state change, subscribed), read/done state, unread count, mark-all-read, per-thread subscriptions and per-repository watch levels (`/repos/{owner}/{name}/subscription`: watching, participating, ignoring). Recipients that cannot read the repository are skipped.
- Email notifications through `internal/mail` (templates `notification` in English and Italian), sent unless the thread was read or superseded meanwhile, with an opt-out in the notification settings.

Phase 5, web UI:

- Issues: list with state, label, milestone and sort filters plus search, detail with the conversation (comments, reactions, timeline events, lock), sidebar for assignees, labels, milestone and repository watch level, and a new issue form with issue templates.
- Pull requests: list, detail with conversation, reviews (dismiss) and merge box (mergeability checks, merge method, delete branch, auto-merge), commits tab, and files tab on the diff viewer with review comment threads (reply, resolve, edit, delete), pending reviews and "apply suggestion".
- Notifications inbox (`/notifications`) with unread, participating and all filters, mark read, done, ignore and mark all read, plus an inbox entry in the navigation and email opt-out under the account settings.
- Repository settings sections for branch protection, tag rules, webhooks (deliveries, details, redeliver, ping) and GitHub (connections, sync link and status with divergence resolution, import); organization webhooks for owners.
- Three list layouts chosen per user and kept in `localStorage`: dense rows (default), filter column, and split view with a preview pane and `j`/`k` navigation. The filter column layout shows a symmetric six-column strip on the detail pages; the split view adds a previous and next bar (`wk-pnav`). Label chips and avatars pick black or white text with at least 4.5:1 contrast.
- Strings in the new `work`, `issues`, `pulls`, `notifications`, `protection`, `hooks` and `github` catalogs, in English and Italian; styles in `web/src/styles/work.css`.

Phase 5, GitHub import of issues, pull requests and releases:

- The GitHub import (`POST /api/v1/github/imports`, optional `include` subset of `labels`, `milestones`, `pulls`, `issues`, `releases`; all by default) now also imports labels, milestones, issues with comments, assignees and reactions, pull requests with their reviews and review comments, and releases with their assets (streamed into the release storage class and charged to the owner quota).
- Original numbers and timestamps are kept; the shared issue and pull request counter is raised past the highest GitHub number. Content from GitHub users without a linked identity is attributed to the importing user with an "Originally by @login on GitHub" line; approvals and change requests from unlinked reviewers become comments, so they never satisfy branch protection.
- `refs/pull/<n>/head` is fetched from GitHub, so closed and fork pull requests keep their head commit.
- Imports are idempotent across retries through the `github_import_map` table (migration 00170, GitHub id to local id per kind); GitHub rate limits (`Retry-After`, `X-RateLimit-Reset`) and pagination (`Link`) are honored.
- Event bus, webhooks and notifications are suppressed while an import runs (`events.Quiet`), including the pushes of the git import.

Phase 5, GitHub compatible REST API:

- `/api/v3` (`internal/ghapi`) serves a subset of the GitHub REST API over the existing services and permissions: repositories, contents, commits, branches, tags and refs, pull requests with reviews, review comments and requested reviewers, issues with comments, labels, assignees and milestones, releases with asset upload (`/api/uploads/...`, the `upload_url`) and download (`Accept: application/octet-stream`, ranges), plus `/user`, `/meta` and `/rate_limit`. Commit statuses and checks are served by the statuses service (see below). GraphQL is served by the subset described below.
- GitHub-shaped JSON (snake_case, `node_id`, URLs from the public URL), `Link` pagination with `page`/`per_page`, and errors as `{"message", "documentation_url"}`, the documented exception to `application/problem+json`. Stable numeric ids for UUID objects in `ghapi_ids` (migration 00175).
- Compatibility table and the list of working `gh` commands in `docs/api-v3.md` and `docs/api-v3.it.md`.

Phase 5, commit statuses and checks:

- Commit statuses (`state`, `context`, `description`, `target_url`; at most 1000 per commit and context) and check runs grouped in check suites per commit and reporter, with output and annotations (50 per request, 1000 per run), stored by `internal/statuses` (tables `commit_statuses`, `check_suites`, `check_runs`, migration 00180). Refs are resolved to their commit; writing needs the write permission, reading the read permission.
- The latest status of each context and the latest check run of each name are the required status checks of branch protection (`success`, `neutral` and `skipped` runs pass); a new status, check run or completed suite re-evaluates auto-merge.
- `/api/v1`: `GET/POST /repos/{owner}/{name}/statuses/{sha}`, `GET .../commits/{sha}/status`, `.../commits/{sha}/check-runs`, `.../commits/{sha}/check-suites`, `POST .../check-runs`, `GET/PATCH .../check-runs/{checkRunId}`, `GET .../check-runs/{checkRunId}/annotations`, `GET .../check-suites/{checkSuiteId}` and `.../check-suites/{checkSuiteId}/check-runs`.
- `/api/v3`: the GitHub-shaped statuses and check runs and suites endpoints replace the stubs (`POST .../check-suites` still answers 501); see `docs/api-v3.md`.
- Events `status` (`created`), `check_run` (`created`, `completed`) and `check_suite` (`completed`) on the bus, delivered to webhooks with GitHub-shaped payloads; hooks can subscribe to `check_run` and `check_suite`.

Phase 5, GitHub compatible GraphQL for `gh`:

- `POST /api/graphql` and `/api/v3/graphql` (`internal/ghapi/graphql`, standard library lexer, parser and executor) serve the subset of the GitHub GraphQL API used by `gh`: `viewer`, `repository`, `repositoryOwner`, `node`/`nodes`, `search` (issues and pull requests with `repo:` and the usual qualifiers, `@me`), minimal `__type`/`__schema` introspection, and the issue, comment, pull request, review, auto-merge, label and assignee mutations. Global ids are the REST `node_id` values; the same services and permission checks as `/api/v3` apply; errors as `{"errors":[{"type","message","path"}]}` with partial data. Reading needs `repo:read`, mutations `repo:write`.
- Authenticated `/api` answers carry `X-OAuth-Scopes` with the classic GitHub scope names, so `gh auth login --hostname` and `gh auth status` accept the token (it needs `repo:write` and `user:read`).
- `gh repo view/list`, `gh pr list/view/create/checkout/merge/status/comment`, `gh issue list/view/create/close/reopen/comment`, `gh release list` and `gh label list` are expected to work; matrix and known gaps in `docs/api-v3.md` and `docs/api-v3.it.md`.

Phase 5, pull request follow-ups:

- Fork networks (migration `00190_fork_networks.sql`): forks of a public repository share a local, append-only object pool (`<hot>/pools/<aa>/<network>.git`, refs `refs/net/<parent>/...`) through `objects/info/alternates`; compaction repacks only local objects (`repack -l`) and the pool is dropped with the last member. Journals stay self-contained, so a fork hydrated from its journal is a full copy. Forks of private repositories and forks created before this change keep a full copy.
- Fork lifecycle: fork creation is charged to the owner quota, a half-created fork is removed when the copy fails, and deleting a repository (new delete hook in `internal/repos`) closes the open pull requests of other repositories whose head it holds, removes their `refs/pull/<n>/merge` (the head ref stays readable) and drops the fork network pool when it was the last member.
- `PUT /api/v1/repos/{owner}/{name}/pulls/{number}/update-branch` (`merge` or `rebase`, optional `expectedHeadSha`): brings the head branch up to date with the base as the caller, through a hook session (head branch protection applies); the push then synchronizes the pull request. The merge box offers it when the branch is behind.
- Cross-references: `#n` and `owner/name#n` in pull request bodies and in review comments published outside a review are recorded like issue references; `GET /api/v1/repos/{owner}/{name}/issues/{number}/linked-pulls` lists the pull requests referencing an issue (filtered by read access) and the issue detail shows them.
- Review comments on the base (LEFT) side are re-anchored when the merge base moves.
- `GET /api/v1/repos/{owner}/{name}/pulls` accepts `q` (title and body) and `reviewRequested`; the pull request list has a search box and a "Review requested from you" view.
- The merge box lists the commit statuses and latest check runs of the head commit.
- `/api/v3`: `GET .../pulls/{n}` serves `Accept: application/vnd.github.diff` and `.patch` (so `gh pr diff` works), PR files carry the blob `sha` and `patch`, and `PUT .../pulls/{n}/update-branch` is implemented.

Phase 5, notifications, pickers and paging follow-ups:

- `GET/PUT/DELETE /api/v1/notifications/subject?repo=owner/name&number=|release=`: the caller's subscription to one issue, pull request or release (explicit or from the default rules); the issue and pull request sidebars and the release page have a subscribe/unsubscribe button, the sidebar also a reset to the repository setting.
- `GET /api/v1/notifications` accepts `repo=owner/name`; `GET /api/v1/notifications/repos` returns the per-repository thread and unread counts. The inbox filters by repository on the server and its counts no longer depend on the loaded page.
- `GET /api/v1/webhooks/events`: the catalogue of webhook events; the webhook form uses it instead of a hardcoded list.
- `X-Has-More: true|false` header on the issue list, the notifications and the webhook deliveries (response bodies unchanged); the UI no longer asks for one extra row there.
- `GET /api/v1/search/users?q=&repo=&limit=`: username or display name prefix search for the assignee and reviewer pickers. New setting `security.user_directory`: `shared` (default) finds only the people the caller shares an organization or a repository with, plus the people of `repo`; `instance` finds every active user. Administrators always search the whole instance, restricted users never do. The assignee picker has a "Search people" entry.
- `GET /api/v1/github/imports`: the GitHub imports the caller started, on repositories it can still read (`X-Has-More` paging); listed in the GitHub settings page.
- `/api/v3`: `GET /repos/{owner}/{repo}/readme` (and `readme/{dir}`), `POST /repos/{owner}/{repo}/git/refs`, `PATCH` and `DELETE /repos/{owner}/{repo}/git/refs/{ref}`; refs containing `/` are accepted in the commit and status endpoints. Limits: the readme has no `vnd.github.html` rendering and no `.github`/`docs` fallback, and only regular files are served; ref writes are limited to `heads/` and `tags/` with a full sha, deleting the default branch is refused, a branch protection refusal is a 422 and a concurrent change a 409, the returned object type is always `commit`, and no quota check is made. In `commits/{ref}/...` a ref whose last segment is `status`, `statuses`, `check-runs` or `check-suites` is read as that sub-resource, as on GitHub.

Phase 6, Actions (Docker backend):

- Runner protocol: ConnectRPC contract in `proto/` (registration, declare, fetch task, update task and log), served on `/api/actions/runner/*`.
- `ervisio-runner` daemon (`cmd/ervisio-runner`) built on the act library: registration with labels, Docker backend with cgroup limits, log streaming, systemd unit.
- Migration 00200: workflow runs, jobs, steps, logs, secrets, variables, runners and registration tokens. `internal/actions`: workflow parser, triggers and filters, matrix, `needs`, `concurrency`, `environment` approval, reusable workflows, River scheduling, job tokens, sealed secrets (HKDF from the master key), masking, log storage, check runs and commit statuses on PRs. Job tokens also work on `/api/v1` (aliased to the GitHub-compatible API).
- REST (`/api/v1`): runs, jobs, logs (SSE), re-run, re-run failed jobs, cancel, approve, dispatch, workflow badges, repository and organization secrets and variables, runners and registration tokens.
- Migration 00210: cache v2 and artifact v4 results services (Twirp) with blob storage on the tiered store, mounted next to the runner API.
- Web UI: run list, run page with job graph and live logs, runner administration and Actions settings (layout A from `design/wip/003-actions-run/DECISION.md`).
- Documentation: disaster recovery guide in English and Italian (`docs/dr.md`, `docs/dr.it.md`).

Phase 8, Ervisio integration and installation (reduced scope):

- Docker: multi-stage `Dockerfile`, `deploy/docker/compose.yaml`, `setup.sh` and `setup.bat`.
- Standalone: nfpm `.deb` and `.rpm` packages, systemd units, `deploy/install.sh` and signed release tooling (`scripts/release`).
- Plugin admin socket `/api/plugin/*` (per-process secret) to read and write the configuration; the Ervisio core plugin in `plugin/` installs standalone or Docker mode and offers a graphical configuration page.
- Caddy setup in Go (`ervisio-repo caddy setup`) and in the plugin, with the Git parameters of PLAN section 9.4.

Known limitations of Phase 6:

- The official `actions/upload-artifact@v4` and `actions/download-artifact@v4` refuse hosts other than github.com: use a compatible fork such as `christopherhx/gitea-upload-artifact` and its download counterpart.
- The proxy cache for remote actions (`_actions`) is not built (it needs a server-side git mirror).
- Artifact and cache downloads do not support `Range` requests.
- Changing Actions settings requires a server restart (no live reload).
- The UI has no per-environment secrets.

### Removed

- Organization role `billing` (existing members become `member`).

### Fixed

- Deleting a repository now releases the bytes of its release assets from the owner quota (they were summed after the cascade delete, so always as 0), and those of its issue attachments.

### Security

- The SPA `index.html` is served with a per-response CSP nonce in `style-src`, so the `<style>` elements injected by Radix (scroll lock) are allowed without `'unsafe-inline'`; `script-src` stays `'self'`.
- The admin API is protected by `RequireAdmin` instead of the phase 1 loopback guard; `ervisio-repo storage test` keeps working from the CLI.
- Login, password reset, resend and registration answer the same way, with comparable timing, whether or not the account or address exists (with mail enabled). Duplicate registrations send a notice to the address owner instead of failing.
- TOTP codes are accepted once per time step (no replay within the window), recovery codes once; wrong second factors count against the per-account backoff.
- Brute-force limits are in memory and per process. The per-account backoff can be used to slow down a victim's logins, up to `login_backoff_max`.
