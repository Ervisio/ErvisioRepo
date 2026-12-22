import { useNavigate, type LinkProps } from "@tanstack/react-router";
import { useDeferredValue, useEffect, useId, useMemo, useState, type KeyboardEvent, type ReactNode } from "react";
import { canWrite, useFiles, useRepoSearch } from "../api/code.ts";
import { useMyRepos } from "../api/repos.ts";
import { useT } from "../i18n/useT.ts";
import { fuzzyFind } from "../lib/fuzzy.ts";
import { Dialog, Icon, type IconName } from "../ui/index.ts";
import { useShell } from "../ui/shell/context.ts";
import { useBuilds, usePinned, useRecent, useViewer, type RepoRef } from "../ui/shell/data.ts";
import { useSignOut } from "../ui/shell/Header.tsx";
import { mainItems, reposItem, siteItems, useShellContext, withCount } from "../ui/shell/nav.tsx";
import { densities, themes, usePrefs, widths } from "../ui/shell/prefs.ts";
import { RepoMark } from "../ui/shell/RepoMark.tsx";
import { useOrgPlace, useRepoPlace } from "../ui/shell/sections.tsx";
import { useSetPrefs } from "../ui/shell/useAppearance.ts";
import { usePinToggle } from "../ui/shell/usePin.ts";
import { settingsIndex, settingsLink } from "./settingsIndex.ts";

// Ctrl+K: goes to any page, section, repository, file or setting, and runs the commands of the interface.

type Kind = "page" | "repo" | "file" | "setting" | "command";
type Target = Pick<LinkProps, "to" | "params" | "search">;
type Row = {
  id: string;
  kind: Kind;
  label: string;
  icon: ReactNode;
  /** More words that find it. */
  words?: string;
  /** What it is, at the end of the row. */
  note?: string;
} & ({ go: Target } | { run: () => void });

const kinds: Kind[] = ["page", "repo", "file", "setting", "command"];
/** Rows of each kind while all kinds are shown, and when only one is. */
const FEW = 5;
const MANY = 50;

const plain = (s: string) => s.normalize("NFD").replace(/[\u0300-\u036f]/g, "").toLowerCase();

/** How well a row answers: 0 its name begins with what was typed, 4 only its letters do, in order. */
const NO_MATCH = 9;
function rankOf(row: Row, query: string): number {
  const q = plain(query.trim());
  if (!q) return 0;
  const words = q.split(/\s+/);
  const label = plain(row.label);
  const name = row.kind === "repo" ? label.slice(label.indexOf("/") + 1) : label;
  if (label.startsWith(q) || name.startsWith(q)) return 0;
  if (label.includes(q)) return 1;
  if (words.every((w) => label.includes(w))) return 2;
  if (words.every((w) => plain(`${row.label} ${row.words ?? ""} ${row.note ?? ""}`).includes(w))) return 3;
  return row.kind === "file" ? 4 : NO_MATCH;
}

/** The rows that answer, the best first. */
const filter = (rows: Row[], query: string): Row[] =>
  rows
    .map((row) => ({ row, rank: rankOf(row, query) }))
    .filter((x) => x.rank < NO_MATCH)
    .sort((a, b) => a.rank - b.rank)
    .map((x) => x.row);

function useDebounced(v: string, ms: number) {
  const [d, setD] = useState(v);
  useEffect(() => {
    const h = window.setTimeout(() => setD(v), ms);
    return () => window.clearTimeout(h);
  }, [v, ms]);
  return d;
}

const icon = (name: IconName) => <Icon name={name} />;

/** The pages of the site and the sections of the open repository or organization, the hidden ones marked. */
function usePages(): Row[] {
  const t = useT("shell");
  const to = useT("org");
  const { user } = useViewer();
  const place = useRepoPlace();
  const org = useOrgPlace();
  const rows: Row[] = [];
  if (place) {
    const params = { owner: place.owner, name: place.name };
    const { main, code, hidden, settings } = place.nav;
    for (const it of [...main, ...code, ...hidden, ...(settings ? [settings] : [])]) {
      const isHidden = hidden.includes(it);
      const n = place.count(it.sub);
      rows.push({
        id: `sec:${it.sub}`, kind: "page", icon: icon(it.icon), go: { to: it.to, params },
        label: isHidden ? t("palette.hidden", { name: t(it.labelKey) }) : n ? withCount(t, t(it.labelKey), n) : t(it.labelKey),
        note: place.name,
      });
    }
  }
  if (org) {
    for (const it of org.tabs) rows.push({ id: `org:${it.tab}`, kind: "page", icon: icon(it.icon), label: to(`tab.${it.tab}`), note: org.title, go: { to: "/orgs/$org", params: { org: org.org }, search: { tab: it.tab } } });
  }
  const site = user ? [...mainItems, reposItem, ...siteItems(user.role === "admin")] : siteItems(false).slice(0, 1);
  for (const it of site) rows.push({ id: `page:${it.to}`, kind: "page", icon: icon(it.icon), label: t(it.labelKey), go: { to: it.to } });
  if (user) rows.push({ id: "page:profile", kind: "page", icon: icon("user"), label: t("user.profile"), go: { to: "/$owner", params: { owner: user.username } } });
  return rows;
}

/** Sections and options of the settings the user can open from here. */
function useSettingsRows(): Row[] {
  const t = useT("shell");
  const { user } = useViewer();
  const place = useRepoPlace();
  const org = useOrgPlace();
  if (!user) return [];
  const from = (kind: "account" | "repo" | "org" | "admin", at: { owner?: string; name?: string; org?: string }, where: string): Row[] =>
    settingsIndex(kind).flatMap((e) => [
      { id: `${kind}:${e.id}`, kind: "setting" as const, icon: icon(e.icon), label: e.label, note: where, go: settingsLink(kind, e.id, at) },
      ...e.options.map((o, i) => ({ id: `${kind}:${e.id}:${i}`, kind: "setting" as const, icon: icon(e.icon), label: o.label, note: `${where}, ${e.label}`, go: o.link ?? settingsLink(kind, e.id, at) })),
    ]);
  return [
    ...(place?.nav.settings ? from("repo", { owner: place.owner, name: place.name }, place.name) : []),
    ...(org?.settings ? from("org", { org: org.org }, org.title) : []),
    ...from("account", {}, t("settings.account")),
    ...(user.role === "admin" ? from("admin", {}, t("group.admin")) : []),
  ];
}

function useCommands(): Row[] {
  const t = useT("shell");
  const ta = useT("account");
  const { user } = useViewer();
  const shell = useShell();
  const { repo } = shell;
  const place = useRepoPlace();
  const pin = usePinToggle(place?.owner ?? "", place?.name ?? "");
  const prefs = usePrefs();
  const set = useSetPrefs();
  const signOut = useSignOut();
  const command = (id: string, name: IconName, label: string, run: () => void, words?: string): Row => ({ id: `cmd:${id}`, kind: "command", icon: icon(name), label, words, run });
  const go = (id: string, name: IconName, label: string, to: Target): Row => ({ id: `cmd:${id}`, kind: "command", icon: icon(name), label, go: to });
  const params = repo && { owner: repo.owner, name: repo.name };
  const writes = canWrite(repo?.permission);
  return [
    ...(user ? [command("todo", "todo", t("new.todo"), () => shell.create("todo"))] : []),
    ...(user && params ? [go("issue", "issue", t("new.issue"), { to: "/$owner/$name/issues/new", params })] : []),
    ...(writes && params
      ? [
          go("pull", "pr", t("new.pull"), { to: "/$owner/$name/pulls", params, search: { compare: true } }),
          go("release", "pkg", t("new.release"), { to: "/$owner/$name/releases/new", params }),
          go("file", "file", t("new.file"), { to: "/$owner/$name/new", params }),
          go("run", "play", t("new.run"), { to: "/$owner/$name/actions", params, search: { start: true } }),
        ]
      : []),
    ...(user
      ? [
          command("repo", "book", t("new.repo"), () => shell.create("repo")),
          go("import", "download", t("new.import"), { to: "/new/import" }),
          command("org", "users", t("new.org"), () => shell.create("org")),
        ]
      : []),
    command("switch", "swap", t("switch.title"), shell.openSwitcher),
    ...(place && pin ? [command("pin", "pin", `${pin.label}: ${place.name}`, pin.toggle)] : []),
    ...(shell.settings || shell.mode === "drawer" ? [] : [command("sidebar", "sidebar", t("keys.sidebar"), shell.toggleSidebar)]),
    command("keys", "info", t("keys.title"), shell.openKeys),
    ...themes.filter((x) => x !== prefs.theme).map((x) => command(`theme:${x}`, x === "light" ? "sun" : x === "dark" ? "moon" : x === "black" ? "contrast" : "monitor", `${ta("appearance.theme")}: ${ta(`theme.${x}`)}`, () => set({ theme: x }))),
    ...densities.filter((x) => x !== prefs.density).map((x) => command(`density:${x}`, "list", `${ta("appearance.density")}: ${ta(`density.${x}`)}`, () => set({ density: x }))),
    ...widths.filter((x) => x !== prefs.width).map((x) => command(`width:${x}`, "expand", `${ta("appearance.width")}: ${ta(`width.${x}`)}`, () => set({ width: x }))),
    ...(user ? [command("out", "logout", t("user.signOut"), () => void signOut())] : []),
  ];
}

const refRow = (r: RepoRef, build: ReturnType<ReturnType<typeof useBuilds>>): Row => ({
  id: `repo:${r.fullName}`, kind: "repo", icon: <RepoMark repo={r} size={18} build={build} />, label: r.fullName, note: build.mark === "none" ? undefined : build.label,
  go: { to: "/$owner/$name", params: { owner: r.owner, name: r.name } },
});

/** Pinned and recent repositories, then all of the user; what is typed is also looked for on the server. */
function useRepoRows(query: string): Row[] {
  const { user } = useViewer();
  const pins = usePinned().list;
  const recent = useRecent(user?.id);
  const mine = useMyRepos(!!user).data;
  const found = useRepoSearch(useDebounced(query.trim(), 200)).data;
  const all: RepoRef[] = [];
  const seen = new Set<string>();
  for (const r of [...pins, ...recent, ...(mine ?? []), ...(query.trim() ? found ?? [] : [])]) {
    if (seen.has(r.fullName)) continue;
    seen.add(r.fullName);
    all.push(r);
  }
  const q = plain(query.trim());
  const shown = all.filter((r) => q.split(/\s+/).every((w) => plain(r.fullName).includes(w))).slice(0, MANY);
  const build = useBuilds(shown.slice(0, 20).map((r) => r.fullName));
  return shown.map((r) => refRow(r, build(r.fullName)));
}

/** Files of the open repository, on its default branch. */
function useFileRows(query: string, enabled: boolean): Row[] {
  const { repo } = useShell();
  const on = enabled && !!repo && query.trim().length > 1;
  const files = useFiles(repo?.owner ?? "", repo?.name ?? "", repo?.defaultBranch ?? "", on);
  const paths = files.data?.paths;
  return useMemo(() => {
    if (!on || !paths) return [];
    return fuzzyFind(paths, query, MANY).map((path): Row => {
      const slash = path.lastIndexOf("/") + 1;
      return {
        id: `file:${path}`, kind: "file", icon: icon("file"), label: path.slice(slash), note: path.slice(0, Math.max(0, slash - 1)),
        go: { to: "/$owner/$name/blob", params: { owner: repo.owner, name: repo.name }, search: { ref: repo.defaultBranch, path } },
      };
    });
  }, [on, paths, query, repo]);
}

export function Palette({ onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT("shell");
  const navigate = useNavigate();
  const listId = useId();
  const ctx = useShellContext();
  const [typed, setTyped] = useState("");
  const query = useDeferredValue(typed);
  const [only, setOnly] = useState<Kind | null>(null);
  const [active, setActive] = useState(0);
  const signedIn = !!useViewer().user;

  const pages = usePages();
  const settings = useSettingsRows();
  const commands = useCommands();
  const repos = useRepoRows(query);
  const files = useFileRows(query, only === null || only === "file");
  const asked = query.trim() !== "";

  const groups: { kind: Kind; code?: boolean; rows: Row[] }[] = kinds
    .filter((k) => (only ? k === only : true))
    .map((kind) => {
      const limit = only ? MANY : asked ? FEW : kind === "page" ? 20 : kind === "setting" || kind === "file" ? 0 : FEW;
      const rows = kind === "repo" ? repos : kind === "file" ? files : filter(kind === "page" ? pages : kind === "setting" ? settings : commands, query);
      return { kind, rows: rows.slice(0, limit) };
    })
    .filter((g) => g.rows.length > 0)
    // The kind with the best answer comes first: Enter opens it.
    .sort((a, b) => rankOf(a.rows[0] as Row, query) - rankOf(b.rows[0] as Row, query));
  // The code itself is searched on its own page: offered last, so that Enter opens what was found by name.
  if (asked && ctx.kind === "repo" && (only === null || only === "file")) {
    const code: Row = { id: "code", kind: "file", icon: icon("search"), label: t("search.inRepo", { query: query.trim(), repo: ctx.name }), go: { to: "/$owner/$name/search", params: { owner: ctx.owner, name: ctx.name }, search: { q: query.trim() } } };
    groups.push({ kind: "file", code: true, rows: [code] });
  }
  const rows = groups.flatMap((g) => g.rows);
  const place = new Map(rows.map((row, i) => [row.id, i]));
  const at = Math.min(active, rows.length - 1);
  const close = () => onOpenChange(false);
  const open = (row: Row | undefined) => {
    if (!row) return;
    close();
    if ("run" in row) row.run();
    else void navigate(row.go);
  };
  const move = (by: number) => {
    const next = rows.length ? (at + by + rows.length) % rows.length : 0;
    setActive(next);
    document.getElementById(`${listId}-${next}`)?.scrollIntoView({ block: "nearest" });
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown") move(1);
    else if (e.key === "ArrowUp") move(-1);
    else if (e.key === "Enter") open(rows[at]);
    else return;
    e.preventDefault();
  };
  const choose = (k: Kind | null) => {
    setOnly(k);
    setActive(0);
  };
  const filters = kinds.filter((k) => (k !== "file" || ctx.kind === "repo") && (k !== "setting" || signedIn));
  return (
    <Dialog open onOpenChange={(o) => !o && close()} title={t("search.title")} className="sh-pal">
      <div className="pl">
        <label className="pl-in">
          <Icon name="search" />
          <input
            className="ui-input"
            type="search"
            role="combobox"
            aria-label={t("search.title")}
            aria-expanded={rows.length > 0}
            aria-controls={listId}
            aria-activedescendant={rows.length ? `${listId}-${at}` : undefined}
            placeholder={t(ctx.kind === "repo" ? "search.placeholderRepo" : "search.placeholder")}
            autoFocus
            autoComplete="off"
            spellCheck={false}
            value={typed}
            onChange={(e) => {
              setTyped(e.target.value);
              setActive(0);
            }}
            onKeyDown={onKey}
          />
        </label>
        <div className="sh-pal-f" role="group" aria-label={t("palette.filter")}>
          <button type="button" aria-pressed={only === null} onClick={() => choose(null)}>{t("palette.all")}</button>
          {filters.map((k) => <button key={k} type="button" aria-pressed={only === k} onClick={() => choose(only === k ? null : k)}>{t(`palette.${k}`)}</button>)}
        </div>
        <div id={listId} role="listbox" className="pl-list" aria-label={t("search.results")}>
          {groups.map((g) => (
            <div key={g.code ? "code" : g.kind} role="group" aria-label={t(g.code ? "repo.search" : `palette.${g.kind}`)}>
              {!only && !g.code && <div className="sh-pal-g" aria-hidden="true">{t(`palette.${g.kind}`)}</div>}
              {g.rows.map((row) => {
                const i = place.get(row.id) ?? 0;
                return (
                  <div key={row.id} id={`${listId}-${i}`} role="option" aria-selected={i === at} className="pl-item" onMouseMove={() => i !== at && setActive(i)} onClick={() => open(row)}>
                    {row.icon}
                    <b>{row.label}</b>
                    {row.note && <span className="pl-desc">{row.note}</span>}
                  </div>
                );
              })}
            </div>
          ))}
        </div>
        {rows.length === 0 && <p className="pl-st" role="status">{asked ? t("search.none") : t(`palette.hint.${only ?? "all"}`)}</p>}
        <p className="pl-keys" aria-hidden="true">
          <span><kbd>↑</kbd><kbd>↓</kbd> {t("search.keyMove")}</span>
          <span><kbd>↵</kbd> {t("search.keyOpen")}</span>
          <span><kbd>Esc</kbd> {t("search.keyClose")}</span>
        </p>
      </div>
    </Dialog>
  );
}
