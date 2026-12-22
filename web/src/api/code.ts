import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { ApiError, request } from "./http.ts";
import { IMMUTABLE, isFullSha } from "./queryClient.ts";
import type { Repo } from "./repos.ts";
import type { components } from "./schema";

// Code browsing (tree, blob, blame, history, refs, compare, search, web edit).
type S = components["schemas"];
export type ResolvedRef = S["ResolvedRef"];
export type Tree = S["Tree"];
export type TreeEntry = S["TreeEntry"];
export type BlobFile = S["BlobFile"];
export type Blame = S["Blame"];
export type GitCommit = S["GitCommit"];
export type CommitUser = S["CommitUser"];
export type CommitPage = S["CommitPage"];
export type CommitDetail = S["CommitDetail"];
export type Diff = S["Diff"];
export type FileDiff = S["FileDiff"];
export type DiffLine = S["DiffLine"];
export type Branch = S["Branch"];
export type BranchPage = S["BranchPage"];
export type GitTag = S["GitTag"];
export type TagPage = S["TagPage"];
export type Comparison = S["Comparison"];
export type CodeSearchResult = S["CodeSearchResult"];
export type FileEdit = S["FileEdit"];
export type FileEditResult = S["FileEditResult"];
export type ContributorList = S["ContributorList"];
export type LanguageList = S["LanguageList"];
export type RefPath = S["RefPath"];
export type FileList = S["FileList"];

export const PAGE_SIZE = 30;

const enc = encodeURIComponent;
export const repoBase = (owner: string, name: string) => `/repos/${enc(owner)}/${enc(name)}`;

/** Builds a query string, leaving out empty values. */
export function qs(params: Record<string, string | number | boolean | undefined>): string {
  const u = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === "" || v === false) continue;
    u.set(k, String(v));
  }
  const s = u.toString();
  return s ? `?${s}` : "";
}

/** URL of the raw file (streamed, not in the OpenAPI document). */
export const rawUrl = (owner: string, name: string, ref: string, path: string, options?: { preview: true }) =>
  `/api/v1${repoBase(owner, name)}/raw${qs({ ref, path, preview: options ? 1 : undefined })}`;

/** URL of a source archive of a ref. */
export const archiveUrl = (owner: string, name: string, ref: string, format: "zip" | "tar.gz") =>
  `/api/v1${repoBase(owner, name)}/archive${qs({ ref, format })}`;

// A cold repository is hydrated in the background: the API answers 503 with
// Retry-After until it is ready (file lists and READMEs often come earlier, from
// the metadata cache or GitHub). Retry those (and only those), honouring the
// header, for up to about ten minutes; useHydration refetches as soon as it ends.
const hydrationRetry = {
  retry: (count: number, err: Error) => err instanceof ApiError && err.status === 503 && count < 60,
  retryDelay: (_count: number, err: Error) =>
    Math.min(err instanceof ApiError && err.retryAfter ? err.retryAfter : 5, 10) * 1000,
};

/** True while a query is waiting for the repository to become available. */
export const isHydrating = (err: Error | null | undefined) => err instanceof ApiError && err.status === 503;

/** One event of the hydration progress stream (gittier.Event). */
export type HydrationEvent = { phase: string; percent?: number; done?: number; total?: number; state?: string; error?: string };

/**
 * Follows the hydration of a repository while `active` (a page is waiting for it):
 * the latest progress event, and a refetch of the repository's code queries when it ends.
 */
export function useHydration(owner: string, name: string, active: boolean): HydrationEvent | null {
  const qc = useQueryClient();
  const [ev, setEv] = useState<HydrationEvent | null>(null);
  useEffect(() => {
    if (!active || !owner || !name || typeof EventSource === "undefined") return;
    const es = new EventSource(`/api/v1${repoBase(owner, name)}/hydration`);
    es.addEventListener("progress", (m) => {
      let e: HydrationEvent;
      try {
        e = JSON.parse((m as MessageEvent<string>).data) as HydrationEvent;
      } catch {
        return;
      }
      setEv(e);
      if (e.phase === "done" || e.phase === "failed") {
        es.close();
        void qc.invalidateQueries({ queryKey: ["code", owner, name] });
      }
    });
    es.onerror = () => es.close();
    return () => es.close();
  }, [active, owner, name, qc]);
  return active ? ev : null;
}

const key = (owner: string, name: string, ...rest: unknown[]) => ["code", owner, name, ...rest];

/** `sha`: the ref or commit the answer depends on; with a full commit id the answer never changes and is kept. */
function codeQuery<T>(owner: string, name: string, parts: unknown[], path: string, sha = "") {
  return {
    queryKey: key(owner, name, ...parts),
    queryFn: () => request<T>("GET", `${repoBase(owner, name)}${path}`),
    ...hydrationRetry,
    ...(isFullSha(sha) ? IMMUTABLE : {}),
  };
}

function useCode<T>(owner: string, name: string, parts: unknown[], path: string, enabled = true, sha?: string) {
  return useQuery({ ...codeQuery<T>(owner, name, parts, path, sha), enabled });
}

/** One directory with the last commit of each entry: the walk of the history can take seconds the first time. */
export const useTree = (owner: string, name: string, ref: string, path: string, enabled = true) =>
  useCode<Tree>(owner, name, ["tree", ref, path], `/tree${qs({ ref, path, lastCommits: true })}`, enabled);

const namesKey = (owner: string, name: string, ref: string, path: string) => key(owner, name, "tree-names", ref, path);

/** Entries of one directory without last-commit data (cheap): what a page shows first, and the file tree sidebar. */
export const useTreeNames = (owner: string, name: string, ref: string, path: string, enabled = true) =>
  useCode<Tree>(owner, name, ["tree-names", ref, path], `/tree${qs({ ref, path })}`, enabled, ref);

/**
 * The directories from the root down to `path` in one request, stored where useTreeNames reads them. Returns true
 * once they are there (or the request failed): until then nobody should ask for a single level.
 */
export function useTreeLevels(owner: string, name: string, ref: string, path: string, enabled = true): boolean {
  const qc = useQueryClient();
  const levels = useQuery({
    ...codeQuery<string[]>(owner, name, ["tree-levels", ref, path], "", ref),
    queryFn: async () => {
      const list = await request<Tree[]>("GET", `${repoBase(owner, name)}/tree/levels${qs({ ref, path })}`);
      for (const l of list) qc.setQueryData(namesKey(owner, name, ref, l.path), l);
      return list.map((l) => l.path);
    },
    enabled: enabled && !hasLevels(qc, owner, name, ref, path),
  });
  return !enabled || !levels.isPending || levels.fetchStatus === "idle";
}

/** True when every directory above `path` is already in the cache. */
function hasLevels(qc: QueryClient, owner: string, name: string, ref: string, path: string): boolean {
  const parts = path.split("/").slice(0, -1);
  return ["", ...parts.map((_, i) => parts.slice(0, i + 1).join("/"))].every((dir) => qc.getQueryData(namesKey(owner, name, ref, dir)) !== undefined);
}

/** Paths of every file of a ref, for "Go to file". */
export const useFiles = (owner: string, name: string, ref: string, enabled = true) =>
  useCode<FileList>(owner, name, ["files", ref], `/files${qs({ ref })}`, enabled && ref !== "", ref);

/** Splits the "ref/path" of a GitHub style address. */
export const splitRefQuery = (owner: string, name: string, value: string) =>
  codeQuery<RefPath>(owner, name, ["split", value], `/refs/split${qs({ value })}`);

const blobQuery = (owner: string, name: string, ref: string, path: string) =>
  codeQuery<BlobFile>(owner, name, ["blob", ref, path], `/blob${qs({ ref, path })}`, ref);

export const useBlob = (owner: string, name: string, ref: string, path: string, enabled = true) =>
  useQuery({ ...blobQuery(owner, name, ref, path), enabled: enabled && path !== "" });

/** The README of a directory; a 404 when there is none. It does not need the listing first. */
export const useReadme = (owner: string, name: string, ref: string, dir: string, enabled = true) =>
  useCode<BlobFile>(owner, name, ["readme", ref, dir], `/readme${qs({ ref, path: dir })}`, enabled, ref);

export const useBlame = (owner: string, name: string, ref: string, path: string, enabled: boolean) =>
  useCode<Blame>(owner, name, ["blame", ref, path], `/blame${qs({ ref, path })}`, enabled, ref);

export const useCommits = (owner: string, name: string, ref: string, path: string, page: number) =>
  useQuery({
    queryKey: key(owner, name, "commits", ref, path, page),
    queryFn: () =>
      request<CommitPage>("GET", `${repoBase(owner, name)}/commits${qs({ ref, path, offset: page * PAGE_SIZE, limit: PAGE_SIZE })}`),
    placeholderData: keepPreviousData,
    ...hydrationRetry,
  });

/** History of a ref as a growing list ("Load more commits"). */
export const useCommitLog = (owner: string, name: string, ref: string, path: string) =>
  useInfiniteQuery({
    queryKey: key(owner, name, "log", ref, path),
    initialPageParam: 0,
    queryFn: ({ pageParam }) =>
      request<CommitPage>("GET", `${repoBase(owner, name)}/commits${qs({ ref, path, offset: pageParam * PAGE_SIZE, limit: PAGE_SIZE })}`),
    getNextPageParam: (last, pages) => (last.hasMore ? pages.length : undefined),
    ...hydrationRetry,
  });

export const useCommit = (owner: string, name: string, sha: string) =>
  useCode<CommitDetail>(owner, name, ["commit", sha], `/commits/${enc(sha)}`, true, sha);

const branchesQuery = (owner: string, name: string, page: number, limit: number) => ({
  queryKey: key(owner, name, "branches", page, limit),
  queryFn: () => request<BranchPage>("GET", `${repoBase(owner, name)}/branches${qs({ offset: page * limit, limit })}`),
  ...hydrationRetry,
});
export const useBranches = (owner: string, name: string, page: number, limit = PAGE_SIZE) =>
  useQuery({ ...branchesQuery(owner, name, page, limit), placeholderData: keepPreviousData });

const tagsQuery = (owner: string, name: string, page: number, limit: number) => ({
  queryKey: key(owner, name, "tags", page, limit),
  queryFn: () => request<TagPage>("GET", `${repoBase(owner, name)}/tags${qs({ offset: page * limit, limit })}`),
  ...hydrationRetry,
});
export const useTags = (owner: string, name: string, page: number, limit = PAGE_SIZE) =>
  useQuery({ ...tagsQuery(owner, name, page, limit), placeholderData: keepPreviousData });

/** Starts loading the first branches and tags: called when the pointer reaches a closed branch picker. */
export function usePrefetchRefs(owner: string, name: string, limit: number) {
  const qc = useQueryClient();
  return () => {
    void qc.prefetchQuery(branchesQuery(owner, name, 0, limit));
    void qc.prefetchQuery(tagsQuery(owner, name, 0, limit));
  };
}

export const useContributors = (owner: string, name: string, ref: string, limit: number) =>
  useCode<ContributorList>(owner, name, ["contributors", ref, limit], `/contributors${qs({ ref, limit })}`);

export const useLanguages = (owner: string, name: string, ref: string) =>
  useCode<LanguageList>(owner, name, ["languages", ref], `/languages${qs({ ref })}`);

export const useCompare = (owner: string, name: string, base: string, head: string) =>
  useQuery({
    ...codeQuery<Comparison>(owner, name, ["compare", base, head], `/compare${qs({ base, head })}`, isFullSha(base) ? head : ""),
    enabled: base !== "" && head !== "",
    // A large answer nobody expects to change while reading it.
    refetchOnWindowFocus: false,
  });

export type CodeSearch = { q: string; ref: string; path: string; regexp: boolean; ignoreCase: boolean };

export const useCodeSearch = (owner: string, name: string, s: CodeSearch) =>
  useCode<CodeSearchResult>(
    owner,
    name,
    ["search", s],
    `/search/code${qs({ q: s.q, ref: s.ref, path: s.path, regexp: s.regexp, ignoreCase: s.ignoreCase, limit: 200 })}`,
    s.q.trim() !== "",
  );

/** Creates, updates or deletes one file with a commit (POST contents). */
export function useEditFile(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: FileEdit) => request<FileEditResult>("POST", `${repoBase(owner, name)}/contents`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["code", owner, name] }),
  });
}

/** Global repository search by name. */
export const useRepoSearch = (q: string) =>
  useQuery({
    queryKey: ["repos", "search", q],
    queryFn: () => request<Repo[]>("GET", `/search/repos${qs({ q, limit: 20 })}`),
    enabled: q.trim() !== "",
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  });

/** Repository permissions that can push (web edit, releases). */
export const canWrite = (p: Repo["permission"] | undefined) => p === "write" || p === "maintain" || p === "admin";
/** Repository permissions that can change settings such as the default branch. */
export const canMaintain = (p: Repo["permission"] | undefined) => p === "maintain" || p === "admin";
