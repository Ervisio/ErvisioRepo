import { useLayoutEffect, useState, useSyncExternalStore, type RefObject } from "react";

// Room there really is: the window for the shell, #main for the pages, which have a sidebar beside them. The styles
// of the pages use @container main with the same numbers.

const appWidth = () => document.documentElement.clientWidth;
const onResize = (fn: () => void) => {
  window.addEventListener("resize", fn);
  return () => window.removeEventListener("resize", fn);
};

/** Width of the window, for the shell. */
export const useAppWidth = () => useSyncExternalStore(onResize, appWidth);
/** The shell of a phone: drawer, strip at the bottom, menus as sheets. */
export const PHONE = 760;
export const usePhone = () => useSyncExternalStore(onResize, () => appWidth() <= PHONE);

/** Under this width of the window a list and its open item are never side by side. */
export const SPLIT_ROOM = 1000;

let main: HTMLElement | null = null;
const listeners = new Set<() => void>();
const observer = typeof ResizeObserver === "function" ? new ResizeObserver(() => listeners.forEach((fn) => fn())) : undefined;

/** Ref of #main, given by the shell. */
export function watchMain(el: HTMLElement | null) {
  observer?.disconnect();
  main = el;
  if (!el) return;
  observer?.observe(el);
  // The header ends where the page does, not over its scrollbar.
  el.parentElement?.style.setProperty("--scrollbar", `${el.offsetWidth - el.clientWidth}px`);
}

/** Room inside an element, its padding apart; a guess until it is on screen. For what lays itself out in the room it gets: a diff beside a list. */
export function useBoxWidth(ref: RefObject<HTMLElement | null>): number {
  const [width, setWidth] = useState(mainWidth);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const measure = () => {
      const s = getComputedStyle(el);
      setWidth(el.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight));
    };
    measure();
    const box = new ResizeObserver(measure);
    box.observe(el);
    return () => box.disconnect();
  }, [ref]);
  return width;
}

const mainWidth = () => main?.clientWidth ?? appWidth();

/** True while the room for the page is at most `max` pixels wide. */
export function useNarrow(max: number): boolean {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => mainWidth() <= max,
  );
}
/** The same, once, for code that runs on an event. */
export const isNarrow = (max: number) => mainWidth() <= max;
