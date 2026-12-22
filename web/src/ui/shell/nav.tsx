import { useParams, useRouterState, useSearch } from "@tanstack/react-router";
import type { ComponentProps, ReactNode } from "react";
import type { IconName } from "../Icon.tsx";
import { ShellLink } from "./ShellLink.tsx";

// Single source of navigation data. Labels are keys of the "shell" namespace.

export type Section = "code" | "pr" | "issue" | "act" | "pkg";

type GlobalTo = "/" | "/code" | "/explore" | "/repos" | "/orgs" | "/notifications" | "/todo" | "/new/import";
type AdminTo = "/admin" | "/admin/users" | "/admin/settings" | "/admin/storage" | "/admin/runners" | "/admin/connectors" | "/admin/updates" | "/admin/audit";

/** `shortKey`: the label where the room is little (the foot of the sidebar). */
export type NavItem = { to: GlobalTo | AdminTo; icon: IconName; labelKey: string; shortKey?: string };

export const homeItem: NavItem = { to: "/", icon: "home", labelKey: "nav.home" };
export const inboxItem: NavItem = { to: "/notifications", icon: "bell", labelKey: "nav.notifications" };
/** My ToDo: items assigned to me across the lists I can open. */
export const todoItem: NavItem = { to: "/todo", icon: "todo", labelKey: "nav.todo" };
export const reposItem: NavItem = { to: "/repos", icon: "book", labelKey: "nav.allRepos" };
export const exploreItem: NavItem = { to: "/explore", icon: "globe", labelKey: "nav.explore" };
export const orgsItem: NavItem = { to: "/orgs", icon: "users", labelKey: "nav.orgs" };
const codeHubItem: NavItem = { to: "/code", icon: "terminal", labelKey: "nav.ervisioCode" };
// One entry for the whole admin block: its pages have the settings menu.
const adminItem: NavItem = { to: "/admin", icon: "shield", labelKey: "group.admin", shortKey: "nav.admin" };
/** Import a repository from another Git server: in the New menu, beside New repository. */
export const importItem: NavItem = { to: "/new/import", icon: "download", labelKey: "new.import" };

/** The pages a signed-in user reaches from everywhere: the top of the sidebar, without "All repositories". */
export const mainItems: readonly NavItem[] = [homeItem, inboxItem, todoItem];
/** The foot of the sidebar. */
export const siteItems = (admin: boolean): readonly NavItem[] => [exploreItem, orgsItem, codeHubItem, ...(admin ? [adminItem] : [])];

/** The name of an entry with its open items: "ToDo, 4 open". */
export const withCount = (t: (key: string, params?: Record<string, string | number>) => string, name: string, count: number) =>
  t(count === 1 ? "section.openOne" : "section.open", { name, count });

/** Administration channels of the Console, shown to instance admins only. */
export const adminItems: readonly NavItem[] = [
  { to: "/admin", icon: "info", labelKey: "nav.overview" },
  { to: "/admin/users", icon: "users", labelKey: "nav.adminUsers" },
  { to: "/admin/settings", icon: "gear", labelKey: "nav.adminSettings" },
  { to: "/admin/storage", icon: "db", labelKey: "nav.storage" },
  { to: "/admin/runners", icon: "cpu", labelKey: "nav.runners" },
  { to: "/admin/connectors", icon: "link", labelKey: "nav.connectors" },
  { to: "/admin/updates", icon: "download", labelKey: "nav.updates" },
  { to: "/admin/audit", icon: "clock", labelKey: "nav.audit" },
];

/* Repository context. `sub` is the first path segment after /owner/name that makes the item active. */
type RepoTo =
  | "/$owner/$name"
  | "/$owner/$name/issues"
  | "/$owner/$name/pulls"
  | "/$owner/$name/commits"
  | "/$owner/$name/branches"
  | "/$owner/$name/tags"
  | "/$owner/$name/releases"
  | "/$owner/$name/search"
  | "/$owner/$name/actions"
  | "/$owner/$name/todo"
  | "/$owner/$name/settings";
export type RepoNavItem = { to: RepoTo; sub: string; icon: IconName; labelKey: string; shortKey?: string };

const repoMain: readonly RepoNavItem[] = [
  { to: "/$owner/$name", sub: "", icon: "code", labelKey: "repo.code" },
  { to: "/$owner/$name/actions", sub: "actions", icon: "play", labelKey: "repo.actions" },
  { to: "/$owner/$name/releases", sub: "releases", icon: "pkg", labelKey: "repo.releases" },
  { to: "/$owner/$name/todo", sub: "todo", icon: "todo", labelKey: "repo.todo" },
  { to: "/$owner/$name/pulls", sub: "pulls", icon: "pr", labelKey: "repo.pulls", shortKey: "repo.pullsShort" },
  { to: "/$owner/$name/issues", sub: "issues", icon: "issue", labelKey: "repo.issues" },
];
/** The pages under the code: small links in the open sidebar, a menu elsewhere. */
const repoCode: readonly RepoNavItem[] = [
  { to: "/$owner/$name/commits", sub: "commits", icon: "commit", labelKey: "repo.commits" },
  { to: "/$owner/$name/branches", sub: "branches", icon: "branch", labelKey: "repo.branches" },
  { to: "/$owner/$name/tags", sub: "tags", icon: "tag", labelKey: "repo.tags" },
  { to: "/$owner/$name/search", sub: "search", icon: "search", labelKey: "repo.search", shortKey: "repo.searchShort" },
];
const repoSettings: RepoNavItem = { to: "/$owner/$name/settings", sub: "settings", icon: "gear", labelKey: "repo.settings" };

/** What the navigation needs to know about a repository; undefined fields are not known yet. */
export type RepoNavFacts = { hiddenSections?: readonly string[]; openTodoCount?: number; permission?: string };
export type RepoNav = { main: RepoNavItem[]; hidden: RepoNavItem[]; code: readonly RepoNavItem[]; settings?: RepoNavItem };

/**
 * The sections of a repository: the ones in the navigation, the ones an admin left out of it, the pages under the
 * code, and the settings. The ToDo section only for people who can open the list (its count is there only for them).
 */
export function repoNav(repo: RepoNavFacts | undefined, instanceAdmin = false): RepoNav {
  const all = repoMain.filter((i) => i.sub !== "todo" || repo?.openTodoCount !== undefined);
  const isHidden = (i: RepoNavItem) => !!repo?.hiddenSections?.includes(i.sub);
  return {
    main: all.filter((i) => !isHidden(i)),
    hidden: all.filter(isHidden),
    code: repoCode,
    settings: instanceAdmin || repo?.permission === "admin" ? repoSettings : undefined,
  };
}

const globalPages: [prefix: string, labelKey: string][] = [
  ["/notifications", "nav.notifications"],
  ["/todo", "nav.todo"],
  ["/repos", "nav.allRepos"],
  ["/explore", "nav.explore"],
  ["/orgs", "nav.orgs"],
  ["/settings", "user.settings"],
  ["/admin", "group.admin"],
  ["/new/import", "nav.import"],
];

/** Label key of a global page; undefined when the page has none (profiles, catalog). */
export function globalPageKey(pathname: string): string | undefined {
  if (pathname === "/") return "nav.home";
  if (pathname === "/code" || pathname === "/code/") return codeHubItem.labelKey;
  return globalPages.find(([p]) => pathname === p || pathname.startsWith(`${p}/`))?.[1];
}

const segments = (pathname: string) => pathname.split("/").filter(Boolean);
const repoSubs = [...repoMain, ...repoCode, repoSettings].map((i) => i.sub);

/** Section of a repository path: "" for the code and the pages of files. A commit and a comparison belong to the commits. */
export function repoSub(pathname: string): string {
  const seg = segments(pathname)[2] ?? "";
  if (seg === "commit" || seg === "compare") return "commits";
  return repoSubs.includes(seg) ? seg : "";
}

/**
 * Pages that need the width: a folder, a file, a commit, a comparison, a run, the changes of a pull request. They
 * have a sidebar preference of their own and ignore the centred column. `split`: the lists of runs and commits show
 * the open item beside them.
 */
export function readingPage(ctx: ShellContext, pathname: string, search: { path?: unknown; tab?: unknown }, split: boolean): boolean {
  if (ctx.kind !== "repo") return false;
  const [, , sub = "", kind = ""] = segments(pathname);
  if (sub === "") return !!search.path;
  if (["blob", "edit", "new", "commit", "compare", "tree", "blame"].includes(sub)) return true;
  if (sub === "actions") return kind === "runs" || (split && !kind);
  if (sub === "commits") return split;
  return sub === "pulls" && !!kind && search.tab === "files";
}

export type SettingsKind = "repo" | "org" | "account" | "admin";

/** The settings a page belongs to: their sections take the place of the navigation in the sidebar. */
export function settingsKind(ctx: ShellContext, pathname: string, search: { tab?: unknown }): SettingsKind | undefined {
  if (ctx.kind === "repo") return repoSub(pathname) === "settings" ? "repo" : undefined;
  if (ctx.kind === "org") return typeof search.tab === "string" && isOrgSettingsTab(search.tab) ? "org" : undefined;
  const [first] = segments(pathname);
  return first === "settings" ? "account" : first === "admin" ? "admin" : undefined;
}

/* Organization context: the org page tabs, opened with ?tab=. */
export type OrgTab = "repos" | "members" | "teams" | "invites" | "hooks" | "secrets" | "variables" | "runners" | "oauth-apps" | "apps" | "installations" | "credentials" | "settings";
export type OrgNavItem = { tab: OrgTab; icon: IconName };

/** Outsiders (signed out or non-members) only see the public repositories. */
export function orgTabs(canManage: boolean, isOwner: boolean, member: boolean): OrgNavItem[] {
  if (!member) return [{ tab: "repos", icon: "book" }];
  return [
    { tab: "repos", icon: "book" },
    { tab: "members", icon: "users" },
    { tab: "teams", icon: "layers" },
    ...(canManage ? [{ tab: "invites" as const, icon: "mail" as const }] : []),
    // Webhooks, remote credentials, secrets, variables, runners, Apps and OAuth apps live under Settings, in its own sub-navigation.
    ...(isOwner ? [{ tab: "settings" as const, icon: "gear" as const }] : []),
  ];
}

const orgSettingsTabs = ["settings", "hooks", "credentials", "secrets", "variables", "runners", "oauth-apps", "apps", "installations"] as const;
export type OrgSettingsTab = (typeof orgSettingsTabs)[number];
export const isOrgSettingsTab = (tab: string): tab is OrgSettingsTab => (orgSettingsTabs as readonly string[]).includes(tab);

export type ShellContext =
  | { kind: "global" }
  | { kind: "profile"; owner: string }
  | { kind: "repo"; owner: string; name: string }
  | { kind: "org"; org: string };

/** Where the user is: a repository, an organization, the profile of somebody or the global pages. */
export function useShellContext(): ShellContext {
  const p = useParams({ strict: false }) as { owner?: string; name?: string; org?: string };
  // Only the root matches an address without a page, but the parameters of the nearest route stay around.
  const found = useRouterState({ select: (s) => s.matches.length > 1 });
  if (!found) return { kind: "global" };
  if (p.owner && p.name) return { kind: "repo", owner: p.owner, name: p.name };
  if (p.org) return { kind: "org", org: p.org };
  if (p.owner) return { kind: "profile", owner: p.owner };
  return { kind: "global" };
}

export const usePathname = () => useRouterState({ select: (s) => s.location.pathname });

/** Search parameters of the page, whatever its route. */
export const usePageSearch = () => useSearch({ strict: false }) as { tab?: string; path?: string; ref?: string; section?: string };

/** True for the entry the page belongs to. The list of organizations is not the page of one. */
const isOpen = (item: NavItem, pathname: string) =>
  pathname === item.to || (item.to !== "/" && item.to !== "/orgs" && pathname.startsWith(`${item.to}/`));

/** A link to a global page, marked when it is the open one. */
export function NavLink({ item, ...rest }: { item: NavItem; children: ReactNode } & Omit<ComponentProps<"a">, "href" | "ref">) {
  return <ShellLink to={item.to} current={isOpen(item, usePathname()) ? "page" : undefined} {...rest} />;
}
