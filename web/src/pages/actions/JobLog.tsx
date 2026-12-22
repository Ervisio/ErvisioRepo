import { useQueryClient } from "@tanstack/react-query";
import { useDeferredValue, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { logRawUrl, useJob, useLogSearch, type ActionsJob, type ActionsStep } from "../../api/actions.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Icon } from "../../ui/index.ts";
import { duration, isActive, runState, StatusIcon, waited, type RunState } from "./common.tsx";
import { LogRows, type LogView } from "./LogRows.tsx";
import { parseRow } from "./logtext.ts";
import { useLogRows, type LogRows as Rows } from "./useLogRows.ts";
import { WaitText } from "./WaitText.tsx";
import { BuildCacheLine } from "./BuildCache.tsx";

const PHRASES: Partial<Record<RunState, string>> = {
  success: "job.after.success",
  failure: "job.after.failure",
  cancelled: "job.after.cancelled",
  timed_out: "job.after.timed_out",
  in_progress: "job.after.in_progress",
};

/** Rows shown when a block opens, and added by each "show more". */
const FIRST = 500;
const MORE = 1000;
/** A running step keeps this many rows on the page while it is followed, and this many once it is not. */
const FOLLOWED = 2000;
const UNFOLLOWED = 5000;

const isFailure = (s: RunState) => s === "failure" || s === "timed_out";

/** A stretch of the log under one heading: a step, or what the runner did before and after them. */
type Block = { id: string; name: string; from: number; to: number; step?: ActionsStep; state: RunState; live: boolean };

/**
 * Splits the log by the row ranges of the steps. Rows between two steps go with the earlier one; while
 * the job runs, the rows past the last known range belong to the step in progress, since the ranges
 * arrive later than the rows.
 */
function blocksOf(job: ActionsJob, steps: ActionsStep[], length: number, names: { setup: string; complete: string }): Block[] {
  const running = isActive(job.status);
  const ran = steps.filter((s) => s.logLength > 0).sort((a, b) => a.logIndex - b.logIndex);
  const current = running ? steps.findLast((s) => s.status === "in_progress") : undefined;
  const begun = ran.length > 0 || current !== undefined;
  const last = ran[ran.length - 1];
  const setupEnd = ran[0]?.logIndex ?? length;
  const lastEnd = last ? last.logIndex + last.logLength : setupEnd;
  const outcome = runState(job.status, job.conclusion);
  const out: Block[] = [
    { id: "setup", name: names.setup, from: 0, to: setupEnd, state: begun ? "success" : running ? "in_progress" : outcome, live: running && !begun },
  ];
  for (const s of steps) {
    const i = ran.indexOf(s);
    const live = s === current;
    let from = i >= 0 ? s.logIndex : lastEnd;
    let to = i >= 0 ? (ran[i + 1]?.logIndex ?? s.logIndex + s.logLength) : lastEnd;
    if (live) {
      from = i >= 0 ? s.logIndex : lastEnd;
      to = Math.max(length, from);
    }
    out.push({ id: String(s.index), name: s.name, from, to, step: s, state: runState(s.status, s.conclusion), live });
  }
  if (!running || (begun && !current && steps.every((s) => s.status === "completed"))) {
    if (length > lastEnd && begun) out.push({ id: "complete", name: names.complete, from: lastEnd, to: length, state: running ? "in_progress" : "success", live: running });
  }
  return out;
}

const hashLine = () => {
  const m = /^#L(\d+)$/.exec(window.location.hash);
  return m ? Number(m[1]) - 1 : undefined;
};

export function JobLog({ owner, name, job, attempt, tools, actions }: { owner: string; name: string; job: ActionsJob; /** Attempt the job is shown in. */ attempt: number; /** Buttons of the header. */ tools?: ReactNode; /** Notes and decisions above the log. */ actions?: ReactNode }) {
  const t = useT("actions");
  const qc = useQueryClient();
  const running = isActive(job.status);
  const started = job.status === "in_progress" || !running;
  const detail = useJob(owner, name, job.id, running);
  const known = detail.data?.job.logLength ?? job.logLength;
  const rows = useLogRows(owner, name, job.id, job.logExpired ? 0 : known, running, () => void qc.invalidateQueries({ queryKey: ["actions", owner, name] }));
  const [follow, setFollow] = useState(true);
  const [stamps, setStamps] = useState(false);
  const [query, setQuery] = useState("");
  const [target, setTarget] = useState(hashLine);
  useEffect(() => {
    const on = () => setTarget(hashLine());
    window.addEventListener("hashchange", on);
    return () => window.removeEventListener("hashchange", on);
  }, []);
  const view = useMemo<LogView>(
    () => ({
      stamps,
      target,
      onPick: (index) => {
        // The job and the attempt too: the link must hold after a re-run.
        const url = new URL(window.location.href);
        url.searchParams.set("job", job.id);
        url.searchParams.set("attempt", String(attempt));
        url.hash = `L${index + 1}`;
        window.history.replaceState(window.history.state, "", url);
        setQuery("");
        setTarget(index);
      },
    }),
    [stamps, target, job.id, attempt],
  );

  const steps = detail.data?.steps ?? [];
  const blocks = steps.length > 0 ? blocksOf(job, steps, rows.length, { setup: t("log.setup"), complete: t("log.complete") }) : [];
  const failing = blocks.find((b) => isFailure(b.state));
  const state = runState(job.status, job.conclusion);
  const took = duration(job.startedAt, job.completedAt);
  const phrase = took && PHRASES[state] ? t(PHRASES[state], { duration: took }) : t(`state.${state}`);
  const queue = waited(job);
  const text = useDeferredValue(query.trim());

  return (
    <section className="ui-box ax-jc" aria-label={t("log.title", { job: job.name })}>
      <header className="ax-jh">
        <StatusIcon status={job.status} conclusion={job.conclusion} wait={job.wait?.reason} bare />
        <h2 className="ax-jt">{job.name}</h2>
        <span className="ui-tm">
          {[started ? phrase : "", queue && t("job.waited", { duration: queue }), job.runner || job.runsOn.join(", ")].filter(Boolean).join(" · ")}
        </span>
        <span className="ax-jr">
          <label className="ax-search">
            <Icon name="search" />
            <input type="search" value={query} placeholder={t("log.search")} aria-label={t("log.search")} maxLength={200} onChange={(e) => setQuery(e.target.value)} />
          </label>
          <Button size="sm" icon="clock" aria-pressed={stamps} aria-label={t("log.timestamps")} title={t("log.timestamps")} onClick={() => setStamps(!stamps)} />
          {running && (
            <label className="acc-toggle">
              <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)} />
              <span>{t("log.follow")}</span>
            </label>
          )}
          {!job.logExpired && (
            <a className="ui-btn ui-btn-secondary ui-btn-sm" href={logRawUrl(owner, name, job.id)} download>
              <Icon name="download" />
              {t("log.raw")}
            </a>
          )}
          {tools}
        </span>
      </header>
      {actions}
      {job.retryOf && (
        <p className="ax-jobact ax-info">
          <span>{t("job.retried")}</span>
          <a href={logRawUrl(owner, name, job.retryOf)} target="_blank" rel="noreferrer">{t("job.retriedLog")}</a>
        </p>
      )}
      {job.wait && <p role="status" className="ax-jobact ax-info"><WaitText owner={owner} name={name} job={job} /></p>}
      <BuildCacheLine owner={owner} name={name} job={job} />
      {job.logExpired && <p role="status" className="ax-logmsg">{t("log.expired")}</p>}
      <div className="ui-in">
        {text !== "" && !job.logExpired ? (
          <SearchResults owner={owner} name={name} job={job} text={text} view={view} />
        ) : blocks.length > 0 ? (
          <ol className="ax-steps" aria-label={t("log.steps")}>
            {blocks.map((b) => (
              <BlockRow key={b.id} block={b} rows={rows} view={view} expired={job.logExpired} first={b === failing} follow={follow} />
            ))}
          </ol>
        ) : detail.isPending ? (
          <p role="status" className="ax-logmsg">{t("log.loading")}</p>
        ) : (
          !job.logExpired && started && (
            <BlockBody block={{ id: "all", name: job.name, from: 0, to: rows.length, state, live: running }} rows={rows} view={view} expired={false} follow={follow} />
          )
        )}
        {!running && blocks.length === 0 && !detail.isPending && !job.logExpired && rows.length === 0 && state !== "skipped" && <p role="status" className="ax-logmsg">{t("log.empty")}</p>}
      </div>
    </section>
  );
}

/** One expandable block: open at first when it is the failing step, is running or holds the linked row. */
function BlockRow({ block: b, rows, view, expired, first, follow }: { block: Block; rows: Rows; view: LogView; expired: boolean; first: boolean; follow: boolean }) {
  const [picked, setPicked] = useState<boolean>();
  const linked = view.target !== undefined && view.target >= b.from && view.target < b.to;
  // A new link opens its block again, also after it was closed by hand.
  const [seen, setSeen] = useState(view.target);
  if (seen !== view.target) {
    setSeen(view.target);
    if (linked) setPicked(undefined);
  }
  const open = picked ?? (linked || (view.target === undefined && first) || b.live);
  const body = `ax-step-${b.id}`;
  return (
    <li className="ax-step">
      <button type="button" className="ax-sum" aria-expanded={open} aria-controls={body} onClick={() => setPicked(!open)}>
        <span className="ax-chv" aria-hidden="true"><Icon name="right" /></span>
        <StatusIcon status={b.live ? "in_progress" : "completed"} conclusion={b.live ? "" : b.state} bare />
        <span className="ax-sn">{b.name}</span>
        {b.step && <span className="ui-tm">{duration(b.step.startedAt, b.step.completedAt)}</span>}
      </button>
      {open && (
        <div className="ax-sp" id={body}>
          <BlockBody block={b} rows={rows} view={view} expired={expired} follow={follow} />
        </div>
      )}
    </li>
  );
}

/** Part of a block shown at first: around the linked row, the end of a failed or running one, else its start. */
function firstWindow(b: Block, target?: number): [number, number] {
  if (target !== undefined && target >= b.from && target < b.to) return [Math.max(b.from, target - 100), Math.min(b.to, target + FIRST - 100)];
  if (b.live || isFailure(b.state)) return [Math.max(b.from, b.to - FIRST), b.to];
  return [b.from, Math.min(b.to, b.from + FIRST)];
}

/**
 * The rows of a block. It says which of the three empty states it is in: deleted with the log, still
 * loading, or really without output.
 */
function BlockBody({ block: b, rows, view, expired, follow }: { block: Block; rows: Rows; view: LogView; expired: boolean; follow: boolean }) {
  const t = useT("actions");
  const [range, setRange] = useState(() => firstWindow(b, view.target));
  const [aim, setAim] = useState(view.target);
  if (aim !== view.target) {
    setAim(view.target);
    if (view.target !== undefined && view.target >= b.from && view.target < b.to && (view.target < range[0] || view.target >= range[1])) setRange(firstWindow(b, view.target));
  }
  // A step that just ended goes on showing its last rows.
  const [live, setLive] = useState(b.live);
  if (live !== b.live) {
    setLive(b.live);
    if (!b.live) setRange([Math.max(b.from, b.to - FOLLOWED), b.to]);
  }
  const start = Math.max(b.from, Math.min(range[0], b.to));
  const from = b.live && follow ? Math.max(start, b.to - FOLLOWED) : start;
  const to = !b.live ? Math.min(range[1], b.to) : follow ? b.to : Math.min(b.to, Math.max(range[1], from + UNFOLLOWED));
  const { load, version } = rows;
  useEffect(() => {
    if (!expired && to > from) load(from, to);
  }, [expired, load, from, to]);

  const box = useRef<HTMLDivElement>(null);
  const shown = useMemo(() => rows.slice(from, to), [rows, from, to]);
  // Only the box scrolls: to the linked row, to the end of a failed or running step.
  const placed = useRef<string>(undefined);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el || shown.length === 0) return;
    if (b.live) {
      if (follow) el.scrollTop = el.scrollHeight;
      return;
    }
    const key = view.target !== undefined && view.target >= from && view.target < to ? `L${view.target}` : isFailure(b.state) ? "end" : "start";
    if (placed.current === key || !rows.has(from, to)) return;
    placed.current = key;
    if (key === "end") el.scrollTop = el.scrollHeight;
    else if (key !== "start") {
      const line = el.querySelector<HTMLElement>(`#L${(view.target ?? 0) + 1}`);
      if (line) {
        el.scrollTop += line.getBoundingClientRect().top - el.getBoundingClientRect().top - el.clientHeight / 3;
        el.scrollIntoView({ block: "nearest" });
      }
    }
  }, [shown, version, b.live, b.state, follow, view.target, from, to, rows]);

  if (expired) return <p className="ax-note">{t("log.expiredStep")}</p>;
  if (rows.failed && shown.length === 0) {
    return (
      <p role="alert" className="ax-logmsg ax-err">
        {t("log.failed")} <Button size="sm" onClick={rows.retry}>{t("log.retry")}</Button>
      </p>
    );
  }
  if (b.to <= b.from || shown.length === 0) {
    const loading = b.to > b.from && !b.live;
    return <p role="status" className="ax-note">{t(loading ? "log.loading" : b.live ? "log.waiting" : b.state === "skipped" ? "log.stepSkipped" : "log.stepEmpty")}</p>;
  }
  const earlier = from - b.from;
  const later = b.to - to;
  return (
    <LogRows
      rows={shown}
      view={view}
      label={t("log.stepLines", { step: b.name })}
      boxRef={box}
      live={b.live}
      before={
        earlier > 0 && (
          <button type="button" className="ax-more" onClick={() => {
            const next = Math.max(b.from, from - MORE);
            load(next, from);
            setRange([next, to]);
          }}>
            {t("log.earlier", { n: Math.min(MORE, earlier), left: earlier })}
          </button>
        )
      }
      after={
        <>
          {later > 0 && (
            <button type="button" className="ax-more" onClick={() => setRange([from, Math.min(b.to, to + MORE)])}>
              {t("log.later", { n: Math.min(MORE, later), left: later })}
            </button>
          )}
          {rows.failed && (
            <p role="alert" className="ax-logmsg ax-err">
              {t("log.failed")} <Button size="sm" onClick={rows.retry}>{t("log.retry")}</Button>
            </p>
          )}
        </>
      }
    />
  );
}

/** Matches in the whole log, also in the parts not on the page; a line number goes to its place. */
function SearchResults({ owner, name, job, text, view }: { owner: string; name: string; job: ActionsJob; text: string; view: LogView }) {
  const t = useT("actions");
  const found = useLogSearch(owner, name, job.id, text);
  const rows = useMemo(() => (found.data?.pages ?? []).flatMap((p) => p.lines.map(parseRow)).filter((r) => r.kind !== "hidden"), [found.data]);
  if (found.isPending) return <p role="status" className="ax-logmsg">{t("log.searching")}</p>;
  if (found.isError) {
    return (
      <p role="alert" className="ax-logmsg ax-err">
        {t("log.failed")} <Button size="sm" onClick={() => void found.refetch()}>{t("log.retry")}</Button>
      </p>
    );
  }
  if (rows.length === 0) return <p role="status" className="ax-logmsg">{t("log.noMatch")}</p>;
  return (
    <>
      <p role="status" className="ax-logmsg">{t(rows.length === 1 ? "log.matches.one" : "log.matches.other", { n: found.hasNextPage ? `${rows.length}+` : rows.length })}</p>
      <LogRows
        rows={rows}
        view={view}
        label={t("log.search")}
        fold={false}
        after={found.hasNextPage && <button type="button" className="ax-more" disabled={found.isFetchingNextPage} onClick={() => void found.fetchNextPage()}>{t("log.moreMatches")}</button>}
      />
    </>
  );
}
