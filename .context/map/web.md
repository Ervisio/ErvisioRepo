# web
Purpose: React + Vite SPA served by the core. Kit in web/src/ui, pages in web/src/pages, typed API clients in web/src/api, copy in web/src/i18n.
Entry points:
- web/src/router.tsx: TanStack Router tree. Signed-out routes sit under "bare" (no shell); everything else under "shell", which wraps AppShell and passes the shell dialogs (NewRepo, NewOrg, NewTodo) so the kit never imports pages.
- web/src/ui/shell/AppShell.tsx: providers around ConsoleShell, the only shell since 1.37 (data-layout="console" stays on <html>: the kit rules rely on its specificity).
- web/src/ui/shell/ConsoleShell.tsx: the default shell (redesign 2026-11-17, round 015 B). header.tb-top: TopRow (SiteMenu popover = useNavItems, logo, Where = RepoSwitch / org / globalPageKey label, SearchTrigger pill .tb-find, New .tb-new, Bell .tb-dot, avatar) and Tabs (repo or org only; global pages have no second row). Repo tabs = repoTabs(): main (Code, Issues, PRs, Actions, Releases) + More + Settings. More and the site menu are `NavPopover`: native popover of links, no menu roles.
- web/src/styles/app.css: console block uses tb-* classes; .tb-main is a 920 px centred column, widened to 1160 px when it holds .page-body-aside or .st. The window scrolls (virtual code rows rely on it).
- web/src/styles/tokens.css: console tokens are scoped to :root[data-layout="console"] (and its light variant), remapping core surfaces; use --acc-fill + --on-accent for filled accent, never raw --accent behind text.
- web/src/ui/shell/nav.tsx: single source of nav data (global items, admin block, repo groups, org tabs, shell context). Add nav entries here, not in the shells.
- web/src/ui/shell/theme.ts + useAppearance.ts: theme from the user preference (data-theme); localStorage only caches for first paint. The API still accepts the removed layouts (foglio, corsie) and stores console (internal/dashboard, migration 00680); ui.default_layout is accepted and ignored.
- web/src/ui/SettingsLayout.tsx: shared settings frame for account, repo, org and instance settings.
Flow:
- Route guard: pages are wrapped by Protected (admin flag for /admin/*). Nav hiding is cosmetic; the guard is the real check.
- Shell context comes from route params: owner+name = repo, org = org, otherwise global. repoSub() and the org ?tab= search decide the active item.
- Home (/) is a dashboard. Admin routes: /admin (AdminOverview), /admin/users (+ /$login), /admin/invites, /admin/settings/$section (auth|registration|email|git|actions|webhooks|appearance|server; /admin/settings redirects to auth), /admin/storage, /admin/runners, /admin/audit. All sit under the pathless layout route id "admin" (guard + AdminFrame = SettingsLayout sub-nav, AdminPane for each pane); code in web/src/pages/admin/, hooks in api/admin.ts, key-to-section map in settingsCatalog.ts. Edits only send changed keys; 422 field errors come from ApiError.errors.
- Org settings are one tab ("settings") with its own sub-navigation: hooks, secrets, variables, runners are reached through it. isOrgSettingsTab maps them back to "settings" for the active highlight.
- Repo settings page (RepoSettings) and RepoAccess share the settings frame.
- Repo pages (RepoFrame in pages/code/common.tsx): tabs come from repoTabs() in nav.tsx; RepoFrame runs the repo query and shows RepoHead (Pin, Watch, Fork, Star) only with `head` (Code home). History, Add file and Settings sit in RepoMore (⋯), CloneMenu in RepoHead.tsx.
- Repo settings "storage" section is instance-admin only (pin/unpin/evict via useTiering).
Invariants:
- Every UI string goes in web/src/i18n/{en,it}/<ns>.json with the same keys. `make check-i18n` (npm run check-i18n in web/) enforces it. Namespaces in use include shell, home, admin, account, org, repos, ui.
- Colors, radii and fonts come from tokens only (web/src/styles/tokens.css, copied from design/tokens.css; kit styles in web/src/ui/ui.css). No new hex values in pages.
- Section hue is set by a sec-* class (code, pr, issue, act, pkg). Status colors never use the hue.
- Console rules: DESIGN.md decision "Console a barra unica (2026-11-10)" supersedes the acrylic one;
- Icons in nav and rail need aria-label; the active item carries aria-current.
- Verification for this area: npm run build (tsc + vite), npm run lint, npm run typecheck, check-i18n. No new tests.
Gotchas:
- design/DESIGN.md section "A Console: regole" describes the first Console (round 006); the top-bar decision (2026-11-10) supersedes it and 009a. Code follows the top bar.
- NavLink uses exact matching only for "/" and "/admin"; other admin and repo links match by prefix, so a new route that shares a prefix will highlight two items.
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

## Palettes (2026-11-15)
- tokens.css: `:root` = GitHub dark, `[data-theme=light]` = GitHub light; classic values live under `:root[data-palette=classic]` (oled = dark, soft = light). design/tokens.css mirrors it.
- ui/shell/layout.ts `paint()` maps the preference (system, light, dark, oled, soft) to data-theme + data-palette. Enum also in api/openapi.yaml, internal/dashboard, migration 00240.
- Kit tokens `--bd` (1px ring: `--line` in GitHub, transparent in classic), `--edge`, `--field`. The GitHub-only overrides sit at the end of ui.css under `:root:not([data-palette=classic])`; filled controls use `--acc-fill` + `--on-accent`.
- Trap: those overrides have specificity 0,3,0. Page CSS that must undo the ring needs `:root:root` (e.g. `.st-sec` card reset in ui.css).
- Home: see "Redesign phase 1" below (the `.hm-*` dashboard is gone).

## Repository code pages (2026-11-15)
- `Page` has a `quiet` prop (sr-only h1, no header); `RepoFrame` sets it in the Console layout. Visibility pill = `.tb-pill` in ConsoleShell. Repo pages use a 1060px column (`.tb-main`), settings follow it.
- TreePage: one box = latest-commit strip + fixed-column table (stretched name link makes the row clickable). Readme: box with header strip, 75ch body. BlobPage: toolbar strip with segmented view, Raw/History icon buttons, ⋯ menu (Edit, Download, Delete).
- Not shown for lack of data: commits count (strip links to History) and the last commit of a single file (blob response has none).

## Work, Actions, settings pages (2026-11-15)
- Issue/PR detail (pages/work/Conversation.tsx, common.tsx; `.wk-*` in work.css): grid `.wk-dgrid` = timeline + 300px sticky side column. Side = Status box (issue state, or merge readiness + merge button; the old timeline merge box is gone) then metadata groups with one pencil each. Under ~900px the side goes on top and metadata fold into `<details>`.
- Actions run (pages/actions/RunPage.tsx, JobLog.tsx; `.ax-*`): job list left (selection via the `job` search param), steps as expandable rows, log split per step; `##[error]` lines highlighted. Graph and gantt views removed.
- Settings frame (ui/SettingsLayout.tsx, `.st-*` in ui.css): `Page compact` title, search only with 13+ items, sections as boxes, danger zone = error border. Admin has no top-bar tabs any more (AdminFrame left menu only).
- Console widths: `.tb-main` 1060px for repository, detail and settings pages; home 1264px.
- Repository home sidebar (pages/code/RepoSidebar.tsx, Console only, root view only): About, Releases (first page of useReleases, shows 30+ when full), Contributors (useContributors -> GET /repos/{owner}/{name}/contributors, internal/gitbrowse/contributors.go), Languages (useLanguages -> GET .../languages, internal/gitbrowse/languages.go: bytes per extension from one ls-tree, built-in table, server folds <0.1% into "Other" which the UI translates). Home column 1216px.

## GitHub-style rework (2026-11-16)
- Read routes of repositories are not guarded (anonymous browsing of public repos); RepoFrame shows a sign-in prompt on 404 for anonymous callers. Write routes stay behind `guard`.
- Settings kit restyled to GitHub (round 010 A) purely in ui.css `.st-*`: open sections, first section title = page title, stacked rows, toggles left of the label via `:has`.
- Lists: `RepoRows` (client filter/type/sort) and `RepoRow` in pages/repos/RepoList.tsx, `.rl-*` in app.css; Explore uses RepoRow with server search.
- Org page: `OrgHead` + `.oh-grid` with `OrgAside` (members, teams); settings tabs render their own compact Page.
- Profile: `/$owner` -> pages/repos/ProfilePage.tsx (`useUserProfile`, GET /users/{username}), `.up-*`; avatars elsewhere are still not links.

## Repository header (2026-11-16, round 012 A)
- `RepoHead` (pages/code/RepoHead.tsx, `.rh-*` in app.css) is rendered by RepoFrame in the Console before every repo page: owner avatar, owner / name, visibility, Pin (usePinToggle), Watch (useRepoSubscription levels), Fork (ForkDialog), Star (`useStar` in api/repos.ts, optimistic on ["repos","one",owner,name]). Signed out: links to /login?next=.
- `CloneMenu` replaces CloneDialog and ArchiveMenu: kit Menu with `MenuRadioGroup`/`MenuRadioItem` (new in ui/Menu.tsx) for HTTPS/SSH/CLI, copy item, archive links. SSH only when cloneUrls() derives a host.
- No watcher or fork counts in the API: none shown.
- Profile README: `ProfileReadme` in ProfilePage.tsx reads repo user/user (public only) and its tree readme, rendered with `Readme` (new label/action props). Owner without it gets a CTA: create repo (if missing) + POST /contents README.md, then the edit route.

## Redesign phase 1 (2026-11-17, soft surfaces)
- Tokens: `--b-r` 14 (containers), `--b-rc` 10 (controls), `--b-gap`; filled state pills `--st-open/--st-merged/--st-closed` + `--on-state` (GitHub hex per DESIGN contrast notes).
- ui.css end block: in Console, Button/Input/Select/Card/Table/Tabs/Badge are ring-less soft surfaces (34 px controls on --surface; inside a card fields go --bg, buttons --raise; Tabs = segmented). The GitHub ring rule now skips Console for those.
- Reusable primitives (any area): `.ui-box` + `.ui-in` (surface box with inner --bg list), `.ui-box-h`, `.ui-li` row, `.ui-n` count, `.ui-chip` (+ -ok -err -warn -acc -rev), `.ui-seg`/`.ui-segi` (aria-pressed or aria-current), `.ui-sech` (section title + count + link), `.ui-state` (+ -merged -closed -draft), `.ui-udot`, `.ui-tm`, `.ui-st-*` icon colours.
- Home: see "Home (2026-12-08, round 003 B)" at the end (the `.db-*` dashboard is gone).
- Notifications (`.nt-*`, full width, 100dvh − 61px): views unread / review / assigned / all (`filter` search; review and assigned filter the loaded page by reason); preview fetches useIssue / usePull. Omitted: Saved (no API), checks list.
- Tab counts: Issues and Pull requests show `openIssuesCount` / `openPullsCount` (GET repo only; issue/PR mutations invalidate ["repos","one",owner,name]). No release count.

## Actions and releases redesign (2026-11-17, rounds 023 A and 024 B)
- Build cache (pages/actions/BuildCache.tsx): BuildCacheSection (repo settings id `build-cache`), RunnerCaches (also on the caches page), BuildCacheLine (top of a job, `ActionsJob.buildCache`).
- Runs (pages/actions/RunsPage.tsx, `.ax-*` in styles/actions.css): `.ax-nav` workflow column (+ "Management" → repo settings runners, admin only) and runs as `.ax-rr` rows inside `.ui-box` / `.ui-in`; event/status Selects sit in the box header, branch filter above.
- Run (RunPage.tsx): `.ax-jn` job column; `?job=summary` shows RunSummary (also the view when there are no jobs). JobLog card = `.ui-box.ax-jc`, header search + timestamps apply to every step (`LogView`), steps auto-open on failure, running or search hit. Log `.ax-log` (dark inset, `##[group]` accent, `##[error]` err). `StatusIcon bare` shows `.ax-spin` while running.
- Runners (Runners.tsx, `.rn-*`): one component for admin, org and repo; `.rn-sum` pills, `.rn-t` table in `.ui-box` (role=region, tabIndex), `Meter` (value + bar, >70 warn, >90 err), `Details` expanded row (`.rn-kv`, jobs with spinner). The admin left menu shell is not part of this.
- Releases (round 032 C, 2026-12-04; pages/releases/ReleasesPages.tsx + Sections.tsx + files.ts, `.rel-*` at the end of styles/actions.css, `.tb-main:has(.rel-wide)` 1328 px): list = header (title, Releases/Tags `ui-seg`, New release) then `ReleaseView` of the latest (page 1 only): `.rel-top` card + `QuickDownload` (hidden without mac/win/linux files), `SectionNav` hash pills, `FilesSection` (table `.rel-ft`, one `<tbody>` per platform, `ExtLabel` lowercase ext with `--h-*` bar, `FileName` split head/tail for middle truncation), `SourceSection` (archiveUrl, cloneUrls, `git clone --branch`), `VerifySection`; then `PreviousReleases` `.rel-t` with `FileExts` and ⋯ `RowMenu` (Edit/Delete, writers). Detail = same `ReleaseView` + breadcrumb with Subscribe/Edit/⋯, `NotLatest` banner from `useLatestRelease` (GET /releases/latest, 404 → null), Upload in the Files header opens `ManageAssets`. files.ts is pure: platform/arch/family/verification classification, `preferred()` per platform, `detectPlatform()` (userAgentData.platform or UA), `sha256Sums`, `shellQuote`. Kit icons `apple`, `windows`, `linux` (filled). Form `.rel-ng`, `useUploader` sequential uploads, `DropZone` unchanged.
- Omitted for lack of API: run author filter and free-text run search, per-run ⋯ menu, Cache/Metrics/Usage entries, release/tag counts, release search, reactions, signed-tag info, "Generate notes", previous-tag picker, "Latest release" flag. Compare in the release panel only when the previous release is on the first page. Old `.rl-card`/`.rl-body` rules in ui/code/code.css are now unused.

## Code and history (2026-11-17, rounds 018 A / 020)
- `CodeLayout` (pages/code/FileTree.tsx, `.cx-*` in code.css): tree sidebar for folder, blob and edit pages; folders via `useTreeLevels` (one request down to the open path) then `useTreeNames`, "Go to file" filters useFiles (GET /files); closed state in localStorage `erepo.codeTree`.
- `LastCommit` strip (TreePage.tsx) heads folder and file boxes (`.ui-box` + `.ui-in`); file toolbar `.cx-code`/`.cx-tb`.
- Editor: `Editor` takes `options` (indent tab/2/4, wrap; cm.ts compartments); Save opens a dialog (`CommitFields` with description, `pull` option -> compare page); "Preview changes" = `lineDiff` (ui/code/linediff.ts, LCS) rendered by `DiffBody`.
- `DiffView` (ui/code/DiffView.tsx) is the shared diff layout for commit, compare and PR files: props `diff`, `header`, `toolbar`, `fileActions`; full-height file column (`--dv-top` 105px in Console), split by default, word highlight. Pages wrap it in `.cd-page` to go full width.
- History: `useCommitLog` (infinite) timeline `.cm-*`, `CommitRow` (also used by PRs) with ref chips from the first 100 branches/tags; branches/tags tables `.br-*`; search `.sr-*` with client facets (extension, top folder).
- Omitted (no API): per-commit check status, new/delete branch, protected-branch lock, search over commits/issues/PRs, "Most relevant" sort, PR preselection after "new branch + PR" (lands on compare).

## Issues and pull requests (2026-11-17, rounds 021 B / 022 B)
- Lists (`ListFrame`, `ListSearch`, `FilterChip`, `RowGroups`, `WorkRow` in pages/work/common.tsx; `.wk-lg/.wk-vw/.wk-ir` in styles/work.css): views are links (`.wk-vw-a`, aria-current), issue labels below them, chips are kit Menus. Issues group by milestone on the loaded page (`group=none` turns it off). The old A/B/C list layouts, split preview and j/k step navigation are gone (layout.ts deleted).
- Detail: `WorkHeader` (breadcrumb, 30 px title, rename) + `DetailLayout` (`.wk-dgrid`, sticky `.wk-props` panel 300 px, top 121 px). `CommentBox` is now a post (`.wk-post`, `compact` for review threads); `TimelineExtra` has `kind` and consecutive events render in one `.wk-evs` block. `SideBlock` = key/value row `.wk-prow`; editors are `AssigneesMenu` / `LabelsMenu` / `MilestoneMenu` (any trigger). `PropsFooter` replaces NotifyBlock (subscribe, copy link, ⋯ with lock/delete/draft). Repo watch level lives only in RepoHead now.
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
- Org page: `OrgHead` (members, Settings, New repository), popular cards + rows with languages from GET /orgs/{org}/languages (12 newest hot repos, cold skipped), `OrgAside` people row, top languages bar, teams.
- Explore `?view=orgs|users` (orgs = useMyOrgs, users = /search/users, signed in only), `sort=stars`; aside most starred + orgs. My repos `?view=personal|orgs|stars` (`.px-*`).
- Pins on profiles reuse the dashboard pins (user_pinned_repos): there is no separate profile pin list.

## Settings and admin (2026-11-17, rounds 026 A / 028 a)
- `SettingsLayout` takes `header` (avatar, name, label, action) and `wide` (admin: no 780 px cap, `.tb-main` 1320 px). Nav items have `count` (+ `warn`); an empty group title renders no heading. `SaveBar` is now an inline save row at the end of the section (button disabled until dirty; leave guard unchanged). New `SettingsGrid`, `OptionCards` (native radios, `.st-opt`).
- Admin menu (AdminFrame): Settings = generalSections (server, registration, git, actions, webhooks, appearance) shown as a `ui-seg` in AdminSettings; Authentication and Email are separate entries. Counts come from `useAdminOverview("24h")`.
- Overview (pages/AdminOverview.tsx, admin/Charts.tsx, `.ao-*` in styles/admin.css): GET /admin/overview (internal/httpapi/adminoverview.go). Requests and disk history live in memory (internal/monitor, fed by the router middleware and serve.go's SampleDisk every 10 min) and reset on restart. Users `.au-*`, storage chains/destinations `.as-*`.
- Omitted: admin Organizations and Jobs and queue pages (no API), Documentation button, cache "Empty" action, org people list in settings (members live in the org page tabs), repo "Features" and merge-method sections (no API).

## ToDo (2026-12-04, round 033 B)
- Routes: `/$owner/$name/todo` (TodoPage; search `view=board`, `tab=mine|late|done`, `cat`, `item`) and `/todo` (MyTodoPage, `tab=late|done`), both guarded. nav.tsx: `todoItem` in useNavItems/globalPages; repo item `sub: "todo"` only when `repoGroups(canAdmin, hasTodo)` gets hasTodo = `repo.openTodoCount !== undefined` (server sends it only to people who can open the list); it is a main Console tab with the count.
- api/todos.ts: `useTodo(scope, viewer)` = query + `save` (PUT whole board, optimistic, always sends status and every field via `writeBoard`), `update` (PATCH item, optimistic for plain fields), `create` (POST item), `preference`. `useMyTodos(state)`, `useTodoPeople(scope, enabled)`, `useTodoWrite()` for any list (quick add, My ToDo). Writes invalidate ["todo","mine"] and the repo query (tab count).
- pages/todo/: `TodoList.tsx` (`useBoard`, `AddLine` with token parsing, `TodoGroups`, `TodoRow`, `RowMenu`, `useDrag` native DnD, `useBoardDialogs`, `DetailDialog`), `TodoDetail.tsx` (inline detail, every control PATCHes), `TodoKanban.tsx`, `bits.tsx`, `board.ts` (pure list operations, filters, counts), `parse.ts` (`@user`, `!high`, today/tomorrow, dates), `QuickAdd.tsx`, `SharedTodo.tsx` (org panel in OrgAside), `todo.css` (`td-*`; `.todo-panel` for the org aside).
- ui/shell/QuickTodo.tsx: provider in AppShell owns the N shortcut (not in fields, not with a dialog/menu open, signed in only) and opens `dialogs.NewTodo`; `useClaimQuickTodo(fn)` lets the repo tab take N to focus its add line. ConsoleShell New menu has "New ToDo".
- The Code toolbar ToDo button and its dialog are gone. Omitted: org item deep link (My ToDo rows of org lists open the org page), link titles in My ToDo (not resolved there), dragging between the open and done sections of the list view.

## Markdown code blocks (2026-12-08)
- lib/markdown.tsx wraps every `<pre>` in `CodeBlock` (ui/code/CodeBlock.tsx, `.md-code`/`.md-copy` in code.css): copy button on the rendered text. Block margins go on `.md-code`, not on `pre`.

## ToDo dock (2026-12-08, round 002 A)
- pages/todo/TodoDock.tsx (`.td-dock*` at the end of styles/todo.css): panel on the repository root Code view, opened by N, or by a pill shown only while the ToDo tab is out of sight (phones); signed in and `repo.openTodoCount !== undefined`. Rendered by TreePage beside `.rp-home`.
- Uses `useBoard`, `AddLine` (new `placeholder` prop) and `agenda()` (board.ts: late / today / next, 6 rows). It claims N through `useClaimQuickTodo`. The panel is a region, not a dialog: QuickTodo ignores N while any `[role=dialog]` exists.
- Open state in localStorage `erepo.todoDock` (ignored at load under 720px). The pill stays with nothing open, so the add line is reachable.
- `--raise` is translucent in classic Console: floating surfaces layer it over `--surface`. Red text on `--err-s` is mixed 25% toward `--ink` for AA.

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
