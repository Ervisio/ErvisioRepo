import * as RDialog from "@radix-ui/react-dialog";
import { useRef, useState, type KeyboardEvent } from "react";
import { useRepoSearch } from "../../api/code.ts";
import { useMyRepos, useOwnerRepos, type Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { relativeShort } from "../../lib/relative.ts";
import { Icon } from "../Icon.tsx";
import { useReturnFocus } from "../useReturnFocus.ts";
import { useShell } from "./context.ts";
import { useBuilds, usePinned, useRecent, useViewer, type Build, type RepoRef } from "./data.ts";
import { exploreItem, NavLink, repoSub, reposItem, usePathname, useShellContext } from "./nav.tsx";
import { usePrefs } from "./prefs.ts";
import { RepoMark } from "./RepoMark.tsx";
import { ShellLink } from "./ShellLink.tsx";
import { usePinToggle } from "./usePin.ts";

type Row = RepoRef & { updatedAt?: string };
type Group = { title: string; rows: Row[]; own?: boolean };

const RECENT = 5;
/** Build marks are asked for the rows somebody can see without scrolling much. */
const MARKS = 40;

const matches = (r: RepoRef, words: string[]) => words.every((w) => r.fullName.toLowerCase().includes(w));

function useGroups(query: string): { groups: Group[]; total: number; loading: boolean } {
  const t = useT("shell");
  const ctx = useShellContext();
  const { repo } = useShell();
  const { user } = useViewer();
  const mine = useMyRepos(!!user);
  const pins = usePinned().list;
  const recent = useRecent(user?.id);
  // Without an account: the public repositories of the open owner, then what the server finds.
  const owner = ctx.kind === "repo" ? ctx.owner : ctx.kind === "org" ? ctx.org : "";
  const theirs = useOwnerRepos(owner, ctx.kind === "org" ? "org" : repo?.ownerKind ?? "user", !user && !!owner);
  const found = useRepoSearch(query);
  const all: Repo[] = [...((user ? mine.data : theirs.data) ?? [])].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const byName = new Map(all.map((r) => [r.fullName, r]));
  const fresh = (r: RepoRef): Row => byName.get(r.fullName) ?? r;
  const groups: Group[] = [];
  const add = (title: string, rows: Row[], own?: boolean) => {
    const shown = rows.filter((r) => matches(r, words));
    if (shown.length) groups.push({ title, rows: shown, own });
  };
  const pinned = new Set(pins.map((r) => r.fullName));
  add(t("pins.title"), pins.map(fresh));
  const others = recent.filter((r) => !pinned.has(r.fullName));
  if (!words.length) add(t("recent.title"), others.slice(0, RECENT).map(fresh));
  const owners = [...new Set(all.map((r) => r.owner))];
  for (const o of owners) add(o, all.filter((r) => r.owner === o && (!words.length || !pinned.has(r.fullName))), true);
  if (words.length) {
    const known = new Set([...all.map((r) => r.fullName), ...pinned]);
    add(t("switch.others"), (found.data ?? []).filter((r) => !known.has(r.fullName)));
  }
  return { groups, total: all.length, loading: (user ? mine.isPending : !!owner && theirs.isPending) || (words.length > 0 && found.isPending) };
}

/**
 * Changes repository and stays in the same section: from the Actions of one to the Actions of another. A dialog
 * beside the sidebar, a sheet on phones. Arrows move between the results, Enter opens the first; the pins are stops
 * of their own.
 */
export function RepoSwitcher({ onClose }: { onClose: () => void }) {
  const t = useT("shell");
  const { create, mode, phone } = useShell();
  const { user } = useViewer();
  const { singleKeys } = usePrefs();
  const [query, setQuery] = useState("");
  const list = useRef<HTMLDivElement>(null);
  const returnFocus = useReturnFocus();
  const { groups, total, loading } = useGroups(query.trim());
  const build = useBuilds(groups.flatMap((g) => g.rows).slice(0, MARKS).map((r) => r.fullName));
  const links = () => [...(list.current?.querySelectorAll<HTMLAnchorElement>("a[data-row]") ?? [])];

  const onKey = (e: KeyboardEvent<HTMLElement>) => {
    const all = links();
    const row = e.target instanceof Element ? e.target.closest(".sh-sw-r")?.querySelector<HTMLAnchorElement>("a[data-row]") : null;
    const at = row ? all.indexOf(row) : -1;
    const inField = e.target instanceof HTMLInputElement;
    if (e.key === "ArrowDown") all[Math.min(at + 1, all.length - 1)]?.focus();
    else if (e.key === "ArrowUp" && at > 0) all[at - 1]?.focus();
    else if (e.key === "ArrowUp" && at === 0) e.currentTarget.querySelector("input")?.focus();
    else if (e.key === "Enter" && inField) all[0]?.click();
    else return;
    e.preventDefault();
  };

  return (
    <RDialog.Root open onOpenChange={(o) => !o && onClose()}>
      <RDialog.Portal>
        <RDialog.Overlay className="sh-clear" />
        <RDialog.Content className="sh-sw" data-from={phone ? "sheet" : mode} aria-describedby={undefined} onKeyDown={onKey} onCloseAutoFocus={returnFocus}>
          <RDialog.Title className="sr-only">{t("switch.title")}</RDialog.Title>
          <div className="sh-sw-h">
            <Icon name="search" />
            <input type="search" autoFocus value={query} onChange={(e) => setQuery(e.target.value)} placeholder={total ? t("switch.filter", { count: total }) : t("switch.find")} aria-label={t("switch.find")} autoComplete="off" spellCheck={false} />
            {!phone && singleKeys && <kbd aria-hidden="true">R</kbd>}
          </div>
          <div className="sh-sw-l" ref={list}>
            {groups.map((g) => (
              <section key={g.title} aria-label={g.title}>
                <h3>{g.title}<span>{g.rows.length}</span></h3>
                {g.rows.map((r) => <SwitchRow key={r.fullName} repo={r} build={build(r.fullName)} own={g.own} onOpen={onClose} />)}
              </section>
            ))}
            {groups.length === 0 && <p className="sh-hint" role="status">{loading ? t("switch.loading") : t("switch.none")}</p>}
          </div>
          <div className="sh-sw-f">
            <NavLink item={user ? reposItem : exploreItem} className="ui-item" onClick={onClose}>
              <Icon name={user ? "book" : "globe"} />
              {t(user ? reposItem.labelKey : exploreItem.labelKey)}
            </NavLink>
            {user && (
              <button type="button" className="ui-item" onClick={() => { onClose(); create("repo"); }}>
                <Icon name="plus" />
                {t("new.repo")}
              </button>
            )}
          </div>
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

/** The same section of another repository; the code when the section may not be there for this user. */
function useSameSection(): (r: RepoRef & { permission?: string }) => "/$owner/$name" {
  const ctx = useShellContext();
  const sub = repoSub(usePathname());
  const mine = useMyRepos(!!useViewer().user).data;
  return (r) => {
    if (ctx.kind !== "repo" || !sub) return "/$owner/$name";
    if (sub === "settings" && r.permission !== "admin") return "/$owner/$name";
    // The ToDo list is only for the people of the repository, also when the code is public.
    if (sub === "todo" && !mine?.some((m) => m.fullName === r.fullName)) return "/$owner/$name";
    return `/$owner/$name/${sub}` as "/$owner/$name";
  };
}

function SwitchRow({ repo: r, build, own, onOpen }: { repo: Row; build: Build; own?: boolean; onOpen: () => void }) {
  const t = useT("shell");
  const ctx = useShellContext();
  const to = useSameSection();
  const pin = usePinToggle(r.owner, r.name);
  const here = ctx.kind === "repo" && r.fullName === `${ctx.owner}/${ctx.name}`;
  return (
    <div className="sh-sw-r" aria-current={here ? "true" : undefined}>
      <ShellLink to={to(r)} params={{ owner: r.owner, name: r.name }} data-row current={here ? "true" : undefined} title={r.fullName} onClick={onOpen}>
        <RepoMark repo={r} size={20} build={build} />
        <span className="sh-t">
          {!own && <span>{r.owner} / </span>}
          {r.name}
        </span>
        {r.visibility !== "public" && <Icon name="lock" />}
        <span className="sr-only">{r.visibility !== "public" && `${t(`visibility.${r.visibility}`)}, `}{build.label}</span>
        {r.updatedAt && <small>{relativeShort(r.updatedAt)}</small>}
      </ShellLink>
      {pin && (
        <button type="button" className="sh-ib" aria-pressed={pin.pinned} aria-label={`${pin.label}: ${r.fullName}`} title={pin.label} disabled={pin.pending} onClick={pin.toggle}>
          <Icon name="pin" />
        </button>
      )}
    </div>
  );
}
