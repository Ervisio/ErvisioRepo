import { useRouter } from "@tanstack/react-router";
import { useEffect, useSyncExternalStore } from "react";
import { usePathname } from "./nav.tsx";
import { useShortcut } from "./shortcuts.tsx";

// Previous and next on a page opened from a list (a run, a commit, a release, an issue): the list remembers the
// addresses it showed, in order, and the page finds itself there.

let list: readonly string[] = [];
/** The item a list shows beside itself, while the address is the one of the list. */
let shown: string | undefined;
const listeners = new Set<() => void>();
const subscribe = (fn: () => void) => {
  listeners.add(fn);
  return () => listeners.delete(fn);
};
const same = (a: readonly string[], b: readonly string[]) => a.length === b.length && a.every((x, i) => x === b[i]);

const tell = () => listeners.forEach((fn) => fn());

/** Called by a list with the addresses of its items, as the links write them (path only); `open`: the one it shows beside itself. */
export function useStepList(paths: readonly string[] | undefined, open?: string) {
  const key = paths?.join("\n");
  useEffect(() => {
    if (!key) return;
    const next = key.split("\n");
    if (same(list, next)) return;
    list = next;
    tell();
  }, [key]);
  useEffect(() => {
    if (!open) return;
    shown = open;
    tell();
    return () => {
      shown = undefined;
      tell();
    };
  }, [open]);
}

/** The neighbours of the open page in the list it was opened from; undefined when there was none. */
export function useSteps(): { prev?: string; next?: string } | undefined {
  const pathname = usePathname();
  const all = useSyncExternalStore(subscribe, () => list);
  const beside = useSyncExternalStore(subscribe, () => shown);
  const at = all.indexOf(beside ?? pathname);
  if (at < 0 || all.length < 2) return undefined;
  return { prev: all[at - 1], next: all[at + 1] };
}

/**
 * J and K: on a page opened from a list, the next and the previous item; on a list, the focus goes from row to row.
 * A list says where its links are: data-list="<selector of the main link of a row>".
 */
export function useListKeys() {
  const steps = useSteps();
  const router = useRouter();
  const move = (by: 1 | -1) => {
    if (steps) {
      const to = by > 0 ? steps.next : steps.prev;
      if (to) void router.navigate({ href: to });
      return;
    }
    const lists = [...document.querySelectorAll<HTMLElement>("#main [data-list]")];
    const links = lists.flatMap((l) => [...l.querySelectorAll<HTMLElement>(l.dataset.list || "a")]).filter((a) => a.checkVisibility());
    if (links.length === 0) return;
    const at = links.findIndex((a) => a === document.activeElement);
    const next = links[at < 0 ? 0 : Math.min(Math.max(at + by, 0), links.length - 1)];
    next?.focus({ preventScroll: true });
    next?.scrollIntoView({ block: "nearest" });
  };
  useShortcut("j", () => move(1));
  useShortcut("k", () => move(-1));
}

const enc = encodeURIComponent;
/** Address of a page below a repository, as the router writes it. */
export const repoPath = (owner: string, name: string, ...rest: string[]) => `/${[owner, name, ...rest].map(enc).join("/")}`;
