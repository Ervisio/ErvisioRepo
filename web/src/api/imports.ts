import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { qs, repoBase } from "./code.ts";
import { ApiError, request } from "./http.ts";
import { pagedHeader } from "./issues.ts";
import type { components } from "./schema";

// Imports from any Git remote, saved remote credentials, upstreams and generic remote links (phase C).
type S = components["schemas"];
export type RemoteProvider = S["RemoteProvider"];
export type RemoteCredential = S["RemoteCredential"];
export type RemoteCredentialKind = S["RemoteCredentialKind"];
export type RemoteCredentialCreate = S["RemoteCredentialCreate"];
export type RemoteCredentialUpdate = S["RemoteCredentialUpdate"];
export type RemoteCredentialCheck = S["RemoteCredentialCheck"];
export type ImportPreview = S["ImportPreview"];
export type ImportPreviewRequest = S["ImportPreviewRequest"];
export type Import = S["Import"];
export type ImportProgress = S["ImportProgress"];
export type ImportPhase = S["ImportPhase"];
export type ImportPhaseCount = S["ImportPhaseCount"];
export type ImportCreate = S["ImportCreate"];
export type ImportKind = S["ImportKind"];
export type ImportMode = S["ImportMode"];
export type ImportLink = S["ImportLink"];
export type RepoUpstream = S["RepoUpstream"];
export type RepoUpstreamPut = S["RepoUpstreamPut"];
export type UpstreamBranchResult = S["UpstreamBranchResult"];
export type UpstreamComparison = S["UpstreamComparison"];
export type UpstreamImportCreate = S["UpstreamImportCreate"];
export type RemoteLink = S["RemoteLink"];
export type RemoteLinkPut = S["RemoteLinkPut"];
export type RemoteLinkRef = S["RemoteLinkRef"];
export type RemoteLinkResolve = S["RemoteLinkResolve"];

const enc = encodeURIComponent;
const running = (i: Import | undefined) => i !== undefined && (i.status === "pending" || i.status === "running");
/** A 404 means "none" for the upstream, the link and the import of a repository. */
export const isNotFound = (e: unknown) => e instanceof ApiError && e.status === 404;

function useInvalidating<V, R>(prefix: unknown[], fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => qc.invalidateQueries({ queryKey: prefix }) });
}

/* Remote credentials: owner is a user or an organization; the caller when undefined. */

export const useRemoteCredentials = (owner?: string, enabled = true) =>
  useQuery({
    queryKey: ["remote-credentials", owner ?? ""],
    queryFn: () => request<RemoteCredential[]>("GET", `/remote-credentials${qs({ owner })}`),
    enabled,
    retry: false,
  });
export const useCreateCredential = () =>
  useInvalidating<RemoteCredentialCreate, RemoteCredential>(["remote-credentials"], (b) => request("POST", "/remote-credentials", b));
export const useUpdateCredential = () =>
  useInvalidating<{ id: string; body: RemoteCredentialUpdate }, RemoteCredential>(["remote-credentials"], ({ id, body }) =>
    request("PATCH", `/remote-credentials/${enc(id)}`, body),
  );
export const useDeleteCredential = () => useInvalidating<string, void>(["remote-credentials"], (id) => request("DELETE", `/remote-credentials/${enc(id)}`));
/** Checks a credential against its host, or against a repository when url is given; a first ssh check pins the host key. */
export const useCheckCredential = () =>
  useInvalidating<{ id: string; url?: string }, RemoteCredentialCheck>(["remote-credentials"], ({ id, url }) =>
    request("POST", `/remote-credentials/${enc(id)}/check`, url ? { url } : {}),
  );

/* Imports. */

/** Looks at a remote before importing it; disabled until the URL looks like one. */
export const useImportPreview = (body: ImportPreviewRequest, enabled: boolean) =>
  useQuery({
    queryKey: ["imports", "preview", body],
    queryFn: () => request<ImportPreview>("POST", "/imports/preview", body),
    enabled,
    retry: false,
    staleTime: 60_000,
  });
export const useCreateImport = () => useInvalidating<ImportCreate, Import>(["imports"], (b) => request("POST", "/imports", b));
export const useImports = (page: number) =>
  useQuery({
    queryKey: ["imports", "mine", page],
    queryFn: () => pagedHeader<Import>("/imports", page),
    placeholderData: keepPreviousData,
    refetchInterval: (q) => (q.state.data?.items.some(running) ? 4000 : false),
  });
/** One import, polled while it is queued or running. */
export const useImport = (id: string) =>
  useQuery({
    queryKey: ["imports", "one", id],
    queryFn: () => request<Import>("GET", `/imports/${enc(id)}`),
    retry: false,
    refetchInterval: (q) => (running(q.state.data) ? 2000 : false),
  });
export const useCancelImport = () => useInvalidating<string, void>(["imports"], (id) => request("DELETE", `/imports/${enc(id)}`));
/** The import filling a repository, polled for its step; only enabled while Repo.import says it is pending or running, and its end reloads the repository and the code pages. */
export function useRepoImportState(owner: string, name: string, enabled: boolean) {
  const qc = useQueryClient();
  return useQuery({
    queryKey: ["imports", "repo", owner, name],
    queryFn: async () => {
      const next = await request<Import>("GET", `${repoBase(owner, name)}/import`);
      if (!running(next)) {
        void qc.invalidateQueries({ queryKey: ["code", owner, name] });
        void qc.invalidateQueries({ queryKey: ["repos", "one", owner, name] });
      }
      return next;
    },
    enabled,
    retry: false,
    refetchInterval: (q) => (running(q.state.data) ? 3000 : false),
  });
}

/* Upstream: an external repository a repository follows. */

const upstreamBase = (owner: string, name: string) => `${repoBase(owner, name)}/upstream`;
export const useUpstream = (owner: string, name: string) =>
  useQuery({
    queryKey: ["upstream", owner, name],
    queryFn: () => request<RepoUpstream>("GET", upstreamBase(owner, name)),
    retry: false,
    staleTime: 5 * 60_000,
  });
/** Follows (body) or stops following (null) an upstream. */
export const usePutUpstream = (owner: string, name: string) =>
  useInvalidating<RepoUpstreamPut | null, unknown>(["upstream", owner, name], (b) =>
    b ? request("PUT", upstreamBase(owner, name), b) : request("DELETE", upstreamBase(owner, name)),
  );
export const useSyncUpstream = (owner: string, name: string) =>
  useInvalidating<void, UpstreamBranchResult[]>(["upstream", owner, name], () => request("POST", `${upstreamBase(owner, name)}/sync`));
export const useCompareUpstream = (owner: string, name: string, enabled: boolean) =>
  useQuery({
    queryKey: ["upstream", owner, name, "compare"],
    queryFn: () => request<UpstreamComparison[]>("GET", `${upstreamBase(owner, name)}/compare`),
    enabled,
    retry: false,
  });
export const useImportUpstream = (owner: string, name: string) =>
  useInvalidating<UpstreamImportCreate, Import>(["upstream", owner, name], (b) => request("POST", `${upstreamBase(owner, name)}/import`, b));

/* Remote link: mirror, backup or sync with any Git remote. */

const linkBase = (owner: string, name: string) => `${repoBase(owner, name)}/remote-link`;
export const useRemoteLink = (owner: string, name: string) =>
  useQuery({ queryKey: ["remote-link", owner, name], queryFn: () => request<RemoteLink>("GET", linkBase(owner, name)), retry: false });
export const useRemoteLinkRefs = (owner: string, name: string, enabled: boolean) =>
  useQuery({ queryKey: ["remote-link", owner, name, "refs"], queryFn: () => request<RemoteLinkRef[]>("GET", `${linkBase(owner, name)}/refs`), enabled });
/** Creates or replaces (body) or removes (null) the link. */
export const usePutRemoteLink = (owner: string, name: string) =>
  useInvalidating<RemoteLinkPut | null, unknown>(["remote-link", owner, name], (b) =>
    b ? request("PUT", linkBase(owner, name), b) : request("DELETE", linkBase(owner, name)),
  );
export const useRunRemoteLink = (owner: string, name: string) =>
  useInvalidating<void, unknown>(["remote-link", owner, name], () => request("POST", `${linkBase(owner, name)}/run`));
export const useResolveRemoteLink = (owner: string, name: string) =>
  useInvalidating<RemoteLinkResolve, RemoteLinkRef>(["remote-link", owner, name], (b) => request("POST", `${linkBase(owner, name)}/resolve`, b));
