import { useId, useState } from "react";
import { useSession } from "../../api/identity.ts";
import { maxCategories, scopeKey, statusOf, type TodoScope } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../../ui/index.ts";
import { AddLine, TodoGroups, useBoard, useBoardDialogs, type BoardApi } from "./TodoList.tsx";
import "./todo.css";

/**
 * Shared list of an organization, in the side column of its page: the same compact rows as the repository
 * tab (round 033 B), the detail in a dialog. Hidden from people who cannot open the list.
 */
export function SharedTodo({ scope }: { scope: TodoScope }) {
  const session = useSession();
  return session.data ? <TodoPanel key={scopeKey(scope)} scope={scope} /> : null;
}

function TodoPanel({ scope }: { scope: TodoScope }) {
  const t = useT("todo");
  const api = useBoard(scope);
  const dialogs = useBoardDialogs(api);
  const headingId = useId();
  const contentId = useId();
  const [open, setOpen] = useState<string>();
  const [showDone, setShowDone] = useState(false);
  if (api.denied || !api.board) return null;
  const loaded = api as BoardApi & { board: NonNullable<BoardApi["board"]> };
  const board = loaded.board;
  const active = board.items.filter((item) => statusOf(item) !== "done");
  const done = board.items.filter((item) => statusOf(item) === "done");
  const collapsed = api.collapsed;
  return (
    <section className="todo-panel" aria-labelledby={headingId}>
      <div className="td-ph">
        <h2 id={headingId}>
          {t("title")}
          <span className="ui-n" aria-label={t("openCount", { count: active.length })}>{active.length}</span>
        </h2>
        <button
          type="button"
          className="td-more"
          aria-expanded={!collapsed}
          aria-controls={contentId}
          aria-label={collapsed ? t("expand") : t("collapse")}
          title={collapsed ? t("expand") : t("collapse")}
          disabled={api.busy}
          onClick={() => void api.collapse(!collapsed)}
        >
          <Icon name="down" className={collapsed ? undefined : "td-up"} />
        </button>
      </div>
      <div id={contentId} hidden={collapsed}>
        {!collapsed && (
          <>
            <p className="td-members">{t("members")}</p>
            <AddLine api={loaded} />
            {api.message && <p className="td-err" role="alert">{api.message}</p>}
            {active.length > 0 && <TodoGroups api={loaded} items={active} open={open} onOpen={setOpen} dialogs={dialogs} detail="dialog" />}
            {!board.items.length && <p className="td-none">{t("empty.panel")}</p>}
            <div className="td-pf">
              {done.length > 0 && (
                <button type="button" className="td-coll" aria-expanded={showDone} onClick={() => setShowDone(!showDone)}>
                  <Icon name={showDone ? "down" : "right"} />
                  {t("doneLine", { count: done.length })}
                </button>
              )}
              <button type="button" className="td-add2" disabled={api.busy || board.categories.length >= maxCategories} onClick={() => dialogs.nameCategory()}>
                <Icon name="plus" />
                {t("newCategory")}
              </button>
            </div>
            {showDone && done.length > 0 && <TodoGroups api={loaded} items={done} open={open} onOpen={setOpen} dialogs={dialogs} detail="dialog" categoryMenus={false} />}
          </>
        )}
      </div>
      {api.message && collapsed && <p className="td-err" role="alert">{api.message}</p>}
      {dialogs.node}
    </section>
  );
}
