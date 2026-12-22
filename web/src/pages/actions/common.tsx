import type { RunFilter } from "../../api/actions.ts";
import { Icon, type IconName } from "../../ui/index.ts";
import { useT } from "../../i18n/useT.ts";

/** Visual state of a run, job or step: the conclusion once completed, else the status. */
export type RunState = "success" | "failure" | "cancelled" | "skipped" | "timed_out" | "in_progress" | "queued" | "waiting" | "pending" | "blocked";
type Tone = "ok" | "err" | "run" | "wait" | "idle";

export function runState(status: string, conclusion: string): RunState {
  if (status === "completed") {
    // GitHub-only conclusions of imported runs.
    if (conclusion === "neutral" || conclusion === "stale") return "skipped";
    return conclusion === "success" || conclusion === "failure" || conclusion === "cancelled" || conclusion === "skipped" || conclusion === "timed_out" ? conclusion : "failure";
  }
  return status === "in_progress" || status === "queued" || status === "waiting" || status === "pending" || status === "blocked" ? status : "queued";
}

const tones: Record<RunState, Tone> = {
  success: "ok",
  failure: "err",
  timed_out: "err",
  in_progress: "run",
  waiting: "wait",
  blocked: "wait",
  cancelled: "idle",
  skipped: "idle",
  queued: "idle",
  pending: "idle",
};
const icons: Record<RunState, IconName> = {
  success: "check",
  failure: "x",
  timed_out: "clock",
  in_progress: "play",
  waiting: "lock",
  blocked: "lock",
  cancelled: "skip",
  skipped: "skip",
  queued: "clock",
  pending: "clock",
};

/** Outcome and times of an attempt from its jobs: the run itself only tells those of the last one. */
export function outcomeOf(jobs: { status: string; conclusion: string; startedAt?: string | null; completedAt?: string | null; carriedOver?: boolean }[]) {
  const states = jobs.map((j) => runState(j.status, j.conclusion));
  const has = (...s: RunState[]) => states.some((x) => s.includes(x));
  const times = jobs.filter((j) => !j.carriedOver);
  const pick = (k: "startedAt" | "completedAt") => times.map((j) => j[k]).filter((x): x is string => !!x).sort();
  return {
    status: "completed",
    conclusion: has("failure", "timed_out") ? "failure" : has("cancelled") ? "cancelled" : "success",
    startedAt: pick("startedAt")[0],
    completedAt: pick("completedAt").at(-1),
  };
}

export const isActive = (status: string) => status !== "completed";

/** Name of a state; "waiting" depends on what the job waits for. */
const stateKey = (s: RunState, wait?: string) => (s === "waiting" && wait && wait !== "approval" ? "state.held" : `state.${s}`);

/** Icon only, with an accessible name; `bare` drops the round tinted background. */
export function StatusIcon({ status, conclusion, wait, bare }: { status: string; conclusion: string; wait?: string; bare?: boolean }) {
  const t = useT("actions");
  const s = runState(status, conclusion);
  const label = t(stateKey(s, wait));
  return (
    <span className={`ax-si ax-${tones[s]}${bare ? " ax-bare" : ""}`} role="img" aria-label={label} title={label}>
      {bare && s === "in_progress" ? <span className="ax-spin" aria-hidden="true" /> : <Icon name={icons[s]} />}
    </span>
  );
}

/** Pill with icon and text; the colour never carries the meaning alone. */
export function StatusPill({ status, conclusion }: { status: string; conclusion: string }) {
  const t = useT("actions");
  const s = runState(status, conclusion);
  return (
    <span className={`ax-pill ax-${tones[s]}`}>
      <Icon name={icons[s]} />
      {t(`state.${s}`)}
    </span>
  );
}

/** "1m 05s" style duration between two instants (now when still running). */
export function duration(start?: string | null, end?: string | null, now = Date.now()): string {
  if (!start) return "";
  const a = Date.parse(start);
  const b = end ? Date.parse(end) : now;
  if (Number.isNaN(a) || Number.isNaN(b)) return "";
  const s = Math.max(0, Math.round((b - a) / 1000));
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m ${String(s % 60).padStart(2, "0")}s`;
  return `${Math.floor(m / 60)}h ${String(m % 60).padStart(2, "0")}m`;
}

/** Time a job waited between the end of the jobs it needs and its start; "" under two seconds. */
export function waited(j: { queuedAt?: string | null; startedAt?: string | null; carriedOver?: boolean }): string {
  if (!j.queuedAt || !j.startedAt || j.carriedOver) return "";
  return Date.parse(j.startedAt) - Date.parse(j.queuedAt) < 2000 ? "" : duration(j.queuedAt, j.startedAt);
}

/** What started a run, in words where the name of the event is a word of the machine. */
export const eventName = (t: (key: string) => string, event: string) => (["workflow_dispatch", "schedule", "pull_request"].includes(event) ? t(`event.${event}`) : event);

/** The filters of the list of runs of each repository, for the page of a run that shows the list beside it. */
const lastFilter = new Map<string, RunFilter>();
export const keepRunFilter = (repo: string, filter: RunFilter) => void lastFilter.set(repo, filter);
export const lastRunFilter = (repo: string): RunFilter => lastFilter.get(repo) ?? {};

export const branchOf = (ref: string) => ref.replace(/^refs\/(heads|tags)\//, "");
