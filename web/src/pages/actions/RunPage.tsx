import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { Suspense, useEffect, useRef } from "react";
import {
  useCancelJob,
  useRerunJob,
  useReviewDeployment,
  useRun,
  useRunAction,
  useRunJobs,
  type ActionsJob,
  type ActionsRun,
} from "../../api/actions.ts";
import { canWrite } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { lazyPage } from "../../lib/lazyPage.tsx";
import { BotMark, Button, EmptyState, Icon, InitialsAvatar, Select } from "../../ui/index.ts";
import { useSplit, useSplitKey } from "../../ui/shell/SplitView.tsx";
import { useTrailName } from "../../ui/shell/trail.ts";
import { useTabRow } from "../../ui/shell/useTabRow.ts";
import { useNotify } from "../account/common.tsx";
import { Gate, RepoFrame, shortSha, When } from "../code/common.tsx";
import { branchOf, duration, isActive, lastRunFilter, outcomeOf, runState, StatusIcon, StatusPill, waited } from "./common.tsx";
import { JobLog } from "./JobLog.tsx";
import { RunArtifacts, RunSummaries } from "./RunOutputs.tsx";
import { HolderLink, WaitText } from "./WaitText.tsx";

// Only the side by side view needs the list.
const Runs = lazyPage(() => import("./RunsPage.tsx"), "Runs");

/** What the address of a run selects: a job (or "summary") and an earlier attempt. */
export type RunSearch = { job?: string; attempt?: number };

export function RunPage({ owner, name, runId, search }: { owner: string; name: string; runId: string; search: RunSearch }) {
  return (
    <RepoFrame owner={owner} name={name} tab="actions" section="act">
      {(repo) => <RunBody repo={repo} runId={runId} search={search} />}
    </RepoFrame>
  );
}

/** The run alone, or beside the list it was opened from (V). */
function RunBody({ repo, runId, search }: { repo: Repo; runId: string; search: RunSearch }) {
  useSplitKey();
  const run = useRun(repo.owner, repo.name, runId).data;
  useTrailName(run && `${run.workflowName || run.workflowPath} #${run.runNumber}`);
  if (!useSplit()) return <RunDetail key={runId} repo={repo} runId={runId} search={search} />;
  return (
    <Suspense fallback={null}>
      <Runs repo={repo} search={lastRunFilter(repo.id)} open={{ id: runId, search }} />
    </Suspense>
  );
}

/** Job shown by default: the one the URL names, else the first failure, else the first running job. */
function pick(jobs: ActionsJob[], id?: string): ActionsJob | undefined {
  return (
    jobs.find((j) => j.id === id) ??
    jobs.find((j) => ["failure", "timed_out"].includes(runState(j.status, j.conclusion))) ??
    jobs.find((j) => j.status === "in_progress") ??
    jobs[0]
  );
}

export function RunDetail({ repo, runId, search }: { repo: Repo; runId: string; search: RunSearch }) {
  const t = useT("actions");
  const { owner, name } = repo;
  const { job } = search;
  const navigate = useNavigate();
  const run = useRun(owner, name, runId);
  // The latest attempt has no number in the address: it goes on changing.
  const attempt = search.attempt && run.data && search.attempt < run.data.attempt ? search.attempt : undefined;
  const jobs = useRunJobs(owner, name, runId, run.data, attempt);
  // Polling stops when the run ends: read its last jobs, artifacts and summaries once more.
  const qc = useQueryClient();
  const status = run.data?.status;
  const before = useRef(status);
  useEffect(() => {
    if (before.current && before.current !== "completed" && status === "completed") void qc.invalidateQueries({ queryKey: ["actions", owner, name, "run", runId] });
    before.current = status;
  }, [qc, owner, name, runId, status]);
  const go = (s: RunSearch) => void navigate({ to: "/$owner/$name/actions/runs/$runId", params: { owner, name, runId }, search: s, replace: true });
  const select = (id: string) => go({ job: id, attempt });
  const notFound = <EmptyState icon="play" title={t("run.notFound")} action={<Link to="/$owner/$name/actions" params={{ owner, name }}><Button>{t("run.back")}</Button></Link>} />;

  return (
    <Gate query={run} notFound={notFound}>
      {(r) => (
        <div className="ax-main">
          <RunHeader repo={repo} run={r} attempt={attempt} past={attempt && jobs.data?.length ? outcomeOf(jobs.data) : undefined} onAttempt={(n) => go({ attempt: n < r.attempt ? n : undefined })} onRerun={() => go({})} />
          {r.error && <RunError repo={repo} run={r} />}
          <Gate query={jobs}>
            {(list) => {
              if (r.error && list.length === 0) return null;
              const summary = job === SUMMARY || list.length === 0;
              const sel = summary ? undefined : pick(list, job);
              return (
                <div className="ax-grid">
                  <JobNav repo={repo} run={r} jobs={list} selected={sel?.id ?? SUMMARY} onSelect={select} />
                  {sel ? (
                    <JobLog key={sel.id} owner={owner} name={name} job={sel} attempt={attempt ?? r.attempt} tools={!attempt && !isActive(r.status) && <RerunJob repo={repo} job={sel} onRerun={() => go({})} />} actions={<JobActions repo={repo} job={sel} />} />
                  ) : (
                    <div className="ax-main">
                      <RunSummary repo={repo} run={r} jobs={list} attempt={attempt} onSelect={select} />
                      <RunArtifacts repo={repo} run={r} attempt={attempt} />
                      <RunSummaries repo={repo} run={r} attempt={attempt} />
                    </div>
                  )}
                </div>
              );
            }}
          </Gate>
        </div>
      )}
    </Gate>
  );
}

/** Value of the `job` search param that shows the run summary instead of a job. */
const SUMMARY = "summary";

/** Why the run failed before any job: the mistake in the workflow file, with a link to its line. */
function RunError({ repo, run: r }: { repo: Repo; run: ActionsRun }) {
  const t = useT("actions");
  return (
    <div role="alert" className="ax-invalid">
      <Icon name="alert" />
      <div>
        <b>{t("run.invalid")}</b>
        <p>{r.error}</p>
        <Link to="/$owner/$name/blob" params={{ owner: repo.owner, name: repo.name }} search={{ ref: r.sha, path: r.workflowPath }} hash={r.errorLine ? `L${r.errorLine}` : undefined}>
          {r.errorLine ? t("run.invalidLine", { path: r.workflowPath, n: r.errorLine }) : r.workflowPath}
        </Link>
      </div>
    </div>
  );
}

function RunHeader({ repo, run: r, attempt, past, onAttempt, onRerun }: { repo: Repo; run: ActionsRun; attempt?: number; /** How the earlier attempt shown ended. */ past?: ReturnType<typeof outcomeOf>; onAttempt: (n: number) => void; /** Shows the new attempt. */ onRerun: () => void }) {
  const t = useT("actions");
  const notify = useNotify();
  const { owner, name } = repo;
  const rerun = useRunAction(owner, name, r.id, "rerun");
  const rerunFailed = useRunAction(owner, name, r.id, "rerun-failed");
  const cancel = useRunAction(owner, name, r.id, "cancel");
  const approve = useRunAction(owner, name, r.id, "approve");
  const writer = canWrite(repo.permission);
  const act = (m: typeof rerun, done: string, then?: () => void) => m.mutate(undefined, { onSuccess: () => (notify.ok(done), then?.()), onError: notify.fail });
  const active = isActive(r.status);
  const wasFailed = ["failure", "timed_out", "cancelled"].includes(runState(r.status, r.conclusion));
  const actor = r.triggerActor || r.actor;
  // Never the badge of the last attempt on an earlier one.
  const shown = attempt ? past : r;
  const took = duration(shown?.startedAt, shown?.completedAt);

  return (
    <header className="ax-head">
      <div className="ax-tr">
        <h2 className="ax-h1">
          {r.title || r.workflowName}{" "}
          <Link className="ax-num" to="/$owner/$name/actions" params={{ owner, name }} search={{ workflow: r.workflowPath }}>
            {r.workflowName || r.workflowPath} #{r.runNumber}
          </Link>
        </h2>
        {writer && (
          <div className="ax-acts">
            {r.needsApproval && <Button variant="primary" icon="check" disabled={approve.isPending} onClick={() => act(approve, t("run.approved"))}>{t("run.approve")}</Button>}
            {active && !r.needsApproval && <Button className="ax-cancel" icon="x" disabled={cancel.isPending} onClick={() => act(cancel, t("run.cancelled"))}>{t("run.cancel")}</Button>}
            {!active && !r.error && <Button icon="play" disabled={rerun.isPending || rerunFailed.isPending} onClick={() => act(rerun, t("run.rerunDone"), onRerun)}>{t("run.rerun")}</Button>}
            {!active && !r.error && wasFailed && <Button variant="primary" icon="play" disabled={rerun.isPending || rerunFailed.isPending} title={t("run.rerunFailedHint")} onClick={() => act(rerunFailed, t("run.rerunDone"), onRerun)}>{t("run.rerunFailed")}</Button>}
          </div>
        )}
      </div>
      <p className="ax-meta">
        {shown && <StatusPill status={shown.status} conclusion={shown.conclusion} />}
        <span className="ax-who">
          <InitialsAvatar name={actor} size={18} />
          {t("run.triggered", { actor, event: r.eventAction ? `${r.event} · ${r.eventAction}` : r.event })} <BotMark login={actor} />
        </span>
        <code className="ax-ref">{branchOf(r.ref)}</code>
        <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: r.sha }} className="ax-sha">{shortSha(r.sha)}</Link>
        <span>· <When iso={shown?.startedAt ?? r.startedAt ?? r.createdAt} /></span>
        {took && <span>· {t("run.took", { duration: took })}</span>}
        {r.attempt > 1 && (
          <Select
            label={t("run.attemptPick")}
            hideLabel
            className="ax-flt"
            value={String(attempt ?? r.attempt)}
            onValueChange={(v) => onAttempt(Number(v))}
            options={Array.from({ length: r.attempt }, (_, i) => r.attempt - i).map((n) => ({ value: String(n), label: n === r.attempt ? t("run.attemptLatest", { n }) : t("run.attempt", { n }) }))}
          />
        )}
      </p>
      {attempt && <p className="ax-forknote">{t("run.oldAttempt", { n: attempt, last: r.attempt })}</p>}
      {r.wait && r.status !== "completed" && (
        <p role="status" className="ax-forknote">
          {t(r.wait.reason === "approval" ? "run.waitApproval" : "run.waitConcurrency")}
          {r.wait.holder && <> {t("wait.holder")} <HolderLink owner={owner} name={name} holder={r.wait.holder} /></>}
        </p>
      )}
      {r.fork && <p className="ax-forknote">{t("run.forkNote")}</p>}
    </header>
  );
}

/** Repeat the selected job of a finished run. */
function RerunJob({ repo, job, onRerun }: { repo: Repo; job: ActionsJob; onRerun: () => void }) {
  const t = useT("actions");
  const notify = useNotify();
  const again = useRerunJob(repo.owner, repo.name);
  if (!canWrite(repo.permission) || isActive(job.status) || job.conclusion === "skipped") return null;
  return (
    <Button size="sm" icon="play" disabled={again.isPending} title={t("job.rerunHint")} onClick={() => again.mutate(job.id, { onSuccess: () => (notify.ok(t("run.rerunDone")), onRerun()), onError: notify.fail })}>
      {t("job.rerun")}
    </Button>
  );
}

/** Cancel the selected job, or review its deployment to an environment. */
function JobActions({ repo, job }: { repo: Repo; job: ActionsJob }) {
  const t = useT("actions");
  const notify = useNotify();
  const cancel = useCancelJob(repo.owner, repo.name);
  const review = useReviewDeployment(repo.owner, repo.name);
  const awaiting = job.environment !== "" && job.status === "waiting" && !job.approved && (job.wait?.reason ?? "approval") === "approval";
  const writer = canWrite(repo.permission);
  if (!job.carriedOver && (!writer || (!awaiting && !isActive(job.status)))) return null;
  const opts = (done: string) => ({ onSuccess: () => notify.ok(done), onError: notify.fail });
  return (
    <div className={awaiting ? "ax-jobact" : "ax-jobact ax-info"} role="group" aria-label={t("job.actions", { job: job.name })}>
      {job.carriedOver && <span>{t("job.carriedOver")}</span>}
      {writer && awaiting && (
        <>
          <span>{t("job.awaiting", { env: job.environment })}</span>
          <Button size="sm" variant="primary" icon="check" disabled={review.isPending} onClick={() => review.mutate({ jobId: job.id, approve: true }, opts(t("job.approved")))}>{t("job.approve")}</Button>
          <Button size="sm" variant="danger" icon="x" disabled={review.isPending} onClick={() => review.mutate({ jobId: job.id, approve: false }, opts(t("job.rejected")))}>{t("job.reject")}</Button>
        </>
      )}
      {writer && isActive(job.status) && !job.cancelRequested && (
        <Button size="sm" icon="x" disabled={cancel.isPending} onClick={() => cancel.mutate(job.id, opts(t("job.cancelled")))}>{t("job.cancel")}</Button>
      )}
      {job.cancelRequested && isActive(job.status) && <span className="ui-chip ui-chip-warn">{t("job.cancelling")}</span>}
    </div>
  );
}

/** Job column: Summary, the jobs with state and duration, then the workflow file. */
function JobNav({ repo, run: r, jobs, selected, onSelect }: { repo: Repo; run: ActionsRun; jobs: ActionsJob[]; selected: string; onSelect: (id: string) => void }) {
  const t = useT("actions");
  // On phones the jobs are a row: the one that is open has to be in sight.
  const row = useRef<HTMLElement>(null);
  const onScroll = useTabRow(row, `${selected} ${jobs.length}`);
  return (
    <nav ref={row} className="ax-jn" aria-label={t("jobs.title")} onScroll={onScroll}>
      <button type="button" className="ax-ni" aria-current={selected === SUMMARY ? "page" : undefined} onClick={() => onSelect(SUMMARY)}>
        <Icon name="home" />
        {t("run.summary")}
      </button>
      <h3>{t("jobs.title")}</h3>
      {jobs.map((j) => (
        <button key={j.id} type="button" className="ax-ni" aria-current={j.id === selected ? "page" : undefined} onClick={() => onSelect(j.id)}>
          <StatusIcon status={j.status} conclusion={j.conclusion} wait={j.wait?.reason} bare />
          <span className="ax-ell">{j.name}</span>
          <span className="ui-tm">{duration(j.startedAt, j.completedAt)}</span>
        </button>
      ))}
      {jobs.length === 0 && <p className="ui-note ax-nnote">{t("jobs.none")}</p>}
      <h3>{t("run.detailsNav")}</h3>
      <Link className="ax-ni" to="/$owner/$name/blob" params={{ owner: repo.owner, name: repo.name }} search={{ ref: r.sha, path: r.workflowPath }}>
        <Icon name="file" />
        {t("run.workflowFile")}
      </Link>
    </nav>
  );
}

/** Where each job sits between the start of the first and the end of the last. */
function timeline(jobs: ActionsJob[]) {
  const span = (j: ActionsJob): [number, number] | undefined => (j.startedAt && !j.carriedOver ? [Date.parse(j.startedAt), j.completedAt ? Date.parse(j.completedAt) : Date.now()] : undefined);
  const all = jobs.flatMap((j) => span(j) ?? []);
  const from = Math.min(...all);
  const total = Math.max(...all) - from;
  return (j: ActionsJob) => {
    const s = span(j);
    if (!s || !(total > 0)) return null;
    return <i data-state={runState(j.status, j.conclusion)} style={{ left: `${((s[0] - from) / total) * 100}%`, width: `${((s[1] - s[0]) / total) * 100}%` }} />;
  };
}

function RunSummary({ repo, run: r, jobs, attempt, onSelect }: { repo: Repo; run: ActionsRun; jobs: ActionsJob[]; attempt?: number; onSelect: (id: string) => void }) {
  const t = useT("actions");
  const { owner, name } = repo;
  const names = new Map(jobs.map((j) => [j.key, j.name]));
  const bar = timeline(jobs);
  return (
    <section className="ui-box ax-jc" aria-label={t("run.summary")}>
      <div className="ax-jh">
        <h2 className="ax-jt">{t("run.summary")}</h2>
      </div>
      <div className="ui-in ax-sum-in">
        <dl className="ax-dl">
          <dt>{t("run.workflow")}</dt>
          <dd>{r.workflowName || r.workflowPath}</dd>
          <dt>{t("run.event")}</dt>
          <dd>{r.eventAction ? `${r.event} · ${r.eventAction}` : r.event}</dd>
          <dt>{t("run.ref")}</dt>
          <dd><code className="ax-ref">{branchOf(r.ref)}</code></dd>
          <dt>{t("run.commit")}</dt>
          <dd><Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: r.sha }} className="ui-mono">{shortSha(r.sha)}</Link></dd>
          {!attempt && (
            <>
              <dt>{t("runners.status")}</dt>
              <dd><StatusPill status={r.status} conclusion={r.conclusion} /></dd>
            </>
          )}
        </dl>
        {jobs.length > 0 && (
          <ul className="ax-sjobs">
            {jobs.map((j) => {
              const needs = j.needs.map((n) => names.get(n) ?? n).join(", ");
              return (
                <li key={j.id}>
                  <button type="button" className="ui-li" onClick={() => onSelect(j.id)}>
                    <StatusIcon status={j.status} conclusion={j.conclusion} wait={j.wait?.reason} bare />
                    <span className="ax-ell">{j.name}</span>
                    {j.carriedOver && <span className="ui-chip">{t("job.carriedChip")}</span>}
                    {j.retryOf && <span className="ui-chip ui-chip-warn">{t("job.retriedChip")}</span>}
                    {needs && <span className="ui-tm ax-ell ax-needs">{t("job.needs", { jobs: needs })}</span>}
                    <span className="ax-tl" aria-hidden="true">{bar(j)}</span>
                    <span className="ui-tm ax-tl-d">{[waited(j) && t("job.waited", { duration: waited(j) }), duration(j.startedAt, j.completedAt)].filter(Boolean).join(" · ")}</span>
                  </button>
                  {j.wait && j.wait.reason !== "needs" && <p className="ax-why"><WaitText owner={owner} name={name} job={j} short /></p>}
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </section>
  );
}
