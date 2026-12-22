import { useSyncExternalStore } from "react";
import type { UserPreferences } from "../../api/preferences.ts";

// The interface preferences on this page: theme, accent, density, page width, sidebar, shortcuts. localStorage keeps a
// copy, so the first paint is already right; the preferences of the account always win once loaded. A visitor
// without an account has only the copy.

export type Prefs = Omit<UserPreferences, "layout">;

export const themes = ["system", "light", "dark", "black"] as const satisfies readonly Prefs["theme"][];
export const accents = ["blue", "lilac", "green", "orange", "pink"] as const satisfies readonly Prefs["accent"][];
export const densities = ["comfortable", "compact"] as const satisfies readonly Prefs["density"][];
export const widths = ["centered", "full"] as const satisfies readonly Prefs["width"][];
export const sidebarNavs = ["open", "rail"] as const satisfies readonly Prefs["sidebarNav"][];
export const sidebarReadings = ["auto", "open", "rail"] as const satisfies readonly Prefs["sidebarReading"][];

export const defaults: Prefs = {
  theme: "system", accent: "blue", density: "comfortable", width: "centered", sidebarNav: "open", sidebarReading: "auto", splitView: false, singleKeys: true,
};

const key = "ervisio.prefs";
/** The theme of 1.37 and before, read once. */
const oldThemeKey = "ervisio.theme";
const oldThemes: Record<string, Prefs["theme"]> = { oled: "black", soft: "light" };

const one = <T extends string>(all: readonly T[], value: unknown, otherwise: T): T => all.find((x) => x === value) ?? otherwise;
const flag = (value: unknown, otherwise: boolean) => (typeof value === "boolean" ? value : otherwise);

/** Reads preferences from anywhere (the cache, a newer server): what is unknown takes the default. */
export function parsePrefs(value: unknown): Prefs {
  const v = (typeof value === "object" && value !== null ? value : {}) as Record<string, unknown>;
  return {
    theme: one(themes, oldThemes[String(v.theme)] ?? v.theme, defaults.theme),
    accent: one(accents, v.accent, defaults.accent),
    density: one(densities, v.density, defaults.density),
    width: one(widths, v.width, defaults.width),
    sidebarNav: one(sidebarNavs, v.sidebarNav, defaults.sidebarNav),
    sidebarReading: one(sidebarReadings, v.sidebarReading, defaults.sidebarReading),
    splitView: flag(v.splitView, defaults.splitView),
    singleKeys: flag(v.singleKeys, defaults.singleKeys),
  };
}

function readCache(): Prefs {
  try {
    const stored = localStorage.getItem(key);
    return parsePrefs(stored ? JSON.parse(stored) : { theme: localStorage.getItem(oldThemeKey) });
  } catch {
    return defaults;
  }
}

let current = defaults;
const listeners = new Set<() => void>();
const light = typeof matchMedia === "function" ? matchMedia("(prefers-color-scheme: light)") : undefined;

function paint() {
  const root = document.documentElement;
  root.dataset.theme = current.theme === "system" ? (light?.matches ? "light" : "dark") : current.theme;
  root.dataset.accent = current.accent;
  root.dataset.density = current.density;
  root.dataset.width = current.width;
}

/** Applies the cached preferences to <html>. Call once before rendering. */
export function initPrefs() {
  current = readCache();
  light?.addEventListener("change", paint);
  // Another tab of the same browser changed them.
  window.addEventListener("storage", (e) => {
    if (e.key !== key) return;
    current = readCache();
    paint();
    listeners.forEach((fn) => fn());
  });
  paint();
}

/** Applies preferences to this page at once and keeps them for the next visit. */
export function applyPrefs(patch: Partial<Prefs>) {
  const next = parsePrefs({ ...current, ...patch });
  if (JSON.stringify(next) === JSON.stringify(current)) return;
  current = next;
  try {
    localStorage.setItem(key, JSON.stringify(current));
    localStorage.removeItem(oldThemeKey);
  } catch {
    // storage unavailable: the cache only avoids a flash
  }
  paint();
  listeners.forEach((fn) => fn());
}

export function usePrefs(): Prefs {
  return useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => current,
  );
}
