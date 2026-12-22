import { useEffect, useMemo, useSyncExternalStore } from "react";
import { useSession, type User } from "../../api/identity.ts";
import { useUnreadCount } from "../../api/notifications.ts";
import { useUserPins } from "../../api/personal.ts";
import { useMyRepos, useRunStates, type Repo, type RunState } from "../../api/repos.ts";
import { useMyTodos } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { relativeShort } from "../../lib/relative.ts";
import { useLive } from "./live.ts";

// Data of the sidebar, shared with the switcher and the palette: each source is loaded once and kept by the query
// cache. A small copy in localStorage draws the sidebar at the first paint; it is tied to the account.

/** What a repository needs to be listed. */
export type RepoRef = Pick<Repo, "owner" | "name" | "fullName" | "ownerKind" | "visibility" | "avatarUrl" | "ownerAvatarUrl">;
const refOf = (r: RepoRef): RepoRef => ({
  owner: r.owner, name: r.name, fullName: r.fullName, ownerKind: r.ownerKind, visibility: r.visibility, avatarUrl: r.avatarUrl, ownerAvatarUrl: r.ownerAvatarUrl,
});

const isRef = (r: Partial<RepoRef> | null | undefined) => typeof r?.fullName === "string" && typeof r.owner === "string" && typeof r.name === "string";

/* ---------- Recent repositories ---------- */

/** A visited repository, with what its block in the sidebar needs before the server answers. */
export type RecentRepo = RepoRef & Pick<Repo, "hiddenSections" | "permission" | "openTodoCount" | "openPullsCount" | "openIssuesCount">;
const RECENT_MAX = 30;

function read<T>(key: string): T | undefined {
  try {
    const v = localStorage.getItem(key);
    return v ? (JSON.parse(v) as T) : undefined;
  } catch {
    return undefined;
  }
}

function write(key: string, value: unknown) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // storage unavailable: nothing is remembered
  }
}

const recentKey = (user: string) => `erepo.recent.${user}`;
let recent: { user: string; list: RecentRepo[] } = { user: "", list: [] };
const recentListeners = new Set<() => void>();
const none: RecentRepo[] = [];

function recentOf(user: string | undefined): RecentRepo[] {
  if (!user) return none;
  if (recent.user !== user) {
    const stored = read<RecentRepo[]>(recentKey(user));
    recent = { user, list: Array.isArray(stored) ? stored.filter(isRef) : [] };
  }
  return recent.list;
}

function setRecent(user: string, list: RecentRepo[]) {
  recent = { user, list };
  write(recentKey(user), list);
  recentListeners.forEach((fn) => fn());
}

/** Repositories the user opened in this browser, the latest first. */
export function useRecent(user: string | undefined): RecentRepo[] {
  return useSyncExternalStore(
    (fn) => {
      recentListeners.add(fn);
      return () => recentListeners.delete(fn);
    },
    () => recentOf(user),
  );
}

/** Puts the open repository at the top of the recent ones, or forgets one that is gone. */
export function useRememberRepo(user: string | undefined, repo: Repo | undefined, gone: string | undefined) {
  useEffect(() => {
    if (!user || !repo) return;
    const { hiddenSections, permission, openTodoCount, openPullsCount, openIssuesCount } = repo;
    const entry: RecentRepo = { ...refOf(repo), hiddenSections, permission, openTodoCount, openPullsCount, openIssuesCount };
    const list = recentOf(user);
    if (JSON.stringify(list[0]) === JSON.stringify(entry)) return;
    setRecent(user, [entry, ...list.filter((r) => r.fullName !== entry.fullName)].slice(0, RECENT_MAX));
  }, [user, repo]);
  useEffect(() => {
    if (!user || !gone) return;
    const list = recentOf(user);
    if (list.some((r) => r.fullName === gone)) setRecent(user, list.filter((r) => r.fullName !== gone));
  }, [user, gone]);
}

/* ---------- The copy for the first paint ---------- */

type Viewer = Pick<User, "id" | "username" | "displayName" | "avatarUrl" | "role">;
type Snapshot = { user: Viewer; pins: RepoRef[]; total?: number; unread?: number; todos?: number; runs: Record<string, RunState | null> };
const snapshotKey = "erepo.shell";

/** The copy, unless another version wrote it in another form. */
function readSnapshot(): Snapshot | undefined {
  const s = read<Snapshot>(snapshotKey);
  const whole = typeof s?.user?.id === "string" && typeof s.user.username === "string" && Array.isArray(s.pins) && s.pins.every(isRef) && !!s.runs;
  return whole ? s : undefined;
}
let snapshot = readSnapshot();

/** Sign out: forgets what this browser kept about the account, the names of its repositories included. */
export function forgetAccount() {
  const user = snapshot?.user.id ?? recent.user;
  snapshot = undefined;
  recent = { user: "", list: [] };
  try {
    localStorage.removeItem(snapshotKey);
    if (user) localStorage.removeItem(recentKey(user));
  } catch {
    // storage unavailable: there was nothing
  }
}

/** The signed-in user; while the session is being read, the one of the last visit. `known` tells the two apart. */
export function useViewer(): { user?: Viewer; known: boolean } {
  const session = useSession();
  if (session.data) return { user: session.data, known: true };
  return session.isPending ? { user: snapshot?.user, known: false } : { known: true };
}

/** Keeps the copy up to date. Mounted once by the shell. */
export function useKeepSnapshot() {
  const user = useSession().data;
  const pins = useUserPins(!!user).data;
  const total = useMyRepos(!!user).data?.length;
  const unread = useUnreadCount(!!user, false).data?.unread;
  const todos = useMyTodos("open", !!user).data?.openCount;
  const names = useMemo(() => (pins ?? []).map((r) => r.fullName), [pins]);
  const runs = useRunStates(names, false);
  useEffect(() => {
    if (!user || !pins) return;
    const { id, username, displayName, avatarUrl, role } = user;
    const known = names.map((n, i): [string, RunState | null | undefined] => [n, runs[i]]).filter((e): e is [string, RunState | null] => e[1] !== undefined);
    write(snapshotKey, { user: { id, username, displayName, avatarUrl, role }, pins: pins.map(refOf), total, unread, todos, runs: Object.fromEntries(known) } satisfies Snapshot);
  }, [user, pins, total, unread, todos, names, runs]);
}

/* ---------- Counts and lists ---------- */

const mine = (user: Viewer | undefined) => (user && snapshot?.user.id === user.id ? snapshot : undefined);

/** Unread notifications, open ToDos and repositories of the user; undefined while unknown. */
export function useCounts() {
  const { user, known } = useViewer();
  const on = known && !!user;
  const old = mine(user);
  // The stream says when they change; without it they are asked for once a minute.
  const poll = useLive() ? false : 60_000;
  return {
    unread: useUnreadCount(on, poll).data?.unread ?? old?.unread,
    todos: useMyTodos("open", on, poll).data?.openCount ?? old?.todos,
    repos: useMyRepos(on).data?.length ?? old?.total,
  };
}

/** Pinned repositories in their order, with a way to ask again when they could not be loaded. */
export function usePinned(): { list: RepoRef[]; loading: boolean; failed: boolean; retry: () => void } {
  const { user, known } = useViewer();
  const pins = useUserPins(known && !!user);
  const list = pins.data ?? mine(user)?.pins;
  return { list: list ?? [], loading: !list && !pins.isError, failed: !list && pins.isError, retry: () => void pins.refetch() };
}

/* ---------- Build marks ---------- */

export type BuildMark = "none" | "success" | "failure" | "running";

export function markOf(run: RunState | null | undefined): BuildMark {
  if (!run) return "none";
  if (run.status !== "completed") return "running";
  return run.conclusion === "success" ? "success" : "failure";
}

/** Without live events the marks are read again this often, only while the tab is visible. */
const POLL = 30_000;

export type Build = { mark: BuildMark; label: string };

/** State of the latest run of each repository, with the words that say it. */
export function useBuilds(names: readonly string[]): (name: string) => Build {
  const t = useT("shell");
  const live = useLive();
  const unique = useMemo(() => [...new Set(names)], [names]);
  const states = useRunStates(unique, live ? false : POLL);
  return useMemo(() => {
    const byName = new Map(unique.map((n, i) => [n, states[i] === undefined ? snapshot?.runs[n] : states[i]]));
    return (name) => {
      const run = byName.get(name);
      const mark = markOf(run);
      if (!run) return { mark, label: t("build.none") };
      return { mark, label: mark === "running" ? t("build.running", { run: `${run.workflowName} #${run.runNumber}` }) : t(`build.${mark}`, { when: relativeShort(run.updatedAt) }) };
    };
  }, [unique, states, t]);
}
