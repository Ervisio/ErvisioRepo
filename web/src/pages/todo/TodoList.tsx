import { useId, useState, type DragEvent, type FormEvent, type KeyboardEvent, type ReactNode, type Ref } from "react";
import { ApiError } from "../../api/http.ts";
import { useSession } from "../../api/identity.ts";
import {
  maxCategories, maxItems, newTodoId, statusOf, todoAccessDenied, useTodo, useTodoPeople,
  type TodoBoard, type TodoCategory, type TodoItem, type TodoItemCreate, type TodoItemPatch, type TodoScope,
} from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose, Icon, Input, Menu, MenuItem, MenuSeparator } from "../../ui/index.ts";
import { Assignee, CategoryName, DueText, QuickHints, RowMarks, TodoCheck } from "./bits.tsx";
import { groupItems, placeItem, removeCategory, removeItem, swap, uncategorized, type Direction, type Group } from "./board.ts";
import { parseQuick } from "./parse.ts";
import { TodoDetail } from "./TodoDetail.tsx";

/** One shared list as the pages use it: the data, the save state and the write actions. */
export function useBoard(scope: TodoScope) {
  const t = useT("todo");
  const session = useSession();
  const me = session.data?.username;
  const { query, save, update, create, preference } = useTodo(scope, me);
  const busy = save.isPending || update.isPending || create.isPending;
  const error = save.error ?? update.error ?? create.error ?? preference.error;
  const message = !error ? undefined
    : error instanceof ApiError && error.status === 409 ? t("conflict")
    : error instanceof ApiError && error.status === 400 ? t("invalid")
    : t("failed");
  const reset = () => { save.reset(); update.reset(); create.reset(); preference.reset(); };
  const run = async (write: () => Promise<unknown>) => {
    reset();
    try {
      await write();
      return true;
    } catch {
      return false;
    }
  };
  return {
    scope,
    me,
    query,
    board: query.data?.board,
    collapsed: query.data?.collapsed ?? false,
    denied: todoAccessDenied(query.error),
    busy,
    message,
    reset,
    put: (next: TodoBoard) => run(() => save.mutateAsync(next)),
    patch: (item: TodoItem, patch: TodoItemPatch) => run(() => update.mutateAsync({ id: item.id, patch })),
    add: (item: TodoItemCreate) => run(() => create.mutateAsync(item)),
    toggle: (item: TodoItem) => run(() => update.mutateAsync({ id: item.id, patch: { status: statusOf(item) === "done" ? "todo" : "done" } })),
    collapse: (collapsed: boolean) => run(() => preference.mutateAsync(collapsed)),
  };
}

export type BoardApi = ReturnType<typeof useBoard>;
type LoadedBoard = BoardApi & { board: TodoBoard };

/* ---------- Quick add line ---------- */

/** "Add a ToDo…": Enter saves; `@user`, `!high` and a day in the text fill the other fields. */
export function AddLine({ api, inputRef, defaults, shortcut, placeholder }: {
  api: LoadedBoard;
  inputRef?: Ref<HTMLInputElement>;
  defaults?: Partial<TodoItemCreate>;
  /** Shows the N hint (the page takes the shortcut). */
  shortcut?: boolean;
  placeholder?: string;
}) {
  const t = useT("todo");
  const hintId = useId();
  const [text, setText] = useState("");
  const people = useTodoPeople(api.scope, text.includes("@"));
  const parsed = parseQuick(text, people.data);
  const full = api.board.items.length >= maxItems;
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!parsed.title || api.busy || full) return;
    const ok = await api.add({
      status: "todo",
      ...defaults,
      title: parsed.title,
      ...(parsed.assignee && { assigneeId: parsed.assignee.id }),
      ...(parsed.due && { due: parsed.due }),
      ...(parsed.priority && { priority: parsed.priority }),
    });
    if (ok) setText("");
  }
  return (
    <form className="td-add" onSubmit={submit}>
      <Icon name="plus" />
      <input
        ref={inputRef}
        aria-label={t("addLabel")}
        aria-describedby={hintId}
        aria-keyshortcuts={shortcut ? "N" : undefined}
        placeholder={full ? t("itemLimit", { max: maxItems }) : placeholder ?? t("addPlaceholder")}
        value={text}
        maxLength={300}
        disabled={full}
        enterKeyHint="done"
        onChange={(event) => setText(event.target.value)}
        onKeyDown={(event) => {
          if (event.key === "Escape" && text) {
            event.stopPropagation();
            setText("");
          }
        }}
      />
      <QuickHints id={hintId} parsed={parsed} />
      {shortcut && !text && <kbd className="td-kbd" aria-hidden="true">N</kbd>}
    </form>
  );
}

/* ---------- Names and deletions (dialogs) ---------- */

export type NameEdit = { kind: "item"; item: TodoItem } | { kind: "category"; category?: TodoCategory };
export type Deletion = { kind: "item" | "category"; id: string; name: string };

/** Rename an item or a category, or name a new category. */
export function NameDialog({ api, edit, onClose }: { api: LoadedBoard; edit: NameEdit; onClose: () => void }) {
  const t = useT("todo");
  const formId = useId();
  const [name, setName] = useState(edit.kind === "item" ? edit.item.title : edit.category?.name ?? "");
  const board = api.board;
  const full = edit.kind === "category" && !edit.category && board.categories.length >= maxCategories;
  const canSave = !!name.trim() && !api.busy && !full;
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!canSave) return;
    let ok: boolean;
    if (edit.kind === "item") {
      ok = await api.patch(edit.item, { title: name.trim() });
    } else {
      const row = { id: edit.category?.id ?? newTodoId(), name: name.trim() };
      ok = await api.put({
        ...board,
        categories: edit.category ? board.categories.map((c) => (c.id === row.id ? row : c)) : [...board.categories, row],
      });
    }
    if (ok) onClose();
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => { if (!open) onClose(); }}
      title={t(edit.kind === "item" ? "rename" : edit.category ? "renameCategory" : "newCategory")}
      className="td-dialog"
      footer={<>
        <DialogClose asChild><Button disabled={api.busy}>{t("cancel")}</Button></DialogClose>
        <Button type="submit" form={formId} variant="primary" disabled={!canSave}>{t("save")}</Button>
      </>}
    >
      <form className="td-form" id={formId} onSubmit={submit}>
        <Input
          label={t(edit.kind === "item" ? "itemTitle" : "categoryName")}
          placeholder={edit.kind === "category" ? t("categoryPlaceholder") : undefined}
          value={name}
          maxLength={edit.kind === "item" ? 240 : 80}
          autoFocus
          onChange={(event) => setName(event.target.value)}
        />
        {full && <p className="td-note">{t("categoryLimit", { max: maxCategories })}</p>}
        {api.message && <p className="td-err" role="alert">{api.message}</p>}
      </form>
    </Dialog>
  );
}

export function DeleteDialog({ api, target, onClose }: { api: LoadedBoard; target: Deletion; onClose: () => void }) {
  const t = useT("todo");
  return (
    <Dialog
      open
      onOpenChange={(open) => { if (!open && !api.busy) onClose(); }}
      title={t(target.kind === "item" ? "deleteItem" : "deleteCategory")}
      description={t(target.kind === "item" ? "deleteItemHint" : "deleteCategoryHint", { name: target.name })}
      footer={<>
        <DialogClose asChild><Button disabled={api.busy}>{t("cancel")}</Button></DialogClose>
        <Button variant="danger" disabled={api.busy} onClick={async () => {
          const next = target.kind === "item" ? removeItem(api.board, target.id) : removeCategory(api.board, target.id);
          if (await api.put(next)) onClose();
        }}>{t("delete")}</Button>
      </>}
    >
      {api.message && <p className="td-err" role="alert">{api.message}</p>}
    </Dialog>
  );
}

/** Dialog state shared by the list, the Kanban and the organization panel. */
export function useBoardDialogs(api: BoardApi) {
  const [name, setName] = useState<NameEdit>();
  const [deletion, setDeletion] = useState<Deletion>();
  const node = api.board && (
    <>
      {name && <NameDialog api={api as LoadedBoard} edit={name} onClose={() => setName(undefined)} />}
      {deletion && <DeleteDialog api={api as LoadedBoard} target={deletion} onClose={() => setDeletion(undefined)} />}
    </>
  );
  return {
    node,
    rename: (item: TodoItem) => { api.reset(); setName({ kind: "item", item }); },
    nameCategory: (category?: TodoCategory) => { api.reset(); setName({ kind: "category", category }); },
    remove: (target: Deletion) => { api.reset(); setDeletion(target); },
  };
}
export type BoardDialogs = ReturnType<typeof useBoardDialogs>;

/* ---------- Menus ---------- */

export function RowMenu({ item, disabled, canUp, canDown, onMove, dialogs, extra }: {
  item: TodoItem; disabled: boolean; canUp: boolean; canDown: boolean;
  onMove: (direction: Direction) => void; dialogs: BoardDialogs; extra?: ReactNode;
}) {
  const t = useT("todo");
  const label = t("options", { name: item.title });
  return (
    <Menu align="end" label={label} trigger={<button type="button" className="td-more" aria-label={label} title={label} disabled={disabled}><Icon name="dots" /></button>}>
      <MenuItem icon="edit" onSelect={() => dialogs.rename(item)}>{t("rename")}</MenuItem>
      {extra}
      {canUp && <MenuItem onSelect={() => onMove(-1)}>{t("moveUp")}</MenuItem>}
      {canDown && <MenuItem onSelect={() => onMove(1)}>{t("moveDown")}</MenuItem>}
      <MenuSeparator />
      <MenuItem icon="trash" danger onSelect={() => dialogs.remove({ kind: "item", id: item.id, name: item.title })}>{t("delete")}</MenuItem>
    </Menu>
  );
}

function CategoryMenu({ api, category, index, dialogs }: { api: LoadedBoard; category: TodoCategory; index: number; dialogs: BoardDialogs }) {
  const t = useT("todo");
  const label = t("options", { name: category.name });
  const cats = api.board.categories;
  const move = (direction: Direction) => void api.put({ ...api.board, categories: swap(cats, category, cats[index + direction]) });
  return (
    <Menu align="end" label={label} trigger={<button type="button" className="td-more" aria-label={label} title={label} disabled={api.busy}><Icon name="dots" /></button>}>
      <MenuItem icon="edit" onSelect={() => dialogs.nameCategory(category)}>{t("renameCategory")}</MenuItem>
      {index > 0 && <MenuItem onSelect={() => move(-1)}>{t("moveUp")}</MenuItem>}
      {index < cats.length - 1 && <MenuItem onSelect={() => move(1)}>{t("moveDown")}</MenuItem>}
      <MenuSeparator />
      <MenuItem icon="trash" danger onSelect={() => dialogs.remove({ kind: "category", id: category.id, name: category.name })}>{t("deleteCategory")}</MenuItem>
    </Menu>
  );
}

/* ---------- Drag and drop (HTML5), shared by rows and cards ---------- */

export type Drop = { id: string; side: "before" | "after" };
const dragType = "application/x-ervisio-todo";

export function useDrag(onDrop: (id: string, target: { before?: string; after?: string }, zone?: string) => void) {
  const [dragging, setDragging] = useState<string>();
  const [over, setOver] = useState<Drop>();
  const [zone, setZone] = useState<string>();
  const clear = () => { setDragging(undefined); setOver(undefined); setZone(undefined); };
  return {
    dragging,
    over,
    zone,
    item: (id: string) => ({
      draggable: true,
      onDragStart: (event: DragEvent) => {
        event.dataTransfer.setData(dragType, id);
        event.dataTransfer.effectAllowed = "move";
        setDragging(id);
      },
      onDragEnd: clear,
      onDragOver: (event: DragEvent<HTMLElement>) => {
        if (!dragging || dragging === id) return;
        event.preventDefault();
        event.stopPropagation();
        const box = event.currentTarget.getBoundingClientRect();
        const side = event.clientY < box.top + box.height / 2 ? "before" : "after";
        if (over?.id !== id || over.side !== side) setOver({ id, side });
      },
      onDrop: (event: DragEvent) => {
        event.preventDefault();
        event.stopPropagation();
        const moved = event.dataTransfer.getData(dragType) || dragging;
        if (moved && over && moved !== over.id) onDrop(moved, over.side === "before" ? { before: over.id } : { after: over.id }, zone);
        clear();
      },
    }),
    /** A group or column: dropping on its empty part puts the item at its end. */
    area: (key: string, last: string | undefined) => ({
      onDragOver: (event: DragEvent) => {
        if (!dragging) return;
        event.preventDefault();
        if (zone !== key) setZone(key);
        // Over the empty part (rows stop their own events): the drop goes to the end, not beside a row seen before.
        if (over) setOver(undefined);
      },
      onDragLeave: (event: DragEvent<HTMLElement>) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setZone(undefined);
      },
      onDrop: (event: DragEvent) => {
        event.preventDefault();
        const moved = event.dataTransfer.getData(dragType) || dragging;
        if (moved) onDrop(moved, over ? (over.side === "before" ? { before: over.id } : { after: over.id }) : last ? { after: last } : {}, key);
        clear();
      },
    }),
  };
}

/* ---------- Rows ---------- */

export function TodoRow({ api, item, open, onOpen, canUp, canDown, onMove, dialogs, drag, drop, detail = "inline" }: {
  api: LoadedBoard;
  item: TodoItem;
  open: boolean;
  onOpen: (id: string | undefined) => void;
  canUp: boolean;
  canDown: boolean;
  onMove: (direction: Direction) => void;
  dialogs: BoardDialogs;
  drag?: ReturnType<ReturnType<typeof useDrag>["item"]>;
  drop?: Drop["side"];
  /** "dialog" in narrow places (organization panel). */
  detail?: "inline" | "dialog";
}) {
  const detailId = useId();
  const status = statusOf(item);
  const close = () => onOpen(undefined);
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key === "Escape" && open && detail === "inline" && event.currentTarget.contains(event.target as Node)) {
      event.stopPropagation();
      close();
      document.getElementById(`${detailId}-t`)?.focus();
    }
  };
  return (
    <li className="td-li" data-item={item.id} onKeyDown={onKeyDown}>
      <div className={`td-row${status === "done" ? " td-done" : ""}${open && detail === "inline" ? " td-sel" : ""}`} data-drop={drop} {...drag}>
        <TodoCheck item={item} disabled={api.busy} onToggle={() => void api.toggle(item)} />
        <span className="td-m">
          <button
            type="button"
            id={`${detailId}-t`}
            className="td-ttl"
            aria-expanded={open}
            aria-controls={open && detail === "inline" ? detailId : undefined}
            onClick={() => onOpen(open ? undefined : item.id)}
          >
            {item.title}
          </button>
          <RowMarks item={item} />
        </span>
        <DueText item={item} />
        <Assignee user={item.assignee} />
        <RowMenu item={item} disabled={api.busy} canUp={canUp} canDown={canDown} onMove={onMove} dialogs={dialogs} />
      </div>
      {open && detail === "inline" && <TodoDetail id={detailId} api={api} item={item} onClose={() => { close(); document.getElementById(`${detailId}-t`)?.focus(); }} />}
      {open && detail === "dialog" && <DetailDialog api={api} item={item} onClose={close} />}
    </li>
  );
}

/** The detail in a dialog: Kanban cards and the organization panel. */
export function DetailDialog({ api, item, onClose }: { api: LoadedBoard; item: TodoItem; onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(open) => { if (!open) onClose(); }} title={item.title} className="td-dialog td-dialog-detail">
      <TodoDetail api={api} item={item} onClose={onClose} inDialog />
    </Dialog>
  );
}

/** Category groups in surface boxes. Items move inside their group with the row menu, or anywhere by dragging. */
export function TodoGroups({ api, items, open, onOpen, dialogs, detail, categoryMenus = true }: {
  api: LoadedBoard;
  items: TodoItem[];
  open: string | undefined;
  onOpen: (id: string | undefined) => void;
  dialogs: BoardDialogs;
  detail?: "inline" | "dialog";
  categoryMenus?: boolean;
}) {
  const t = useT("todo");
  const board = api.board;
  const drag = useDrag((id, target, zone) => {
    const anchor = board.items.find((row) => row.id === (target.before ?? target.after));
    // Dropped on a row: take its category. Dropped on a group: take the group's.
    const categoryId = anchor ? anchor.categoryId : zone === uncategorized ? undefined : zone;
    void api.put({ ...board, items: placeItem(board.items, id, target, (item) => ({ ...item, categoryId })) });
  });
  const groups: Group[] = groupItems(board, items);
  return (
    <>
      {groups.map((group) => {
        const title = group.category?.name ?? t("uncategorized");
        return (
          <section key={group.key} className="td-g" aria-label={title}>
            <div className="td-gh">
              <CategoryName name={title} index={group.index} />
              <span className="td-n">{group.items.length}</span>
              {categoryMenus && group.category && group.index !== undefined && (
                <CategoryMenu api={api} category={group.category} index={group.index} dialogs={dialogs} />
              )}
            </div>
            <ul className={drag.zone === group.key ? "td-grp td-zone" : "td-grp"} {...drag.area(group.key, group.items.at(-1)?.id)}>
              {group.items.map((item, index) => (
                <TodoRow
                  key={item.id}
                  api={api}
                  item={item}
                  open={open === item.id}
                  onOpen={onOpen}
                  canUp={index > 0}
                  canDown={index < group.items.length - 1}
                  onMove={(direction) => void api.put({ ...board, items: swap(board.items, item, group.items[index + direction]) })}
                  dialogs={dialogs}
                  drag={drag.item(item.id)}
                  drop={drag.over?.id === item.id ? drag.over.side : undefined}
                  detail={detail}
                />
              ))}
            </ul>
          </section>
        );
      })}
    </>
  );
}
