import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { qs, repoBase } from "./code.ts";
import { request } from "./http.ts";
import type { components } from "./schema";

// GitHub-style Actions: workflows, runs, jobs, logs, secrets, variables, environments, runners.
type S = components["schemas"];
export type ActionsWorkflow = S["ActionsWorkflow"];
export type ActionsRun = S["ActionsRun"];
export type ActionsRunList = S["ActionsRunList"];
export type ActionsJob = S["ActionsJob"];
export type ActionsStep = S["ActionsStep"];
export type ActionsJobDetail = S["ActionsJobDetail"];
export type ActionsLogLine = S["ActionsLogLine"];
export type ActionsLogPage = S["ActionsLogPage"];
export type ActionsWait = S["ActionsWait"];
export type ActionsArtifact = S["ActionsArtifact"];
export type ActionsSummaryList = S["ActionsSummaryList"];
export type ActionsSecret = S["ActionsSecret"];
export type ActionsVariable = S["ActionsVariable"];
export type ActionsEnvironment = S["ActionsEnvironment"];
export type ActionsEnvironmentPut = S["ActionsEnvironmentPut"];
export type ActionsRunner = S["ActionsRunner"];
export type ActionsRegistrationToken = S["ActionsRegistrationToken"];
export type ActionsRunnerUpdateAll = S["ActionsRunnerUpdateAll"];
export type ActionsRunnerWakeSettings = S["ActionsRunnerWakeSettings"];
export type ActionsRunnerDevice = S["ActionsRunnerDevice"];
export type ActionsRunnerDeviceDecision = S["ActionsRunnerDeviceDecision"];
export type ActionsGitHubImport = S["ActionsGitHubImport"];
export type ActionsGitHubImportRequest = S["ActionsGitHubImportRequest"];
export type ActionsCache = S["ActionsCache"];
export type ActionsCacheList = S["ActionsCacheList"];
export type ActionsCacheDeleted = S["ActionsCacheDeleted"];
export type ActionsBuildCache = S["ActionsBuildCache"];
export type ActionsBuildCacheEntry = S["ActionsBuildCacheEntry"];
export type ActionsBuildCacheSettings = S["ActionsBuildCacheSettings"];
export type ActionsBuildCacheSettingsPut = S["ActionsBuildCacheSettingsPut"];
export type ActionsBuildCacheUse = S["ActionsBuildCacheUse"];
export type ActionsCodeBuild = S["ActionsCodeBuild"];
export type ActionsCodeBuildSettings = S["ActionsCodeBuildSettings"];
export type ActionsCodeBuildTest = S["ActionsCodeBuildTest"];
export type ActionsCodeBuildBuild = S["ActionsCodeBuildBuild"];
export type ActionsCodeBuildSize = S["ActionsCodeBuildSize"];

const enc = encodeURIComponent;
export const RUNS_PER_PAGE = 30;

/** Collection base of the Actions endpoints of a repository, an organization or the instance. */
export type ActionsScope = { kind: "repo"; owner: string; name: string } | { kind: "org"; org: string } | { kind: "instance" };
export const scopeBase = (s: ActionsScope) =>
  s.kind === "repo" ? `${repoBase(s.owner, s.name)}/actions` : s.kind === "org" ? `/orgs/${enc(s.org)}/actions` : "/admin/actions";
const scopeKey = (s: ActionsScope) => (s.kind === "repo" ? `${s.owner}/${s.name}` : s.kind === "org" ? `org:${s.org}` : "instance");

/** `q`: text in the title, the workflow or the branch, the start of a sha, or "#46". */
export type RunFilter = { workflow?: string; event?: string; status?: string; branch?: string; sha?: string; q?: string; page?: number };

export const useWorkflows = (owner: string, name: string) =>
  useQuery({ queryKey: ["actions", owner, name, "workflows"], queryFn: () => request<ActionsWorkflow[]>("GET", `${repoBase(owner, name)}/actions/workflows`) });

/** `poll` in milliseconds; false when the live events say when the runs change, or nobody waits for them. */
export const useRuns = (owner: string, name: string, f: RunFilter, poll: number | false = 10_000, enabled = true) =>
  useQuery({
    enabled,
    queryKey: ["actions", owner, name, "runs", f],
    queryFn: () =>
      request<ActionsRunList>(
        "GET",
        `${repoBase(owner, name)}/actions/runs${qs({ workflow: f.workflow, event: f.event, status: f.status, branch: f.branch, sha: f.sha, q: f.q, page: f.page, perPage: RUNS_PER_PAGE })}`,
      ),
    placeholderData: keepPreviousData,
    refetchInterval: poll,
  });

const live = (run?: ActionsRun) => run !== undefined && run.status !== "completed";

export const useRun = (owner: string, name: string, runId: string) =>
  useQuery({
    queryKey: ["actions", owner, name, "run", runId],
    queryFn: () => request<ActionsRun>("GET", `${repoBase(owner, name)}/actions/runs/${enc(runId)}`),
    refetchInterval: (q) => (live(q.state.data) ? 4000 : false),
  });

/** Jobs of a run; attempt picks an earlier attempt, which never changes. */
export const useRunJobs = (owner: string, name: string, runId: string, run?: ActionsRun, attempt?: number) =>
  useQuery({
    queryKey: ["actions", owner, name, "run", runId, "jobs", attempt ?? "latest"],
    queryFn: () => request<ActionsJob[]>("GET", `${runPath(owner, name, runId)}/jobs${qs({ attempt })}`),
    refetchInterval: live(run) && !attempt ? 4000 : false,
  });

/** Artifacts of a run as of an attempt, the newest of each name. */
export const useRunArtifacts = (owner: string, name: string, runId: string, run?: ActionsRun, attempt?: number) =>
  useQuery({
    queryKey: ["actions", owner, name, "run", runId, "artifacts", attempt ?? "latest"],
    queryFn: () => request<ActionsArtifact[]>("GET", `${runPath(owner, name, runId)}/artifacts${qs({ attempt })}`),
    refetchInterval: live(run) && !attempt ? 10_000 : false,
    retry: false,
  });
export const artifactUrl = (owner: string, name: string, id: number) => `/api/v1${repoBase(owner, name)}/actions/artifacts/${id}/download`;
export const useDeleteArtifact = (owner: string, name: string) =>
  useActionsMutation<number, void>(owner, name, (id) => request("DELETE", `${repoBase(owner, name)}/actions/artifacts/${id}`));

/** Markdown the steps wrote to GITHUB_STEP_SUMMARY. */
export const useRunSummaries = (owner: string, name: string, runId: string, run?: ActionsRun, attempt?: number) =>
  useQuery({
    queryKey: ["actions", owner, name, "run", runId, "summaries", attempt ?? "latest"],
    queryFn: () => request<ActionsSummaryList>("GET", `${runPath(owner, name, runId)}/summaries${qs({ attempt })}`),
    refetchInterval: live(run) && !attempt ? 10_000 : false,
  });

export const useJob = (owner: string, name: string, jobId: string, running: boolean) =>
  useQuery({
    queryKey: ["actions", owner, name, "job", jobId],
    queryFn: () => request<ActionsJobDetail>("GET", `${repoBase(owner, name)}/actions/jobs/${enc(jobId)}`),
    refetchInterval: running ? 4000 : false,
  });

export const jobLogPath = (owner: string, name: string, jobId: string) => `${repoBase(owner, name)}/actions/jobs/${enc(jobId)}/logs`;
/** Rows read by one request: the most the server returns. */
export const LOG_PAGE = 1000;
export const fetchLogPage = (owner: string, name: string, jobId: string, from: number, limit = LOG_PAGE) =>
  request<ActionsLogPage>("GET", `${jobLogPath(owner, name, jobId)}${qs({ from, limit })}`);
/** Rows of the whole log that contain text; next goes on with a long list of matches. */
export const useLogSearch = (owner: string, name: string, jobId: string, text: string) =>
  useInfiniteQuery({
    queryKey: ["actions", owner, name, "job", jobId, "search", text],
    queryFn: ({ pageParam }) => request<ActionsLogPage>("GET", `${jobLogPath(owner, name, jobId)}${qs({ q: text, from: pageParam, limit: 500 })}`),
    initialPageParam: 0,
    getNextPageParam: (last) => (last.lines.length === 500 ? last.next : undefined),
    enabled: text !== "",
  });
export const logRawUrl = (owner: string, name: string, jobId: string) => `/api/v1${jobLogPath(owner, name, jobId)}/raw`;
export const logStreamUrl = (owner: string, name: string, jobId: string, from: number) => `/api/v1${jobLogPath(owner, name, jobId)}/stream${qs({ from })}`;

function useActionsMutation<V, R>(owner: string, name: string, fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => qc.invalidateQueries({ queryKey: ["actions", owner, name] }) });
}

const runPath = (owner: string, name: string, runId: string) => `${repoBase(owner, name)}/actions/runs/${enc(runId)}`;
export const useRunAction = (owner: string, name: string, runId: string, action: "rerun" | "rerun-failed" | "cancel" | "approve") =>
  useActionsMutation<void, void>(owner, name, () => request("POST", `${runPath(owner, name, runId)}/${action}`));
/** Repeats one job of the last attempt and the jobs that need it. */
export const useRerunJob = (owner: string, name: string) =>
  useActionsMutation<string, void>(owner, name, (jobId) => request("POST", `${repoBase(owner, name)}/actions/jobs/${enc(jobId)}/rerun`));

export const useCancelJob = (owner: string, name: string) =>
  useActionsMutation<string, void>(owner, name, (jobId) => request("POST", `${repoBase(owner, name)}/actions/jobs/${enc(jobId)}/cancel`));
export const useReviewDeployment = (owner: string, name: string) =>
  useActionsMutation<{ jobId: string; approve: boolean }, void>(owner, name, ({ jobId, approve }) =>
    request("POST", `${repoBase(owner, name)}/actions/jobs/${enc(jobId)}/deployment`, { approve }),
  );

export const useDispatch = (owner: string, name: string) =>
  useActionsMutation<{ workflow: string; ref?: string; inputs?: Record<string, string> }, void>(owner, name, ({ workflow, ...body }) =>
    request("POST", `${repoBase(owner, name)}/actions/workflows/${enc(workflow)}/dispatches`, body),
  );

/* Build caches (actions/cache) of a repository: maintainers only. */

export const CACHES_PER_PAGE = 30;
export type CacheSort = "lastUsed" | "created" | "size";
export type CacheFilter = { key?: string; ref?: string; sort?: CacheSort; page?: number };

export const useCaches = (owner: string, name: string, f: CacheFilter) =>
  useQuery({
    queryKey: ["actions", owner, name, "caches", f],
    queryFn: () =>
      request<ActionsCacheList>(
        "GET",
        `${repoBase(owner, name)}/actions/caches${qs({ key: f.key, ref: f.ref, sort: f.sort, offset: ((f.page ?? 1) - 1) * CACHES_PER_PAGE, limit: CACHES_PER_PAGE })}`,
      ),
    placeholderData: keepPreviousData,
  });

/** After a deletion: the cache list and the repository sizes (Actions cache figure) are stale. */
function useCacheMutation<V, R>(owner: string, name: string, fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["actions", owner, name, "caches"] });
      void qc.invalidateQueries({ queryKey: ["repos"] });
    },
  });
}

export const useDeleteCache = (owner: string, name: string) =>
  useCacheMutation<number, void>(owner, name, (id) => request("DELETE", `${repoBase(owner, name)}/actions/caches/${id}`));

/** Deletes the entries with exactly key and/or ref; all deletes every entry. */
export const useDeleteCaches = (owner: string, name: string) =>
  useCacheMutation<{ key?: string; ref?: string; all?: boolean }, ActionsCacheDeleted>(owner, name, (f) =>
    request<ActionsCacheDeleted>("DELETE", `${repoBase(owner, name)}/actions/caches${qs({ key: f.key, ref: f.ref, all: f.all })}`),
  );

/* Build cache the runners keep on their own disk. */

/** The list changes when a runner reports: every few seconds while something is being deleted. */
export const useBuildCache = (owner: string, name: string) =>
  useQuery({
    queryKey: ["actions", owner, name, "build-cache"],
    queryFn: () => request<ActionsBuildCache>("GET", `${repoBase(owner, name)}/actions/build-cache`),
    refetchInterval: (q) => (q.state.data?.items.some((e) => e.deleting && e.runnerOnline) ? 5000 : false),
  });

function useBuildCacheMutation<V, R>(owner: string, name: string, fn: (v: V) => Promise<R>) {
  const qc = useQueryClient();
  return useMutation({ mutationFn: fn, onSuccess: () => qc.invalidateQueries({ queryKey: ["actions", owner, name, "build-cache"] }) });
}

export const usePutBuildCache = (owner: string, name: string) =>
  useBuildCacheMutation<ActionsBuildCacheSettingsPut, ActionsBuildCacheSettings>(owner, name, (body) =>
    request<ActionsBuildCacheSettings>("PUT", `${repoBase(owner, name)}/actions/build-cache`, body),
  );

export const useClearBuildCache = (owner: string, name: string) =>
  useBuildCacheMutation<void, ActionsCacheDeleted>(owner, name, () => request<ActionsCacheDeleted>("DELETE", `${repoBase(owner, name)}/actions/build-cache`));

export const useDeleteBuildCacheEntry = (owner: string, name: string) =>
  useBuildCacheMutation<ActionsBuildCacheEntry, unknown>(owner, name, (e) =>
    request("DELETE", `${repoBase(owner, name)}/actions/build-cache/${e.runnerId}/${enc(e.id)}`),
  );

/* Secrets and variables: repository, organization (and, for the repository, per environment). */

type Kind = "secrets" | "variables";
export const useEntries = <T>(s: ActionsScope, kind: Kind) =>
  useQuery({ queryKey: ["actions-cfg", scopeKey(s), kind], queryFn: () => request<T[]>("GET", `${scopeBase(s)}/${kind}`) });

export function usePutEntry(s: ActionsScope, kind: Kind) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, value }: { name: string; value: string }) => request("PUT", `${scopeBase(s)}/${kind}/${enc(name)}`, { value }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", scopeKey(s), kind] }),
  });
}
export function useDeleteEntry(s: ActionsScope, kind: Kind) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => request("DELETE", `${scopeBase(s)}/${kind}/${enc(name)}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", scopeKey(s), kind] }),
  });
}

/* Environments (repository only). */

export const useEnvironments = (owner: string, name: string) =>
  useQuery({ queryKey: ["actions-cfg", `${owner}/${name}`, "environments"], queryFn: () => request<ActionsEnvironment[]>("GET", `${repoBase(owner, name)}/actions/environments`) });
export function usePutEnvironment(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ env, body }: { env: string; body: ActionsEnvironmentPut }) => request("PUT", `${repoBase(owner, name)}/actions/environments/${enc(env)}`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", `${owner}/${name}`, "environments"] }),
  });
}
export function useDeleteEnvironment(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (env: string) => request("DELETE", `${repoBase(owner, name)}/actions/environments/${enc(env)}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", `${owner}/${name}`, "environments"] }),
  });
}

/* Runners and registration tokens. */

export const useRunners = (s: ActionsScope) =>
  useQuery({ queryKey: ["actions-cfg", scopeKey(s), "runners"], queryFn: () => request<ActionsRunner[]>("GET", `${scopeBase(s)}/runners`), refetchInterval: 15_000 });
export function useDeleteRunner(s: ActionsScope) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request("DELETE", `${scopeBase(s)}/runners/${enc(id)}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", scopeKey(s), "runners"] }),
  });
}
export function useSetRunnerPaused(s: ActionsScope) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, paused }: { id: string; paused: boolean }) => request<ActionsRunner>("PUT", `${scopeBase(s)}/runners/${enc(id)}/paused`, { paused }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", scopeKey(s), "runners"] }),
  });
}

/** Instance only (admin): keep a runner on its version, out of the automatic updates. */
export function useSetRunnerPinned() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, pinned }: { id: string; pinned: boolean }) => request<ActionsRunner>("PUT", `/admin/actions/runners/${enc(id)}/pinned`, { pinned }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}

/** Instance only (admin): ask one runner, or every outdated one, to update itself to the server version. */
export function useUpdateRunner() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request<ActionsRunner>("POST", `/admin/actions/runners/${enc(id)}/update`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}
export function useUpdateAllRunners() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request<ActionsRunnerUpdateAll>("POST", "/admin/actions/runners/update"),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}

/** Instance only (admin): on-demand start URL of a runner, and a manual start. */
export function useSetRunnerWake() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: ActionsRunnerWakeSettings | null }) =>
      body
        ? request<ActionsRunner>("PUT", `/admin/actions/runners/${enc(id)}/wake`, body)
        : request<ActionsRunner>("DELETE", `/admin/actions/runners/${enc(id)}/wake`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}
export function useWakeRunner() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request<ActionsRunner>("POST", `/admin/actions/runners/${enc(id)}/wake`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}

/** Instance only (admin): replace the custom labels of a runner. */
export function useSetRunnerLabels() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, labels }: { id: string; labels: string[] }) => request<ActionsRunner>("PUT", `/admin/actions/runners/${enc(id)}/labels`, { labels }),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["actions-cfg", "instance", "runners"] }),
  });
}

/* AWS CodeBuild reserve of runners: instance only (admin). */

const codeBuildPath = "/admin/actions/codebuild";
const codeBuildKey = ["actions-cfg", "instance", "codebuild"];
const liveBuild = (b: ActionsCodeBuildBuild) => b.status === "starting" || b.status === "running";

export const useCodeBuild = () =>
  useQuery({ queryKey: codeBuildKey, queryFn: () => request<ActionsCodeBuild>("GET", codeBuildPath), refetchInterval: 15_000 });

/** Latest builds, newest first; polled faster while one is starting or running. */
export const useCodeBuildBuilds = () =>
  useQuery({
    queryKey: [...codeBuildKey, "builds"],
    queryFn: () => request<ActionsCodeBuildBuild[]>("GET", `${codeBuildPath}/builds${qs({ limit: 50 })}`),
    refetchInterval: (q) => (q.state.data?.some(liveBuild) ? 10_000 : 30_000),
  });

export function useSaveCodeBuild() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ActionsCodeBuildSettings) => request<ActionsCodeBuild>("PUT", codeBuildPath, body),
    onSuccess: (data) => qc.setQueryData(codeBuildKey, data),
  });
}
export function useDeleteCodeBuild() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request("DELETE", codeBuildPath),
    onSuccess: () => qc.invalidateQueries({ queryKey: codeBuildKey }),
  });
}
export const useTestCodeBuild = () => useMutation({ mutationFn: () => request<ActionsCodeBuildTest>("POST", `${codeBuildPath}/test`) });

const devicePath = (userCode: string) => `/actions/runner-devices/${enc(userCode.trim())}`;

/** Pending runner enrolment started by the installer (device approval); looked up by its XXXX-XXXX code. */
export const useRunnerDevice = (userCode: string | undefined) =>
  useQuery({
    queryKey: ["runner-device", userCode],
    queryFn: () => request<ActionsRunnerDevice>("GET", devicePath(userCode ?? "")),
    enabled: !!userCode,
    retry: false,
    staleTime: Infinity,
  });

export const useDecideRunnerDevice = (userCode: string) =>
  useMutation({ mutationFn: (d: ActionsRunnerDeviceDecision) => request<void>("POST", devicePath(userCode), d) });

export const useRegistrationToken = (s: ActionsScope) =>
  useMutation({ mutationFn: () => request<ActionsRegistrationToken>("POST", `${scopeBase(s)}/runners/registration-token`) });

/* Import of the Actions configuration and runs from GitHub (repository). */

const ghImportKey = (owner: string, name: string) => ["actions-cfg", `${owner}/${name}`, "github"];
export const useGitHubActionsImport = (owner: string, name: string) =>
  useQuery({ queryKey: ghImportKey(owner, name), queryFn: () => request<ActionsGitHubImport>("GET", `${repoBase(owner, name)}/actions/github`) });
export function useImportGitHubActions(owner: string, name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ActionsGitHubImportRequest) => request<ActionsGitHubImport>("POST", `${repoBase(owner, name)}/actions/github/import`, body),
    onSuccess: (data) => {
      qc.setQueryData(ghImportKey(owner, name), data);
      void qc.invalidateQueries({ queryKey: ["actions-cfg", `${owner}/${name}`] });
      void qc.invalidateQueries({ queryKey: ["actions", owner, name] });
    },
  });
}
