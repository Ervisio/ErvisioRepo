import type { LinkProps } from "@tanstack/react-router";
import { useLayoutEffect, useSyncExternalStore } from "react";
import { useOrg } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { globalPageKey, isOrgSettingsTab, settingsKind, usePageSearch, usePathname, useShellContext, type ShellContext } from "./nav.tsx";

// Where the page is, for the header of the shell and for the first row of a page on phones. The address says
// almost everything; a page adds what only it knows (the number of a run, the title of a release).

export type TrailLink = Pick<LinkProps, "to" | "params" | "search">;
export type Crumb = { label: string; link?: TrailLink };
export type Trail = {
  crumbs: Crumb[];
  /** The page itself, the last item. */
  now: string;
  /** A top-level page: `now` is its title, and the only h1. Other pages have a title of their own. */
  top: boolean;
  /** Written in the font of the code: the whole way to a file, or the last item (a commit id). */
  mono?: "all" | "now";
  /** The address says nothing: the title of the page names it. */
  unnamed?: boolean;
};

/* ---------- The name a page gives itself ---------- */

let given: string | undefined;
const listeners = new Set<() => void>();
const set = (name: string | undefined) => {
  if (given === name) return;
  given = name;
  listeners.forEach((fn) => fn());
};
const subscribe = (fn: () => void) => {
  listeners.add(fn);
  return () => listeners.delete(fn);
};

/** While mounted, names the page in the header; undefined (data still loading) leaves what the address says. */
export function useTrailName(name: string | undefined) {
  useLayoutEffect(() => {
    if (name === undefined) return;
    set(name);
    return () => set(undefined);
  }, [name]);
}

/* ---------- What the address says ---------- */

type Translate = (key: string) => string;

function decode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

const top = (now: string, crumbs: Crumb[] = []): Trail => ({ crumbs, now, top: true });
/** A section of the settings. Without a name (still loading, or not for this user) there is only where it is. */
const settingsPage = (name: string | undefined, where: string): Trail => (name ? top(name, [{ label: where }]) : top(where));
const unnamed = (name: string | undefined): Trail => ({ crumbs: [], now: name ?? "", top: true, unnamed: true });

function repoTrail(ctx: ShellContext & { kind: "repo" }, rest: string[], path: string | undefined, ref: string | undefined, name: string | undefined, t: Translate): Trail {
  const params = { owner: ctx.owner, name: ctx.name };
  const link = (to: TrailLink["to"]): TrailLink => ({ to, params });
  const [sub = "", id = "", tag = ""] = rest;
  const files = (parts: string[]): Trail => ({
    crumbs: parts.slice(0, -1).map((label, i) => ({ label, link: { to: "/$owner/$name", params, search: { ref, path: parts.slice(0, i + 1).join("/") } } })),
    now: parts.at(-1) ?? "",
    top: false,
    mono: "all",
  });
  const parts = path?.split("/").filter(Boolean) ?? [];
  const nested = (parent: string, to: TrailLink["to"], now: string, mono?: boolean): Trail => ({ crumbs: [{ label: t(parent), link: link(to) }], now, top: false, mono: mono ? "now" : undefined });
  switch (sub) {
    case "":
      return parts.length ? files(parts) : top(t("repo.code"));
    case "blob":
    case "edit":
      return files(parts);
    case "new":
      return { crumbs: [{ label: t("repo.code"), link: { to: "/$owner/$name", params, search: { ref, path } } }], now: t("title.newFile"), top: false };
    case "commit":
      return nested("repo.commits", "/$owner/$name/commits", id.slice(0, 7), true);
    case "compare":
      return nested("repo.commits", "/$owner/$name/commits", t("title.compare"));
    case "actions":
      if (id === "caches") return nested("repo.actions", "/$owner/$name/actions", t("title.caches"));
      return id === "runs" ? nested("repo.actions", "/$owner/$name/actions", name ?? t("title.run")) : top(t("repo.actions"));
    case "releases":
      if (!id) return top(t("repo.releases"));
      return nested("repo.releases", "/$owner/$name/releases", id === "new" ? t("new.release") : tag === "edit" ? t("title.editRelease") : name ?? (id === "tag" ? tag : t("title.release")));
    case "issues":
    case "pulls": {
      const key = sub === "issues" ? "repo.issues" : "repo.pulls";
      if (!id) return top(t(key));
      return nested(key, sub === "issues" ? "/$owner/$name/issues" : "/$owner/$name/pulls", id === "new" ? t("new.issue") : `#${id}`);
    }
    case "settings":
      return settingsPage(name, t("repo.settings"));
    default:
      return ["commits", "branches", "tags", "search", "todo"].includes(sub) ? top(t(`repo.${sub}`)) : unnamed(name);
  }
}

/** Where the page is. The name a page gives itself counts only where the address does not say it all. */
export function useTrail(): Trail {
  const t = useT("shell");
  const to = useT("org");
  const ctx = useShellContext();
  const pathname = usePathname();
  const search = usePageSearch();
  const name = useSyncExternalStore(subscribe, () => given);
  const org = useOrg(ctx.kind === "org" ? ctx.org : "", ctx.kind === "org").data;
  const segments = pathname.split("/").filter(Boolean).map(decode);
  if (ctx.kind === "repo") {
    const { path, ref } = search;
    return repoTrail(ctx, segments.slice(2), typeof path === "string" ? path : undefined, typeof ref === "string" ? ref : undefined, name, t);
  }
  if (ctx.kind === "org") {
    const title = org?.displayName || ctx.org;
    if (typeof search.tab === "string" && isOrgSettingsTab(search.tab)) return settingsPage(name, t("repo.settings"));
    if (!search.tab || search.tab === "repos") return { crumbs: [{ label: t("nav.orgs"), link: { to: "/orgs" } }], now: title, top: false };
    return top(to(`tab.${search.tab}`), [{ label: title, link: { to: "/orgs/$org", params: { org: ctx.org } } }]);
  }
  const kind = settingsKind(ctx, pathname, search);
  if (kind) return settingsPage(name, t(kind === "admin" ? "group.admin" : "repo.settings"));
  const key = globalPageKey(pathname);
  if (key) return top(t(key));
  // A profile has its own title; what is left (an invitation, an app, an address without a page) names itself.
  if (ctx.kind === "profile") return { crumbs: [], now: ctx.owner, top: false };
  return unnamed(name);
}
