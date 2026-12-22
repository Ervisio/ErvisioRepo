import { useEffect, useRef } from "react";
import { usePrefs } from "./prefs.ts";

// Shortcuts made of one key. They work outside text fields, without modifiers, and with no dialog, menu or list
// open; the switch in Settings > Appearance turns them off (WCAG 2.1.4). One listener for all: a page can claim a key
// the shell uses too (the ToDo page takes N for its own field).

type Handler = (e: KeyboardEvent) => void;
const handlers = new Map<string, { run: Handler; claim: boolean }[]>();
let on = true;

export const typing = (el: EventTarget | null) =>
  el instanceof HTMLElement && (el.isContentEditable || (el.matches("input, textarea, select") && !el.matches("[type=checkbox], [type=radio]")));

/** Something is open over the page and has the keyboard. */
export const layerOpen = () => [...document.querySelectorAll("[role=dialog], [role=alertdialog], [role=menu], [role=listbox]")].some((el) => el.checkVisibility());

function onKey(e: KeyboardEvent) {
  if (!on || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.defaultPrevented || e.isComposing) return;
  const all = handlers.get(e.key.toLowerCase());
  const fn = (all?.findLast((h) => h.claim) ?? all?.at(-1))?.run;
  if (!fn || typing(e.target) || layerOpen()) return;
  e.preventDefault();
  fn(e);
}

/** Listens for the shortcuts; mounted once by the shell. */
export function useShortcutKeys() {
  const { singleKeys } = usePrefs();
  useEffect(() => {
    on = singleKeys;
  }, [singleKeys]);
  useEffect(() => {
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, []);
}

/** While mounted (and `enabled`), `key` runs `handler`; `claim` puts it before the ones of the shell. */
export function useShortcut(key: string, handler: Handler, enabled = true, claim = false) {
  const latest = useRef(handler);
  useEffect(() => {
    latest.current = handler;
  });
  useEffect(() => {
    if (!enabled) return;
    const fn = { run: (e: KeyboardEvent) => latest.current(e), claim };
    handlers.set(key, [...(handlers.get(key) ?? []), fn]);
    return () => {
      handlers.set(key, (handlers.get(key) ?? []).filter((x) => x !== fn));
    };
  }, [key, enabled, claim]);
}

/** Every shortcut, for the list opened with "?". `single` ones follow the switch. */
export const shortcutList: { keys: string[]; labelKey: string; single?: boolean }[] = [
  { keys: ["Ctrl K", "/"], labelKey: "keys.palette" },
  { keys: ["B"], labelKey: "keys.sidebar", single: true },
  { keys: ["R"], labelKey: "keys.switcher", single: true },
  { keys: ["T"], labelKey: "keys.file", single: true },
  { keys: ["N"], labelKey: "keys.todo", single: true },
  { keys: ["J", "K"], labelKey: "keys.step", single: true },
  { keys: ["V"], labelKey: "keys.split", single: true },
  { keys: ["?"], labelKey: "keys.help", single: true },
  { keys: ["Esc"], labelKey: "keys.close" },
];
