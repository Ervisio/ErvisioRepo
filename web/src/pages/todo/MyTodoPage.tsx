import { Link } from "@tanstack/react-router";
import { isLate, localDay, statusOf, useMyTodos, useTodoWrite, type MyTodo, type TodoScope } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Icon, Page } from "../../ui/index.ts";
import { useQuickTodo } from "../../ui/shell/QuickTodo.tsx";
import { When } from "../code/common.tsx";
import { Assignee, DueText, RowMarks, TodoCheck } from "./bits.tsx";

export type MyTodoTab = "late" | "done";
const tabs = ["open", "late", "done"] as const;

const scopeOf = (row: MyTodo): TodoScope =>
  row.board.kind === "org" ? { org: row.board.name } : { owner: row.board.owner ?? "", name: row.board.name };

/** My ToDo: what is assigned to me (and what I wrote for nobody) across the lists I can open, by list. */
export function MyTodoPage({ tab }: { tab?: MyTodoTab }) {
  const t = useT("todo");
  const quick = useQuickTodo();
  const current = tab ?? "open";
  const open = useMyTodos("open");
  const done = useMyTodos("done", current === "done");
  const write = useTodoWrite();
  const today = localDay();
  const list = current === "done" ? done : open;
  const rows = (list.data?.items ?? []).filter((row) => current !== "late" || isLate(row.item, today));
  const count = {
    open: open.data?.openCount,
    late: open.data?.items.filter((row) => isLate(row.item, today)).length,
    done: open.data?.doneCount,
  };
  // The server sorts by due day: a list comes where its first item falls.
  const groups = new Map<string, MyTodo[]>();
  for (const row of rows) groups.set(row.board.fullName, [...(groups.get(row.board.fullName) ?? []), row]);
  const pending = write.update.isPending ? write.update.variables?.id : undefined;

  return (
    <Page section="issue" title={t("mine.title")}>
      <div className="td-page td-mine" data-list=".td-ttl">
        <div className="ui-tools">
          <nav className="ui-seg" aria-label={t("filters.label")}>
            {tabs.map((f) => (
              <Link key={f} to="/todo" search={{ tab: f === "open" ? undefined : f }} replace className={f === "late" && !!count.late ? "ui-segi td-tab-late" : "ui-segi"} aria-current={current === f ? "page" : undefined}>
                {t(`mine.${f}`)}
                {count[f] !== undefined && <span className="td-tab-n">{count[f]}</span>}
              </Link>
            ))}
          </nav>
          <span className="ui-grow" />
          {quick && <Button variant="primary" icon="plus" className="td-new" aria-label={t("new")} aria-keyshortcuts="N" onClick={quick.open}><span>{t("new")}</span></Button>}
        </div>
        {write.update.isError && <p className="td-err" role="alert">{t("failed")}</p>}
        {list.isPending ? (
          <p role="status" className="ui-note">{t("loading")}</p>
        ) : list.isError ? (
          <EmptyState icon="alert" title={t("failed")} />
        ) : !rows.length ? (
          <EmptyState icon="todo" title={t(`mine.none.${current}`)} description={current === "open" ? t("mine.noneBody") : undefined} />
        ) : (
          [...groups].map(([fullName, items]) => {
            const first = items[0]?.board;
            return (
              <section key={fullName} className="td-g" aria-label={fullName}>
                <div className="td-gh">
                  {first?.kind === "repo" && first.owner ? (
                    <Link to="/$owner/$name/todo" params={{ owner: first.owner, name: first.name }} className="td-board">
                      <Icon name="book" />
                      {fullName}
                    </Link>
                  ) : (
                    <Link to="/orgs/$org" params={{ org: first?.name ?? "" }} className="td-board">
                      <Icon name="users" />
                      {fullName}
                    </Link>
                  )}
                  <span className="td-n">{items.length}</span>
                </div>
                <ul className="ui-rows td-grp">
                  {items.map((row) => (
                    <MyRow
                      key={`${fullName}/${row.item.id}`}
                      row={row}
                      busy={pending === row.item.id}
                      onToggle={() => write.update.mutate({
                        scope: scopeOf(row),
                        id: row.item.id,
                        patch: { status: statusOf(row.item) === "done" ? "todo" : "done" },
                      })}
                    />
                  ))}
                </ul>
              </section>
            );
          })
        )}
      </div>
    </Page>
  );
}

function MyRow({ row, busy, onToggle }: { row: MyTodo; busy: boolean; onToggle: () => void }) {
  const { board, item, category } = row;
  const done = statusOf(item) === "done";
  return (
    <li className="ui-rw td-li">
      <div className={done ? "td-row td-done" : "td-row"}>
        <TodoCheck item={item} disabled={busy} onToggle={onToggle} />
        <span className="td-m">
          {board.kind === "repo" && board.owner ? (
            <Link className="td-ttl" to="/$owner/$name/todo" params={{ owner: board.owner, name: board.name }} search={{ item: item.id }}>{item.title}</Link>
          ) : (
            <Link className="td-ttl" to="/orgs/$org" params={{ org: board.name }}>{item.title}</Link>
          )}
          <RowMarks item={item} />
          {category && <span className="td-cat td-cat-none td-cat-s">{category.name}</span>}
        </span>
        {item.due ? <DueText item={item} /> : <span className="td-due">{item.createdAt && <When iso={item.createdAt} />}</span>}
        {item.assignee && <Assignee user={item.assignee} />}
      </div>
    </li>
  );
}
