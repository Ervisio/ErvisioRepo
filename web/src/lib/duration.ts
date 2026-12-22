import { currentLocale } from "../i18n/locale.ts";

const units: Record<string, number> = { ms: 0.001, s: 1, m: 60, h: 3600, d: 86400, w: 604800 };

/** Seconds of a duration as the settings write it ("90s", "1h30m", "14d"); undefined when it is not one. */
export function parseDuration(text: string): number | undefined {
  const s = text.trim();
  if (s === "0") return 0;
  if (!/^(\d+(\.\d+)?(ms|[smhdw]))+$/.test(s)) return undefined;
  let total = 0;
  for (const [, n, , unit] of s.matchAll(/(\d+(\.\d+)?)(ms|[smhdw])/g)) total += Number(n) * (units[unit ?? ""] ?? 0);
  return total;
}

/** The same duration without the zero parts the server appends ("2m0s" is "2m"). */
export const shortDuration = (text: string): string => text.replace(/^(\d+h)0m0s$/, "$1").replace(/^((\d+h)?\d+m)0s$/, "$1");

const parts = [
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
  ["second", 1],
] as const;

/** Seconds in words with at most two units, in the language of the interface: "1 min 20 s", "2 minutes". */
export function formatSeconds(seconds: number, unitDisplay: "short" | "long" = "short"): string {
  let rest = Math.max(0, Math.round(seconds));
  const out: string[] = [];
  for (const [unit, size] of parts) {
    const n = Math.floor(rest / size);
    rest -= n * size;
    if (n > 0 && out.length < 2) out.push(new Intl.NumberFormat(currentLocale(), { style: "unit", unit, unitDisplay }).format(n));
  }
  return out.length > 0 ? out.join(" ") : new Intl.NumberFormat(currentLocale(), { style: "unit", unit: "second", unitDisplay }).format(0);
}

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["week", 7 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];
let rtf: Intl.RelativeTimeFormat | undefined;

/** An instant as seen from now: "3 days ago", "in 2 hours". */
export function relativeTime(d: Date): string {
  rtf ??= new Intl.RelativeTimeFormat(currentLocale(), { numeric: "auto" });
  const s = (d.getTime() - Date.now()) / 1000;
  for (const [unit, secs] of steps) if (Math.abs(s) >= secs) return rtf.format(Math.round(s / secs), unit);
  return rtf.format(Math.round(s), "second");
}
