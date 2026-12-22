import { createRootRoute, createRoute, createRouter, Navigate, Outlet, redirect, type AnyRoute } from "@tanstack/react-router";
import { Suspense, useEffect, type ComponentType, type ReactNode } from "react";
import { USER_ROLES } from "./api/admin.ts";
import { isUnauthenticated, useSession } from "./api/identity.ts";
import { Protected } from "./auth/Protected.tsx";
import { ConfirmIdentity, prepareConfirm } from "./auth/ConfirmIdentity.tsx";
import { prepareSignIn, SessionExpired } from "./auth/SessionExpired.tsx";
import { lazyPage, type LazyPage } from "./lib/lazyPage.tsx";
import { DialogBoundary, RouteError, RouteNotFound, RoutePending } from "./pages/RouteStates.tsx";
import { RouteTitle } from "./pages/RouteTitle.tsx";
import { isSettingSection } from "./pages/admin/settingsCatalog.ts";
import type { AccountSection } from "./pages/account/Account.tsx";
import type { RunSearch } from "./pages/actions/RunPage.tsx";
import type { RunsSearch } from "./pages/actions/RunsPage.tsx";
import type { UsersSearch } from "./pages/admin/AdminUsers.tsx";
import type { BlobMode } from "./pages/code/BlobPage.tsx";
import type { RefPathKind } from "./pages/code/GitHubLinks.tsx";
import type { CodeSearchParams } from "./pages/code/SearchPage.tsx";
import type { IssueSearch } from "./pages/issues/IssuesPages.tsx";
import type { InboxSearch } from "./pages/notifications/NotificationsPage.tsx";
import type { PullSearch, PullTab } from "./pages/pulls/PullsPages.tsx";
import type { ExploreSearch } from "./pages/repos/ExplorePage.tsx";
import type { MyReposView } from "./pages/repos/MyReposPage.tsx";
import type { ProfileTab } from "./pages/repos/ProfilePage.tsx";
import type { RepoSettingsSection } from "./pages/repos/RepoSettings.tsx";
import type { TodoSearch } from "./pages/todo/TodoPage.tsx";
import { AppShell } from "./ui/shell/AppShell.tsx";
import type { ShellDialogs } from "./ui/shell/context.ts";
import type { OrgTab } from "./ui/shell/nav.tsx";
import { ToastProvider } from "./ui/Toast.tsx";

// Every page is a script of its own (lib/lazyPage.tsx); the list at the end of this file ties it to its route, so
// that the router loads it before showing the route. The server preloads the same scripts (internal/httpapi/spapages.go).
const Account = lazyPage(() => import("./pages/account/Account.tsx"), "Account");
const CreateOrgDialog = lazyPage(() => import("./pages/account/CreateOrgDialog.tsx"), "CreateOrgDialog");
const CachesPage = lazyPage(() => import("./pages/actions/Caches.tsx"), "CachesPage");
const RunPage = lazyPage(() => import("./pages/actions/RunPage.tsx"), "RunPage");
const RunsPage = lazyPage(() => import("./pages/actions/RunsPage.tsx"), "RunsPage");
const AdminConnectors = lazyPage(() => import("./pages/admin/AdminConnectors.tsx"), "AdminConnectors");
const AdminFrame = lazyPage(() => import("./pages/admin/AdminFrame.tsx"), "AdminFrame");
const AdminInvites = lazyPage(() => import("./pages/admin/AdminInvites.tsx"), "AdminInvites");
const AdminSettings = lazyPage(() => import("./pages/admin/AdminSettings.tsx"), "AdminSettings");
const AdminUpdates = lazyPage(() => import("./pages/admin/AdminUpdates.tsx"), "AdminUpdates");
const AdminUserDetail = lazyPage(() => import("./pages/admin/AdminUserDetail.tsx"), "AdminUserDetail");
const AdminUsers = lazyPage(() => import("./pages/admin/AdminUsers.tsx"), "AdminUsers");
const AdminAudit = lazyPage(() => import("./pages/AdminAudit.tsx"), "AdminAudit");
const AdminOverview = lazyPage(() => import("./pages/AdminOverview.tsx"), "AdminOverview");
const AdminRunners = lazyPage(() => import("./pages/AdminRunners.tsx"), "AdminRunners");
const AdminStorage = lazyPage(() => import("./pages/AdminStorage.tsx"), "AdminStorage");
const InstallApp = lazyPage(() => import("./pages/apps/InstallApp.tsx"), "InstallApp");
const DeviceLogin = lazyPage(() => import("./pages/auth/DeviceLogin.tsx"), "DeviceLogin");
const Login = lazyPage(() => import("./pages/auth/Login.tsx"), "Login");
const OAuthAuthorize = lazyPage(() => import("./pages/auth/OAuthAuthorize.tsx"), "OAuthAuthorize");
const ForgotPassword = lazyPage(() => import("./pages/auth/PasswordReset.tsx"), "ForgotPassword");
const ResetPassword = lazyPage(() => import("./pages/auth/PasswordReset.tsx"), "ResetPassword");
const Register = lazyPage(() => import("./pages/auth/Register.tsx"), "Register");
const RunnerApprove = lazyPage(() => import("./pages/auth/RunnerApprove.tsx"), "RunnerApprove");
const TwoFactor = lazyPage(() => import("./pages/auth/TwoFactor.tsx"), "TwoFactor");
const VerifyEmail = lazyPage(() => import("./pages/auth/VerifyEmail.tsx"), "VerifyEmail");
const Catalog = lazyPage(() => import("./pages/Catalog.tsx"), "Catalog");
const BlobPage = lazyPage(() => import("./pages/code/BlobPage.tsx"), "BlobPage");
const ComparePage = lazyPage(() => import("./pages/code/ComparePage.tsx"), "ComparePage");
const EditPage = lazyPage(() => import("./pages/code/EditPage.tsx"), "EditPage");
const GoToFile = lazyPage(() => import("./pages/code/GoToFile.tsx"), "GoToFile");
const LatestRelease = lazyPage(() => import("./pages/code/GitHubLinks.tsx"), "LatestRelease");
const RefPathRedirect = lazyPage(() => import("./pages/code/GitHubLinks.tsx"), "RefPathRedirect");
const BranchesPage = lazyPage(() => import("./pages/code/HistoryPages.tsx"), "BranchesPage");
const CommitPage = lazyPage(() => import("./pages/code/HistoryPages.tsx"), "CommitPage");
const CommitsPage = lazyPage(() => import("./pages/code/HistoryPages.tsx"), "CommitsPage");
const TagsPage = lazyPage(() => import("./pages/code/HistoryPages.tsx"), "TagsPage");
const SearchPage = lazyPage(() => import("./pages/code/SearchPage.tsx"), "SearchPage");
const TreePage = lazyPage(() => import("./pages/code/TreePage.tsx"), "TreePage");
const CodeHub = lazyPage(() => import("./pages/CodeHub.tsx"), "CodeHub");
const MobileCodeHub = lazyPage(() => import("./pages/CodeHub.tsx"), "MobileCodeHub");
const Home = lazyPage(() => import("./pages/Home.tsx"), "Home");
const ImportPage = lazyPage(() => import("./pages/imports/ImportPage.tsx"), "ImportPage");
const IssuePage = lazyPage(() => import("./pages/issues/IssuesPages.tsx"), "IssuePage");
const IssuesPage = lazyPage(() => import("./pages/issues/IssuesPages.tsx"), "IssuesPage");
const NewIssuePage = lazyPage(() => import("./pages/issues/IssuesPages.tsx"), "NewIssuePage");
const NotificationsPage = lazyPage(() => import("./pages/notifications/NotificationsPage.tsx"), "NotificationsPage");
const ConnectorAccess = lazyPage(() => import("./pages/oauth/ConnectorAccess.tsx"), "ConnectorAccess");
const ConnectorConsent = lazyPage(() => import("./pages/oauth/ConnectorConsent.tsx"), "ConnectorConsent");
const OrgPage = lazyPage(() => import("./pages/Org.tsx"), "OrgPage");
const OrgInviteAccept = lazyPage(() => import("./pages/OrgInvite.tsx"), "OrgInviteAccept");
const OrgsPage = lazyPage(() => import("./pages/OrgsPage.tsx"), "OrgsPage");
const PullPage = lazyPage(() => import("./pages/pulls/PullsPages.tsx"), "PullPage");
const PullsPage = lazyPage(() => import("./pages/pulls/PullsPages.tsx"), "PullsPage");
const ReleaseFormPage = lazyPage(() => import("./pages/releases/ReleasesPages.tsx"), "ReleaseFormPage");
const ReleasePage = lazyPage(() => import("./pages/releases/ReleasesPages.tsx"), "ReleasePage");
const ReleasesPage = lazyPage(() => import("./pages/releases/ReleasesPages.tsx"), "ReleasesPage");
const ExplorePage = lazyPage(() => import("./pages/repos/ExplorePage.tsx"), "ExplorePage");
const MyReposPage = lazyPage(() => import("./pages/repos/MyReposPage.tsx"), "MyReposPage");
const ProfilePage = lazyPage(() => import("./pages/repos/ProfilePage.tsx"), "ProfilePage");
const loadPalette = () => import("./pages/Palette.tsx");
const Palette = lazyPage(loadPalette, "Palette");
const ForkDialog = lazyPage(() => import("./pages/repos/RepoList.tsx"), "ForkDialog");
const CreateRepoDialog = lazyPage(() => import("./pages/repos/RepoList.tsx"), "CreateRepoDialog");
const RepoSettings = lazyPage(() => import("./pages/repos/RepoSettings.tsx"), "RepoSettings");
const MyTodoPage = lazyPage(() => import("./pages/todo/MyTodoPage.tsx"), "MyTodoPage");
const QuickAddTodo = lazyPage(() => import("./pages/todo/QuickAdd.tsx"), "QuickAddTodo");
const TodoPage = lazyPage(() => import("./pages/todo/TodoPage.tsx"), "TodoPage");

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
      <RouteTitle />
      <Outlet />
      <SessionExpired />
      <ConfirmIdentity />
    </>
  ),
  // An address without a page: the navigation stays, so there is a way out.
  notFoundComponent: () => (
    <AppShell dialogs={shellDialogs}>
      <RouteNotFound />
    </AppShell>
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
// What an AI connection asks for on top, from the link it gives in the chat; it signs anonymous visitors in itself too.
const connectorAccessRoute = createRoute({ getParentRoute: () => bareRoute, path: "/oauth/access/$id", component: () => <ConnectorAccess id={connectorAccessRoute.useParams().id} /> });
const registerRoute = createRoute({ getParentRoute: () => bareRoute, path: "/register", validateSearch: (s: Record<string, unknown>): { invite?: string; next?: string } => ({ invite: str(s.invite), ...nextSearch(s) }), component: () => <Register {...registerRoute.useSearch()} /> });
const verifyRoute = createRoute({ getParentRoute: () => bareRoute, path: "/verify-email", validateSearch: (s: Record<string, unknown>) => ({ ...tokenSearch(s), ...nextSearch(s) }), component: () => <VerifyEmail {...verifyRoute.useSearch()} /> });
const forgotRoute = createRoute({ getParentRoute: () => bareRoute, path: "/forgot-password", validateSearch: nextSearch, component: () => <ForgotPassword next={forgotRoute.useSearch().next} /> });
const resetRoute = createRoute({ getParentRoute: () => bareRoute, path: "/reset-password", validateSearch: tokenSearch, component: () => <ResetPassword token={resetRoute.useSearch().token} /> });

/** A shell dialog: its script is loaded when it opens. */
function onOpen<P extends { open: boolean; onOpenChange: (open: boolean) => void }>(Dialog: ComponentType<P>) {
  return function LazyDialog(props: P) {
    if (!props.open) return null;
    return (
      <DialogBoundary onClose={() => props.onOpenChange(false)}>
        <Suspense fallback={null}>
          <Dialog {...props} />
        </Suspense>
      </DialogBoundary>
    );
  };
}
const shellDialogs: ShellDialogs = {
  NewRepo: onOpen(CreateRepoDialog),
  NewOrg: onOpen(CreateOrgDialog),
  NewTodo: onOpen(QuickAddTodo),
  GoToFile: onOpen(GoToFile),
  Palette: onOpen(Palette),
  Fork: ({ repo, open, onOpenChange }) => (open ? <DialogBoundary onClose={() => onOpenChange(false)}><Suspense fallback={null}><ForkDialog repo={repo} open onOpenChange={onOpenChange} /></Suspense></DialogBoundary> : null),
};

// Pages inside the navigation shell.
const shellRoute = createRoute({ getParentRoute: () => rootRoute, id: "shell", component: ShellRoute });
function ShellRoute() {
  // Ctrl+K has to open at once: its script comes after the page. A failure here must not reach the dialog, which
  // tries again by itself, so the component is prepared only once the script is there. The same for the forms that
  // sign in or confirm over a page: they are not left to a moment when the server may already run another release.
  useEffect(() => {
    const timer = setTimeout(() => {
      void loadPalette().then(Palette.preload, () => undefined);
      prepareSignIn();
      prepareConfirm();
    }, 2500);
    return () => clearTimeout(timer);
  }, []);
  return (
    <AppShell dialogs={shellDialogs}>
      <Outlet />
    </AppShell>
  );
}
const guard = (node: ReactNode, admin = false) => <Protected admin={admin}>{node}</Protected>;
/** Home, for visitors without an account the public repositories. */
function HomeRoute() {
  const session = useSession();
  if (!session.data && session.isError && isUnauthenticated(session.error)) return <Navigate to="/explore" replace />;
  return guard(<Home />);
}
const homeRoute = createRoute({ getParentRoute: () => shellRoute, path: "/", component: HomeRoute });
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
    section: str(s.section) as AccountSection | undefined, // the page falls back to the profile for an unknown one
    app: str(s.app),
    installation: id(s.installation),
    ...oidcSearch(s),
  }),
  component: function AccountRoute() {
    const s = settingsRoute.useSearch();
    return guard(<Account section={s.section} app={s.app} installation={s.installation} oidcError={s.oidc_error} />);
  },
});
// GitHub addresses: /settings/tokens, /settings/installations/<id>.
const settingsPathRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/settings/$section",
  beforeLoad: ({ params }) => {
    throw redirect({ to: "/settings", search: { section: params.section as AccountSection }, replace: true });
  },
});
const installationPathRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/settings/installations/$id",
  beforeLoad: ({ params }) => {
    throw redirect({ to: "/settings", search: { section: "installations", installation: id(params.id) }, replace: true });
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
const appPathRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/apps/$slug",
  beforeLoad: ({ params }) => {
    throw redirect({ to: "/apps/$slug/installations/new", params, replace: true });
  },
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
  validateSearch: (s: Record<string, unknown>): { section?: RepoSettingsSection } => ({ section: str(s.section) as RepoSettingsSection | undefined }),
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
  validateSearch: (s: Record<string, unknown>): RunsSearch => ({ workflow: str(s.workflow), event: str(s.event), status: str(s.status), branch: str(s.branch), q: str(s.q), page: num(s.page), start: bool(s.start) }),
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
/*
 * Addresses written like on GitHub, replaced by the page they stand for (pages/code/GitHubLinks.tsx). A "$" also
 * matches nothing, and would then take the address of our own page (/blob?ref=...): the first segment is a
 * parameter of its own, and rest() puts the two together again.
 */
const rest = (p: { first?: string; _splat?: string }) => [p.first, p._splat].filter(Boolean).join("/");
const refPathRoute = (kind: RefPathKind) => {
  const route: AnyRoute = createRoute({
    getParentRoute: () => shellRoute,
    path: `/$owner/$name/${kind}/$first/$`,
    component: function RefPath() {
      const p = route.useParams() as { owner: string; name: string; first: string; _splat?: string };
      return <RefPathRedirect owner={p.owner} name={p.name} value={rest(p)} kind={kind} />;
    },
  });
  return route;
};
const refPathRoutes = (["blob", "tree", "blame", "edit", "commits"] as const).map(refPathRoute);
const pullTabOf: Record<string, PullTab> = { files: "files", commits: "commits", checks: "checks" };
const toPull = ({ params, location }: { params: { owner: string; name: string; number: string; _splat?: string }; location: { hash: string } }) => {
  const { owner, name, number, _splat = "" } = params;
  const [tab = "", sha] = _splat.split("/");
  // /pull/<n>/commits/<sha> is one commit of the pull request.
  if (tab === "commits" && sha) throw redirect({ to: "/$owner/$name/commit/$sha", params: { owner, name, sha }, replace: true });
  throw redirect({ to: "/$owner/$name/pulls/$number", params: { owner, name, number }, search: { tab: pullTabOf[tab] }, hash: location.hash, replace: true });
};
const ghPullRoute = createRoute({ getParentRoute: () => shellRoute, path: "/$owner/$name/pull/$number/$", beforeLoad: toPull });
const ghCompareRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/compare/$first/$",
  beforeLoad: ({ params }) => {
    const { owner, name } = params;
    const [a = "", b] = rest(params).split(/\.{2,3}/);
    throw redirect({ to: "/$owner/$name/compare", params: { owner, name }, search: b === undefined ? { head: a } : { base: a || undefined, head: b || undefined }, replace: true });
  },
});
const ghLatestRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/latest",
  component: function ReleaseLatest() {
    const p = ghLatestRoute.useParams();
    return <LatestRelease owner={p.owner} name={p.name} />;
  },
});
// A tag with slashes written without escapes.
const ghTagRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/releases/tag/$tag/$first/$",
  beforeLoad: ({ params: { owner, name, tag, ...more } }) => {
    throw redirect({ to: "/$owner/$name/releases/tag/$tag", params: { owner, name, tag: `${tag}/${rest(more)}` }, replace: true });
  },
});
const ghWorkflowRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/actions/workflows/$file",
  beforeLoad: ({ params: { owner, name, file } }) => {
    throw redirect({ to: "/$owner/$name/actions", params: { owner, name }, search: { workflow: file }, replace: true });
  },
});
const ghLabelRoute = createRoute({
  getParentRoute: () => shellRoute,
  path: "/$owner/$name/labels/$label",
  beforeLoad: ({ params: { owner, name, label } }) => {
    throw redirect({ to: "/$owner/$name/issues", params: { owner, name }, search: { labels: label }, replace: true });
  },
});
const toIssues = ({ params: { owner, name } }: { params: { owner: string; name: string } }) => {
  throw redirect({ to: "/$owner/$name/issues", params: { owner, name }, search: {}, replace: true });
};
const issueListPaths = ["labels", "milestones", "milestones/$id", "milestone/$id"] as const;
const issueListRoutes: AnyRoute[] = issueListPaths.map((path) => createRoute({ getParentRoute: () => shellRoute, path: `/$owner/$name/${path}`, beforeLoad: toIssues }));

// Component catalog for the design kit (Fase UI).
const catalogRoute = createRoute({ getParentRoute: () => shellRoute, path: "/_ui", component: Catalog });

export const router = createRouter({
  routeTree: rootRoute.addChildren([
    bareRoute.addChildren([loginRoute, twoFactorRoute, deviceRoute, runnerApproveRoute, oauthAuthorizeRoute, connectorConsentRoute, connectorAccessRoute, registerRoute, verifyRoute, forgotRoute, resetRoute]),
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
      settingsPathRoute,
      installationPathRoute,
      appPathRoute,
      ghPullRoute,
      ghCompareRoute,
      ghLatestRoute,
      ghTagRoute,
      ghWorkflowRoute,
      ghLabelRoute,
      ...refPathRoutes,
      ...issueListRoutes,
    ]),
  ]),
  notFoundMode: "root",
  defaultErrorComponent: RouteError,
  defaultPendingComponent: RoutePending,
  // Pointing at a link, or touching it, starts the download of its page script.
  defaultPreload: "intent",
  // The page scrolls inside the shell: a new page starts at the top, Back returns to where one was.
  scrollRestoration: true,
  scrollToTopSelectors: ["#main"],
});

/** The page scripts of each route, loaded before the route is shown; a route whose component is a page itself needs no entry. */
const scripts: [AnyRoute, ...LazyPage[]][] = [
  [loginRoute, Login],
  [twoFactorRoute, TwoFactor],
  [deviceRoute, DeviceLogin],
  [runnerApproveRoute, RunnerApprove],
  [registerRoute, Register],
  [verifyRoute, VerifyEmail],
  [forgotRoute, ForgotPassword],
  [resetRoute, ResetPassword],
  [homeRoute, Home],
  [codeHubRoute, MobileCodeHub, CodeHub],
  [adminLayoutRoute, AdminFrame],
  [adminUsersRoute, AdminUsers],
  [adminUserRoute, AdminUserDetail],
  [adminInvitesRoute, AdminInvites],
  [adminSettingsRoute, AdminSettings],
  [settingsRoute, Account],
  [orgInviteRoute, OrgInviteAccept],
  [orgRoute, OrgPage],
  [installAppRoute, InstallApp],
  [orgsRoute, OrgsPage],
  [importRoute, ImportPage],
  [exploreRoute, ExplorePage],
  [profileRoute, ProfilePage],
  [reposRoute, MyReposPage],
  [repoRoute, TreePage],
  [blobRoute, BlobPage],
  [commitsRoute, CommitsPage],
  [commitRoute, CommitPage],
  [branchesRoute, BranchesPage],
  [tagsRoute, TagsPage],
  [compareRoute, ComparePage],
  [codeSearchRoute, SearchPage],
  [editRoute, EditPage],
  [newFileRoute, EditPage],
  [releasesRoute, ReleasesPage],
  [releaseNewRoute, ReleaseFormPage],
  [releaseRoute, ReleasePage],
  [releaseTagRoute, ReleasePage],
  [releaseEditRoute, ReleaseFormPage],
  [issuesRoute, IssuesPage],
  [issueNewRoute, NewIssuePage],
  [issueRoute, IssuePage],
  [pullsRoute, PullsPage],
  [pullRoute, PullPage],
  [todoRoute, TodoPage],
  [myTodoRoute, MyTodoPage],
  [notificationsRoute, NotificationsPage],
  [repoSettingsRoute, RepoSettings],
  [actionsRoute, RunsPage],
  [actionCachesRoute, CachesPage],
  [actionRunRoute, RunPage],
  [ghLatestRoute, LatestRelease],
  ...refPathRoutes.map((r): [AnyRoute, LazyPage] => [r, RefPathRedirect]),
];
for (const [route, ...pages] of scripts) {
  Object.assign(route.options.component as object, { preload: () => Promise.all(pages.map((p) => p.preload())) });
}

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
