import { createRootRoute, createRoute, createRouter, Outlet, redirect } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { Protected } from "./auth/Protected.tsx";
import { SessionExpired } from "./auth/SessionExpired.tsx";
import { AdminAudit } from "./pages/AdminAudit.tsx";
import { AdminRunners } from "./pages/AdminRunners.tsx";
import { AdminConnectors } from "./pages/admin/AdminConnectors.tsx";
import { ConnectorConsent } from "./pages/oauth/ConnectorConsent.tsx";
import { AdminUpdates } from "./pages/admin/AdminUpdates.tsx";
import { CachesPage } from "./pages/actions/Caches.tsx";
import { RunPage, type RunSearch } from "./pages/actions/RunPage.tsx";
import { RunsPage, type RunsSearch } from "./pages/actions/RunsPage.tsx";
import { AdminStorage } from "./pages/AdminStorage.tsx";
import { Account, accountSections, type AccountSection } from "./pages/account/Account.tsx";
import { Login } from "./pages/auth/Login.tsx";
import { ForgotPassword, ResetPassword } from "./pages/auth/PasswordReset.tsx";
import { Register } from "./pages/auth/Register.tsx";
import { TwoFactor } from "./pages/auth/TwoFactor.tsx";
import { VerifyEmail } from "./pages/auth/VerifyEmail.tsx";
import { DeviceLogin } from "./pages/auth/DeviceLogin.tsx";
import { RunnerApprove } from "./pages/auth/RunnerApprove.tsx";
import { OAuthAuthorize } from "./pages/auth/OAuthAuthorize.tsx";
import { Catalog } from "./pages/Catalog.tsx";
import { Home } from "./pages/Home.tsx";
import { CodeHub, MobileCodeHub } from "./pages/CodeHub.tsx";
import { OrgPage } from "./pages/Org.tsx";
import { InstallApp } from "./pages/apps/InstallApp.tsx";
import { OrgInviteAccept } from "./pages/OrgInvite.tsx";
import { BlobPage, type BlobMode } from "./pages/code/BlobPage.tsx";
import { ComparePage } from "./pages/code/ComparePage.tsx";
import { EditPage } from "./pages/code/EditPage.tsx";
import { BranchesPage, CommitPage, CommitsPage, TagsPage } from "./pages/code/HistoryPages.tsx";
import { SearchPage, type CodeSearchParams } from "./pages/code/SearchPage.tsx";
import { TreePage } from "./pages/code/TreePage.tsx";
import { ReleaseFormPage, ReleasePage, ReleasesPage } from "./pages/releases/ReleasesPages.tsx";
import { ExplorePage, type ExploreSearch } from "./pages/repos/ExplorePage.tsx";
import { MyReposPage, type MyReposView } from "./pages/repos/MyReposPage.tsx";
import { ProfilePage, type ProfileTab } from "./pages/repos/ProfilePage.tsx";
import { RepoSettings, repoSettingsSections, type RepoSettingsSection } from "./pages/repos/RepoSettings.tsx";
import { IssuePage, IssuesPage, NewIssuePage, type IssueSearch } from "./pages/issues/IssuesPages.tsx";
import { NotificationsPage, type InboxSearch } from "./pages/notifications/NotificationsPage.tsx";
import { PullPage, PullsPage, type PullSearch, type PullTab } from "./pages/pulls/PullsPages.tsx";
import { MyTodoPage } from "./pages/todo/MyTodoPage.tsx";
import { QuickAddTodo } from "./pages/todo/QuickAdd.tsx";
import { TodoPage, type TodoSearch } from "./pages/todo/TodoPage.tsx";
import { AppShell, ToastProvider, type ShellDialogs } from "./ui/index.ts";
import { CreateRepoDialog } from "./pages/repos/RepoList.tsx";
import { CreateOrgDialog } from "./pages/account/CreateOrgDialog.tsx";
import { AdminOverview } from "./pages/AdminOverview.tsx";
import { AdminFrame } from "./pages/admin/AdminFrame.tsx";
import { AdminInvites } from "./pages/admin/AdminInvites.tsx";
import { AdminSettings } from "./pages/admin/AdminSettings.tsx";
import { AdminUserDetail } from "./pages/admin/AdminUserDetail.tsx";
import { AdminUsers, type UsersSearch } from "./pages/admin/AdminUsers.tsx";
import { isSettingSection } from "./pages/admin/settingsCatalog.ts";
import { USER_ROLES } from "./api/admin.ts";
import { OrgsPage } from "./pages/OrgsPage.tsx";
import { ImportPage } from "./pages/imports/ImportPage.tsx";
import type { OrgTab } from "./ui/shell/nav.tsx";

// The default search parser JSON-decodes values, so "1" arrives as a number: accept both forms.
const str = (v: unknown) => (typeof v === "string" ? v : typeof v === "number" ? String(v) : undefined);
const num = (v: unknown) => {
  const n = typeof v === "number" ? v : typeof v === "string" ? Number(v) : NaN;
  return Number.isInteger(n) && n > 1 ? n : undefined;
};
// Positive integer ids (installation ids, run attempts), 1 included.
const id = (v: unknown) => {
  const n = typeof v === "number" ? v : typeof v === "string" ? Number(v) : NaN;
  return Number.isSafeInteger(n) && n > 0 ? n : undefined;
};
const bool = (v: unknown) => (v === true || v === "true" ? true : v === false || v === "false" ? false : undefined);
const nextSearch = (s: Record<string, unknown>): { next?: string } => ({ next: str(s.next) });
const tokenSearch = (s: Record<string, unknown>): { token?: string } => ({ token: str(s.token) });

const rootRoute = createRootRoute({
  component: () => (
    <>
      <Outlet />
      <SessionExpired />
    </>
  ),
});

// Signed-out pages: no navigation shell.
const bareRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "bare",
  component: () => (
    <ToastProvider>
      <Outlet />
    </ToastProvider>
  ),
});
const oidcSearch = (s: Record<string, unknown>): { oidc_error?: string } => ({ oidc_error: str(s.oidc_error) });
const loginRoute = createRoute({
  getParentRoute: () => bareRoute,
  path: "/login",
  validateSearch: (s: Record<string, unknown>): { next?: string; oidc_error?: string; expired?: boolean } => ({ ...nextSearch(s), ...oidcSearch(s), expired: bool(s.expired) }),
  component: function LoginPage() {
    const s = loginRoute.useSearch();
    return <Login next={s.next} oidcError={s.oidc_error} expired={s.expired} />;
  },
});
const twoFactorRoute = createRoute({ getParentRoute: () => bareRoute, path: "/login/2fa", validateSearch: nextSearch, component: () => <TwoFactor next={twoFactorRoute.useSearch().next} /> });
// OAuth device flow approval (gh-style CLIs open it); Protected sends anonymous visitors to /login?next=.
const deviceRoute = createRoute({
  getParentRoute: () => bareRoute,
  path: "/login/device",
  validateSearch: (s: Record<string, unknown>): { user_code?: string; from?: "code" } => ({
    user_code: str(s.user_code),
    from: s.from === "code" ? "code" : undefined,
  }),
  component: function DeviceRoute() {
    const search = deviceRoute.useSearch();
    return guard(<DeviceLogin userCode={search.user_code} fromCode={search.from === "code"} />);
  },
});
// Runner enrolment approval (install.sh prints the code); same guard as /login/device.
const runnerApproveRoute = createRoute({
  getParentRoute: () => bareRoute,
  path: "/runner/approve",
  validateSearch: (s: Record<string, unknown>): { code?: string } => ({ code: str(s.code) }),
  component: () => guard(<RunnerApprove userCode={runnerApproveRoute.useSearch().code} />),
});
// OAuth web flow consent (GitHub's /login/oauth/authorize query); the page signs anonymous visitors in itself.
const oauthAuthorizeRoute = createRoute({ getParentRoute: () => bareRoute, path: "/login/oauth/authorize", component: OAuthAuthorize });
// AI connector (MCP) consent, where /oauth/authorize sends the browser; the page signs anonymous visitors in itself.
const connectorConsentRoute = createRoute({ getParentRoute: () => bareRoute, path: "/oauth/consent", component: ConnectorConsent });
const registerRoute = createRoute({ getParentRoute: () => bareRoute, path: "/register", validateSearch: (s: Record<string, unknown>): { invite?: string; next?: string } => ({ invite: str(s.invite), ...nextSearch(s) }), component: () => <Register {...registerRoute.useSearch()} /> });
const verifyRoute = createRoute({ getParentRoute: () => bareRoute, path: "/verify-email", validateSearch: (s: Record<string, unknown>) => ({ ...tokenSearch(s), ...nextSearch(s) }), component: () => <VerifyEmail {...verifyRoute.useSearch()} /> });
const forgotRoute = createRoute({ getParentRoute: () => bareRoute, path: "/forgot-password", validateSearch: nextSearch, component: () => <ForgotPassword next={forgotRoute.useSearch().next} /> });
const resetRoute = createRoute({ getParentRoute: () => bareRoute, path: "/reset-password", validateSearch: tokenSearch, component: () => <ResetPassword token={resetRoute.useSearch().token} /> });

const shellDialogs: ShellDialogs = { NewRepo: CreateRepoDialog, NewOrg: CreateOrgDialog, NewTodo: QuickAddTodo };

// Pages inside the navigation shell.
const shellRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: "shell",
  component: () => (
    <AppShell dialogs={shellDialogs}>
      <Outlet />
    </AppShell>
  ),
});
const guard = (node: ReactNode, admin = false) => <Protected admin={admin}>{node}</Protected>;
const homeRoute = createRoute({ getParentRoute: () => shellRoute, path: "/", component: () => guard(<Home />) });
const codeHubRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: "/code",
  validateSearch: (s: Record<string, unknown>): { mobile?: number; accountId?: string } => ({
    mobile: s.mobile === 1 || s.mobile === "1" ? 1 : undefined,
    accountId: typeof s.accountId === "string" ? s.accountId : undefined,
  }),
  component: function CodeHubRoute() {
    const { mobile, accountId } = codeHubRoute.useSearch();
    if (mobile === 1) return <MobileCodeHub accountId={accountId} />;
    return guard(<CodeHub />);
  },
});
// Admin pages share one frame (sub-nav) and one guard; the child routes keep their full /admin paths.
const adminLayoutRoute = createRoute({ getParentRoute: () => shellRoute, id: "admin", component: () => guard(<AdminFrame />, true) });
const adminRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin", component: AdminOverview });
const storageRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin/storage", component: AdminStorage });
const auditRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin/audit", component: AdminAudit });
const adminUsersRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: "/admin/users",
  validateSearch: (s: Record<string, unknown>): UsersSearch => ({ q: str(s.q), role: USER_ROLES.find((r) => r === s.role), suspended: bool(s.suspended), twoFactor: bool(s.twoFactor), bot: bool(s.bot), page: num(s.page) }),
  component: function UsersRoute() {
    const navigate = adminUsersRoute.useNavigate();
    return <AdminUsers search={adminUsersRoute.useSearch()} onSearch={(search) => void navigate({ search })} />;
  },
});
const adminUserRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: "/admin/users/$login",
  component: () => <AdminUserDetail login={adminUserRoute.useParams().login} />,
});
const adminInvitesRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: "/admin/invites",
  validateSearch: (s: Record<string, unknown>): { page?: number } => ({ page: num(s.page) }),
  component: function InvitesRoute() {
    const navigate = adminInvitesRoute.useNavigate();
    return <AdminInvites page={adminInvitesRoute.useSearch().page ?? 1} onPage={(p) => void navigate({ search: { page: p > 1 ? p : undefined } })} />;
  },
});
const adminSettingsIndexRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: "/admin/settings",
  beforeLoad: () => {
    throw redirect({ to: "/admin/settings/$section", params: { section: "auth" }, replace: true });
  },
});
const adminSettingsRoute = createRoute({
  getParentRoute: () => adminLayoutRoute,
  path: "/admin/settings/$section",
  beforeLoad: ({ params }) => {
    if (!isSettingSection(params.section)) throw redirect({ to: "/admin/settings/$section", params: { section: "auth" }, replace: true });
  },
  component: function SettingsSectionRoute() {
    const section = adminSettingsRoute.useParams().section;
    return isSettingSection(section) ? <AdminSettings section={section} /> : null;
  },
});
const settingsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/settings",
  validateSearch: (s: Record<string, unknown>): { section?: AccountSection; app?: string; installation?: number; oidc_error?: string } => ({
    section: accountSections.find((x) => x === s.section),
    app: str(s.app),
    installation: id(s.installation),
    ...oidcSearch(s),
  }),
  component: function AccountRoute() {
    const s = settingsRoute.useSearch();
    return guard(<Account section={s.section} app={s.app} installation={s.installation} oidcError={s.oidc_error} />);
  },
});
const orgInviteRoute = createRoute({ getParentRoute: () => shellRoute, path: "/org-invite", validateSearch: tokenSearch, component: () => guard(<OrgInviteAccept token={orgInviteRoute.useSearch().token} />) });
const orgTabValues: OrgTab[] = ["repos", "members", "teams", "invites", "hooks", "secrets", "variables", "runners", "oauth-apps", "apps", "installations", "credentials", "settings"];
const orgRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/orgs/$org",
  validateSearch: (s: Record<string, unknown>): { tab?: OrgTab; app?: string; installation?: number } => ({ tab: orgTabValues.find((v) => v === s.tab), app: str(s.app), installation: id(s.installation) }),
  component: function OrgRoute() {
    const { tab, app, installation } = orgRoute.useSearch();
    const navigate = orgRoute.useNavigate();
    return <OrgPage name={orgRoute.useParams().org} tab={tab ?? "repos"} app={app} installation={installation} onTab={(v) => void navigate({ search: { tab: v === "repos" ? undefined : v } })} />;
  },
});
// App install flow (account, repositories, permissions); signed-in only.
const installAppRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/apps/$slug/installations/new",
  component: () => guard(<InstallApp slug={installAppRoute.useParams().slug} />),
});
const orgsRoute = createRoute({ getParentRoute: () => shellRoute, path: "/orgs", component: () => guard(<OrgsPage />) });
// Import a repository from any Git remote; id shows the progress of one import ("new" is a reserved owner name).
const importRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/new/import",
  validateSearch: (s: Record<string, unknown>): { owner?: string; id?: string } => ({ owner: str(s.owner), id: str(s.id) }),
  component: function ImportRoute() {
    const s = importRoute.useSearch();
    return guard(<ImportPage key={s.id ?? "new"} owner={s.owner} id={s.id} />);
  },
});
const exploreRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/explore",
  validateSearch: (s: Record<string, unknown>): ExploreSearch => ({
    q: str(s.q),
    sort: s.sort === "name" || s.sort === "stars" ? s.sort : undefined,
    view: s.view === "orgs" || s.view === "users" ? s.view : undefined,
    ...pageSearch(s),
  }),
  component: () => <ExplorePage search={exploreRoute.useSearch()} />,
});
const profileRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner",
  validateSearch: (s: Record<string, unknown>): { tab?: ProfileTab } => ({ tab: s.tab === "repositories" || s.tab === "stars" ? s.tab : undefined }),
  component: () => <ProfilePage username={profileRoute.useParams().owner} tab={profileRoute.useSearch().tab} />,
});
const reposRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/repos",
  validateSearch: (s: Record<string, unknown>): { view?: MyReposView } => ({ view: s.view === "personal" || s.view === "orgs" || s.view === "stars" ? s.view : undefined }),
  component: () => guard(<MyReposPage view={reposRoute.useSearch().view} />),
});
type RefPath = { ref?: string; path?: string };
const refPathSearch = (s: Record<string, unknown>): RefPath => ({ ref: str(s.ref), path: str(s.path) });
const pageSearch = (s: Record<string, unknown>): { page?: number } => ({ page: num(s.page) });
const blobModes: BlobMode[] = ["code", "blame", "preview"];
const repoRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name",
  validateSearch: refPathSearch,
  component: function RepoHome() {
    const p = repoRoute.useParams();
    const s = repoRoute.useSearch();
    return <TreePage owner={p.owner} name={p.name} refName={s.ref} path={s.path} />;
  },
});
const blobRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/blob",
  validateSearch: (s: Record<string, unknown>): RefPath & { view?: BlobMode } => ({
    ...refPathSearch(s),
    view: blobModes.find((m) => m === s.view),
  }),
  component: function Blob() {
    const p = blobRoute.useParams();
    const s = blobRoute.useSearch();
    return <BlobPage owner={p.owner} name={p.name} refName={s.ref} path={s.path ?? ""} view={s.view} />;
  },
});
const commitsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/commits",
  validateSearch: (s: Record<string, unknown>) => ({ ...refPathSearch(s), ...pageSearch(s) }),
  component: function Commits() {
    const p = commitsRoute.useParams();
    const s = commitsRoute.useSearch();
    return <CommitsPage owner={p.owner} name={p.name} refName={s.ref} path={s.path} page={s.page} />;
  },
});
const commitRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/commit/$sha",
  component: function Commit() {
    const p = commitRoute.useParams();
    return <CommitPage owner={p.owner} name={p.name} sha={p.sha} />;
  },
});
const branchesRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/branches",
  validateSearch: pageSearch,
  component: function Branches() {
    const p = branchesRoute.useParams();
    return <BranchesPage owner={p.owner} name={p.name} page={branchesRoute.useSearch().page} />;
  },
});
const tagsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/tags",
  validateSearch: pageSearch,
  component: function Tags() {
    const p = tagsRoute.useParams();
    return <TagsPage owner={p.owner} name={p.name} page={tagsRoute.useSearch().page} />;
  },
});
const compareRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/compare",
  validateSearch: (s: Record<string, unknown>): { base?: string; head?: string } => ({ base: str(s.base), head: str(s.head) }),
  component: function Compare() {
    const p = compareRoute.useParams();
    const s = compareRoute.useSearch();
    return <ComparePage owner={p.owner} name={p.name} base={s.base} head={s.head} />;
  },
});
const codeSearchRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/search",
  validateSearch: (s: Record<string, unknown>): CodeSearchParams => ({
    q: str(s.q),
    ref: str(s.ref),
    path: str(s.path),
    regexp: bool(s.regexp),
    ignoreCase: bool(s.ignoreCase),
  }),
  component: function CodeSearch() {
    const p = codeSearchRoute.useParams();
    return <SearchPage owner={p.owner} name={p.name} params={codeSearchRoute.useSearch()} />;
  },
});
const editRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/edit",
  validateSearch: refPathSearch,
  component: function Edit() {
    const p = editRoute.useParams();
    const s = editRoute.useSearch();
    return guard(<EditPage owner={p.owner} name={p.name} refName={s.ref} path={s.path} mode="edit" />);
  },
});
const newFileRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/new",
  validateSearch: refPathSearch,
  component: function NewFile() {
    const p = newFileRoute.useParams();
    const s = newFileRoute.useSearch();
    return guard(<EditPage owner={p.owner} name={p.name} refName={s.ref} path={s.path} mode="new" />);
  },
});
const releasesRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases",
  validateSearch: pageSearch,
  component: function Releases() {
    const p = releasesRoute.useParams();
    return <ReleasesPage owner={p.owner} name={p.name} page={releasesRoute.useSearch().page} />;
  },
});
const releaseNewRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/new",
  component: function ReleaseNew() {
    const p = releaseNewRoute.useParams();
    return guard(<ReleaseFormPage owner={p.owner} name={p.name} />);
  },
});
const releaseRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/$id",
  component: function ReleaseOne() {
    const p = releaseRoute.useParams();
    return <ReleasePage owner={p.owner} name={p.name} id={p.id} />;
  },
});
const releaseTagRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/tag/$tag",
  component: function ReleaseByTag() {
    const { owner, name, tag } = releaseTagRoute.useParams();
    return <ReleasePage owner={owner} name={name} id={tag} byTag />;
  },
});
const releaseEditRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/$id/edit",
  component: function ReleaseEdit() {
    const p = releaseEditRoute.useParams();
    return guard(<ReleaseFormPage owner={p.owner} name={p.name} id={p.id} />);
  },
});
const issueStates = ["closed", "all"] as const;
const issuesRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/issues",
  validateSearch: (s: Record<string, unknown>): IssueSearch => ({
    state: issueStates.find((x) => x === s.state),
    q: str(s.q),
    labels: str(s.labels),
    milestone: str(s.milestone),
    assignee: str(s.assignee),
    author: str(s.author),
    mentioned: str(s.mentioned),
    sort: s.sort === "updated" || s.sort === "comments" ? s.sort : undefined,
    group: s.group === "none" ? "none" : undefined,
    page: num(s.page),
  }),
  component: function Issues() {
    const p = issuesRoute.useParams();
    return <IssuesPage owner={p.owner} name={p.name} search={issuesRoute.useSearch()} />;
  },
});
const issueNewRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/issues/new",
  component: function IssueNew() {
    const p = issueNewRoute.useParams();
    return guard(<NewIssuePage owner={p.owner} name={p.name} />);
  },
});
const issueRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/issues/$number",
  component: function IssueOne() {
    const p = issueRoute.useParams();
    return <IssuePage owner={p.owner} name={p.name} number={Number(p.number)} />;
  },
});
const pullStates = ["closed", "merged", "all"] as const;
const pullsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/pulls",
  validateSearch: (s: Record<string, unknown>): PullSearch => ({
    state: pullStates.find((x) => x === s.state),
    q: str(s.q),
    author: str(s.author),
    reviewRequested: str(s.reviewRequested),
    base: str(s.base),
    sort: s.sort === "updated" ? "updated" : undefined,
    compare: bool(s.compare),
    page: num(s.page),
  }),
  component: function Pulls() {
    const p = pullsRoute.useParams();
    return <PullsPage owner={p.owner} name={p.name} search={pullsRoute.useSearch()} />;
  },
});
const pullTabs = ["commits", "checks", "files"] as const;
const pullRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/pulls/$number",
  validateSearch: (s: Record<string, unknown>): { tab?: PullTab; page?: number } => ({ tab: pullTabs.find((x) => x === s.tab), page: num(s.page) }),
  component: function PullOne() {
    const p = pullRoute.useParams();
    const s = pullRoute.useSearch();
    return <PullPage owner={p.owner} name={p.name} number={Number(p.number)} tab={s.tab} page={s.page} />;
  },
});
const todoTabs = ["mine", "late", "done"] as const;
// Repository ToDo tab: ?view=board for the Kanban, ?tab= filter, ?cat= category, ?item= opened item.
const todoRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/todo",
  validateSearch: (s: Record<string, unknown>): TodoSearch => ({
    view: s.view === "board" ? "board" : undefined,
    tab: todoTabs.find((x) => x === s.tab),
    cat: str(s.cat),
    item: str(s.item),
  }),
  component: function Todo() {
    const p = todoRoute.useParams();
    return guard(<TodoPage owner={p.owner} name={p.name} search={todoRoute.useSearch()} />);
  },
});
const myTodoTabs = ["late", "done"] as const;
const myTodoRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/todo",
  validateSearch: (s: Record<string, unknown>): { tab?: (typeof myTodoTabs)[number] } => ({ tab: myTodoTabs.find((x) => x === s.tab) }),
  component: () => guard(<MyTodoPage tab={myTodoRoute.useSearch().tab} />),
});
const inboxFilters = ["review", "assigned", "all"] as const;
const notificationsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/notifications",
  validateSearch: (s: Record<string, unknown>): InboxSearch => ({ filter: inboxFilters.find((x) => x === s.filter), page: num(s.page), repo: str(s.repo) }),
  component: () => guard(<NotificationsPage search={notificationsRoute.useSearch()} />),
});
const repoSettingsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/settings",
  validateSearch: (s: Record<string, unknown>): { section?: RepoSettingsSection } => ({ section: repoSettingsSections.find((x) => x === s.section) }),
  component: function Settings() {
    const p = repoSettingsRoute.useParams();
    return guard(<RepoSettings owner={p.owner} name={p.name} section={repoSettingsRoute.useSearch().section} />);
  },
});
const runnersRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin/runners", component: AdminRunners });
const connectorsRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin/connectors", component: AdminConnectors });
const updatesRoute = createRoute({ getParentRoute: () => adminLayoutRoute, path: "/admin/updates", component: AdminUpdates });
const actionsRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/actions",
  validateSearch: (s: Record<string, unknown>): RunsSearch => ({ workflow: str(s.workflow), event: str(s.event), status: str(s.status), branch: str(s.branch), page: num(s.page) }),
  component: function Actions() {
    const p = actionsRoute.useParams();
    return <RunsPage owner={p.owner} name={p.name} search={actionsRoute.useSearch()} />;
  },
});
const actionCachesRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/actions/caches",
  component: function ActionCaches() {
    const p = actionCachesRoute.useParams();
    return guard(<CachesPage owner={p.owner} name={p.name} />);
  },
});
const actionRunRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/actions/runs/$runId",
  validateSearch: (s: Record<string, unknown>): RunSearch => ({ job: str(s.job), attempt: id(s.attempt) }),
  component: function ActionRun() {
    const p = actionRunRoute.useParams();
    return <RunPage owner={p.owner} name={p.name} runId={p.runId} search={actionRunRoute.useSearch()} />;
  },
});
// The address check runs and the GitHub API give for a job.
const actionJobRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/actions/runs/$runId/jobs/$jobId",
  beforeLoad: ({ params: { jobId, ...params }, location }) => {
    throw redirect({ to: "/$owner/$name/actions/runs/$runId", params, search: { job: jobId }, hash: location.hash || undefined, replace: true });
  },
});
// Component catalog for the design kit (Fase UI).
const catalogRoute = createRoute({ getParentRoute: () => shellRoute, path: "/_ui", component: Catalog });

export const router = createRouter({
  routeTree: rootRoute.addChildren([
    bareRoute.addChildren([loginRoute, twoFactorRoute, deviceRoute, runnerApproveRoute, oauthAuthorizeRoute, connectorConsentRoute, registerRoute, verifyRoute, forgotRoute, resetRoute]),
    codeHubRoute,
    shellRoute.addChildren([homeRoute, adminLayoutRoute.addChildren([adminRoute, adminUsersRoute, adminUserRoute, adminInvitesRoute, adminSettingsIndexRoute, adminSettingsRoute, storageRoute, auditRoute, runnersRoute, connectorsRoute, updatesRoute]), orgsRoute, importRoute, settingsRoute, orgInviteRoute, orgRoute, installAppRoute, reposRoute, exploreRoute, profileRoute,
      repoRoute,
      issuesRoute,
      issueNewRoute,
      issueRoute,
      pullsRoute,
      pullRoute,
      notificationsRoute,
      todoRoute,
      myTodoRoute,
      blobRoute,
      commitsRoute,
      commitRoute,
      branchesRoute,
      tagsRoute,
      compareRoute,
      codeSearchRoute,
      editRoute,
      newFileRoute,
      releasesRoute,
      releaseNewRoute,
      releaseRoute,
      releaseEditRoute,
      releaseTagRoute,
      actionsRoute,
      actionCachesRoute,
      actionRunRoute,
      actionJobRoute,
      repoSettingsRoute,
      catalogRoute,
    ]),
  ]),
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
