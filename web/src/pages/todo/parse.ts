import { addDays, localDay, type TodoPerson, type TodoPriority } from "../../api/todos.ts";

/** What a quick add line says beside the title. */
export type QuickParse = { title: string; assignee?: TodoPerson; priority?: Exclude<TodoPriority, "none">; due?: string };

const priorityWords: Record<string, QuickParse["priority"]> = {
  high: "high", alta: "high", medium: "medium", media: "medium", low: "low", bassa: "low",
};
const dayWords: Record<string, number> = { today: 0, oggi: 0, tomorrow: 1, domani: 1 };

/**
 * Tokens of a quick add line, each taken once: `@user` (someone who can be assigned), `!high` / `!medium` /
 * `!low`, and a due day (today, tomorrow, YYYY-MM-DD, DD/MM or DD/MM/YYYY). The rest is the title.
 */
export function parseQuick(text: string, people: readonly TodoPerson[] | undefined, today = localDay()): QuickParse {
  const out: QuickParse = { title: "" };
  const words: string[] = [];
  for (const word of text.split(/\s+/).filter(Boolean)) {
    const lower = word.toLowerCase();
    if (!out.assignee && lower.length > 1 && lower.startsWith("@")) {
      const person = people?.find((p) => p.username.toLowerCase() === lower.slice(1));
      if (person) {
        out.assignee = person;
        continue;
      }
    }
    const priority = lower.startsWith("!") ? priorityWords[lower.slice(1)] : undefined;
    if (!out.priority && priority) {
      out.priority = priority;
      continue;
    }
    if (!out.due) {
      const shift = dayWords[lower];
      const due = shift !== undefined ? addDays(today, shift) : parseDate(lower, today);
      if (due) {
        out.due = due;
        continue;
      }
    }
    words.push(word);
  }
  out.title = words.join(" ");
  return out;
}

function parseDate(word: string, today: string) {
  const iso = /^(\d{4})-(\d{2})-(\d{2})$/.exec(word);
  if (iso) return day(Number(iso[1]), Number(iso[2]), Number(iso[3]));
  const short = /^(\d{1,2})\/(\d{1,2})(?:\/(\d{4}))?$/.exec(word);
  if (!short) return undefined;
  const [d, m] = [Number(short[1]), Number(short[2])];
  if (short[3]) return day(Number(short[3]), m, d);
  // Without a year, a day already gone means next year.
  const year = Number(today.slice(0, 4));
  const due = day(year, m, d);
  return due && due < today ? day(year + 1, m, d) : due;
}

function day(y: number, m: number, d: number) {
  const date = new Date(y, m - 1, d);
  if (y < 1900 || y > 9999 || date.getFullYear() !== y || date.getMonth() !== m - 1 || date.getDate() !== d) return undefined;
  return localDay(date);
}
