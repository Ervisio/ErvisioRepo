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
