import * as RDialog from "@radix-ui/react-dialog";
import { useRouterState } from "@tanstack/react-router";
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { ApiError } from "../../api/http.ts";
import { useOrg, useSession } from "../../api/identity.ts";
import { useRepo, useSetHiddenSections, type Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button } from "../Button.tsx";
import { useToast } from "../Toast.tsx";
import { useReturnFocus } from "../useReturnFocus.ts";
import { BottomStrip } from "./BottomStrip.tsx";
import { SettingsSlotContext, ShellApiContext, type ShellApi, type ShellDialogs, type SidebarMode } from "./context.ts";
import { useKeepSnapshot, useRememberRepo, useViewer } from "./data.ts";
import { focusFileField, GoToFileLayer } from "./GoToFileKey.tsx";
import { Header, PhoneRow } from "./Header.tsx";
import { KeysDialog } from "./KeysDialog.tsx";
import { useLiveChanges } from "./live.ts";
import { readingPage, repoSub, settingsKind, usePageSearch, usePathname, useShellContext, type SettingsKind, type ShellContext } from "./nav.tsx";
import { usePrefs, type Prefs } from "./prefs.ts";
import { useQuickTodo } from "./QuickTodo.tsx";
import { Rail } from "./Rail.tsx";
import { RailTips } from "./RailTips.tsx";
import { RepoSwitcher } from "./RepoSwitcher.tsx";
import { SettingsSidebar } from "./SettingsSidebar.tsx";
import { Sidebar } from "./Sidebar.tsx";
import { layerOpen, typing, useShortcut, useShortcutKeys } from "./shortcuts.tsx";
import { useListKeys } from "./steps.ts";
import { useSetPrefs } from "./useAppearance.ts";
import { PHONE, SPLIT_ROOM, useAppWidth, watchMain } from "./width.ts";

/** Under this width the full column would leave too little to the page: the rail, and the column over the page. */
const WIDE = 1280;
/** The settings keep their column down to here, then their menu is a select in the page. */
const SETTINGS_COLUMN = 1000;
/** Pages that need the width open the column by themselves only from here. */
const VERY_WIDE = 1680;

function modeOf(width: number, settings: SettingsKind | undefined, reading: boolean, prefs: Prefs): SidebarMode {
  if (width <= PHONE) return "drawer";
  if (settings) return width >= SETTINGS_COLUMN ? "open" : "rail";
  if (width < WIDE) return "rail";
  if (!reading) return prefs.sidebarNav;
  return prefs.sidebarReading === "auto" ? (width >= VERY_WIDE ? "open" : "rail") : prefs.sidebarReading;
}

const isMissing = (e: unknown) => e instanceof ApiError && (e.status === 404 || e.status === 403);

/** The settings the user may really open: the others show their page with the normal navigation. Unknown rights count as given, so nothing moves while loading. */
function useSettings(ctx: ShellContext, repo: Repo | undefined, missing: boolean): SettingsKind | undefined {
  const kind = settingsKind(ctx, usePathname(), usePageSearch());
  const { user } = useViewer();
  const org = useOrg(ctx.kind === "org" ? ctx.org : "", ctx.kind === "org");
  const admin = user?.role === "admin";
  if (!kind || !user) return undefined;
  if (kind === "repo") return missing || (repo && repo.permission !== "admin") ? undefined : kind;
  if (kind === "org") return org.isError || (org.data && org.data.role !== "owner" && !admin) ? undefined : kind;
  return kind === "admin" && !admin ? undefined : kind;
}

/** Address of the last page outside the settings of the account and of the instance, for their way back. */
function useLastOutside(settings: SettingsKind | undefined): string {
  const href = useRouterState({ select: (s) => s.location.href });
  const [last, setLast] = useState("/");
  if (settings !== "account" && settings !== "admin" && last !== href) setLast(href);
  return last;
}

/**
 * The shell of 1.38: a sidebar (open, reduced to icons, or over the page), a header of one row, the page, and on
 * phones a strip at the bottom. The document does not scroll: #main does, so what sticks inside a page sticks at 0.
 */
export function Shell({ children, dialogs }: { children: ReactNode; dialogs: ShellDialogs }) {
  const t = useT("shell");
  const ctx = useShellContext();
  const pathname = usePathname();
  const search = usePageSearch();
  const session = useSession();
  const { user } = useViewer();
  const inRepo = ctx.kind === "repo";
  const repoQuery = useRepo(inRepo ? ctx.owner : "", inRepo ? ctx.name : "", inRepo);
  const missingRepo = inRepo && repoQuery.isError && isMissing(repoQuery.error);
  const repo = inRepo ? repoQuery.data : undefined;
  const orgQuery = useOrg(ctx.kind === "org" ? ctx.org : "", ctx.kind === "org");
  const missingOrg = orgQuery.isError && isMissing(orgQuery.error);
  const org = missingOrg ? undefined : orgQuery.data;
  const settings = useSettings(ctx, repo, missingRepo);
  const back = useLastOutside(settings);
  const width = useAppWidth();
  const phone = width <= PHONE;
  const prefs = usePrefs();
  const setPrefs = useSetPrefs();
  const reading = !settings && readingPage(ctx, pathname, search, prefs.splitView && width >= SPLIT_ROOM);
  const mode = modeOf(width, settings, reading, prefs);

  const [over, setOver] = useState(false);
  const [layer, setLayer] = useState<"switcher" | "keys" | "palette" | "file" | null>(null);
  const [creating, setCreating] = useState<"repo" | "org" | null>(null);
  const [forking, setForking] = useState<Repo | null>(null);
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const quickTodo = useQuickTodo();

  useShortcutKeys();
  useKeepSnapshot();
  useLiveChanges(!!session.data);
  useRememberRepo(session.data?.id, repo, missingRepo && session.data && inRepo ? `${ctx.owner}/${ctx.name}` : undefined);
  useListKeys();
  useScrollKeys();

  // Any navigation closes the sidebar over the page.
  const place = `${pathname} ${JSON.stringify(search)}`;
  const [shownAt, setShownAt] = useState(place);
  if (shownAt !== place) {
    setShownAt(place);
    setOver(false);
  }

  // The window became wide enough for the column.
  if (over && mode === "open") setOver(false);

  const refocus = useRef(false);
  const toggleSidebar = useCallback(() => {
    if (over || width < WIDE) {
      if (over || mode !== "open") setOver(!over);
      return;
    }
    if (settings) return; // the column is the menu of the settings
    refocus.current = !!document.activeElement?.closest(".sh-bar, [data-bar-toggle]");
    setPrefs({ [reading ? "sidebarReading" : "sidebarNav"]: mode === "open" ? "rail" : "open" });
  }, [over, width, mode, settings, reading, setPrefs]);

  // The button that was pressed goes away with the column: the focus goes to the one that takes its place.
  useEffect(() => {
    if (!refocus.current) return;
    refocus.current = false;
    document.querySelector<HTMLElement>("[data-bar-toggle]")?.focus();
  }, [mode]);

  const signedIn = !!user;
  const api = useMemo<ShellApi>(
    () => ({
      mode, phone, settings, repo, missingRepo, org, missingOrg, toggleSidebar,
      openSwitcher: () => setLayer("switcher"),
      openPalette: () => setLayer("palette"),
      openKeys: () => setLayer("keys"),
      goToFile: () => !focusFileField() && setLayer("file"),
      create: (what) => (what === "todo" ? quickTodo?.open() : setCreating(what)),
      fork: setForking,
    }),
    [mode, phone, settings, repo, missingRepo, org, missingOrg, toggleSidebar, quickTodo],
  );
  useShortcut("b", toggleSidebar);
  useShortcut("r", api.openSwitcher);
  useShortcut("/", api.openPalette);
  useShortcut("t", api.goToFile, inRepo);
  useShortcut("?", api.openKeys);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey || e.key.toLowerCase() !== "k") return;
      e.preventDefault();
      // Not over a dialog of a page: what is written there would stay under another page.
      if (!document.querySelector(".ui-dialog:not(.sh-pal, .sh-help)")) setLayer("palette");
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const main = useRef<HTMLElement | null>(null);
  const root = useRef<HTMLDivElement>(null);
  const settingsSlot = useMemo(() => ({ inSidebar: !!settings && mode === "open", element: slot }), [settings, mode, slot]);
  const close = () => setLayer(null);
  return (
    <ShellApiContext.Provider value={api}>
      <div ref={root} className="sh" data-mode={mode} data-reading={reading || undefined}>
        <a
          href="#main"
          className="sh-skip"
          onClick={(e) => {
            // Focus alone: the address keeps its own hash (a line of code, a comment).
            e.preventDefault();
            main.current?.focus();
          }}
        >
          {t("nav.skip")}
        </a>
        {mode === "open" && (settings ? <SettingsSidebar kind={settings} back={back} slot={setSlot} /> : <Sidebar />)}
        {mode === "rail" && <Rail />}
        <div className="sh-page">
          <Header />
          <main
            ref={useCallback((el: HTMLElement | null) => {
              main.current = el;
              watchMain(el);
            }, [])}
            id="main"
            tabIndex={-1}
            className="sh-main"
            data-scroll-restoration-id="main"
            onScroll={(e) => reading && phone && hideStrip(root.current, e.currentTarget)}
          >
            <div className="sh-pg">
              {phone && <PhoneRow />}
              {repo && <HiddenNotice repo={repo} />}
              <SettingsSlotContext.Provider value={settingsSlot}>{children}</SettingsSlotContext.Provider>
            </div>
          </main>
          {phone && <BottomStrip />}
        </div>
        {mode === "rail" && <RailTips />}
      </div>
      {over && <Drawer onClose={() => setOver(false)} />}
      {layer === "switcher" && <RepoSwitcher onClose={close} />}
      {layer === "keys" && <KeysDialog onClose={close} />}
      <dialogs.Palette open={layer === "palette"} onOpenChange={(o) => setLayer(o ? "palette" : null)} />
      {signedIn && (
        <>
          <dialogs.NewRepo open={creating === "repo"} onOpenChange={(o) => setCreating(o ? "repo" : null)} />
          <dialogs.NewOrg open={creating === "org"} onOpenChange={(o) => setCreating(o ? "org" : null)} />
          {forking && <dialogs.Fork repo={forking} open onOpenChange={(o) => !o && setForking(null)} />}
        </>
      )}
      {layer === "file" && <GoToFileLayer Dialog={dialogs.GoToFile} onClose={close} />}
    </ShellApiContext.Provider>
  );
}

/** The sidebar over the page, on phones and when it is reduced to icons. Modal: Esc, a click outside and any navigation close it. */
function Drawer({ onClose }: { onClose: () => void }) {
  const t = useT("shell");
  const { singleKeys } = usePrefs();
  const returnFocus = useReturnFocus();
  return (
    <RDialog.Root open onOpenChange={(o) => !o && onClose()}>
      <RDialog.Portal>
        <RDialog.Overlay className="sh-shade" />
        <RDialog.Content
          className="sh-drawer"
          onCloseAutoFocus={returnFocus}
          aria-describedby={undefined}
          // A link to the page that is open already does not navigate.
          onClick={(e) => e.target instanceof Element && e.target.closest("a") && onClose()}
          onKeyDown={(e) => {
            if (e.key.toLowerCase() !== "b" || !singleKeys || e.ctrlKey || e.metaKey || e.altKey || typing(e.target)) return;
            e.preventDefault(); // or the shortcut of the page would open it again
            onClose();
          }}
        >
          <RDialog.Title className="sr-only">{t("sidebar.label")}</RDialog.Title>
          <Sidebar over />
        </RDialog.Content>
      </RDialog.Portal>
    </RDialog.Root>
  );
}

/** On the page of a section left out of the navigation, for the people who can bring it back. */
function HiddenNotice({ repo }: { repo: Repo }) {
  const t = useT("shell");
  const toast = useToast();
  const sub = repoSub(usePathname());
  const set = useSetHiddenSections(repo.owner, repo.name);
  const hidden = repo.hiddenSections;
  if (repo.permission !== "admin" || !hidden.some((s) => s === sub)) return null;
  const show = () =>
    set.mutate(hidden.filter((s) => s !== sub), {
      onSuccess: () => toast({ title: t("section.shown", { name: t(`repo.${sub}`) }), tone: "ok" }),
      onError: (e) => toast({ title: t("section.failed"), description: e.message, tone: "err" }),
    });
  return (
    <div className="sh-note">
      <span>{t("section.isHidden")}</span>
      <Button size="sm" onClick={show} disabled={set.isPending}>{t("section.show")}</Button>
    </div>
  );
}

/* ---------- Scrolling ---------- */

let lastTop = 0;
/** Phones, on the pages one reads: the strip goes away while scrolling down and comes back while scrolling up. */
function hideStrip(root: HTMLElement | null, main: HTMLElement) {
  const top = main.scrollTop;
  const moved = top - lastTop;
  if (Math.abs(moved) < 8) return;
  lastTop = top;
  root?.toggleAttribute("data-strip-off", moved > 0 && top > 80);
}

const SCROLL: Record<string, (main: HTMLElement) => number> = {
  PageDown: (m) => m.clientHeight * 0.9,
  PageUp: (m) => -m.clientHeight * 0.9,
  ArrowDown: () => 40,
  ArrowUp: () => -40,
  End: (m) => m.scrollHeight,
  Home: (m) => -m.scrollHeight,
};

/** The document does not scroll: with the focus nowhere, the keys that would scroll it move the page. */
function useScrollKeys() {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target !== document.body || e.ctrlKey || e.metaKey || e.altKey || e.defaultPrevented) return;
      const main = document.getElementById("main");
      const by = SCROLL[e.key === " " ? (e.shiftKey ? "PageUp" : "PageDown") : e.key];
      if (!main || !by || layerOpen()) return;
      e.preventDefault();
      main.scrollBy({ top: by(main) });
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
}
