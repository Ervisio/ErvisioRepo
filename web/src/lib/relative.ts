import { currentLocale } from "../i18n/locale.ts";

const rtf = new Intl.RelativeTimeFormat(currentLocale(), { numeric: "auto" });
const short = new Intl.RelativeTimeFormat(currentLocale(), { numeric: "auto", style: "short" });
const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["week", 7 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];

function format(f: Intl.RelativeTimeFormat, d: Date): string {
  const s = (d.getTime() - Date.now()) / 1000;
  for (const [unit, secs] of steps) if (Math.abs(s) >= secs) return f.format(Math.round(s / secs), unit);
  return f.format(Math.round(s), "second");
}

/** An instant as seen from now: "3 days ago", "in 2 hours", in the language of the interface. */
export const relative = (d: Date): string => format(rtf, d);

/** "6 min. ago", for labels with little room. */
export const relativeShort = (iso: string): string => format(short, new Date(iso));

/** "Today", "Yesterday": the day unit alone. */
export const relativeDay = (days: number): string => rtf.format(days, "day");
