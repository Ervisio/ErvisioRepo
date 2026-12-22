import { useMutation, useQueries, useQuery, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { request, uploadBlob } from "./http.ts";
import { keepsData } from "./keepsData.ts";
import type { components } from "./schema";

// Repositories. Types come from the generated schema (api/openapi.yaml).
type S = components["schemas"];
export type Repo = S["Repo"];
export type RepoCreate = S["RepoCreate"];
export type RepoUpdate = S["RepoUpdate"];
export type RepoTransfer = S["RepoTransfer"];
export type Visibility = S["Visibility"];
export type PresenceState = S["PresenceState"];
export type RepoSizes = S["RepoSizes"];

/** Size of the repository itself: Git and LFS objects. The Actions cache and the other data are shown apart. */
export const repoSize = (s: RepoSizes) => s.git + s.lfs;

const enc = encodeURIComponent;
const repoPath = (owner: string, name: string) => `/repos/${enc(owner)}/${enc(name)}`;

const PAGE = 100;
/** Pages read at most: beyond, the switcher finds a repository by searching the server. */
const MAX_PAGES = 10;

/** Every page of the list: the server gives 100 at a time and no total. */
async function allMyRepos(): Promise<Repo[]> {
  const all: Repo[] = [];
  for (let page = 0; page < MAX_PAGES; page++) {
    const more = await request<Repo[]>("GET", `/user/repos?limit=${PAGE}${page ? `&offset=${page * PAGE}` : ""}`);
    all.push(...more);
    if (more.length < PAGE) break;
  }
  return all;
}

/** Repositories of the signed-in user, all of them. */
export const useMyRepos = (enabled = true) => useQuery({ queryKey: ["repos", "mine"], queryFn: allMyRepos, enabled });

/** Repositories owned by a user (kind "user") or an organization (kind "org"). */
export const useOwnerRepos = (owner: string, kind: "user" | "org", enabled = true) =>
  useQuery({
    queryKey: ["repos", kind, owner],
    enabled,
    queryFn: () => request<Repo[]>("GET", `/${kind === "org" ? "orgs" : "users"}/${enc(owner)}/repos?limit=100`),
  });

/** One repository. Every page about it hangs from this query, so a failed refresh counts as no news (keepsData). */
export function useRepo(owner: string, name: string, enabled = true): UseQueryResult<Repo> {
  const q = useQuery({ queryKey: ["repos", "one", owner, name], retry: false, enabled, queryFn: () => request<Repo>("GET", repoPath(owner, name)) });
  return q.isError && keepsData(q) ? ({ ...q, status: "success", isSuccess: true, isError: false, isRefetchError: false, error: null } as UseQueryResult<Repo>) : q;
}

function useRepoMutation<V, R>(fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => qc.invalidateQueries({ queryKey: ["repos"] }) });
}

/** Creates a repository under the user (no org) or under an organization. */
export const useCreateRepo = (org?: string) =>
  useRepoMutation<RepoCreate, Repo>((b) => request("POST", org ? `/orgs/${enc(org)}/repos` : "/user/repos", b));
export const useUpdateRepo = (owner: string, name: string) =>
  useRepoMutation<RepoUpdate, Repo>((b) => request("PATCH", repoPath(owner, name), b));
export const useTransferRepo = (owner: string, name: string) =>
  useRepoMutation<RepoTransfer, Repo>((b) => request("POST", `${repoPath(owner, name)}/transfer`, b));
export const useForkRepo = (owner: string, name: string) =>
  useRepoMutation<S["ForkCreate"], Repo>((b) => request("POST", `${repoPath(owner, name)}/forks`, b));
/** Nothing is loaded again here: asking for the deleted repository would replace its page before the caller leaves it. */
export function useDeleteRepo(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request("DELETE", repoPath(owner, name)),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["repos"], refetchType: "none" }),
  });
}

/** Makes an existing branch the default one; the repository and its code views follow it. */
export function useSetDefaultBranch(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (branch: string) => request<Repo>("PATCH", repoPath(owner, name), { defaultBranch: branch } satisfies RepoUpdate),
    onSuccess: () =>
      Promise.all([qc.invalidateQueries({ queryKey: ["repos"] }), qc.invalidateQueries({ queryKey: ["code", owner, name] })]),
  });
}

/** Uploads (PUT) or removes (DELETE) the image of a repository. */
export const useUploadRepoAvatar = (owner: string, name: string) =>
  useRepoMutation<File, Repo>((file) => uploadBlob<Repo>("PUT", `${repoPath(owner, name)}/avatar`, file));
export const useDeleteRepoAvatar = (owner: string, name: string) =>
  useRepoMutation<void, Repo>(() => request("DELETE", `${repoPath(owner, name)}/avatar`));

/** Presence and file locks of a repository (enabled flag, rights, live presences, locks). */
export const usePresence = (owner: string, name: string) =>
  useQuery({ queryKey: ["repos", "presence", owner, name], retry: false, queryFn: () => request<PresenceState>("GET", `${repoPath(owner, name)}/presence`) });
/** Turns presence and file locks on or off (repository admins). */
export function useSetPresenceEnabled(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (enabled: boolean) => request<PresenceState>("PUT", `${repoPath(owner, name)}/presence/enabled`, { enabled }),
    onSuccess: (st) => qc.setQueryData(["repos", "presence", owner, name], st),
  });
}

/** Chooses the sections left out of the navigation; the change shows before the server answers. */
export function useSetHiddenSections(owner: string, name: string) {
  const qc = useQueryClient();
  const key = ["repos", "one", owner, name];
  return useMutation({
    mutationFn: (hiddenSections: Repo["hiddenSections"]) => request<Repo>("PATCH", repoPath(owner, name), { hiddenSections } satisfies RepoUpdate),
    onMutate: async (hiddenSections) => {
      await qc.cancelQueries({ queryKey: key });
      const prev = qc.getQueryData<Repo>(key);
      if (prev) qc.setQueryData<Repo>(key, { ...prev, hiddenSections });
      return { prev };
    },
    onError: (_e, _sections, ctx) => {
      if (ctx?.prev) qc.setQueryData(key, ctx.prev);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["repos"] }),
  });
}

/* ---------- Latest runs ---------- */

export type RunState = S["RunState"];
type Waiting = { resolve: (run: RunState | null) => void; reject: (e: unknown) => void };
let waiting: Map<string, Waiting[]> | undefined;
const STATES_PER_CALL = 100;

/** Asks for one repository; the ones asked for in the same moment travel in one request. */
function runState(fullName: string): Promise<RunState | null> {
  return new Promise((resolve, reject) => {
    if (!waiting) {
      waiting = new Map();
      window.setTimeout(askRunStates, 10);
    }
    waiting.set(fullName, [...(waiting.get(fullName) ?? []), { resolve, reject }]);
  });
}

function askRunStates() {
  const batch = [...(waiting ?? [])];
  waiting = undefined;
  for (let i = 0; i < batch.length; i += STATES_PER_CALL) {
    const part = batch.slice(i, i + STATES_PER_CALL);
    request<S["RunsStateList"]>("GET", `/user/repos/runs-state?repos=${part.map(([n]) => n.split("/").map(enc).join("/")).join(",")}`).then(
      (answer) => part.forEach(([, all], k) => all.forEach((w) => w.resolve(answer.repos[k]?.run ?? null))),
      (e: unknown) => part.forEach(([, all]) => all.forEach((w) => w.reject(e))),
    );
  }
}

/** Latest run of each repository ("owner/name"): null when it has none, undefined while unknown. `poll` in milliseconds, or false. */
export const useRunStates = (names: readonly string[], poll: number | false): (RunState | null | undefined)[] =>
  useQueries({
    queries: names.map((n) => ({ queryKey: ["runs-state", n], queryFn: () => runState(n), refetchInterval: poll, retry: false })),
    combine: runStatesOf,
  });
const runStatesOf = (all: { data?: RunState | null }[]) => all.map((q) => q.data);

/** Stars or unstars a repository; the cached repository shows the change before the server answers. */
export function useStar(owner: string, name: string) {
  const qc = useQueryClient();
  const key = ["repos", "one", owner, name];
  return useMutation({
    mutationFn: (star: boolean) => request<void>(star ? "PUT" : "DELETE", `${repoPath(owner, name)}/star`),
    onMutate: async (star: boolean) => {
      await qc.cancelQueries({ queryKey: key });
      const prev = qc.getQueryData<Repo>(key);
      if (prev && prev.starred !== star) qc.setQueryData<Repo>(key, { ...prev, starred: star, starsCount: Math.max(0, prev.starsCount + (star ? 1 : -1)) });
      return { prev };
    },
    onError: (_e, _star, ctx) => {
      if (ctx?.prev) qc.setQueryData(key, ctx.prev);
    },
    onSettled: () => qc.invalidateQueries({ queryKey: ["repos"] }),
  });
}
