import { currentLocale, format } from "./locale.ts";

type Messages = Record<string, string>;

const locale = currentLocale();
let catalog: Record<string, Messages> = {};

/** Loads the messages of the browser's language (one script per language). Call once before rendering. */
export async function loadMessages(): Promise<void> {
  catalog = (await (locale === "it" ? import("./it.ts") : import("./en.ts"))).default;
}

/**
 * Returns a translate function bound to one namespace (src/i18n/<lang>/<namespace>.json).
 * Both languages have the same keys (scripts/check-i18n.mjs), so there is no second language to fall back to.
 */
export function useT(namespace: string) {
  const messages = catalog[`./${locale}/${namespace}.json`];
  return (key: string, params?: Record<string, string | number>): string => format(messages?.[key] ?? key, params);
}

/** The keys of a namespace that begin with `prefix`, for the lists built from the messages (the search of the settings). */
export const messageKeys = (namespace: string, prefix: string): string[] =>
  Object.keys(catalog[`./${locale}/${namespace}.json`] ?? {}).filter((k) => k.startsWith(prefix));

/** One message, outside a component. */
export const message = (namespace: string, key: string): string => catalog[`./${locale}/${namespace}.json`]?.[key] ?? key;
