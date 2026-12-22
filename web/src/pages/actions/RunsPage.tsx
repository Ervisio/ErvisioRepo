import { Link, useNavigate } from "@tanstack/react-router";
import { Suspense, useEffect, useRef, useState, type FormEvent } from "react";
import { RUNS_PER_PAGE, useDispatch, useRuns, useWorkflows, type ActionsRun, type ActionsWorkflow, type RunFilter } from "../../api/actions.ts";
import { canMaintain, canWrite } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { lazyPage } from "../../lib/lazyPage.tsx";
import { BotMark, Button, Dialog, DialogClose, EmptyState, Icon, Input, Menu, MenuItem, MenuLabel, MenuSeparator, Select } from "../../ui/index.ts";
import { useLive } from "../../ui/shell/live.ts";
import { SplitButton, SplitView, useSplit } from "../../ui/shell/SplitView.tsx";
import { repoPath, useStepList } from "../../ui/shell/steps.ts";
import { useNotify } from "../account/common.tsx";
import { Gate, Pager, RepoFrame, shortSha, When } from "../code/common.tsx";
import { branchOf, duration, eventName, keepRunFilter, StatusIcon } from "./common.tsx";
import type { RunSearch } from "./RunPage.tsx";

// Only the side by side view needs the run beside its list.
const RunDetail = lazyPage(() => import("./RunPage.tsx"), "RunDetail");

/** `start` opens the dialog that starts a workflow (New > Run a workflow). */
export type RunsSearch = RunFilter & { start?: boolean };

const events = ["push", "pull_request", "workflow_dispatch", "schedule", "release"];
/** The states with a button of their own; the others are in the menu of the filters. */
const mainStates = [undefined, "in_progress", "failure", "success"] as const;
const otherStates = ["queued", "completed", "cancelled"];

export function RunsPage({ owner, name, search }: { owner: string; name: string; search: RunsSearch }) {
  return (
    <RepoFrame owner={owner} name={name} tab="actions" section="act">
      {(repo) => <Runs repo={repo} search={search} />}
    </RepoFrame>
  );
}

/**
 * The runs of a repository: the list, or the list with a run beside it (V). `open` is the run of the address; on the
 * address of the list it is the first one.
 */
export function Runs({ repo, search, open }: { repo: Repo; search: RunsSearch; open?: { id: string; search: RunSearch } }) {
  const t = useT("actions");
  const { owner, name } = repo;
  const navigate = useNavigate();
  const split = useSplit();
  const { start, ...filter } = search;
  const runs = useRuns(owner, name, filter, useLive() ? false : undefined);
  useEffect(() => {
    keepRunFilter(repo.id, filter);
  });
  const list = runs.data?.runs ?? [];
  const local = list.filter((r) => !r.external);
  const path = (id: string) => repoPath(owner, name, "actions", "runs", id);
  const shown = split ? open?.id ?? local[0]?.id : undefined;
  useStepList(runs.data && local.map((r) => path(r.id)), shown && !open ? path(shown) : undefined);
  const go = (patch: Partial<RunsSearch>, replace = false) =>
    void navigate({ to: "/$owner/$name/actions", params: { owner, name }, search: { ...filter, page: undefined, ...patch }, replace });

  const tools = <RunsTools repo={repo} filter={filter} total={runs.data?.totalCount} go={go} start={start === true} onStart={(o) => void navigate({ to: "/$owner/$name/actions", params: { owner, name }, search: { ...filter, start: o || undefined }, replace: true })} />;
  const rows = (
    <Gate query={runs}>
      {() =>
        list.length === 0 ? (
          <NoRuns filtered={Object.values(filter).some((v) => v !== undefined)} onClear={() => go({ workflow: undefined, event: undefined, status: undefined, branch: undefined, q: undefined })} />
        ) : (
          <>
            <ul className="ui-rows" data-list=".ui-rw-n" aria-label={t("runs.title")}>
              {list.map((r) => <RunRow key={r.id} repo={repo} run={r} selected={r.id === shown} />)}
            </ul>
            <Pager page={search.page ?? 1} hasMore={(search.page ?? 1) * RUNS_PER_PAGE < (runs.data?.totalCount ?? 0)} onPage={(n) => go({ page: n > 1 ? n : undefined })} />
          </>
        )
      }
    </Gate>
  );
  if (!split) {
    return (
      <>
        {tools}
        {rows}
      </>
    );
  }
  return (
    <SplitView name={`runs ${repo.id}`} label={t("runs.title")} selected={shown} tools={tools} list={rows}>
      {shown && (
        <Suspense fallback={null}>
          <RunDetail key={shown} repo={repo} runId={shown} search={open?.search ?? {}} />
        </Suspense>
      )}
    </SplitView>
  );
}

function NoRuns({ filtered, onClear }: { filtered: boolean; onClear: () => void }) {
  const t = useT("actions");
  if (filtered) return <EmptyState icon="play" title={t("runs.empty")} action={<Button onClick={onClear}>{t("filter.clear")}</Button>} />;
  return <EmptyState icon="play" title={t("runs.none")} description={t("runs.emptyHint")} />;
}

/** The toolbar: search, state, the other filters, the pages around the runs, side by side, start. */
function RunsTools({ repo, filter, total, go, start, onStart }: { repo: Repo; filter: RunFilter; total?: number; go: (patch: Partial<RunFilter>, replace?: boolean) => void; start: boolean; onStart: (open: boolean) => void }) {
  const t = useT("actions");
  const { owner, name } = repo;
  const workflows = useWorkflows(owner, name).data ?? [];
  const current = workflows.find((w) => w.path === filter.workflow);
  const startable = workflows.filter((w) => w.onDefaultBranch !== false);
  const file = current ?? (workflows.length === 1 ? workflows[0] : undefined);
  const chips: [keyof RunFilter, string][] = [
    ...(filter.workflow ? [["workflow", current?.name || filter.workflow] as [keyof RunFilter, string]] : []),
    ...(filter.event ? [["event", eventName(t, filter.event)] as [keyof RunFilter, string]] : []),
    ...(filter.status && otherStates.includes(filter.status) ? [["status", t(`filterStatus.${filter.status}`)] as [keyof RunFilter, string]] : []),
    ...(filter.branch ? [["branch", filter.branch] as [keyof RunFilter, string]] : []),
  ];
  const pick = (key: "workflow" | "event" | "status", value: string, label: string) => (
    <MenuItem key={value} icon={filter[key] === value ? "check" : undefined} onSelect={() => go({ [key]: filter[key] === value ? undefined : value })}>{label}</MenuItem>
  );
  return (
    <div className="ui-tools">
      <SearchField value={filter.q ?? ""} label={t("filter.search")} onChange={(q) => go({ q: q || undefined }, true)} />
      <div className="ui-seg" role="group" aria-label={t("filter.status")}>
        {mainStates.map((s) => (
          <button key={s ?? ""} type="button" className="ui-segi" aria-pressed={filter.status === s} onClick={() => go({ status: s })}>
            {t(s ? `filterStatus.${s}` : "filterStatus.all")}
            {filter.status === s && total !== undefined && <span className="ui-n">{total}</span>}
          </button>
        ))}
      </div>
      <Menu
        label={t("filter.more")}
        trigger={<Button variant="ghost" icon="filter" aria-label={t("filter.more")} title={t("filter.more")}><span className="cx-lbl">{t("filter.more")}</span></Button>}
      >
        <MenuLabel>{t("workflows.label")}</MenuLabel>
        {workflows.map((w) => pick("workflow", w.path, w.name || w.path))}
        {workflows.length === 0 && <MenuLabel>{t("workflows.none")}</MenuLabel>}
        <MenuSeparator />
        <MenuLabel>{t("filter.event")}</MenuLabel>
        {events.map((e) => pick("event", e, eventName(t, e)))}
        <MenuSeparator />
        <MenuLabel>{t("filter.status")}</MenuLabel>
        {otherStates.map((s) => pick("status", s, t(`filterStatus.${s}`)))}
      </Menu>
      {chips.map(([key, label]) => (
        <button key={key} type="button" className="ui-tag" aria-label={t("filter.remove", { name: label })} title={t("filter.remove", { name: label })} onClick={() => go({ [key]: undefined })}>
          <span>{label}</span>
          <Icon name="x" />
        </button>
      ))}
      <span className="ui-grow" />
      <span className="ui-lnks">
        {canMaintain(repo.permission) && <Link to="/$owner/$name/actions/caches" params={{ owner, name }}>{t("caches.title")}</Link>}
        {repo.permission === "admin" && <Link to="/$owner/$name/settings" params={{ owner, name }} search={{ section: "runners" }}>{t("runners.title")}</Link>}
        {file && file.onDefaultBranch !== false && <Link to="/$owner/$name/blob" params={{ owner, name }} search={{ path: file.path }}>{t("run.workflowFile")}</Link>}
      </span>
      <SplitButton />
      {canWrite(repo.permission) && startable.length > 0 && <DispatchDialog key={current?.path} repo={repo} workflows={startable} first={current && startable.includes(current) ? current : undefined} open={start} onOpenChange={onStart} />}
    </div>
  );
}

/** Text that filters while one types; the address changes when the typing stops. */
function SearchField({ value, label, onChange }: { value: string; label: string; onChange: (value: string) => void }) {
  const [text, setText] = useState(value);
  const [seen, setSeen] = useState(value);
  if (seen !== value) {
    // Changed from outside (back, "clear the filters").
    setSeen(value);
    if (text.trim() !== value) setText(value);
  }
  const send = useRef(onChange);
  useEffect(() => {
    send.current = onChange;
  });
  useEffect(() => {
    if (text.trim() === value) return;
    const timer = window.setTimeout(() => send.current(text.trim()), 300);
    return () => window.clearTimeout(timer);
  }, [text, value]);
  return (
    <label className="ui-find">
      <Icon name="search" />
      <input type="search" value={text} placeholder={label} aria-label={label} maxLength={200} autoComplete="off" spellCheck={false} onChange={(e) => setText(e.target.value)} />
    </label>
  );
}

function RunRow({ repo, run: r, selected }: { repo: Repo; run: ActionsRun; selected?: boolean }) {
  const t = useT("actions");
  const { owner, name } = repo;
  const actor = r.triggerActor || r.actor;
  const title = r.title || r.workflowName;
  const when = <When iso={r.createdAt} />;
  return (
    <li className="ui-rw" aria-current={selected ? "true" : undefined}>
      <StatusIcon status={r.status} conclusion={r.conclusion} bare />
      <span className="ui-rw-t">
        {r.external ? (
          <a href={r.htmlUrl} target="_blank" rel="noreferrer" className="ui-rw-n ui-rw-n2" title={t("run.onGitHub")}>{title}</a>
        ) : (
          <Link to="/$owner/$name/actions/runs/$runId" params={{ owner, name, runId: r.id }} className="ui-rw-n ui-rw-n2">{title}</Link>
        )}
        <span className="ui-rw-s">
          <span className="ax-ell">{r.workflowName || r.workflowPath} #{r.runNumber}</span>
          <code className="ui-ref">{branchOf(r.ref)}</code>
          {r.sha && <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: r.sha }} className="ax-sha ui-rw-x ui-wide">{shortSha(r.sha)}</Link>}
          <span className="ui-wide">{t("run.byLine", { event: eventName(t, r.event), actor })} <BotMark login={actor} /></span>
          {r.attempt > 1 && <span>{t("run.attempt", { n: r.attempt })}</span>}
          {r.error && <span className="ax-rr-err ax-ell">{r.error}</span>}
          {r.needsApproval && <span className="ui-chip ui-chip-warn">{t("run.needsApproval")}</span>}
          {r.fork && <span className="ui-chip">{t("run.fork")}</span>}
          {r.external && <span className="ui-chip ui-chip-acc">{t("run.github")}</span>}
          <span className="ui-late">{when}</span>
        </span>
      </span>
      <span className="ui-rw-e ui-wide">
        {duration(r.startedAt, r.completedAt)}
        <br />
        {when}
      </span>
    </li>
  );
}

/** Start a workflow_dispatch run: a ref and free-form inputs, one KEY=value per line. */
function DispatchDialog({ repo, workflows, first, open, onOpenChange: setOpen }: { repo: Repo; workflows: ActionsWorkflow[]; first?: ActionsWorkflow; open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT("actions");
  const notify = useNotify();
  const dispatch = useDispatch(repo.owner, repo.name);
  const [path, setPath] = useState((first ?? workflows[0])?.path ?? "");
  const workflow = workflows.find((w) => w.path === path);
  const [ref, setRef] = useState(repo.defaultBranch);
  const [inputs, setInputs] = useState("");

  function submit(e: FormEvent) {
    e.preventDefault();
    const parsed: Record<string, string> = {};
    for (const line of inputs.split("\n")) {
      const i = line.indexOf("=");
      if (i > 0) parsed[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    dispatch.mutate(
      { workflow: path, ref: ref.trim() || undefined, inputs: Object.keys(parsed).length ? parsed : undefined },
      { onSuccess: () => (notify.ok(t("dispatch.done")), setOpen(false)), onError: notify.fail },
    );
  }

  return (
    <Dialog open={open} onOpenChange={setOpen} title={t("dispatch.title", { name: workflow?.name || path })} description={t("dispatch.hint")} trigger={<Button icon="play">{t("dispatch.button")}</Button>}>
      <form className="acc-form" onSubmit={submit}>
        {workflows.length > 1 && (
          <Select label={t("dispatch.workflow")} value={path} onValueChange={setPath} options={workflows.map((w) => ({ value: w.path, label: w.name || w.path }))} />
        )}
        <Input label={t("dispatch.ref")} mono required value={ref} onChange={(e) => setRef(e.target.value)} />
        <div className="ui-field">
          <label htmlFor="ax-inputs">{t("dispatch.inputs")}</label>
          <textarea id="ax-inputs" className="ui-input ui-mono acc-area" rows={4} spellCheck={false} placeholder="environment=staging" value={inputs} onChange={(e) => setInputs(e.target.value)} />
          <p className="ui-note">{t("dispatch.inputsHint")}</p>
        </div>
        <div className="acc-actions">
          <DialogClose asChild><Button variant="ghost">{t("cancel")}</Button></DialogClose>
          <Button variant="primary" type="submit" disabled={dispatch.isPending}>{t("dispatch.run")}</Button>
        </div>
      </form>
    </Dialog>
  );
}
