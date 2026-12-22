import { memo, useState, type ReactNode, type Ref } from "react";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../../ui/index.ts";
import { ansiSpans, foldGroups, isGroup, type LogGroup, type LogRow, type RowKind } from "./logtext.ts";

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });

/** What the job header controls, for every block of the log. */
export type LogView = { stamps: boolean; /** Row the address points at. */ target?: number; onPick: (index: number) => void };

const rowClass: Partial<Record<RowKind, string>> = { error: " ax-e", warning: " ax-w", notice: " ax-nt", debug: " ax-dim", command: " ax-g" };
const badge: Partial<Record<RowKind, string>> = { error: "log.error", warning: "log.warning", notice: "log.notice" };

const Line = memo(function Line({ row: r, view }: { row: LogRow; view: LogView }) {
  const t = useT("actions");
  return (
    <div className={`ax-l${rowClass[r.kind] ?? ""}${view.target === r.index ? " ax-hit" : ""}`} id={`L${r.index + 1}`}>
      <LineNumber index={r.index} view={view} />
      <Stamp row={r} view={view} />
      <span className="ax-tx">
        {badge[r.kind] && <b className="ax-mk">{t(badge[r.kind] as string)}</b>}
        {r.title && <b>{r.title}: </b>}
        {ansiSpans(r.text).map((s, i) => (s.className || s.color ? <span key={i} className={s.className} style={s.color ? { color: s.color } : undefined}>{s.text}</span> : s.text))}
        {r.file && <span className="ax-at"> {r.file}</span>}
      </span>
    </div>
  );
});

function Stamp({ row, view }: { row: LogRow; view: LogView }) {
  const at = new Date(row.time);
  return view.stamps && !Number.isNaN(at.getTime()) ? <span className="ax-t">{clock.format(at)}</span> : null;
}

/** Line number: a link to the row. */
function LineNumber({ index, view }: { index: number; view: LogView }) {
  const t = useT("actions");
  return (
    <a
      className="ax-n"
      href={`#L${index + 1}`}
      tabIndex={-1}
      aria-label={t("log.lineLink", { n: index + 1 })}
      onClick={(e) => {
        if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        view.onPick(index);
      }}
    >
      {index + 1}
    </a>
  );
}

/** "::group::" rows: a heading that folds its rows, open when one of them matters. */
const Group = memo(function Group({ group: g, view }: { group: LogGroup; view: LogView }) {
  const [picked, setPicked] = useState<boolean>();
  const inside = g.rows.some((r) => r.kind === "error" || r.index === view.target);
  const open = picked ?? inside;
  return (
    <div className="ax-gr">
      <div className={`ax-l ax-g${view.target === g.head.index ? " ax-hit" : ""}`} id={`L${g.head.index + 1}`}>
        <LineNumber index={g.head.index} view={view} />
        <Stamp row={g.head} view={view} />
        <button type="button" className="ax-gb" aria-expanded={open} onClick={() => setPicked(!open)}>
          <span className="ax-chv" aria-hidden="true"><Icon name="right" /></span>
          <span className="ax-tx">{ansiSpans(g.head.text).map((s) => s.text).join("")}</span>
        </button>
      </div>
      {open && g.rows.map((r) => <Line key={r.index} row={r} view={view} />)}
    </div>
  );
});

/** Log rows in a dark mono block with folded groups; fold is off for search results. */
export function LogRows({ rows, view, label, boxRef, live, before, after, fold = true }: {
  rows: LogRow[];
  view: LogView;
  label: string;
  boxRef?: Ref<HTMLDivElement>;
  live?: boolean;
  before?: ReactNode;
  after?: ReactNode;
  fold?: boolean;
}) {
  return (
    <div ref={boxRef} className="ax-log" role="log" aria-live="off" aria-label={label} tabIndex={0}>
      {before}
      {(fold ? foldGroups(rows) : rows).map((i) => (isGroup(i) ? <Group key={i.head.index} group={i} view={view} /> : <Line key={i.index} row={i} view={view} />))}
      {after}
      {live && <span className="ax-cur" aria-hidden="true" />}
    </div>
  );
}
