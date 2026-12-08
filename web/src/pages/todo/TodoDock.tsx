import { Link } from "@tanstack/react-router";
import { useEffect, useId, useMemo, useRef, useState, type RefObject } from "react";
import { useSession } from "../../api/identity.ts";
import type { Repo } from "../../api/repos.ts";
import { localDay, type TodoBoard, type TodoItem } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../../ui/index.ts";
import { useClaimQuickTodo } from "../../ui/shell/QuickTodo.tsx";
import { Assignee, CategoryName, DueText, LinkChip, TodoCheck } from "./bits.tsx";
import { agenda, agendaGroups, counts, matches } from "./board.ts";
import { AddLine, useBoard, type BoardApi } from "./TodoList.tsx";
import "./todo.css";

const storageKey = "erepo.todoDock";
const maxRows = 6;
const ringLength = 2 * Math.PI * 9;

type LoadedBoard = BoardApi & { board: TodoBoard };

/** A remembered open panel stays closed on phones, where it would cover the page with a sheet. */
function startsOpen() {
  try {
    return localStorage.getItem(storageKey) === "open" && !window.matchMedia("(max-width: 720px)").matches;
  } catch {
    return false;
  }
}

function remember(open: boolean) {
  try {
    localStorage.setItem(storageKey, open ? "open" : "closed");
  } catch {
    /* private mode: the choice lasts for this page only */
  }
}

/** The repository ToDo list mirrored on the code page: a floating pill that opens a small panel. */
export function TodoDock({ repo }: { repo: Repo }) {
  const signedIn = !!useSession().data;
  // The server sends the count only to people who can open the list (same rule as the ToDo tab).
  if (!signedIn || repo.openTodoCount === undefined) return null;
  return <Dock key={repo.fullName} owner={repo.owner} name={repo.name} openCount={repo.openTodoCount} />;
}

function Dock({ owner, name, openCount }: { owner: string; name: string; openCount: number }) {
  const scope = useMemo(() => ({ owner, name }), [owner, name]);
  const api = useBoard(scope);
  return api.denied ? null : <DockView api={api} owner={owner} name={name} openCount={openCount} />;
}

function DockView({ api, owner, name, openCount }: { api: BoardApi; owner: string; name: string; openCount: number }) {
  const t = useT("todo");
  const panelId = useId();
  const [open, setOpen] = useState(startsOpen);
  const dockRef = useRef<HTMLDivElement>(null);
  const pillRef = useRef<HTMLButtonElement>(null);
  const addRef = useRef<HTMLInputElement>(null);
  // Focus moves only after a user action, never when a remembered panel opens with the page.
  const wantFocus = useRef<"add" | "pill" | undefined>(undefined);
  const loaded = !!api.board;

  const show = () => {
    remember(true);
    if (addRef.current) addRef.current.focus();
    else wantFocus.current = "add";
    setOpen(true);
  };
  const close = () => {
    remember(false);
    wantFocus.current = "pill";
    setOpen(false);
  };
  useClaimQuickTodo(show);

  useEffect(() => {
    const target = wantFocus.current === "add" && open ? addRef.current : wantFocus.current === "pill" && !open ? pillRef.current : null;
    if (!target) return;
    wantFocus.current = undefined;
    target.focus();
  }, [open, loaded]);

  // Escape from inside the dock, or after the focused row went away. The page keeps its own Escape.
  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || event.defaultPrevented) return;
      if (event.target !== document.body && !dockRef.current?.contains(event.target as Node)) return;
      remember(false);
      wantFocus.current = "pill";
      setOpen(false);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  const items = api.board?.items;
  const n = items && counts(items, api.me);
  const openTotal = n?.open ?? openCount;
  const done = n?.done ?? 0;
  const total = openTotal + done;

  return (
    <div className="td-dock" ref={dockRef}>
      <button ref={pillRef} type="button" className="td-dock-pill" hidden={open} aria-expanded={open} aria-controls={panelId} aria-keyshortcuts="N" onClick={show}>
        <svg className="td-dock-ring" viewBox="0 0 24 24" aria-hidden="true">
          <circle cx="12" cy="12" r="9" />
          {done > 0 && <circle className="td-dock-arc" cx="12" cy="12" r="9" strokeDasharray={`${(done / total) * ringLength} ${ringLength}`} />}
        </svg>
        <b>{t("title")}</b>
        {openTotal > 0 && <span className="td-dock-n">{openTotal === 1 ? t("dock.openOne") : t("openCount", { count: openTotal })}</span>}
        {!!n?.late && (
          <>
            <span className="td-dock-sep" aria-hidden="true" />
            <span className="td-dock-late">{n.late === 1 ? t("dock.lateOne") : t("dock.late", { count: n.late })}</span>
          </>
        )}
        <Icon name="down" className="td-up" />
      </button>

      {open && <div className="td-dock-scrim" aria-hidden="true" onClick={close} />}
      {/* A region, not a dialog: the page stays usable, and an open dialog would switch off the N shortcut. */}
      <section id={panelId} className="td-dock-panel" aria-label={t("title")} tabIndex={-1} hidden={!open}>
        {open && (
          api.board
            ? <DockBody api={api as LoadedBoard} owner={owner} name={name} addRef={addRef} onClose={close} />
            : (
              <>
                <DockHead owner={owner} name={name} count={openTotal} onClose={close} />
                <p className="td-none" role="status">{t(api.query.isError ? "failed" : "loading")}</p>
              </>
            )
        )}
      </section>
    </div>
  );
}

function DockHead({ owner, name, count, filter, onClose }: {
  owner: string;
  name: string;
  count: number;
  filter?: { mine: boolean; mineCount: number; set: (mine: boolean) => void };
  onClose: () => void;
}) {
  const t = useT("todo");
  return (
    <>
      <span className="td-dock-grab" aria-hidden="true" />
      <header className="td-dock-head">
        <Icon name="todo" />
        <h2>{t("title")}<span className="ui-n">{count}</span></h2>
        {filter && (
          <div className="ui-seg" role="group" aria-label={t("dock.show")}>
            <button type="button" className="ui-segi" aria-pressed={filter.mine} onClick={() => filter.set(true)}>
              {t("filters.mine")} <small>{filter.mineCount}</small>
            </button>
            <button type="button" className="ui-segi" aria-pressed={!filter.mine} onClick={() => filter.set(false)}>
              {t("dock.all")} <small>{count}</small>
            </button>
          </div>
        )}
        <div className="td-dock-tools">
          <Link className="td-dock-ib" to="/$owner/$name/todo" params={{ owner, name }} aria-label={t("dock.openList")} title={t("dock.openList")}>
            <Icon name="expand" />
          </Link>
          <button type="button" className="td-dock-ib" aria-label={t("dock.minimize")} title={t("dock.minimize")} onClick={onClose}>
            <Icon name="down" />
          </button>
        </div>
      </header>
    </>
  );
}

function DockBody({ api, owner, name, addRef, onClose }: {
  api: LoadedBoard;
  owner: string;
  name: string;
  addRef: RefObject<HTMLInputElement | null>;
  onClose: () => void;
}) {
  const t = useT("todo");
  const myId = useSession().data?.id;
  const [mine, setMine] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);
  // Items that appear while the panel is open lead their group, so a new ToDo does not vanish below the cut.
  const [before] = useState(() => new Set(api.board.items.map((item) => item.id)));
  const { items, categories } = api.board;
  const today = localDay();
  const n = counts(items, api.me, today);
  const shownCount = mine ? n.mine : n.open;
  const groups = agenda(mine ? items.filter((item) => matches(item, "mine", api.me, today)) : items, (item) => !before.has(item.id), today);
  // The first rows by urgency; each group heading still counts all of its items.
  const top = new Set(agendaGroups.flatMap((group) => groups[group]).slice(0, maxRows));
  const sections = agendaGroups.map((group) => ({ group, rows: groups[group].filter((item) => top.has(item)), count: groups[group].length }));

  // A checked row leaves the list: keep the keyboard on its neighbour instead of losing it to the page.
  const toggle = (item: TodoItem) => {
    const rows = Array.from(listRef.current?.querySelectorAll<HTMLElement>("li") ?? []);
    const at = rows.findIndex((row) => row.dataset.item === item.id);
    if (rows[at]?.contains(document.activeElement)) {
      const next = (rows[at + 1] ?? rows[at - 1])?.querySelector<HTMLElement>("a.td-ttl");
      (next ?? listRef.current?.closest("section"))?.focus();
    }
    void api.toggle(item);
  };

  return (
    <>
      <DockHead owner={owner} name={name} count={n.open} filter={{ mine, mineCount: n.mine, set: setMine }} onClose={onClose} />
      <AddLine api={api} inputRef={addRef} shortcut placeholder={t("dock.placeholder")} defaults={{ assigneeId: mine ? myId : undefined }} />
      {api.message && <p className="td-err" role="alert">{api.message}</p>}
      <div className="td-dock-list" ref={listRef} aria-busy={api.busy}>
        {!shownCount && <p className="td-none">{t(!items.length ? "empty.panel" : mine ? "none.mine" : "none.open")}</p>}
        {sections.map(({ group, rows, count }) => rows.length > 0 && (
          <div key={group}>
            <h3 className={`td-dock-gh td-dock-gh-${group}`}>{t(`dock.group.${group}`)} <span>{count}</span></h3>
            <ul>
              {rows.map((item) => {
                const link = item.links?.[0];
                const category = categories.findIndex((c) => c.id === item.categoryId);
                const priority = item.priority === "high" || item.priority === "medium" ? item.priority : undefined;
                return (
                  <li key={item.id} className="td-row" data-item={item.id}>
                    <TodoCheck item={item} disabled={api.busy} onToggle={() => toggle(item)} />
                    <span className="td-dock-body">
                      <span className="td-dock-title">
                        <Link className="td-ttl" to="/$owner/$name/todo" params={{ owner, name }} search={{ item: item.id }} title={item.title}>
                          {item.title}
                        </Link>
                        {priority && (
                          <span className={`td-flag td-prio-${priority}`} role="img" aria-label={t(`priority.${priority}`)} title={t(`priority.${priority}`)}>
                            <Icon name="flag" />
                          </span>
                        )}
                      </span>
                      {(item.due || link || category >= 0) && (
                        <span className="td-dock-meta">
                          {item.due && <DueText item={item} />}
                          {link && <LinkChip link={link} scope={api.scope} />}
                          {category >= 0 && <CategoryName name={categories[category]?.name ?? ""} index={category} />}
                        </span>
                      )}
                    </span>
                    <Assignee user={item.assignee} />
                  </li>
                );
              })}
            </ul>
          </div>
        ))}
      </div>
      <footer className="td-dock-foot">
        {n.done > 0 && (
          <span className="td-dock-prog">
            <span className="td-dock-bar" aria-hidden="true"><i style={{ width: `${(n.done / (n.done + n.open)) * 100}%` }} /></span>
            {t("dock.progress", { done: n.done, total: n.done + n.open })}
          </span>
        )}
        <Link className="td-dock-all" to="/$owner/$name/todo" params={{ owner, name }} search={{ tab: mine ? "mine" : undefined }}>
          {shownCount ? t("dock.viewAll", { count: shownCount }) : t("dock.viewList")}
          <span aria-hidden="true"> →</span>
        </Link>
      </footer>
    </>
  );
}
