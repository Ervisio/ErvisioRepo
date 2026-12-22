import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useMemo, useRef, useState } from "react";
import { useSession } from "../../api/identity.ts";
import { localDay, statusOf, type TodoItem } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Icon, Menu, MenuItem, MenuRadioGroup, MenuRadioItem, MenuSeparator, SidePanel } from "../../ui/index.ts";
import { useClaimQuickTodo } from "../../ui/shell/QuickTodo.tsx";
import { RepoFrame } from "../code/common.tsx";
import { CategoryName } from "./bits.tsx";
import { counts, filters, inCategory, matches, uncategorized, type Filter } from "./board.ts";
import { TodoKanban } from "./TodoKanban.tsx";
import { TodoDetail } from "./TodoDetail.tsx";
import { AddLine, TodoGroups, useBoard, useBoardDialogs, type BoardApi } from "./TodoList.tsx";

export type TodoSearch = { view?: "board"; tab?: Exclude<Filter, "open">; cat?: string; item?: string };

/** Repository ToDo tab (round 033 B "solo l'essenziale"): list or Kanban of the shared list of the repository. */
export function TodoPage({ owner, name, search }: { owner: string; name: string; search: TodoSearch }) {
  return (
    <RepoFrame owner={owner} name={name} tab="todo" section="issue">
      {() => <RepoTodo key={`${owner}/${name}`} owner={owner} name={name} search={search} />}
    </RepoFrame>
  );
}

/** In Kanban the columns already split by status: "Open" shows every card, "Mine" includes done ones. */
function inKanban(item: TodoItem, filter: Filter, me: string | undefined, today: string) {
  if (filter === "open") return true;
  if (filter === "mine") return !!me && item.assignee?.username === me;
  return matches(item, filter, me, today);
}

function RepoTodo({ owner, name, search }: { owner: string; name: string; search: TodoSearch }) {
  const t = useT("todo");
  const navigate = useNavigate();
  const myId = useSession().data?.id;
  const scope = useMemo(() => ({ owner, name }), [owner, name]);
  const api = useBoard(scope);
  const dialogs = useBoardDialogs(api);
  const addRef = useRef<HTMLInputElement>(null);
  const [showDone, setShowDone] = useState(false);
  const scrolled = useRef(false);
  const focusAdd = () => {
    addRef.current?.focus();
    addRef.current?.scrollIntoView({ block: "nearest" });
  };
  useClaimQuickTodo(focusAdd);
  // Opened from a link (My ToDo, a notification): bring the item into view once.
  useEffect(() => {
    if (scrolled.current || !search.item || !api.board) return;
    scrolled.current = true;
    document.querySelector(`[data-item="${CSS.escape(search.item)}"]`)?.scrollIntoView({ block: "center" });
  }, [search.item, api.board]);

  const go = (next: Partial<TodoSearch>) =>
    void navigate({ to: "/$owner/$name/todo", params: { owner, name }, search: { ...search, ...next }, replace: true });

  if (api.denied) return <EmptyState icon="lock" title={t("denied.title")} description={t("denied.body")} />;
  if (api.query.isError) return <EmptyState icon="alert" title={t("failed")} />;
  if (!api.board) return <p role="status" className="ui-note">{t("loading")}</p>;

  const loaded = api as BoardApi & { board: NonNullable<BoardApi["board"]> };
  const board = loaded.board;
  const view = search.view === "board" ? "board" : "list";
  const filter: Filter = search.tab ?? "open";
  const category = search.cat && (search.cat === uncategorized || board.categories.some((c) => c.id === search.cat)) ? search.cat : undefined;
  const realCategory = category && category !== uncategorized ? category : undefined;
  const today = localDay();
  const scoped = board.items.filter((item) => inCategory(item, category));
  const n = counts(scoped, api.me, today);
  const openItem = board.items.find((item) => item.id === search.item);
  const onOpen = (id: string | undefined) => go({ item: id });
  const shown = scoped.filter((item) => (view === "board" ? inKanban(item, filter, api.me, today) : matches(item, filter, api.me, today)));
  const done = filter === "open" && view === "list" ? scoped.filter((item) => statusOf(item) === "done") : [];
  const doneOpen = showDone || (!!openItem && statusOf(openItem) === "done");
  const categoryLabel = category === uncategorized ? t("uncategorized") : board.categories.find((c) => c.id === category)?.name ?? t("categories.all");

  return (
    <div className="td-page" data-list=".td-ttl">
      <div className="ui-tools">
        <nav className="ui-seg" aria-label={t("filters.label")}>
          {filters.map((f) => (
            <Link
              key={f}
              to="/$owner/$name/todo"
              params={{ owner, name }}
              search={{ ...search, tab: f === "open" ? undefined : f, item: undefined }}
              replace
              className={f === "late" && n.late > 0 ? "ui-segi td-tab-late" : "ui-segi"}
              aria-current={filter === f ? "page" : undefined}
            >
              {t(`filters.${f}`)}
              <span className="td-tab-n">{n[f]}</span>
            </Link>
          ))}
        </nav>
        <Menu
          label={t("categories.label")}
          trigger={
            <Button variant="ghost" aria-label={`${t("categories.label")}: ${categoryLabel}`}>
              {categoryLabel}
              <Icon name="down" />
            </Button>
          }
        >
          <MenuRadioGroup value={category ?? ""} onValueChange={(value) => go({ cat: value || undefined })} label={t("categories.label")}>
            <MenuRadioItem value="">{t("categories.all")}</MenuRadioItem>
            {board.categories.map((c, index) => (
              <MenuRadioItem key={c.id} value={c.id}><CategoryName name={c.name} index={index} /></MenuRadioItem>
            ))}
            <MenuRadioItem value={uncategorized}>{t("uncategorized")}</MenuRadioItem>
          </MenuRadioGroup>
          <MenuSeparator />
          <MenuItem icon="plus" onSelect={() => dialogs.nameCategory()}>{t("newCategoryDots")}</MenuItem>
        </Menu>
        <span className="ui-grow" />
        <div className="ui-seg" role="group" aria-label={t("view.label")}>
          <button type="button" className="ui-segi" aria-pressed={view === "list"} aria-label={t("view.list")} title={t("view.list")} onClick={() => go({ view: undefined })}>
            <Icon name="list" />
            <span className="cx-lbl">{t("view.list")}</span>
          </button>
          <button type="button" className="ui-segi" aria-pressed={view === "board"} aria-label={t("view.board")} title={t("view.board")} onClick={() => go({ view: "board", item: undefined })}>
            <Icon name="board" />
            <span className="cx-lbl">{t("view.board")}</span>
          </button>
        </div>
        <Button variant="primary" icon="plus" className="td-new" aria-label={t("new")} aria-keyshortcuts="N" onClick={focusAdd}>
          <span>{t("new")}</span>
        </Button>
      </div>

      <AddLine
        api={loaded}
        inputRef={addRef}
        shortcut
        defaults={{ categoryId: realCategory, assigneeId: filter === "mine" ? myId : undefined }}
      />
      {api.message && <p className="td-err" role="alert">{api.message}</p>}

      {!board.items.length ? (
        <EmptyState icon="todo" title={t("empty.title")} description={t(view === "board" ? "empty.board" : "empty.body")} />
      ) : view === "board" ? (
        <TodoKanban api={loaded} items={shown} open={search.item} onOpen={onOpen} dialogs={dialogs} categoryId={realCategory} />
      ) : (
        <div className="ui-sd" data-open={openItem ? "" : undefined}>
        <div aria-busy={api.busy}>
          {shown.length ? (
            <TodoGroups api={loaded} items={shown} open={search.item} onOpen={onOpen} dialogs={dialogs} detail="panel" />
          ) : (
            <p className="td-none">{t(`none.${filter}`)}</p>
          )}
          {done.length > 0 && (
            <>
              <button type="button" className="td-coll" aria-expanded={doneOpen} onClick={() => setShowDone(!doneOpen)}>
                <Icon name={doneOpen ? "down" : "right"} />
                {t("doneLine", { count: done.length })}
              </button>
              {doneOpen && <TodoGroups api={loaded} items={done} open={search.item} onOpen={onOpen} dialogs={dialogs} detail="panel" categoryMenus={false} />}
            </>
          )}
        </div>
        {openItem && (
          <SidePanel key={openItem.id} label={t("detail", { title: openItem.title })} head={t("title")} onClose={() => onOpen(undefined)}>
            <h2>{openItem.title}</h2>
            <TodoDetail api={loaded} item={openItem} place="panel" />
          </SidePanel>
        )}
        </div>
      )}
      {dialogs.node}
    </div>
  );
}
