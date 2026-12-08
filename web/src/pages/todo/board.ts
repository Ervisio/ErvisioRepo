import { isLate, localDay, statusOf, type TodoBoard, type TodoCategory, type TodoItem, type TodoPriority, type TodoStatus } from "../../api/todos.ts";

/* Pure operations on a shared list; the pages send the result with PUT (order, categories, deletions). */

export const uncategorized = "none";
export type Filter = "open" | "mine" | "late" | "done";
export const filters: readonly Filter[] = ["open", "mine", "late", "done"];
export type Direction = -1 | 1;

export const withStatus = (item: TodoItem, status: TodoStatus): TodoItem => ({ ...item, status, completed: status === "done" });

export function replaceItem(board: TodoBoard, item: TodoItem): TodoBoard {
  return { ...board, items: board.items.map((row) => (row.id === item.id ? item : row)) };
}

/** Swaps a row with its neighbour among the rows it is shown with (its group or column). */
export function swap<T extends { id: string }>(rows: T[], row: T, neighbor: T | undefined) {
  if (!neighbor) return rows;
  return rows.map((entry) => (entry.id === row.id ? neighbor : entry.id === neighbor.id ? row : entry));
}

/** Moves an item before (or after) another one, applying changes such as a new status or category. */
export function placeItem(items: TodoItem[], id: string, target: { before?: string; after?: string }, changes: (item: TodoItem) => TodoItem) {
  const item = items.find((row) => row.id === id);
  if (!item) return items;
  const rest = items.filter((row) => row.id !== id);
  const anchor = target.before ?? target.after;
  let at = anchor ? rest.findIndex((row) => row.id === anchor) : -1;
  if (at < 0) at = rest.length;
  else if (target.after) at += 1;
  rest.splice(at, 0, changes(item));
  return rest;
}

export function removeItem(board: TodoBoard, id: string): TodoBoard {
  return { ...board, items: board.items.filter((item) => item.id !== id) };
}

/** A deleted category leaves its items uncategorized. */
export function removeCategory(board: TodoBoard, id: string): TodoBoard {
  return {
    ...board,
    categories: board.categories.filter((category) => category.id !== id),
    items: board.items.map((item) => (item.categoryId === id ? { ...item, categoryId: undefined } : item)),
  };
}

export type Group = { key: string; category?: TodoCategory; index?: number; items: TodoItem[] };

/** Items by category, in category order, uncategorized last; empty groups are left out. */
export function groupItems(board: TodoBoard, items: TodoItem[]): Group[] {
  const known = new Set(board.categories.map((c) => c.id));
  const groups: Group[] = board.categories.map((category, index) => ({ key: category.id, category, index, items: [] }));
  const loose: Group = { key: uncategorized, items: [] };
  const byId = new Map(groups.map((g) => [g.key, g]));
  for (const item of items) {
    const group = item.categoryId && known.has(item.categoryId) ? byId.get(item.categoryId) : loose;
    group?.items.push(item);
  }
  return [...groups, loose].filter((g) => g.items.length > 0);
}

export function matches(item: TodoItem, filter: Filter, me: string | undefined, today = localDay()) {
  const status = statusOf(item);
  switch (filter) {
    case "open":
      return status !== "done";
    case "mine":
      return status !== "done" && !!me && item.assignee?.username === me;
    case "late":
      return isLate(item, today);
    case "done":
      return status === "done";
  }
}

export function inCategory(item: TodoItem, category: string | undefined) {
  if (!category) return true;
  if (category === uncategorized) return !item.categoryId;
  return item.categoryId === category;
}

export function counts(items: TodoItem[], me: string | undefined, today = localDay()): Record<Filter, number> {
  const out: Record<Filter, number> = { open: 0, mine: 0, late: 0, done: 0 };
  for (const item of items) for (const f of ["open", "mine", "late", "done"] as const) if (matches(item, f, me, today)) out[f]++;
  return out;
}

const priorityRank: Record<TodoPriority, number> = { high: 0, medium: 1, low: 2, none: 3 };
export const agendaGroups = ["late", "today", "next"] as const;
export type AgendaGroup = (typeof agendaGroups)[number];

/**
 * Open items by urgency: due day (undated last), then priority, then list order.
 * Items in `first` lead their group.
 */
export function agenda(items: TodoItem[], first: (item: TodoItem) => boolean, today = localDay()): Record<AgendaGroup, TodoItem[]> {
  const out: Record<AgendaGroup, TodoItem[]> = { late: [], today: [], next: [] };
  for (const item of items) {
    if (statusOf(item) === "done") continue;
    out[!item.due || item.due > today ? "next" : item.due < today ? "late" : "today"].push(item);
  }
  const order = (a: TodoItem, b: TodoItem) =>
    Number(first(b)) - Number(first(a)) ||
    (a.due ?? "9999").localeCompare(b.due ?? "9999") ||
    priorityRank[a.priority ?? "none"] - priorityRank[b.priority ?? "none"];
  for (const group of agendaGroups) out[group].sort(order);
  return out;
}
