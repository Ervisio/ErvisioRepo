import { useParams, useRouterState, useSearch } from "@tanstack/react-router";
import { useLayoutEffect } from "react";
import { useRun, type ActionsRun } from "../api/actions.ts";
import { useT } from "../i18n/useT.ts";
import { adminItems, globalPageKey } from "../ui/shell/nav.tsx";
import { setBaseTitle, usePageTitle } from "../ui/shell/title.ts";
import { useTrailName } from "../ui/shell/trail.ts";

type Translate = (key: string) => string;

/** First segment after /owner/name, and the label of its section. */
const sections: Record<string, string> = {
  commits: "repo.commits",
  branches: "repo.branches",
  tags: "repo.tags",
  releases: "repo.releases",
  search: "repo.search",
  issues: "repo.issues",
  pulls: "repo.pulls",
  todo: "repo.todo",
  actions: "repo.actions",
  settings: "repo.settings",
  compare: "title.compare",
  edit: "title.edit",
  new: "title.newFile",
};

const signedOut: Record<string, string> = {
  "/login": "nav.signIn",
  "/login/2fa": "title.twoFactor",
  "/login/device": "title.device",
  "/login/oauth/authorize": "title.authorize",
  "/oauth/consent": "title.authorize",
  "/runner/approve": "title.device",
  "/register": "title.register",
  "/verify-email": "title.verifyEmail",
  "/forgot-password": "title.forgotPassword",
  "/reset-password": "title.resetPassword",
};

function repoTitle(repo: string, rest: string[], path: string | undefined, t: Translate): string {
  const [section = "", id = "", tag = ""] = rest;
  const file = path ? `${path} · ${repo}` : repo;
  if (section === "" || section === "blob") return file;
  if (section === "commit") return `${id.slice(0, 7)} · ${repo}`;
  if (section === "issues" && id === "new") return `${t("new.issue")} · ${repo}`;
  if ((section === "issues" || section === "pulls") && id) return `${t(section === "issues" ? "title.issue" : "title.pull")} #${id} · ${repo}`;
  if (section === "releases" && id === "tag") return `${tag} · ${t("repo.releases")} · ${repo}`;
  const key = sections[section];
  return key ? `${t(key)} · ${repo}` : repo;
}

/** What the address alone says: shown at once, before any data. */
function baseTitle(pathname: string, path: string | undefined, org: string | undefined, t: Translate): string {
  const clean = pathname.length > 1 ? pathname.replace(/\/+$/, "") : pathname;
  if (signedOut[clean]) return t(signedOut[clean]);
  if (clean.startsWith("/oauth/access/")) return t("title.authorize");
  if (org) return org;
  if (clean === "/admin") return t("group.admin");
  const admin = adminItems.find((it) => it.to !== "/admin" && (clean === it.to || clean.startsWith(`${it.to}/`)));
  if (admin) return `${t(admin.labelKey)} · ${t("group.admin")}`;
  const global = globalPageKey(clean);
  if (global) return clean === "/" ? "" : t(global);
  const [owner = "", name, ...rest] = clean.split("/").filter(Boolean).map(decode);
  if (owner === "apps" && name) return name;
  return name ? repoTitle(`${owner}/${name}`, rest, path, t) : owner;
}

function decode(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

/** Keeps the title of the browser tab in step with the address; pages refine it with usePageTitle. */
export function RouteTitle() {
  const t = useT("shell");
  const pathname = useRouterState({ select: (s) => s.resolvedLocation?.pathname ?? s.location.pathname });
  const params = useParams({ strict: false }) as { org?: string; owner?: string; name?: string; runId?: string };
  const path = (useSearch({ strict: false }) as { path?: unknown }).path;
  const title = baseTitle(pathname, typeof path === "string" ? path : undefined, params.org, t);
  useLayoutEffect(() => setBaseTitle(title), [title]);
  const { owner, name, runId } = params;
  return owner && name && runId ? <RunTitle owner={owner} name={name} runId={runId} /> : null;
}

const marks: Record<string, string> = { success: "✓", failure: "✗", timed_out: "✗", startup_failure: "✗", cancelled: "⊘", skipped: "⊘" };
const markOf = (run: ActionsRun) => (run.status === "completed" ? marks[run.conclusion] : "●");

/** A run keeps its state in the tab: it is the page people leave open while a build goes on. */
function RunTitle({ owner, name, runId }: { owner: string; name: string; runId: string }) {
  const run = useRun(owner, name, runId).data;
  const what = run && (run.title && run.title !== run.workflowName ? `${run.title} · ${run.workflowName}` : run.workflowName);
  useTrailName(run && `${run.workflowName || run.workflowPath} #${run.runNumber}`);
  usePageTitle(run ? `${[markOf(run), what, `#${run.runNumber}`].filter(Boolean).join(" ")} · ${owner}/${name}` : undefined);
  return null;
}
