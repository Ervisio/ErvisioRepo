export const themes = ["system", "light", "dark", "oled", "soft"] as const;
export type Theme = (typeof themes)[number];

// localStorage only caches the last theme so the first paint has no flash.
// The server value (the user's preference) always wins once loaded.
const themeKey = "ervisio.theme";

export function parseTheme(value: unknown): Theme {
  return themes.find((x) => x === value) ?? "system";
}

function readCache(key: string): string | null {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}

function writeCache(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // storage unavailable: the cache only avoids a flash
  }
}

let currentTheme: Theme = "system";
const dark = typeof matchMedia === "function" ? matchMedia("(prefers-color-scheme: dark)") : undefined;

function paint() {
  const root = document.documentElement;
  // The kit rules are scoped to the Console, the only layout since 1.37.
  root.dataset.layout = "console";
  // oled and soft are the classic palettes (dark and light scheme); the others use the GitHub palette.
  const scheme = currentTheme === "system" ? (dark?.matches === false ? "light" : "dark") : currentTheme === "oled" ? "dark" : currentTheme === "soft" ? "light" : currentTheme;
  root.dataset.theme = scheme;
  if (currentTheme === "oled" || currentTheme === "soft") root.dataset.palette = "classic";
  else delete root.dataset.palette;
}

/** Applies the cached theme to <html>. Call once before rendering. */
export function initTheme() {
  currentTheme = parseTheme(readCache(themeKey));
  dark?.addEventListener("change", paint);
  paint();
}

/** Applies the theme of the user's preferences (undefined: follow the system). */
export function applyTheme(theme: Theme | undefined) {
  currentTheme = parseTheme(theme);
  writeCache(themeKey, currentTheme);
  paint();
}
