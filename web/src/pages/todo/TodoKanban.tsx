import { useState, type FormEvent } from "react";
import { statusOf, statuses, type TodoItem, type TodoStatus } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, MenuItem } from "../../ui/index.ts";
import { When } from "../code/common.tsx";
import { Assignee, DueText } from "./bits.tsx";
import { placeItem, swap, withStatus } from "./board.ts";
import { DetailDialog, RowMenu, useDrag, type BoardApi, type BoardDialogs } from "./TodoList.tsx";

type LoadedBoard = BoardApi & { board: NonNullable<BoardApi["board"]> };

/**
 * Kanban (round 033 B "colonne"): To do, In progress, Done. Compact cards (title, then due / flag / avatar).
 * Dragging between columns changes the status, inside a column it reorders; the card menu does both by keyboard.
 */
export function TodoKanban({ api, items, open, onOpen, dialogs, categoryId }: {
  api: LoadedBoard;
  items: TodoItem[];
  open: string | undefined;
  onOpen: (id: string | undefined) => void;
  dialogs: BoardDialogs;
  categoryId?: string;
}) {
  const t = useT("todo");
  const board = api.board;
  const [adding, setAdding] = useState<TodoStatus>();
  const drag = useDrag((id, target, zone) => {
    const anchor = board.items.find((row) => row.id === (target.before ?? target.after));
    const status = (anchor ? statusOf(anchor) : zone) as TodoStatus | undefined;
    if (!status) return;
    void api.put({ ...board, items: placeItem(board.items, id, target, (item) => withStatus(item, status)) });
  });
  const moveTo = (item: TodoItem, status: TodoStatus) => {
    const last = board.items.filter((row) => statusOf(row) === status).at(-1);
    void api.put({ ...board, items: placeItem(board.items, item.id, last ? { after: last.id } : {}, (row) => withStatus(row, status)) });
  };
  const openItem = items.find((item) => item.id === open);
  return (
    <div className="td-kb">
      {statuses.map((status) => {
        const cards = items.filter((item) => statusOf(item) === status);
        const title = t(`status.${status}`);
        return (
          <section key={status} className="td-kc" aria-label={title}>
            <div className="td-kh">
              <h3>{title}</h3>
              <span className="td-n">{cards.length}</span>
              {status !== "done" && (
                <button type="button" className="td-more td-kplus" aria-label={t("addTo", { column: title })} title={t("addTo", { column: title })} onClick={() => setAdding(status)}>
                  <Icon name="plus" />
                </button>
              )}
            </div>
            <ul className={drag.zone === status ? "td-kl td-zone" : "td-kl"} {...drag.area(status, cards.at(-1)?.id)}>
              {cards.map((item, index) => (
                <li key={item.id} className={status === "done" ? "td-kd td-done" : "td-kd"} data-item={item.id} data-drop={drag.over?.id === item.id ? drag.over.side : undefined} data-lift={drag.dragging === item.id || undefined} {...drag.item(item.id)}>
                  <button type="button" className="td-kt" aria-haspopup="dialog" onClick={() => onOpen(item.id)}>{item.title}</button>
                  <span className="td-km">
                    {status === "done" && item.completedAt ? <When iso={item.completedAt} /> : <DueText item={item} />}
                    <span className="td-kr">
                      {item.priority === "high" && (
                        <span className="td-flag" role="img" aria-label={t("priority.high")} title={t("priority.high")}><Icon name="flag" /></span>
                      )}
                      <Assignee user={item.assignee} />
                    </span>
                  </span>
                  <RowMenu
                    item={item}
                    disabled={api.busy}
                    canUp={index > 0}
                    canDown={index < cards.length - 1}
                    onMove={(direction) => void api.put({ ...board, items: swap(board.items, item, cards[index + direction]) })}
                    dialogs={dialogs}
                    extra={statuses.filter((s) => s !== status).map((s) => (
                      <MenuItem key={s} onSelect={() => moveTo(item, s)}>{t("moveTo", { column: t(`status.${s}`) })}</MenuItem>
                    ))}
                  />
                </li>
              ))}
              {drag.dragging && drag.zone === status && !cards.length && <li className="td-kd td-kdrop" aria-hidden="true">{t("dropHere")}</li>}
            </ul>
            {adding === status && <ColumnAdd status={status} api={api} categoryId={categoryId} onDone={() => setAdding(undefined)} />}
          </section>
        );
      })}
      {openItem && <DetailDialog api={api} item={openItem} onClose={() => onOpen(undefined)} />}
    </div>
  );
}

function ColumnAdd({ status, api, categoryId, onDone }: { status: TodoStatus; api: LoadedBoard; categoryId?: string; onDone: () => void }) {
  const t = useT("todo");
  const [title, setTitle] = useState("");
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!title.trim() || api.busy) return;
    if (await api.add({ title: title.trim(), status, categoryId })) setTitle("");
  }
  return (
    <form className="td-kadd" onSubmit={submit} onKeyDown={(event) => { if (event.key === "Escape") onDone(); }}>
      <input
        aria-label={t("addTo", { column: t(`status.${status}`) })}
        placeholder={t("addPlaceholder")}
        value={title}
        maxLength={240}
        autoFocus
        onChange={(event) => setTitle(event.target.value)}
        onBlur={() => { if (!title.trim()) onDone(); }}
      />
    </form>
  );
}
