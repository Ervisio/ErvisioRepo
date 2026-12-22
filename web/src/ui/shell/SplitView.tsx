import { useLayoutEffect, useRef, type ReactNode } from "react";
import { useT } from "../../i18n/useT.ts";
import { Button } from "../Button.tsx";
import { usePrefs } from "./prefs.ts";
import { useShortcut } from "./shortcuts.tsx";
import { useSetPrefs } from "./useAppearance.ts";
import { SPLIT_ROOM, useAppWidth } from "./width.ts";

// Runs and commits: the list and the open item side by side. Off until somebody turns it on (V, the button of the
// toolbar, Settings > Appearance); the choice is a preference, and does nothing where there is no room for both.

export const useSplitRoom = () => useAppWidth() >= SPLIT_ROOM;

/** True when list and detail are to be shown together. */
export function useSplit(): boolean {
  const { splitView } = usePrefs();
  return useSplitRoom() && splitView;
}

/** V, on the pages that can be shown side by side: the lists and the pages of their items. */
export function useSplitKey(): () => void {
  const room = useSplitRoom();
  const { splitView } = usePrefs();
  const save = useSetPrefs();
  const toggle = () => save({ splitView: !splitView });
  useShortcut("v", toggle, room);
  return toggle;
}

/** The button of the toolbar of a list. */
export function SplitButton() {
  const t = useT("shell");
  const { splitView } = usePrefs();
  const toggle = useSplitKey();
  if (!useSplitRoom()) return null;
  const label = t(splitView ? "split.off" : "split.on");
  return <Button icon="split" variant="ghost" className="rp-ib ui-on" aria-pressed={splitView} aria-label={label} title={label} aria-keyshortcuts="V" onClick={toggle} />;
}

/** How far each list was scrolled: opening an item draws the list again, on the page of the item. */
const scrolled = new Map<string, number>();

/**
 * The two halves, under the toolbar. The list stays while the item scrolls with the page. `name` tells the lists
 * apart; `selected` is the open row.
 */
export function SplitView({ name, label, selected, tools, list, children }: { name: string; label: string; selected?: string; tools: ReactNode; list: ReactNode; children: ReactNode }) {
  const box = useRef<HTMLElement>(null);
  const root = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  // What sticks under the toolbar sticks under all of it, also when it takes two lines.
  useLayoutEffect(() => {
    const el = bar.current;
    if (!el) return;
    const measure = () => root.current?.style.setProperty("--spt", `${el.offsetHeight}px`);
    measure();
    const size = new ResizeObserver(measure);
    size.observe(el);
    return () => size.disconnect();
  }, []);
  useLayoutEffect(() => {
    if (box.current) box.current.scrollTop = scrolled.get(name) ?? 0;
  }, [name]);
  // J and K, or an item opened from elsewhere: its row is on screen.
  useLayoutEffect(() => {
    const row = box.current?.querySelector<HTMLElement>("[aria-current]");
    if (!box.current || !row) return;
    const { top, bottom } = row.getBoundingClientRect();
    const view = box.current.getBoundingClientRect();
    if (top < view.top) box.current.scrollTop -= view.top - top + 8;
    else if (bottom > view.bottom) box.current.scrollTop += bottom - view.bottom + 8;
  }, [selected]);
  return (
    <div className="ui-sp" ref={root}>
      <div className="ui-sp-t" ref={bar}>{tools}</div>
      <section className="ui-sp-l ui-dense" ref={box} aria-label={label} tabIndex={-1} onScroll={(e) => scrolled.set(name, e.currentTarget.scrollTop)}>
        {list}
      </section>
      <div className="ui-sp-r">{children}</div>
    </div>
  );
}
