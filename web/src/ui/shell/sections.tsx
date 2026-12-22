import type { ComponentProps, ReactNode } from "react";
import { useSession } from "../../api/identity.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../Icon.tsx";
import { Menu, MenuItem, MenuSeparator } from "../Menu.tsx";
import { useBuilds, useRecent, useViewer, type Build, type RecentRepo } from "./data.ts";
import { useShell } from "./context.ts";
import { ShellLink } from "./ShellLink.tsx";
import { orgTabs, repoNav, repoSub, usePageSearch, usePathname, useShellContext, type OrgNavItem, type RepoNav, type RepoNavItem, withCount } from "./nav.tsx";

// The sections of the open repository or organization, for the open sidebar, the rail and the strip of phones.

export type RepoPlace = {
  owner: string;
  name: string;
  fullName: string;
  /** Known at once for a repository opened before, then from the server. */
  repo?: Repo | RecentRepo;
  nav: RepoNav;
  /** The open section ("" for the code). */
  sub: string;
  build: Build;
  count: (sub: string) => number;
  /** The accessible name of a section, with what its marks say. */
  label: (item: RepoNavItem) => string;
};

/** The open repository; undefined elsewhere, and for one that does not exist or cannot be seen. */
export function useRepoPlace(): RepoPlace | undefined {
  const t = useT("shell");
  const ctx = useShellContext();
  const { repo: loaded, missingRepo } = useShell();
  const { user } = useViewer();
  const recent = useRecent(user?.id);
  const sub = repoSub(usePathname());
  const inRepo = ctx.kind === "repo" && !missingRepo;
  const wanted = ctx.kind === "repo" ? `${ctx.owner}/${ctx.name}` : "";
  const repo = loaded ?? recent.find((r) => r.fullName === wanted);
  const fullName = repo?.fullName ?? wanted;
  const build = useBuilds(inRepo ? [fullName] : [])(fullName);
  if (!inRepo) return undefined;
  const count = (s: string) => (s === "todo" ? repo?.openTodoCount : s === "pulls" ? repo?.openPullsCount : s === "issues" ? repo?.openIssuesCount : 0) ?? 0;
  const label = (item: RepoNavItem) => {
    const name = t(item.labelKey);
    if (item.sub === "actions") return `${name}: ${build.label}`;
    const n = count(item.sub);
    return n ? withCount(t, name, n) : name;
  };
  return { owner: ctx.owner, name: ctx.name, fullName, repo, nav: repoNav(repo, user?.role === "admin"), sub, build, count, label };
}

/** A section of the open repository, marked when it is the open one. */
export function SectionLink({ place, item, ...rest }: { place: RepoPlace; item: RepoNavItem; children: ReactNode } & Omit<ComponentProps<"a">, "href" | "ref">) {
  return <ShellLink to={item.to} params={{ owner: place.owner, name: place.name }} current={place.sub === item.sub ? "page" : undefined} {...rest} />;
}

/** Commit, Branch, Tag, Search and the sections left out of the navigation, as a menu (rail and phones). */
export function MoreMenu({ place, trigger, side, settings }: { place: RepoPlace; trigger: ReactNode; side?: "right"; settings?: boolean }) {
  const t = useT("shell");
  const item = (it: RepoNavItem) => (
    <MenuItem key={it.sub} asChild>
      <SectionLink place={place} item={it}>
        <Icon name={it.icon} />
        {t(it.labelKey)}
        {place.count(it.sub) > 0 && <span className="ui-n sh-r">{place.count(it.sub)}</span>}
      </SectionLink>
    </MenuItem>
  );
  return (
    <Menu label={t("nav.more")} trigger={trigger} side={side} align={side ? "start" : "end"}>
      {place.nav.code.map(item)}
      {place.nav.hidden.length > 0 && <MenuSeparator />}
      {place.nav.hidden.map(item)}
      {settings && place.nav.settings && (
        <>
          <MenuSeparator />
          {item(place.nav.settings)}
        </>
      )}
    </Menu>
  );
}

/* ---------- Organization ---------- */

export type OrgPlace = { org: string; title: string; avatarUrl?: string; tabs: OrgNavItem[]; settings: boolean; tab: string };

/** The open organization, with the tabs the user may open. */
export function useOrgPlace(): OrgPlace | undefined {
  const ctx = useShellContext();
  const { org, missingOrg } = useShell();
  const user = useSession().data;
  const wanted = usePageSearch().tab ?? "repos";
  if (ctx.kind !== "org" || missingOrg) return undefined;
  const admin = user?.role === "admin";
  const member = !!user && (org?.role !== undefined || admin);
  const owner = member && (org?.role === "owner" || admin);
  const all = orgTabs(owner || (member && org?.role === "admin"), owner, member);
  const tabs = all.filter((x) => x.tab !== "settings");
  return {
    org: ctx.org, title: org?.displayName || ctx.org, avatarUrl: org?.avatarUrl, tabs, settings: owner,
    tab: tabs.some((x) => x.tab === wanted) ? wanted : "repos",
  };
}

export function OrgLink({ org, item, current, ...rest }: { org: string; item: Pick<OrgNavItem, "tab">; current: boolean; children: ReactNode } & Omit<ComponentProps<"a">, "href" | "ref">) {
  return <ShellLink to="/orgs/$org" params={{ org }} search={{ tab: item.tab === "repos" ? undefined : item.tab }} current={current ? "page" : undefined} {...rest} />;
}
