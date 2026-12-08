import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useRunners } from "../../api/actions.ts";
import type { UserIssue } from "../../api/personal.ts";
import { statusOf, type MyTodo } from "../../api/todos.ts";
import { useStorageStatus } from "../../api/useStorage.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, type IconName } from "../../ui/index.ts";
import { formatBytes } from "../code/common.tsx";
import { DueText } from "../todo/bits.tsx";
import "../todo/todo.css";
import { ShortWhen } from "./ShortWhen.tsx";
import type { Brief } from "./useBrief.ts";

const rows = 4;
const mobileRows = 3;

/** Deals the rows of a column among its groups, one each in turn, so that no group takes them all. */
function share(lengths: number[], total = rows) {
  const take = lengths.map(() => 0);
  let left = total;
  let dealt = true;
  while (left > 0 && dealt) {
    dealt = false;
    lengths.forEach((n, i) => {
      if (left > 0 && (take[i] ?? 0) < n) {
        take[i] = (take[i] ?? 0) + 1;
        left--;
        dealt = true;
      }
    });
  }
  return take;
}

type Group = {
  key: string;
  title: string;
  /** Number shown beside the group title, linked when there is a list to open. */
  count?: ReactNode;
  pending: boolean;
  error: boolean;
  items: ReactNode[];
};

export function Columns({ brief, admin }: { brief: Brief; admin: boolean }) {
  return (
    <div className="hp-cols">
      <Review brief={brief} />
      <Work brief={brief} />
      {admin ? <WatchAdmin brief={brief} /> : <WatchColumn brief={brief} />}
    </div>
  );
}

function Column({ id, icon, tone, title, count, groups, empty, extra, footer }: {
  id: string;
  icon: IconName;
  tone: string;
  title: string;
  count?: number;
  groups: Group[];
  empty: string;
  extra?: ReactNode;
  footer?: ReactNode;
}) {
  const t = useT("home");
  const visible = groups.filter((g) => g.pending || g.error || g.items.length > 0);
  // Rows before each group: the phone layout shows only the first ones of a column.
  const before = visible.map((_, i) => visible.slice(0, i).reduce((n, g) => n + g.items.length, 0));
  return (
    <section className="ui-box hp-col" id={id} aria-labelledby={`${id}-h`}>
      <div className="ui-box-h">
        <Icon name={icon} className={tone} />
        <h2 id={`${id}-h`}>
          {title}
          {count !== undefined && <> <span className="ui-n">{count}</span></>}
        </h2>
      </div>
      <div className="ui-in">
        {visible.length === 0 && !extra && <p className="hp-note">{empty}</p>}
        {visible.map((g, n) => {
          const start = before[n] ?? 0;
          return (
            <div key={g.key} className={start >= mobileRows ? "hp-x" : undefined}>
              <div className="hp-sub">
                <h3>{g.title}</h3>
                {g.count}
              </div>
              {g.pending ? (
                <p className="hp-note" role="status">{t("loading")}</p>
              ) : g.error ? (
                <p className="hp-note" role="alert">{t("loadError")}</p>
              ) : (
                <ul>
                  {g.items.map((item, i) => <li key={i} className={start + i >= mobileRows ? "hp-x" : undefined}>{item}</li>)}
                </ul>
              )}
            </div>
          );
        })}
        {extra}
      </div>
      {footer}
    </section>
  );
}

function IssueRow({ i, tone, author }: { i: UserIssue; tone: string; author?: boolean }) {
  const t = useT("home");
  const params = { owner: i.owner, name: i.repo, number: String(i.number) };
  const body = (
    <>
      <Icon name={i.kind === "pull" ? "pr" : "issue"} className={tone} />
      <span className="hp-m">
        <span className="hp-ttl">{i.title}</span>
        <span className="hp-sm">
          {i.fullName} #{i.number}
          {author && i.author ? ` ${t("row.by", { name: i.author })}` : ""}
        </span>
      </span>
      <span className="ui-tm"><ShortWhen iso={i.updatedAt} /></span>
    </>
  );
  return i.kind === "pull"
    ? <Link to="/$owner/$name/pulls/$number" params={params} className="hp-r">{body}</Link>
    : <Link to="/$owner/$name/issues/$number" params={params} className="hp-r">{body}</Link>;
}

function TodoRow({ row: { board, item } }: { row: MyTodo }) {
  const todo = useT("todo");
  const status = statusOf(item);
  const body = (
    <>
      <span className={`td-cb td-cb-${status}`} role="img" aria-label={todo(`status.${status}`)} />
      <span className="hp-m">
        <span className="hp-ttl">{item.title}</span>
        <span className="hp-sm">{board.fullName}</span>
      </span>
      <DueText item={item} />
    </>
  );
  return board.kind === "repo" && board.owner
    ? <Link to="/$owner/$name/todo" params={{ owner: board.owner, name: board.name }} search={{ item: item.id }} className="hp-r">{body}</Link>
    : <Link to="/orgs/$org" params={{ org: board.name }} className="hp-r">{body}</Link>;
}

function Foot({ children }: { children: ReactNode }) {
  return <p className="hp-foot">{children}</p>;
}

function Review({ brief }: { brief: Brief }) {
  const t = useT("home");
  const { review, mentioned } = brief;
  const requested = review.data?.items ?? [];
  const asked = new Set(requested.map((i) => `${i.fullName}#${i.number}`));
  const mentions = (mentioned.data?.items ?? []).filter((i) => !asked.has(`${i.fullName}#${i.number}`));
  // Reviews come first; mentions only fill what is left.
  const reviews = requested.slice(0, rows);
  return (
    <Column
      id="hp-review"
      icon="pr"
      tone="ui-st-merged"
      title={t("review.title")}
      count={review.data?.totalCount}
      empty={t("review.empty")}
      groups={[
        { key: "requested", title: t("review.requested"), pending: review.isPending, error: review.isError, items: reviews.map((i) => <IssueRow key={`${i.fullName}#${i.number}`} i={i} tone="ui-st-merged" author />) },
        { key: "mentioned", title: t("review.mentioned"), pending: false, error: mentioned.isError, items: mentions.slice(0, rows - reviews.length).map((i) => <IssueRow key={`${i.fullName}#${i.number}`} i={i} tone="hp-muted" />) },
      ]}
      footer={<Foot><Link to="/notifications" search={{ filter: "review" }}>{t("review.all")}</Link></Foot>}
    />
  );
}

function Work({ brief }: { brief: Brief }) {
  const t = useT("home");
  const { todos, assigned, mine, due } = brief;
  const issues = assigned.data?.items ?? [];
  const pulls = mine.data?.items ?? [];
  const [nTodo = 0, nIssue = 0, nPull = 0] = share([due.length, issues.length, pulls.length]);
  const known = todos.data || assigned.data || mine.data;
  const total = due.length + (assigned.data?.totalCount ?? 0) + (mine.data?.totalCount ?? 0);
  return (
    <Column
      id="hp-work"
      icon="todo"
      tone="ui-st-info"
      title={t("work.title")}
      count={known ? total : undefined}
      empty={t("work.empty")}
      groups={[
        {
          key: "todo",
          title: brief.late ? t("work.todoLate") : t("work.todo"),
          count: <Link to="/todo" aria-label={t("work.todoAll", { count: due.length })}>{due.length}</Link>,
          pending: todos.isPending,
          error: todos.isError,
          items: due.slice(0, nTodo).map((r) => <TodoRow key={r.item.id} row={r} />),
        },
        {
          key: "assigned",
          title: t("work.assigned"),
          count: <Link to="/notifications" search={{ filter: "assigned" }} aria-label={t("work.assignedAll", { count: assigned.data?.totalCount ?? 0 })}>{assigned.data?.totalCount}</Link>,
          pending: assigned.isPending,
          error: assigned.isError,
          items: issues.slice(0, nIssue).map((i) => <IssueRow key={`${i.fullName}#${i.number}`} i={i} tone="ui-st-open" />),
        },
        {
          key: "mine",
          title: t("work.pulls"),
          count: <span>{mine.data?.totalCount}</span>,
          pending: mine.isPending,
          error: mine.isError,
          items: pulls.slice(0, nPull).map((i) => <IssueRow key={`${i.fullName}#${i.number}`} i={i} tone="ui-st-open" />),
        },
      ]}
      footer={<Foot><Link to="/todo">{t("work.all")}</Link></Foot>}
    />
  );
}

/** The instance endpoints are admin only: they are read from here and nowhere else. */
function WatchAdmin({ brief }: { brief: Brief }) {
  const t = useT("home");
  const runners = useRunners({ kind: "instance" });
  const storage = useStorageStatus();
  const list = runners.data ?? [];
  const online = list.filter((r) => r.online).length;
  const running = list.reduce((n, r) => n + r.running, 0);
  const slots = list.filter((r) => r.online).reduce((n, r) => n + r.capacity, 0);
  const warnings = storage.data?.warnings.length ?? 0;
  const used = storage.data?.policies.reduce((n, p) => n + p.bytes, 0);
  const instance = (
    <div className="hp-x">
      <div className="hp-sub">
        <h3>{t("instance.title")}</h3>
        <Link to="/admin">{t("instance.admin")}</Link>
      </div>
      <ul className="hp-meters">
        {runners.isError && <li className="hp-note" role="alert">{t("instance.runnersError")}</li>}
        {runners.data && (
          <>
            <Meter label={t("instance.runners")} value={online} detail={t("instance.of", { total: list.length })} share={list.length ? online / list.length : 0} ok />
            <Meter label={t("instance.jobs")} value={running} detail={slots > 0 ? t("instance.slots", { total: slots }) : ""} share={slots > 0 ? running / slots : undefined} />
          </>
        )}
        {storage.isError && <li className="hp-note" role="alert">{t("instance.storageError")}</li>}
        {used !== undefined && (
          <Meter
            label={t("instance.storage")}
            value={formatBytes(used)}
            detail={t("instance.used")}
            chip={warnings > 0 && <span className="ui-chip ui-chip-warn">{t(warnings === 1 ? "instance.warnings.one" : "instance.warnings.other", { count: warnings })}</span>}
          />
        )}
      </ul>
    </div>
  );
  return <WatchColumn brief={brief} extra={instance} warnings={warnings} />;
}

function Meter({ label, value, detail, share, ok, chip }: { label: string; value: ReactNode; detail: string; share?: number; ok?: boolean; chip?: ReactNode }) {
  return (
    <li>
      <div className="hp-ml">
        <span>{label} {chip}</span>
        <span><b>{value}</b> {detail}</span>
      </div>
      {share !== undefined && (
        <div className={ok ? "hp-bar hp-bar-ok" : "hp-bar"} aria-hidden="true">
          <i style={{ width: `${Math.min(1, share) * 100}%` }} />
        </div>
      )}
    </li>
  );
}

function WatchColumn({ brief, extra, warnings = 0 }: { brief: Brief; extra?: ReactNode; warnings?: number }) {
  const t = useT("home");
  const { runs, failed } = brief;
  const latest = failed[0];
  const items = failed.slice(0, extra ? 2 : rows).map((r) => (
    <a key={r.id} href={r.url} className="hp-r">
      <Icon name="x" className="ui-st-fail" />
      <span className="hp-m">
        <span className="hp-ttl">{r.title || r.workflowName}</span>
        <span className="hp-sm">{r.fullName}, {r.workflowName} #{r.runNumber} · <code>{r.branch}</code></span>
      </span>
      <span className="ui-tm"><ShortWhen iso={r.updatedAt} /></span>
    </a>
  ));
  return (
    <Column
      id="hp-eye"
      icon="eye"
      tone="ui-st-warn"
      title={t("eye.title")}
      count={runs.data ? failed.length + warnings : undefined}
      empty={t("eye.empty")}
      groups={[{ key: "runs", title: t("eye.runs"), pending: runs.isPending, error: runs.isError, items }]}
      extra={extra}
      footer={latest && (
        <Foot>
          <Link to="/$owner/$name/actions" params={{ owner: latest.owner, name: latest.repo }} search={{ status: "failure" }}>
            {t("eye.all", { repo: latest.fullName })}
          </Link>
        </Foot>
      )}
    />
  );
}
