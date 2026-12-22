# web
Purpose: React + Vite SPA served by the core. Kit in web/src/ui, pages in web/src/pages, typed API clients in web/src/api, copy in web/src/i18n.
Entry points:
- web/src/router.tsx: TanStack Router tree. Signed-out routes sit under "bare" (no shell); everything else under "shell", which wraps AppShell and passes the shell dialogs (NewRepo, NewOrg, NewTodo) so the kit never imports pages.
- web/src/ui/shell/AppShell.tsx: providers around Shell.tsx, the only shell. See "Sidebar shell (1.38)" at the end; it replaces everything older notes here say about ConsoleShell, tb-* classes, tabs, RepoHead and page widths.
- web/src/styles/shell.css: the shell (sh-*). tokens.css: themes, accents, density. ui.css: kit; `:root:root` prefixes keep the specificity the old data-layout attribute gave.
- web/src/ui/shell/nav.tsx: single source of nav data (global items, repoNav with hidden sections, org tabs, readingPage, settingsKind, shell context). Add nav entries here, not in the shells.
- web/src/ui/shell/prefs.ts + useAppearance.ts: preferences (theme, accent, density, width, sidebar, shortcuts) as attributes of <html>; localStorage `ervisio.prefs` for the first paint, GET/PATCH /user/preferences for accounts (internal/dashboard, migration 00720). Change them with useSetPrefs.
- web/src/ui/SettingsLayout.tsx: shared settings frame for account, repo, org and instance settings; its menu is drawn into the sidebar.
Flow:
- Route guard: pages are wrapped by Protected (admin flag for /admin/*). Nav hiding is cosmetic; the guard is the real check.
- Shell context comes from route params: owner+name = repo, org = org, owner alone = profile, otherwise global. repoSub() and the org ?tab= search decide the active item.
- Home (/) is a dashboard. Admin routes: /admin (AdminOverview), /admin/users (+ /$login), /admin/invites, /admin/settings/$section (auth|registration|email|git|actions|webhooks|appearance|server; /admin/settings redirects to auth), /admin/storage, /admin/runners, /admin/audit. All sit under the pathless layout route id "admin" (guard + AdminFrame = SettingsLayout sub-nav, AdminPane for each pane); code in web/src/pages/admin/, hooks in api/admin.ts, key-to-section map in settingsCatalog.ts. Edits only send changed keys; 422 field errors come from ApiError.errors.
- Org settings: hooks, secrets, variables, runners and the others are ?tab= values that isOrgSettingsTab recognises; their menu is in the sidebar.
- Repo settings page (RepoSettings) and RepoAccess share the settings frame.
- Repo pages: RepoFrame (pages/code/common.tsx) runs the repo query and its states; sections and actions are in the shell. History, Add file and Settings sit in RepoMore (⋯) of the Code page.
- Repo settings "storage" section is instance-admin only (pin/unpin/evict via useTiering).
Invariants:
- Every UI string goes in web/src/i18n/{en,it}/<ns>.json with the same keys. `make check-i18n` (npm run check-i18n in web/) enforces it. Namespaces in use include shell, home, admin, account, org, repos, ui.
- Colors, radii and fonts come from tokens only (web/src/styles/tokens.css, copied from design/tokens.css; kit styles in web/src/ui/ui.css). No new hex values in pages.
- Section hue is set by a sec-* class (code, pr, issue, act, pkg). Status colors never use the hue.
- Shell rules: DESIGN.md decision "Barra laterale (2026-12-22)" supersedes the older ones.
- Icons in nav and rail need aria-label; the active item carries aria-current.
- Verification for this area: npm run build (tsc + vite), npm run lint, npm run typecheck, check-i18n. No new tests.
Gotchas:
- design/DESIGN.md keeps the older decisions (round 006, 009, single top bar) for history: the code follows "Barra laterale (2026-12-22)".
- Search params are JSON-decoded by the router: numbers arrive as numbers, so use str/num/bool helpers in router.tsx rather than raw values.
- The /_ui component catalog is reachable by URL but is not in the nav.
- Font stack falls back to system-ui; Figtree and JetBrains Mono are not self-hosted.
- The token values for warn, info and several section hues are reconstructed, not from the core. Replace them when the core tokens.css arrives; names stay stable.
Related:
- design/DESIGN.md (decisions, Console rules), design/tokens.css, design/mock/ (reference HTML).
- docs/design/ux-audit.md (UX audit behind the shell and home decisions).
- docs/PLAN.md §11 (UI phase), §10.5 (agent rules).
- web/src/api/ (identity, repos, issues, notifications, useStorage): the data the shell and home read.
- map/plugin.md: plugin SDK styling contract uses the same token names.

## Repository code pages (2026-11-15)
- `Page` has a `quiet` prop (sr-only h1 on nested pages); `RepoFrame` sets it.
- TreePage: one box = latest-commit strip + fixed-column table (stretched name link makes the row clickable). Readme: box with header strip, 75ch body. BlobPage: toolbar strip with segmented view, Raw/History icon buttons, ⋯ menu (Edit, Download, Delete).
- Not shown for lack of data: commits count (strip links to History) and the last commit of a single file (blob response has none).

## Work, Actions, settings pages (2026-11-15)
- Issue/PR detail (pages/work/Conversation.tsx, common.tsx; `.wk-*` in work.css): grid `.wk-dgrid` = timeline + 300px sticky side column. Side = Status box (issue state, or merge readiness + merge button; the old timeline merge box is gone) then metadata groups with one pencil each. Under ~900px the side goes on top and metadata fold into `<details>`.
- Actions run (pages/actions/RunPage.tsx, JobLog.tsx; `.ax-*`): job list left (selection via the `job` search param), steps as expandable rows, log split per step; `##[error]` lines highlighted. The summary (`job=summary`) draws the jobs on one time line (`.ax-tl`). RunsPage: `Runs` = toolbar + `RunRow` list, also used beside a run; the list of workflows is a filter, `WorkflowNav` is gone.
- Settings frame (ui/SettingsLayout.tsx, `.st-*` in ui.css): `Page compact` title, search only with 13+ items, sections as boxes, danger zone = error border. Admin has no top-bar tabs any more (AdminFrame left menu only).
- Repository home sidebar (pages/code/RepoSidebar.tsx, Console only, root view only): About, Releases (first page of useReleases, shows 30+ when full), Contributors (useContributors -> GET /repos/{owner}/{name}/contributors, internal/gitbrowse/contributors.go), Languages (useLanguages -> GET .../languages, internal/gitbrowse/languages.go: bytes per extension from one ls-tree, built-in table, server folds <0.1% into "Other" which the UI translates).

## GitHub-style rework (2026-11-16)
- Read routes of repositories are not guarded (anonymous browsing of public repos); RepoFrame shows a sign-in prompt on 404 for anonymous callers. Write routes stay behind `guard`.
- Settings kit restyled to GitHub (round 010 A) purely in ui.css `.st-*`: open sections, first section title = page title, stacked rows, toggles left of the label via `:has`.
- Lists: `RepoRows` (client filter/type/sort) and `RepoRow` in pages/repos/RepoList.tsx, `.rl-*` in app.css; Explore uses RepoRow with server search.
- Org page: `OrgHead` + `.oh-grid` with `OrgAside` (members, teams); settings tabs render their own compact Page.
- Profile: `/$owner` -> pages/repos/ProfilePage.tsx (`useUserProfile`, GET /users/{username}), `.up-*`; avatars elsewhere are still not links.

## Clone and profile README (2026-11-16)
- `CloneMenu` (pages/code/CloneMenu.tsx): kit Menu with `MenuRadioGroup`/`MenuRadioItem` for HTTPS/SSH/CLI, copy item, archive links. SSH only when cloneUrls() derives a host. No watcher or fork counts in the API: none shown.
- Profile README: `ProfileReadme` in ProfilePage.tsx reads repo user/user (public only) and its tree readme, rendered with `Readme` (new label/action props). Owner without it gets a CTA: create repo (if missing) + POST /contents README.md, then the edit route.

## Redesign phase 1 (2026-11-17, soft surfaces)
- Tokens: `--b-r` 14 (containers), `--b-rc` 10 (controls), `--b-gap`; filled state pills `--st-open/--st-merged/--st-closed` + `--on-state` (GitHub hex per DESIGN contrast notes).
- ui.css end block: in Console, Button/Input/Select/Card/Table/Tabs/Badge are ring-less soft surfaces (34 px controls on --surface; inside a card fields go --bg, buttons --raise; Tabs = segmented). The GitHub ring rule now skips Console for those.
- Reusable primitives (any area): `.ui-box` + `.ui-in` (surface box with inner --bg list), `.ui-box-h`, `.ui-li` row, `.ui-n` count, `.ui-chip` (+ -ok -err -warn -acc -rev), `.ui-seg`/`.ui-segi` (aria-pressed or aria-current), `.ui-sech` (section title + count + link), `.ui-state` (+ -merged -closed -draft), `.ui-udot`, `.ui-tm`, `.ui-st-*` icon colours.
- Home: see "Home (2026-12-08, round 003 B)" at the end (the `.db-*` dashboard is gone).
- Notifications (`.nt-*`): flat rows with read and archive, the picked one in a `SidePanel` (under 840 px of page a row opens its subject): views unread / review / assigned / all (`filter` search; review and assigned filter the loaded page by reason); the panel fetches useIssue / usePull. Omitted: Saved (no API), checks list.
- Tab counts: Issues and Pull requests show `openIssuesCount` / `openPullsCount` (GET repo only; issue/PR mutations invalidate ["repos","one",owner,name]). No release count.

## Actions and releases redesign (2026-11-17, rounds 023 A and 024 B)
- Build cache (pages/actions/BuildCache.tsx): BuildCacheSection (repo settings id `build-cache`), RunnerCaches (also on the caches page), BuildCacheLine (top of a job, `ActionsJob.buildCache`).
- Runs (pages/actions/RunsPage.tsx, `.ax-*` in styles/actions.css): `.ax-nav` workflow column (+ "Management" → repo settings runners, admin only) and runs as `.ax-rr` rows inside `.ui-box` / `.ui-in`; event/status Selects sit in the box header, branch filter above.
- Run (RunPage.tsx): `.ax-jn` job column; `?job=summary` shows RunSummary (also the view when there are no jobs). JobLog card = `.ui-box.ax-jc`, header search + timestamps apply to every step (`LogView`), steps auto-open on failure, running or search hit. Log `.ax-log` (dark inset, `##[group]` accent, `##[error]` err). `StatusIcon bare` shows `.ax-spin` while running.
- Runners (Runners.tsx, `.rn-*`): one component for admin, org and repo; `RunnerRows` = one flat row per runner with jobs, slots and `Meter`s (label, bar, percent; >70 warn, >90 err) for CPU, memory and disk; `Details` expanded under it (`.rn-kv`, jobs with spinner).
- Releases (round 032 C, 2026-12-04; pages/releases/ReleasesPages.tsx + Sections.tsx + files.ts, `.rel-*` at the end of styles/actions.css): list = header (title, Releases/Tags `ui-seg`, New release) then `ReleaseView` of the latest (page 1 only): title, `QuickDownload` = one button per platform (the reader's first) with jump links to the sections, `FilesSection` (table `.rel-ft`, one `<tbody>` per platform, `ExtLabel` lowercase ext with `--h-*` bar, `FileName` split head/tail for middle truncation), `SourceSection` (archiveUrl, cloneUrls, `git clone --branch`), `VerifySection`; then `PreviousReleases` as `.ui-rows`. Detail = same `ReleaseView` + Subscribe/Edit/⋯, `NotLatest` banner from `useLatestRelease` (GET /releases/latest, 404 → null), Upload in the Files header opens `ManageAssets`. files.ts is pure: platform/arch/family/verification classification, `preferred()` per platform, `detectPlatform()` (userAgentData.platform or UA), `sha256Sums`, `shellQuote`. Kit icons `apple`, `windows`, `linux` (filled). Form `.rel-ng`, `useUploader` sequential uploads, `DropZone` unchanged.
- Omitted for lack of API: run author filter, per-run ⋯ menu, Cache/Metrics/Usage entries, release/tag counts, release search, reactions, signed-tag info, "Generate notes", previous-tag picker, "Latest release" flag. Compare in the release panel only when the previous release is on the first page.

## Code and history (2026-11-17, rounds 018 A / 020)
- `CodeLayout` (pages/code/FileTree.tsx, `.cx-*` in code.css): 264 px tree column on the left edge for folder, blob and edit pages, scrolled to the open file; folders via `useTreeLevels` (one request down to the open path) then `useTreeNames`, "Go to file" filters useFiles (GET /files); closed state in localStorage `erepo.codeTree`.
- `LastCommit` strip (TreePage.tsx) heads folders and files, with one line under it and no box; file toolbar `.cx-code`/`.cx-tb`.
- Editor: `Editor` takes `options` (indent tab/2/4, wrap; cm.ts compartments); Save opens a dialog (`CommitFields` with description, `pull` option -> compare page); "Preview changes" = `lineDiff` (ui/code/linediff.ts, LCS) rendered by `DiffBody`.
- `DiffView` (ui/code/DiffView.tsx) is the shared diff layout for commit, compare and PR files: props `diff`, `header`, `toolbar`, `fileActions`; full-height file column (`--dv-top`, only with more than one file), word highlight. Mode auto / unified / split measured on its own box: auto splits from 720 px, split by hand is kept down to 480 px. Pages wrap it in `.cd-page` to go full width.
- History: `useCommitLog` (infinite) timeline `.cm-*`, `CommitRow` (also used by PRs) with ref chips from the first 100 branches/tags; branches/tags tables `.br-*`; search `.sr-*` with client facets (extension, top folder).
- Omitted (no API): per-commit check status, new/delete branch, protected-branch lock, search over commits/issues/PRs, "Most relevant" sort, PR preselection after "new branch + PR" (lands on compare).

## Issues and pull requests (2026-11-17, rounds 021 B / 022 B)
- Issue and pull request lists (`ListFrame`, `FilterChip`, `RowGroups`, `WorkRow` in pages/work/common.tsx): `.ui-tools` with `SearchField` and the views as `.ui-segi` links (aria-current), the chips under it (`.wk-fb`, kit Menus), rows are `.ui-rows`. Issues group by milestone when one of the loaded page has one (`group=none` turns it off).
- Detail: `WorkHeader` (30 px title with the number, rename) + `DetailLayout` (`.wk-dgrid`, sticky `.wk-props` column 300 px without a box; `.wk-stc` is the only one). `CommentBox` is now a post (`.wk-post`, `compact` for review threads); `TimelineExtra` has `kind` and consecutive events render in one `.wk-evs` block. `SideBlock` = key/value row `.wk-prow`; editors are `AssigneesMenu` / `LabelsMenu` / `MilestoneMenu` (any trigger). `PropsFooter` replaces NotifyBlock (subscribe, copy link, ⋯ with lock/delete/draft). Repo watch level lives only in RepoHead now.
- PR: `PullMeta` (state pill, refs, copy branch, Code menu), `PullTabs` with counts (commits page 1, files, statuses + check runs), `?tab=checks` = PullChecks, status card `.wk-stc` with `useHeadLines` + `CheckRows`, green `.wk-merge` split. Files changed = `DiffView` with `header` / `toolbar` inside `.cd-page`; review threads stay in a box under the diff (no inline threads).
- Composer: soft box (`.wk-cps`), `before` / `extra` slots, write/preview `ui-seg`, `FormatBar` (role=toolbar, roving tabindex), textarea `field-sizing: content`.
- Omitted (no API): view counts other than Open, label counts, PR checks N/M and review verdict in list rows, "Assigned to me" for PRs, linking a PR from the new issue form, inline diff threads, viewed-file tracking.

## Sign-in pages (2026-11-17, round 029)
- pages/auth/AuthFrame.tsx is the only chrome (no header): `.auth-pg` column 400 px (`wide` = 460 px), `.auth-box` + `.auth-in` card, `.auth-nx` box for the footer link, `.auth-lf` version from useMeta. Rules in styles/auth.css (pre-login block); fields/buttons inside `.auth-in` are overridden with `:root:root` to beat the console layout. OAuth consent also uses AuthFrame (`wide`).
- pages/auth/parts.tsx: `OtpInput` (single transparent input over six decorative boxes), `CodeBoxes` (device code), `Details` (hairline rows), `Or` divider.
- Omitted for lack of data/routes: Terms/Privacy/Status footer links, runner label chips and "verified app" line.

## Profile, org, explore (2026-11-17, round 025 A)
- Profile (pages/repos/ProfilePage.tsx, `.up-*`): `?tab=repositories|stars`; card shows UserProfile extras (bio, instanceAdmin, company, location, timezone -> LocalTime, website, publicEmail, socialLinks, orgs visible to the viewer). Overview = ProfileReadme, Featured (GET /users/{u}/pins, else `popular()`), Contributions (GET /users/{u}/contributions?year, UTC days of activity_events, levels via color-mix of --ok), activity (GET /users/{u}/activity).
- Editable in account settings: `ProfileDetailsSection` (pages/account/ProfileDetails.tsx, GET/PUT /user/profile/details, table user_profiles; publicEmail must be a verified address).
- RepoList.tsx: `RepoRow` (lang, StarButton, Sparkline from GET /explore/activity weekly counts, 16 weeks), `RepoCards` (`.rl-pins`), `RepoRows` (type, language when known, sort updated/name/stars; fetches sparklines for the shown rows).
- Org page (1.38): head, then `RepoRows` with `OrgAside` in a side column (ToDo, members, languages, teams); members are rows; the tabs live in the sidebar. Before: `OrgHead` (members, Settings, New repository), popular cards + rows with languages from GET /orgs/{org}/languages (12 newest hot repos, cold skipped), `OrgAside` people row, top languages bar, teams.
- Explore `?view=orgs|users` (orgs = useMyOrgs, users = /search/users, signed in only), `sort=stars`; aside most starred + orgs. My repos `?view=personal|orgs|stars` (`.px-*`).
- Pins on profiles reuse the dashboard pins (user_pinned_repos): there is no separate profile pin list.

## Settings and admin (2026-11-17, rounds 026 A / 028 a)
- `SettingsLayout` takes `header` (avatar, name, label, action) and `wide` (admin: no 780 px cap). Nav items have `count` (+ `warn`); an empty group title renders no heading. `SaveBar` is now an inline save row at the end of the section (button disabled until dirty; leave guard unchanged). New `SettingsGrid`, `OptionCards` (native radios, `.st-opt`).
- Admin menu (AdminFrame): Settings = generalSections (server, registration, git, actions, webhooks, appearance) shown as a `ui-seg` in AdminSettings; Authentication and Email are separate entries. Counts come from `useAdminOverview("24h")`.
- Overview (pages/AdminOverview.tsx, admin/Charts.tsx, `.ao-*` in styles/admin.css): GET /admin/overview (internal/httpapi/adminoverview.go). Requests and disk history live in memory (internal/monitor, fed by the router middleware and serve.go's SampleDisk every 10 min) and reset on restart. Users `.au-*`, storage chains/destinations `.as-*`.
- Omitted: admin Organizations and Jobs and queue pages (no API), Documentation button, cache "Empty" action, org people list in settings (members live in the org page tabs), repo "Features" and merge-method sections (no API).

## ToDo (2026-12-04, round 033 B)
- Routes: `/$owner/$name/todo` (TodoPage; search `view=board`, `tab=mine|late|done`, `cat`, `item`) and `/todo` (MyTodoPage, `tab=late|done`), both guarded. nav.tsx: `todoItem` in useNavItems/globalPages; repo item `sub: "todo"` only when `repoGroups(canAdmin, hasTodo)` gets hasTodo = `repo.openTodoCount !== undefined` (server sends it only to people who can open the list); it is a main Console tab with the count.
- api/todos.ts: `useTodo(scope, viewer)` = query + `save` (PUT whole board, optimistic, always sends status and every field via `writeBoard`), `update` (PATCH item, optimistic for plain fields), `create` (POST item), `preference`. `useMyTodos(state)`, `useTodoPeople(scope, enabled)`, `useTodoWrite()` for any list (quick add, My ToDo). Writes invalidate ["todo","mine"] and the repo query (tab count).
- pages/todo/: `TodoList.tsx` (`useBoard`, `AddLine` with token parsing, `TodoGroups`, `TodoRow`, `RowMenu`, `useDrag` native DnD, `useBoardDialogs`, `DetailDialog`), `TodoDetail.tsx` (every control PATCHes; `place` = `panel` beside the list, `dialog` for Kanban and the org panel), `TodoKanban.tsx`, `bits.tsx`, `board.ts` (pure list operations, filters, counts), `parse.ts` (`@user`, `!high`, today/tomorrow, dates), `QuickAdd.tsx`, `SharedTodo.tsx` (org panel in OrgAside), `todo.css` (`td-*`; `.todo-panel` for the org aside).
- ui/shell/QuickTodo.tsx: provider in AppShell owns the N shortcut (not in fields, not with a dialog/menu open, signed in only) and opens `dialogs.NewTodo`; `useClaimQuickTodo(fn)` lets the repo tab take N to focus its add line. The New menu has "New ToDo".
- The Code toolbar ToDo button and its dialog are gone. Omitted: org item deep link (My ToDo rows of org lists open the org page), link titles in My ToDo (not resolved there), dragging between the open and done sections of the list view.

## Markdown code blocks (2026-12-08)
- lib/markdown.tsx wraps every `<pre>` in `CodeBlock` (ui/code/CodeBlock.tsx, `.md-code`/`.md-copy` in code.css): copy button on the rendered text. Block margins go on `.md-code`, not on `pre`.

## Home (2026-12-08, round 003 B)
- pages/Home.tsx composes pages/home/: Header (greeting, summary links, 20-week strip from useContributions, repository combobox, New/Import), Repos (`Launchpad`: useUserPins, else 6 latest of useMyRepos; recent chips; `RepoGrid`/`RepoAvatar`), Queues (three `.ui-box` columns, 4 rows, 3 on phones), Feed (useUserActivity grouped by day, CSS columns, "older" up to 100), Welcome (no repos and nothing pending), `useBrief` (queries shared by summary and columns). `.hp-*` in app.css, 1264 px; small secondary text uses --ink2.
- Data: useUserIssues review_requested / mentioned / assigned / created PRs; useMyTodos (due today or late); useUserRuns failure, last 7 days of the first 20; admin only useRunners (instance) and useStorageStatus; useWeeklyActivity for sparklines; Welcome adds useSSHKeys, useMyOrgs, useExploreRepos.
- Card language only for organization repositories (useOrgLanguages never restores a cold repository; the per-repository languages endpoint would).
- No global issue/PR/run lists: reviews and assigned open the notification views, the runs footer opens the failed runs of the latest failing repository, your pull requests have no "all" link.
- Omitted (no data or route): storage split by category, commit count of mirrored pushes, activity filter, comment counts and "asked for logs" notes, ToDo priority in rows, documentation and workflow links of the first-steps page.

## Sign-in and sessions (2026-12-22)
- Steps are components without page chrome: pages/auth/SignInForm.tsx (password, passkey, providers) and SecondFactor.tsx (`frame` prop draws page or dialog). Login.tsx / TwoFactor.tsx are the pages, auth/SessionExpired.tsx (mounted in the root route) the dialog over any page.
- api/http.ts: a change sent before the CSRF cookie is there (first visit) fetches /meta first (`currentToken`).
- api/http.ts: /api/v1 marks every cookie or anonymous answer with `X-Session: active|none`. With a user cached, "none" (also on a 200 or 404: a stranger sees less) never reaches the page: `guardSession` opens the dialog and the request is repeated once, or fails as 401 session_expired. A failed refresh keeps the page: `if (q.isError && !keepsData(q))` (api/keepsData.ts), also inside `Gate`, `Async` and `useRepo`. Protected keeps the page whenever cached user data exists: check `session.data` before `isError`.
- `useProblemText` translates by `ApiError.code` (`error.<code>` in auth.json); a new server code needs a key in both languages. attempt.tsx: `useAttempt` (busy, error, countdown), `AttemptError`, `usePasswordRule` (from /meta).
- useSignInProof (pages/auth): `prepare(name)` asks and solves ahead, `attempt(name, send)` adds the proof and retries a 429 once. Used by SignInForm and ConfirmIdentity.
- Links to /login: `useNextHere()` / `nextOf(path)` from auth/next.ts, never by hand. After a sign-in use history.replace.
- usePasskeyAutofill: conditional mediation in the name field; call its stop function before any other navigator.credentials.get.
- Admin > Authentication: AuthSettings.tsx (presets, preview, groups), SignInLocks.tsx (locks table, `ProxyWarning` shown by AdminFrame). lib/duration.ts parses and formats durations.

## Actions run page (2026-12-22)
- JobLog.tsx builds blocks from step row ranges: "Set up job", the steps, "Complete job" (blocksOf). useLogRows.ts loads rows by range (≤ 1000 per call) and follows running jobs over SSE; BlockBody opens a failed step at its end (500 rows) and grows on demand. logtext.ts (pure) reads `::cmd::` / `##[cmd]` markers, folds groups and splits ANSI colours; LogRows.tsx renders. Lines link through `#L<n>` (1-based, whole job log). Search is server-side (`logs?q=`).
- RunPage search: `job` (id or "summary") and `attempt` (earlier attempts only). RunOutputs.tsx = artifacts + step summaries; WaitText.tsx = why a job waits. `/actions/runs/$runId/jobs/$jobId` redirects to `?job=`.

## Loading, addresses and titles (2026-12-22, 1.37)
- Each page is its own script: `lazyPage` (lib/lazyPage.tsx) in router.tsx, and the `scripts` table at its end preloads them before the route shows. A search parameter with fixed values is checked in the page, not in router.tsx (its list would pull the page in): fall back to the first section. New page = new `lazyPage` + table row + entry in `spaRoutes` (internal/httpapi/spapages.go), or it answers 404 and loads slowly. Never import a page module from main, router or shell files (types are fine): it goes back into the entry.
- main.tsx loads the messages of one language (i18n/en.ts, it.ts) and `router.load()` before the first render. A chunk that is gone: RouteError (pages/RouteStates.tsx) reloads only if the server runs another release (`releaseChanged`); lazy dialogs use DialogBoundary and never reload by themselves.
- CSS: all global sheets are imported by main.tsx, in cascade order; pages must not import them. Exception: code-hub.css (with /code).
- internal/httpapi/spa.go serves assets (precompressed .br/.gz from vite.config.ts) and index.html; spapages.go adds modulepreload and `preload as=fetch` links with the exact URLs of the client (change a query URL in api/*.ts = change it there; Chrome warns "preloaded but not used"), only for what the visitor may read; spameta.go the title and Open Graph tags of public pages; weblinks.go the GitHub addresses of files (/raw, /archive, /releases/download, .diff).
- GitHub addresses of pages are routes at the end of router.tsx (`$first/$` because a bare `$` also matches nothing) and pages/code/GitHubLinks.tsx; GET /refs/split tells the ref from the path.
- Queries: defaults in api/queryClient.ts (30 s stale, no retry on 4xx, every mutation marks the cache as old). `codeQuery(..., sha)` keeps answers addressed by a full commit id. Issue and pull mutations take `apply` to write the answer into the cache.
- TreePage: `useDirectory` = plain listing first, last commits when they arrive. RepoDocs (Readme.tsx) = document tabs, `.rp-doc*`.
- Titles: RouteTitle (base from the address) + `usePageTitle` (ui/shell/title.ts). "t" = GoToFileKey in the shell, dialog in pages/code/GoToFile.tsx.
- DiffView: split wraps and is never virtualized; over RENDER_ALL rows a file falls back to unified. FileBody is memoized, `.dv-file` uses content-visibility with a height from countRows.
- Tab rows that scroll on phones: `useTabRow`.

## Sidebar shell (1.38, 2026-12-22)
- Shell.tsx decides the mode (`modeOf`: open 256, rail 60, drawer on phones ≤760; <1280 always rail; settings mode ≥1000) and owns the layers (drawer, RepoSwitcher, KeysDialog, Palette, create and fork dialogs). `useShell()` (context.ts) = mode, open repo or org, commands. Pages come in through ShellDialogs (router.tsx): the kit never imports pages.
- Parts: Sidebar, Rail (+ RailTips), SettingsSidebar, Header (+ PhoneRow, NewMenu, UserMenu), BottomStrip, sections.tsx (useRepoPlace, useOrgPlace, MoreMenu), RepoActions, RepoMark/BuildDot, ShellLink (`current` instead of the router's own active mark: one aria-current="page").
- trail.ts: where the page is, from the address; `useTrailName(name)` when only the page knows (run, release). A top-level page has its h1 in the header: `Page` draws none. steps.ts: `useStepList(paths)` in a list gives previous/next (J, K) on the item; `data-list="<row link selector>"` lets J/K walk a list.
- shortcuts.tsx: `useShortcut(key, fn, enabled, claim)`; never add keydown listeners for single keys elsewhere.
- data.ts: pins, counts, recent (localStorage `erepo.recent.<user>`), build marks (`useBuilds`), copy for the first paint (`erepo.shell`, cleared at sign out). live.ts: one EventSource per visible tab on /user/events?events=runs,todos,notifications, only over HTTP/2 or 3; otherwise queries poll.
- Settings: sections stay in the lists of Account, RepoSettings, Org, AdminFrame. pages/settingsIndex.ts names their options for the search and the palette (pages/Palette.tsx): add a section there too, or Ctrl+K does not find it.
- `#main` scrolls, not the window (router: scrollToTopSelectors). Sticky things stick at 0; heights use cqh; page breakpoints are `@container main (max-width: …)`, in code `useNarrow(px)`. Rules for dialogs (outside main) stay @media.
- Server: GET /user/repos/runs-state (internal/httpapi/runsstateapi.go), Repo.hiddenSections (repos.hidden_sections), events in userevents.go + internal/refevents, fed by the triggers of migration 00722 on channel erepo_live.
- Split view (`splitView`, off by default, V or `SplitButton`; ui/shell/SplitView.tsx): `useSplit()` is true from 1000 px of window; Actions + run and Commits + commit render `<SplitView tools list>detail</SplitView>`. `.ui-sp-r` is itself a container named main, so the detail lays out for its half; the last list filter is kept outside the address (`lastRunFilter`, `lastLog`).
- Flat pages (kit in ui.css, from `.ui-rows` on): `.ui-tools` (toolbar: `SearchField` searches while typing, `FilterTag`, `.ui-grow`, `.ui-lnks`), `.ui-rows`/`.ui-rw` (`-t` text, `-n` link over the row, `-s` second line, `-e` end, `-x` actions), `.ui-ref` for branches and tags, `.ui-sd` + `SidePanel` (Esc closes, focus goes back to the row). `.ui-box:has(> .ui-in)` has no background; `.ui-fill` keeps it. A surface is only for what groups actions, warns or is code.
- Empty repository: `EmptyRepo` in RepoPage.tsx; `/new` works there (EditNew keeps the editor for the first file).
- Sign out clears `erepo.shell` and the recent repositories of the account (data.ts `forgetAccount`); both are checked when read.
- Pages change item without being left (J/K, the switcher R): the detail of an issue, pull request, run and commit has a `key`, and `RepoFrame` keys its content by repository. State that must not follow goes under those keys.
- `LeaveGuard` (ui/LeaveGuard.tsx, also inside `SaveBar`) asks before text that is not saved is left; what a form does after saving or cancelling navigates with `ignoreBlocker`.
- The forms of SessionExpired and ConfirmIdentity are scripts of their own, brought by the shell 2.5 s after the page together with the palette (router.tsx, ShellRoute).
- Not done yet: Agenti entry, homeLayout (home widgets, 1.39).
