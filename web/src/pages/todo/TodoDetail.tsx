import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent } from "react";
import {
  maxLinks, priorities, statusOf, statuses, useTodoPeople,
  type TodoBoard, type TodoItem, type TodoItemPatch, type TodoLink, type TodoScope,
} from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, Menu, MenuItem, MenuLabel, MenuSeparator } from "../../ui/index.ts";
import { When } from "../code/common.tsx";
import { Assignee, CategoryName, LinkChip, linkLabel } from "./bits.tsx";

type Api = {
  scope: TodoScope;
  board?: TodoBoard;
  busy: boolean;
  message?: string;
  patch: (item: TodoItem, patch: TodoItemPatch) => Promise<boolean>;
};

/**
 * Detail of one item (round 033 B "dettaglio"): opened under its row, or inside a dialog for Kanban cards and
 * the organization panel. Every control saves on its own with PATCH; Esc closes.
 */
export function TodoDetail({ id, api, item, onClose, inDialog }: {
  id?: string;
  api: Api;
  item: TodoItem;
  onClose: () => void;
  inDialog?: boolean;
}) {
  const t = useT("todo");
  const status = statusOf(item);
  const save = (patch: TodoItemPatch) => void api.patch(item, patch);
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    // Menus render in a portal but their keys bubble here through React: Esc there closes only the menu.
    if (event.key === "Escape" && !inDialog && event.currentTarget.contains(event.target as Node)) {
      event.stopPropagation();
      onClose();
    }
  };
  return (
    <div id={id} className={inDialog ? "td-xp td-xp-dlg" : "td-xp"} role="region" aria-label={t("detail", { title: item.title })} onKeyDown={onKeyDown}>
      <div className="td-props">
        <div className="td-sts" role="group" aria-label={t("status.label")}>
          {statuses.map((s) => (
            <button key={s} type="button" className={`td-p td-p-${s}`} aria-pressed={status === s} disabled={api.busy} onClick={() => status !== s && save({ status: s })}>
              {t(`status.${s}`)}
            </button>
          ))}
        </div>
        <AssigneePicker api={api} item={item} onPick={(assigneeId) => save({ assigneeId })} />
        <DuePicker item={item} disabled={api.busy} onPick={(due) => save({ due })} />
        <PriorityPicker item={item} disabled={api.busy} onPick={(priority) => save({ priority })} />
        <CategoryPicker board={api.board} item={item} disabled={api.busy} onPick={(categoryId) => save({ categoryId })} />
      </div>
      <Notes key={item.id} item={item} disabled={api.busy} onSave={(notes) => save({ notes })} />
      <Links scope={api.scope} item={item} disabled={api.busy} onSave={(links) => save({ links })} />
      {api.message && <p className="td-err" role="alert">{api.message}</p>}
      <div className="td-ft">
        {item.createdBy && item.createdAt ? (
          <span>{t("createdBy", { name: item.createdBy.displayName || item.createdBy.username })} · <When iso={item.createdAt} /></span>
        ) : item.createdAt ? (
          <span>{t("created")} <When iso={item.createdAt} /></span>
        ) : <span />}
        {!inDialog && (
          <button type="button" className="td-close" onClick={onClose}>
            <kbd className="td-kbd">Esc</kbd>
            {t("close")}
          </button>
        )}
      </div>
    </div>
  );
}

function AssigneePicker({ api, item, onPick }: { api: Api; item: TodoItem; onPick: (id: string) => void }) {
  const t = useT("todo");
  const [asked, setAsked] = useState(false);
  const people = useTodoPeople(api.scope, asked);
  const name = item.assignee ? item.assignee.displayName || item.assignee.username : undefined;
  return (
    <span onPointerDown={() => setAsked(true)} onFocus={() => setAsked(true)}>
      <Menu
        label={t("assignee")}
        trigger={
          <button type="button" className="td-p" disabled={api.busy} aria-label={name ? t("assignedTo", { name }) : t("assign")}>
            <Assignee user={item.assignee} size={16} />
            {item.assignee ? item.assignee.username : t("assign")}
          </button>
        }
      >
        <MenuLabel>{t("assignTo")}</MenuLabel>
        <MenuItem icon={!item.assigneeId ? "check" : undefined} onSelect={() => item.assigneeId && onPick("")}>{t("nobody")}</MenuItem>
        {people.isPending && <MenuLabel>{t("loading")}</MenuLabel>}
        {(people.data ?? []).map((p) => (
          <MenuItem key={p.id} icon={item.assigneeId === p.id ? "check" : undefined} onSelect={() => item.assigneeId !== p.id && onPick(p.id)}>
            <span className="td-person">
              <Assignee user={p} size={18} />
              {p.username}
              {p.displayName && p.displayName !== p.username && <span className="td-dim">{p.displayName}</span>}
            </span>
          </MenuItem>
        ))}
      </Menu>
    </span>
  );
}

function DuePicker({ item, disabled, onPick }: { item: TodoItem; disabled: boolean; onPick: (due: string) => void }) {
  const t = useT("todo");
  const stored = item.due ?? "";
  const [value, setValue] = useState(stored);
  // Saved (or changed by someone else): show the stored day again.
  const [shown, setShown] = useState(stored);
  if (shown !== stored) {
    setShown(stored);
    setValue(stored);
  }
  return (
    <span className="td-p td-p-date">
      <Icon name="calendar" />
      <input
        type="date"
        aria-label={t("due.label")}
        value={value}
        disabled={disabled}
        onChange={(event) => {
          const next = event.target.value;
          setValue(next);
          // The native field reports "" while a typed date is incomplete: save only whole dates and clears.
          if (next !== stored && (next === "" || /^\d{4}-\d{2}-\d{2}$/.test(next))) onPick(next);
        }}
      />
      {item.due && (
        <button type="button" className="td-x" aria-label={t("due.clear")} title={t("due.clear")} disabled={disabled} onClick={() => onPick("")}>
          <Icon name="x" />
        </button>
      )}
    </span>
  );
}

function PriorityPicker({ item, disabled, onPick }: { item: TodoItem; disabled: boolean; onPick: (p: (typeof priorities)[number]) => void }) {
  const t = useT("todo");
  const current = item.priority ?? "none";
  return (
    <Menu
      label={t("priority.label")}
      trigger={
        <button type="button" className={`td-p td-prio td-prio-${current}`} disabled={disabled} aria-label={`${t("priority.label")}: ${t(`priority.${current}`)}`}>
          <Icon name="flag" />
          {t(`priority.${current}`)}
        </button>
      }
    >
      {priorities.map((p) => (
        <MenuItem key={p} icon={p === current ? "check" : undefined} onSelect={() => p !== current && onPick(p)}>
          <span className={`td-prio td-prio-${p}`}><Icon name="flag" />{t(`priority.${p}`)}</span>
        </MenuItem>
      ))}
    </Menu>
  );
}

function CategoryPicker({ board, item, disabled, onPick }: { board?: TodoBoard; item: TodoItem; disabled: boolean; onPick: (id: string) => void }) {
  const t = useT("todo");
  const categories = board?.categories ?? [];
  if (!categories.length) return null;
  const index = categories.findIndex((c) => c.id === item.categoryId);
  const name = categories[index]?.name ?? t("uncategorized");
  return (
    <Menu
      label={t("category")}
      trigger={
        <button type="button" className="td-p" disabled={disabled} aria-label={`${t("category")}: ${name}`}>
          <CategoryName name={name} index={index >= 0 ? index : undefined} />
        </button>
      }
    >
      <MenuItem icon={index < 0 ? "check" : undefined} onSelect={() => index >= 0 && onPick("")}>{t("uncategorized")}</MenuItem>
      <MenuSeparator />
      {categories.map((c, i) => (
        <MenuItem key={c.id} icon={c.id === item.categoryId ? "check" : undefined} onSelect={() => c.id !== item.categoryId && onPick(c.id)}>
          <CategoryName name={c.name} index={i} />
        </MenuItem>
      ))}
    </Menu>
  );
}

/** Markdown notes: a quiet field that saves when it loses focus. */
function Notes({ item, disabled, onSave }: { item: TodoItem; disabled: boolean; onSave: (notes: string) => void }) {
  const t = useT("todo");
  const [draft, setDraft] = useState(item.notes ?? "");
  const ref = useRef<HTMLTextAreaElement>(null);
  const stored = item.notes ?? "";
  // Another member changed the notes: show theirs unless this field is being edited.
  useEffect(() => {
    if (document.activeElement !== ref.current) setDraft(stored);
  }, [stored]);
  return (
    <textarea
      ref={ref}
      className="td-nt"
      aria-label={t("notes")}
      placeholder={t("notesPlaceholder")}
      value={draft}
      maxLength={4000}
      rows={1}
      disabled={disabled && draft === stored}
      onChange={(event) => setDraft(event.target.value)}
      onBlur={() => { if (draft.trim() !== stored.trim()) onSave(draft); }}
    />
  );
}

const linkKinds: TodoLink["kind"][] = ["issue", "pull", "branch", "commit"];

function Links({ scope, item, disabled, onSave }: { scope: TodoScope; item: TodoItem; disabled: boolean; onSave: (links: TodoLink[]) => void }) {
  const t = useT("todo");
  const formId = useId();
  const links = item.links ?? [];
  const [adding, setAdding] = useState(false);
  const [kind, setKind] = useState<TodoLink["kind"]>("issue");
  const [ref, setRef] = useState("");
  const [repo, setRepo] = useState("");
  const org = "org" in scope;
  const strip = (l: TodoLink): TodoLink => ({ kind: l.kind, ref: l.ref, repo: l.repo });
  function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const value = ref.trim().replace(/^#/, "");
    if (!value || (org && !repo.trim()) || links.length >= maxLinks) return;
    onSave([...links.map(strip), { kind, ref: value, repo: repo.trim() || undefined }]);
    setRef("");
    setAdding(false);
  }
  return (
    <div className="td-lks">
      {links.map((link, index) => (
        <span key={`${link.kind}:${link.repo ?? ""}:${link.ref}`} className="td-lkw">
          <LinkChip link={link} scope={scope} />
          <button
            type="button"
            className="td-x"
            aria-label={t("unlink", { ref: linkLabel(link) })}
            title={t("unlink", { ref: linkLabel(link) })}
            disabled={disabled}
            onClick={() => onSave(links.filter((_, i) => i !== index).map(strip))}
          >
            <Icon name="x" />
          </button>
        </span>
      ))}
      {!adding && links.length < maxLinks && (
        <button type="button" className="td-add2" disabled={disabled} onClick={() => setAdding(true)}>
          <Icon name="plus" />
          {t("link")}
        </button>
      )}
      {adding && (
        <form id={formId} className="td-lkf" onSubmit={add} onKeyDown={(event) => {
          if (event.key === "Escape") { event.stopPropagation(); setAdding(false); }
        }}>
          <select aria-label={t("linkKind")} value={kind} onChange={(event) => setKind(event.target.value as TodoLink["kind"])}>
            {linkKinds.map((k) => <option key={k} value={k}>{t(`linkKinds.${k}`)}</option>)}
          </select>
          {org && (
            <input aria-label={t("linkRepo")} placeholder="owner/name" value={repo} maxLength={140} onChange={(event) => setRepo(event.target.value)} />
          )}
          <input
            aria-label={t("linkRef")}
            placeholder={t(`linkHints.${kind}`)}
            value={ref}
            maxLength={255}
            autoFocus
            onChange={(event) => setRef(event.target.value)}
          />
          <button type="submit" className="td-p" disabled={disabled || !ref.trim() || (org && !repo.trim())}>{t("add")}</button>
          <button type="button" className="td-x" aria-label={t("cancel")} title={t("cancel")} onClick={() => setAdding(false)}><Icon name="x" /></button>
        </form>
      )}
    </div>
  );
}
