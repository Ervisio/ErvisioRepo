import { Link, useParams, useRouterState } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useSession } from "../../api/identity.ts";
import { useNextHere } from "../../auth/next.ts";
import type { IconName } from "../Icon.tsx";

// Single source of navigation data. Labels are keys of the "shell" namespace.

export type Section = "code" | "pr" | "issue" | "act" | "pkg";

type GlobalTo = "/" | "/code" | "/explore" | "/repos" | "/orgs" | "/notifications" | "/todo" | "/settings" | "/login" | "/new/import";
type AdminTo = "/admin" | "/admin/users" | "/admin/settings" | "/admin/storage" | "/admin/runners" | "/admin/connectors" | "/admin/updates" | "/admin/audit";

export type NavItem = { to: GlobalTo | AdminTo; icon: IconName; labelKey: string; section?: Section };

export const homeItem: NavItem = { to: "/", icon: "home", labelKey: "nav.home" };
export const exploreItem: NavItem = { to: "/explore", icon: "search", labelKey: "nav.explore", section: "code" };
export const reposItem: NavItem = { to: "/repos", icon: "book", labelKey: "nav.repos", section: "code" };
const codeHubItem: NavItem = { to: "/code", icon: "code", labelKey: "nav.ervisioCode", section: "code" };
export const orgsItem: NavItem = { to: "/orgs", icon: "users", labelKey: "nav.orgs", section: "pr" };
export const inboxItem: NavItem = { to: "/notifications", icon: "bell", labelKey: "nav.notifications", section: "issue" };
/** My ToDo: items assigned to me across the lists I can open. */
export const todoItem: NavItem = { to: "/todo", icon: "todo", labelKey: "nav.todo", section: "issue" };
export const accountItem: NavItem = { to: "/settings", icon: "gear", labelKey: "nav.account", section: "issue" };
const signInItem: NavItem = { to: "/login", icon: "lock", labelKey: "nav.signIn", section: "issue" };
/** Import a repository from another Git server: in the New menu, beside New repository. */
export const importItem: NavItem = { to: "/new/import", icon: "download", labelKey: "new.import", section: "code" };
// One entry for the whole admin block: the admin frame has its own sub-navigation.
const adminItem: NavItem = { to: "/admin", icon: "shield", labelKey: "group.admin", section: "act" };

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

/** Global pages, listed in the site menu. */
export function useNavItems(): readonly NavItem[] {
  const user = useSession().data;
  if (!user) return [homeItem, exploreItem, signInItem];
  return [homeItem, reposItem, codeHubItem, exploreItem, orgsItem, inboxItem, todoItem, ...(user.role === "admin" ? [adminItem] : []), accountItem];
}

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
export type RepoNavItem = { to: RepoTo; sub: string; icon: IconName; labelKey: string; section: Section };
export type NavGroup<T> = { titleKey: string; items: T[] };

/** `hasTodo`: the caller can open the shared ToDo list of the repository. */
export function repoGroups(canAdmin: boolean, hasTodo = false): NavGroup<RepoNavItem>[] {
  return [
    {
      titleKey: "group.code",
      items: [
        { to: "/$owner/$name", sub: "", icon: "code", labelKey: "repo.code", section: "code" },
        { to: "/$owner/$name/commits", sub: "commits", icon: "commit", labelKey: "repo.commits", section: "code" },
        { to: "/$owner/$name/branches", sub: "branches", icon: "branch", labelKey: "repo.branches", section: "code" },
        { to: "/$owner/$name/tags", sub: "tags", icon: "tag", labelKey: "repo.tags", section: "code" },
        { to: "/$owner/$name/releases", sub: "releases", icon: "pkg", labelKey: "repo.releases", section: "pkg" },
        { to: "/$owner/$name/search", sub: "search", icon: "search", labelKey: "repo.search", section: "code" },
      ],
    },
    {
      titleKey: "group.collab",
      items: [
        { to: "/$owner/$name/issues", sub: "issues", icon: "issue", labelKey: "repo.issues", section: "issue" },
        { to: "/$owner/$name/pulls", sub: "pulls", icon: "pr", labelKey: "repo.pulls", section: "pr" },
        ...(hasTodo ? [{ to: "/$owner/$name/todo", sub: "todo", icon: "todo", labelKey: "repo.todo", section: "issue" } as RepoNavItem] : []),
      ],
    },
    { titleKey: "group.automation", items: [{ to: "/$owner/$name/actions", sub: "actions", icon: "play", labelKey: "repo.actions", section: "act" }] },
    ...(canAdmin ? [{ titleKey: "group.manage", items: [{ to: "/$owner/$name/settings", sub: "settings", icon: "gear", labelKey: "repo.settings", section: "issue" }] }] as NavGroup<RepoNavItem>[] : []),
  ];
}

const repoPrimary = ["", "issues", "pulls", "todo", "actions", "releases"];

/** Repository pages split for the Console top bar: the main tabs, the rest under "More", and Settings last. */
export function repoTabs(canAdmin: boolean, hasTodo = false): { main: RepoNavItem[]; more: RepoNavItem[]; settings?: RepoNavItem } {
  const all = repoGroups(canAdmin, hasTodo).flatMap((g) => g.items);
  return {
    main: repoPrimary.map((sub) => all.find((i) => i.sub === sub)).filter((i): i is RepoNavItem => !!i),
    more: all.filter((i) => !repoPrimary.includes(i.sub) && i.sub !== "settings"),
    settings: all.find((i) => i.sub === "settings"),
  };
}

const globalPages: [prefix: string, labelKey: string][] = [
  ["/notifications", "nav.notifications"],
  ["/todo", "nav.todo"],
  ["/repos", "nav.repos"],
  ["/explore", "nav.explore"],
  ["/orgs", "nav.orgs"],
  ["/settings", "user.settings"],
  ["/admin", "group.admin"],
  ["/new/import", "nav.import"],
];

/** Label key of a global page for the Console breadcrumb; undefined when the page has none (profiles, catalog). */
export function globalPageKey(pathname: string): string | undefined {
  if (pathname === "/") return "nav.dashboard";
  if (pathname === "/code" || pathname === "/code/") return codeHubItem.labelKey;
  return globalPages.find(([p]) => pathname === p || pathname.startsWith(`${p}/`))?.[1];
}

/** Sub-page key of a repository path: "" for code pages. */
export function repoSub(pathname: string): string {
  const seg = pathname.split("/").filter(Boolean)[2] ?? "";
  return ["issues", "pulls", "todo", "commits", "branches", "tags", "releases", "search", "actions", "settings"].includes(seg) ? seg : "";
}

/* Organization context: the org page tabs, opened with ?tab=. */
export type OrgTab = "repos" | "members" | "teams" | "invites" | "hooks" | "secrets" | "variables" | "runners" | "oauth-apps" | "apps" | "installations" | "credentials" | "settings";
export type OrgNavItem = { tab: OrgTab; icon: IconName; section: Section };

/** Outsiders (signed out or non-members) only see the public repositories. */
export function orgTabs(canManage: boolean, isOwner: boolean, member: boolean): OrgNavItem[] {
  if (!member) return [{ tab: "repos", icon: "book", section: "code" }];
  return [
    { tab: "repos", icon: "book", section: "code" },
    { tab: "members", icon: "users", section: "pr" },
    { tab: "teams", icon: "users", section: "pr" },
    ...(canManage ? [{ tab: "invites" as const, icon: "plus" as const, section: "pr" as const }] : []),
    // Webhooks, remote credentials, secrets, variables, runners, Apps and OAuth apps live under Settings, in its own sub-navigation.
    ...(isOwner ? [{ tab: "settings" as const, icon: "gear" as const, section: "issue" as const }] : []),
  ];
}

const orgSettingsTabs = ["settings", "hooks", "credentials", "secrets", "variables", "runners", "oauth-apps", "apps", "installations"] as const;
export type OrgSettingsTab = (typeof orgSettingsTabs)[number];
export const isOrgSettingsTab = (tab: string): tab is OrgSettingsTab => (orgSettingsTabs as readonly string[]).includes(tab);

export type ShellContext =
  | { kind: "global" }
  | { kind: "repo"; owner: string; name: string }
  | { kind: "org"; org: string };

/** Where the user is: a repository, an organization or the global pages. */
export function useShellContext(): ShellContext {
  const p = useParams({ strict: false }) as { owner?: string; name?: string; org?: string };
  // Only the root matches an address without a page, but the parameters of the nearest route stay around.
  const found = useRouterState({ select: (s) => s.matches.length > 1 });
  if (!found) return { kind: "global" };
  if (p.owner && p.name) return { kind: "repo", owner: p.owner, name: p.name };
  if (p.org) return { kind: "org", org: p.org };
  return { kind: "global" };
}

export const usePathname = () => useRouterState({ select: (s) => s.location.pathname });

export function NavLink({ item, label, className, iconOnly, children }: {
  item: NavItem;
  label: string;
  className: string;
  iconOnly?: boolean;
  children?: ReactNode;
}) {
  const nextHere = useNextHere();
  return (
    <Link
      to={item.to}
      search={item.to === "/login" ? nextHere : undefined}
      className={item.section ? `${className} sec-${item.section}` : className}
      aria-label={iconOnly ? label : undefined}
      title={iconOnly ? label : undefined}
      activeProps={{ "aria-current": "page" }}
      activeOptions={{ exact: item.to === "/" || item.to === "/code" || item === adminItems[0] }}
    >
      {children}
    </Link>
  );
}
