import { Link, useBlocker } from "@tanstack/react-router";
import { Fragment, useContext, useEffect, useId, useRef, useState, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { useT } from "../i18n/useT.ts";
import { Button } from "./Button.tsx";
import { Dialog, DialogClose } from "./Dialog.tsx";
import { Icon, type IconName } from "./Icon.tsx";
import { Input } from "./Input.tsx";
import { SettingsSlotContext } from "./shell/context.ts";
import { useTrail, useTrailName, type TrailLink } from "./shell/trail.ts";

// Settings layout: the menu of the sections goes into the sidebar of the shell (into a select under 1000 px and on
// phones), with a search over the single options; the page has open sections titled on a rule, fields with a dirty
// marker, the save row at the end of each section, option cards and a danger zone. Used by account, repository,
// organization and instance settings.

/** `count` is a short text at the end of the item (a total, or a warning when `warn` is set). */
export type SettingsNavItem = { id: string; label: string; icon: IconName; keywords?: string; danger?: boolean; count?: string; warn?: boolean };
/** Who the settings belong to, under the title of the menu. */
export type SettingsHeader = { avatar: ReactNode; name: string; label: string; action?: ReactNode };
export type SettingsNavGroup = { title: string; items: SettingsNavItem[] };
/** An option the search finds: `link` when its section alone does not lead to it. */
export type SettingsOption = { label: string; link?: TrailLink };
// The router marks a link active on its own (by path prefix and search subset) and overrides aria-current, so links must match exactly.
export type SettingsLinkProps = { className: string; "aria-current"?: "page"; activeOptions: { exact: true }; children: ReactNode; id?: string; onClick?: () => void };

type Hit = { item: SettingsNavItem; option?: SettingsOption };

const plain = (s: string) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();

/** Sections and options that hold every word typed: names first, then keywords. */
function find(groups: SettingsNavGroup[], options: (id: string) => SettingsOption[], query: string): Hit[] {
  const words = plain(query).split(/\s+/).filter(Boolean);
  const has = (text: string) => words.every((w) => plain(text).includes(w));
  const items = groups.flatMap((g) => g.items);
  return [
    ...items.filter((item) => has(item.label)).map((item) => ({ item })),
    ...items.flatMap((item) => options(item.id).filter((o) => has(o.label) && !has(item.label)).map((option) => ({ item, option }))),
    ...items.filter((item) => !has(item.label) && has(`${item.label} ${item.keywords ?? ""}`)).map((item) => ({ item })),
  ];
}

/** The option chosen in the search, looked for in the section once it is on screen. */
let wanted: string | undefined;
const want = (label: string | undefined) => {
  wanted = label;
};

/** Shows the option that was searched: scrolls to its row and lights it for a moment. */
function useShowWanted(root: RefObject<HTMLElement | null>) {
  useEffect(() => {
    const el = root.current;
    if (!el) return;
    const show = () => {
      if (!wanted) return;
      const label = wanted;
      const at = [...el.querySelectorAll<HTMLElement>(".st-lb, .st-sh h2, .st-sh h3, label, h3")].find((x) => x.textContent === label);
      if (!at) return;
      want(undefined);
      const row = at.closest<HTMLElement>(".st-row, .st-drow, .ui-field, .st-sec") ?? at;
      row.scrollIntoView({ block: "center" });
      row.classList.add("st-hit");
      window.setTimeout(() => row.classList.remove("st-hit"), 2400);
      row.querySelector<HTMLElement>("input, select, textarea, button, [tabindex]")?.focus({ preventScroll: true });
    };
    show();
    // Sections load their data first: look again as they fill in.
    const observer = new MutationObserver(show);
    observer.observe(el, { childList: true, subtree: true });
    return () => observer.disconnect();
  }, [root]);
}

/**
 * The menu and the content. Sections are routes: `renderLink` returns the router link for an item with the given
 * props, so the kit does not need to know the URLs. `options` names the options of a section for the search.
 */
export function SettingsLayout({ label, groups, active, renderLink, header, wide, options = () => [], children }: {
  label: string;
  groups: SettingsNavGroup[];
  active: string;
  renderLink: (item: SettingsNavItem, props: SettingsLinkProps) => ReactNode;
  header?: SettingsHeader;
  /** Lets the content use the whole width (dashboards and tables) instead of the 780 px column. */
  wide?: boolean;
  options?: (id: string) => SettingsOption[];
  children: ReactNode;
}) {
  const t = useT("ui");
  const slot = useContext(SettingsSlotContext);
  const [query, setQuery] = useState("");
  const main = useRef<HTMLDivElement>(null);
  const base = useId();
  useShowWanted(main);
  const items = groups.flatMap((g) => g.items);
  useTrailName(items.find((x) => x.id === active)?.label);

  const searching = query.trim() !== "";
  const search = (
    <div className="st-q">
      <Icon name="search" />
      <Input label={t("settings.search")} hideLabel type="search" placeholder={t("settings.search")} value={query} onChange={(e) => setQuery(e.target.value)} />
    </div>
  );
  const choose = (option?: SettingsOption) => {
    want(option?.label);
    setQuery("");
  };
  const hits = searching ? find(groups, options, query) : [];
  const results = (
    <ul className="st-hits" aria-label={t("settings.results")}>
      {hits.map(({ item, option }) => {
        const children = (
          <span>
            {option?.label ?? item.label}
            {option && <small>{item.label}</small>}
          </span>
        );
        return (
          <li key={`${item.id} ${option?.label ?? ""}`}>
            {option?.link ? (
              <Link {...option.link} className="st-li" onClick={() => choose(option)}>{children}</Link>
            ) : (
              renderLink(item, { className: "st-li", activeOptions: { exact: true }, onClick: () => choose(option), children })
            )}
          </li>
        );
      })}
      {hits.length === 0 && <li className="ui-note st-none" role="status">{t("settings.noMatch")}</li>}
    </ul>
  );
  const link = (it: SettingsNavItem, id?: string) =>
    renderLink(it, {
      id,
      className: it.danger ? "st-li dz" : "st-li",
      "aria-current": it.id === active ? "page" : undefined,
      activeOptions: { exact: true },
      children: (
        <>
          <Icon name={it.icon} />
          <span>{it.label}</span>
          {it.count && <span className={it.warn ? "st-cnt st-cnt-w" : "st-cnt"}>{it.count}</span>}
        </>
      ),
    });
  const who = header && (
    <div className="st-who">
      {header.avatar}
      <div>
        <b>{header.name}</b>
        <span>{header.label}</span>
      </div>
      {header.action}
    </div>
  );
  const menu = (
    <>
      {who}
      {search}
      {searching ? (
        results
      ) : (
        <nav aria-label={label}>
          {groups.map((g) => (
            <div key={g.title || g.items[0]?.id} role="group" aria-label={g.title || label}>
              {g.title && <h3 aria-hidden="true">{g.title}</h3>}
              {g.items.map((it) => <Fragment key={it.id}>{link(it)}</Fragment>)}
            </div>
          ))}
        </nav>
      )}
    </>
  );
  // No room for the column: a native select. It follows the same links, which stay in the page, out of sight.
  const picker = (
    <div className="st-pick">
      {who}
      {search}
      {searching ? (
        results
      ) : (
        <select className="ui-input" aria-label={label} value={active} onChange={(e) => document.getElementById(`${base}${e.target.value}`)?.click()}>
          {groups.map((g) => (
            <optgroup key={g.title || g.items[0]?.id} label={g.title || t("settings.general")}>
              {g.items.map((it) => <option key={it.id} value={it.id}>{it.count ? `${it.label} (${it.count})` : it.label}</option>)}
            </optgroup>
          ))}
        </select>
      )}
      <div hidden>{items.map((it) => <Fragment key={it.id}>{link(it, `${base}${it.id}`)}</Fragment>)}</div>
    </div>
  );
  return (
    <div className={wide ? "st st-wide" : "st"}>
      {slot.inSidebar ? slot.element && createPortal(menu, slot.element) : picker}
      <div className="st-main" ref={main}>{children}</div>
    </div>
  );
}

/**
 * One settings section: a title on a rule (optional hint and actions) over its rows or cards. A section named like
 * the page does not repeat the title, which is in the header of the shell.
 */
export function SettingsSection({ title, titled: always = false, description, actions, children }: {
  title: string;
  /** Shows the title even so: for a section that is not the first of its page. */
  titled?: boolean;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
}) {
  const now = useTrail().now;
  const titled = always || now !== title;
  return (
    <section className="st-sec" aria-label={titled ? undefined : title}>
      {(titled || description || actions) && (
        <header className="st-sh">
          <div>
            {titled && <h2>{title}</h2>}
            {description && <p className="ui-note">{description}</p>}
          </div>
          {actions && <div className="st-sh-a">{actions}</div>}
        </header>
      )}
      <div className="st-body">{children}</div>
    </section>
  );
}

/** Groups setting rows inside a section. */
export function SettingsCard({ children }: { children: ReactNode }) {
  return <div className="st-card">{children}</div>;
}

/** Two columns of fields (one under 720 px). */
export function SettingsGrid({ children }: { children: ReactNode }) {
  return <div className="st-grid">{children}</div>;
}

export type OptionCard<V extends string> = { value: V; label: string; description?: string; icon?: IconName };

/** A choice among a few options shown side by side as cards (native radios, so arrows move the choice). */
export function OptionCards<V extends string>({ label, value, options, onChange, disabled }: {
  label: string;
  value: V;
  options: OptionCard<V>[];
  onChange: (value: V) => void;
  disabled?: boolean;
}) {
  const name = useId();
  return (
    <div className="st-opts" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <label key={o.value} className="st-opt">
          <input type="radio" name={name} value={o.value} checked={o.value === value} disabled={disabled} onChange={() => onChange(o.value)} />
          {o.icon && <Icon name={o.icon} />}
          <span className="st-opt-l">{o.label}</span>
          {o.description && <small>{o.description}</small>}
        </label>
      ))}
    </div>
  );
}

/**
 * Label and description above the control (beside it for a toggle). `dirty` marks a pending change and
 * `was` shows the saved value next to it.
 */
export function SettingRow({ label, description, dirty, was, htmlFor, children }: {
  label: string;
  description?: ReactNode;
  dirty?: boolean;
  was?: string;
  htmlFor?: string;
  children: ReactNode;
}) {
  const t = useT("ui");
  return (
    <div className={dirty ? "st-row dirty" : "st-row"}>
      <div className="st-l">
        {htmlFor ? <label className="st-lb" htmlFor={htmlFor}>{label}</label> : <span className="st-lb">{label}</span>}
        {dirty && <span className="st-dot" role="img" aria-label={t("settings.changed")} />}
        {description && <p className="ui-note">{description}</p>}
        {dirty && was !== undefined && <p className="st-was">{t("settings.was", { value: was || t("settings.empty") })}</p>}
      </div>
      <div className="st-c">{children}</div>
    </div>
  );
}

/** On/off switch with a 44 px target. */
export function Toggle({ label, checked, onChange, disabled, id }: {
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
  id?: string;
}) {
  return (
    <button
      type="button"
      id={id}
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      className="st-tg"
      onClick={() => onChange(!checked)}
    >
      <span className="st-tg-k" aria-hidden="true" />
    </button>
  );
}

/* ---------- Draft state, save bar and leave guard ---------- */

export type Draft<T extends Record<string, unknown>> = {
  value: T;
  initial: T;
  set: <K extends keyof T>(key: K, value: T[K]) => void;
  isDirty: (key: keyof T) => boolean;
  dirty: (keyof T)[];
  discard: () => void;
  /** Makes `next` the saved state (after a successful save). */
  rebase: (next: T) => void;
  /** Read at navigation time, so a save that navigates right away is not blocked. */
  pendingNow: () => boolean;
};

/** Form state with a saved copy: the save bar and the dirty markers read from it. */
export function useDraft<T extends Record<string, unknown>>(start: T): Draft<T> {
  const [state, setState] = useState({ initial: start, value: start });
  // Every change goes through update(), so the ref stays in step without writing it during render.
  const ref = useRef(state);
  const update = (next: { initial: T; value: T }) => {
    ref.current = next;
    setState(next);
  };
  const changed = (s: { initial: T; value: T }) => (Object.keys(s.value) as (keyof T)[]).filter((k) => !Object.is(s.value[k], s.initial[k]));
  return {
    value: state.value,
    initial: state.initial,
    set: (key, v) => update({ ...ref.current, value: { ...ref.current.value, [key]: v } }),
    isDirty: (key) => !Object.is(state.value[key], state.initial[key]),
    dirty: changed(state),
    discard: () => update({ ...ref.current, value: ref.current.initial }),
    rebase: (next) => update({ initial: next, value: next }),
    pendingNow: () => changed(ref.current).length > 0,
  };
}

/**
 * Save row at the end of a section: the primary button (enabled once something changed), Discard and the
 * list of pending changes. It also warns before leaving the page (in-app navigation and browser unload)
 * with unsaved changes.
 */
export function SaveBar<T extends Record<string, unknown>>({ draft, labels, onSave, saving }: {
  draft: Draft<T>;
  labels: Partial<Record<keyof T, string>>;
  onSave: () => void;
  saving?: boolean;
}) {
  const t = useT("ui");
  const id = useId();
  const count = draft.dirty.length;
  const blocker = useBlocker({
    shouldBlockFn: () => draft.pendingNow(),
    enableBeforeUnload: () => draft.pendingNow(),
    withResolver: true,
  });
  return (
    <>
      <div className="st-save" role="group" aria-labelledby={id}>
        <Button variant="primary" onClick={onSave} disabled={saving || count === 0}>{saving ? t("settings.saving") : t("settings.save")}</Button>
        {count > 0 && <Button variant="ghost" onClick={draft.discard} disabled={saving}>{t("settings.discard")}</Button>}
        <span className="st-save-t" id={id} aria-live="polite">
          {count > 0 && (
            <>
              <b>{t(count === 1 ? "settings.unsaved.one" : "settings.unsaved.other", { count })}</b>
              <span className="ui-note">{draft.dirty.map((k) => labels[k] ?? String(k)).join(", ")}</span>
            </>
          )}
        </span>
      </div>
      <Dialog
        open={blocker.status === "blocked"}
        onOpenChange={(o) => { if (!o) blocker.reset?.(); }}
        title={t("settings.leave.title")}
        description={t("settings.leave.description")}
        footer={
          <>
            <Button variant="ghost" onClick={() => blocker.reset?.()}>{t("settings.leave.stay")}</Button>
            <Button variant="danger" onClick={() => blocker.proceed?.()}>{t("settings.leave.go")}</Button>
          </>
        }
      />
    </>
  );
}

/* ---------- Danger zone and confirmations ---------- */

/** Destructive actions, kept apart at the bottom of a page. */
export function DangerZone({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="st-sec st-dz">
      <header className="st-sh"><h2 className="st-dz-h">{title}</h2></header>
      <div className="st-body">{children}</div>
    </section>
  );
}

export function DangerRow({ title, description, action }: { title: string; description: ReactNode; action: ReactNode }) {
  return (
    <div className="st-drow">
      <div className="st-l">
        <span className="st-lb">{title}</span>
        <p className="ui-note">{description}</p>
      </div>
      <div className="st-drow-a">{action}</div>
    </div>
  );
}

/**
 * Confirmation dialog for a destructive action. With `typeToConfirm`, the confirm button stays
 * disabled until that exact text is typed.
 */
export function ConfirmDialog({ trigger, open, onOpenChange, title, description, confirmLabel, onConfirm, pending, typeToConfirm, children }: {
  trigger?: ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  title: string;
  description?: string;
  confirmLabel: string;
  onConfirm: () => void;
  pending?: boolean;
  typeToConfirm?: string;
  children?: ReactNode;
}) {
  const t = useT("ui");
  const [own, setOwn] = useState(false);
  const [typed, setTyped] = useState("");
  const isOpen = open ?? own;
  const setOpen = (o: boolean) => {
    if (!o) setTyped("");
    if (onOpenChange) onOpenChange(o);
    else setOwn(o);
  };
  const ready = !typeToConfirm || typed === typeToConfirm;
  return (
    <Dialog
      open={isOpen}
      onOpenChange={setOpen}
      trigger={trigger}
      title={title}
      description={description}
      footer={
        <>
          <DialogClose asChild><Button variant="ghost">{t("dialog.cancel")}</Button></DialogClose>
          <Button variant="danger" disabled={!ready || pending} onClick={onConfirm}>{confirmLabel}</Button>
        </>
      }
    >
      {children || typeToConfirm ? (
        <>
          {children}
          {typeToConfirm && (
            <Input label={t("confirm.type", { text: typeToConfirm })} mono autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />
          )}
        </>
      ) : undefined}
    </Dialog>
  );
}
