import { useMutation, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { ApiError, request } from "./http.ts";
import type { components } from "./schema";

type Schemas = components["schemas"];
export type TodoBoard = Schemas["TodoBoard"];
export type TodoItem = Schemas["TodoItem"];
export type TodoCategory = Schemas["TodoCategory"];
export type TodoView = Schemas["TodoView"];
export type TodoLink = Schemas["TodoLink"];
export type TodoPerson = Schemas["TodoPerson"];
export type TodoStatus = Schemas["TodoStatus"];
export type TodoPriority = Schemas["TodoPriority"];
export type TodoItemPatch = Schemas["TodoItemPatch"];
export type TodoItemCreate = Schemas["TodoItemCreate"];
export type TodoItemSaved = Schemas["TodoItemSaved"];
export type MyTodo = Schemas["MyTodo"];
export type MyTodoList = Schemas["MyTodoList"];
export type TodoScope = { owner: string; name: string } | { org: string };

const enc = encodeURIComponent;

export const statuses: readonly TodoStatus[] = ["todo", "doing", "done"];
export const priorities: readonly TodoPriority[] = ["none", "low", "medium", "high"];
export const maxItems = 500;
export const maxCategories = 64;
export const maxLinks = 8;

export function todoPath(scope: TodoScope) {
  return "org" in scope ? `/orgs/${enc(scope.org)}/todo` : `/repos/${enc(scope.owner)}/${enc(scope.name)}/todo`;
}

/** Stable text key of a list: "owner/name" or "org:name". */
export function scopeKey(scope: TodoScope) {
  return "org" in scope ? `org:${scope.org}` : `${scope.owner}/${scope.name}`;
}

export function scopeFromKey(key: string): TodoScope | undefined {
  if (key.startsWith("org:")) return key.length > 4 ? { org: key.slice(4) } : undefined;
  const [owner, name, ...rest] = key.split("/");
  return owner && name && !rest.length ? { owner, name } : undefined;
}

export const statusOf = (item: Pick<TodoItem, "status" | "completed">): TodoStatus => item.status ?? (item.completed ? "done" : "todo");

/** Items as written by this client: always with status, so the server takes every field from here. */
export function writeBoard({ revision, categories, items }: TodoBoard) {
  return {
    revision,
    categories,
    items: items.map((item) => {
      const status = statusOf(item);
      return {
        id: item.id,
        title: item.title,
        completed: status === "done",
        status,
        categoryId: item.categoryId,
        assigneeId: item.assigneeId,
        due: item.due,
        priority: item.priority ?? "none",
        notes: item.notes,
        links: item.links?.map(({ kind, ref, repo }) => ({ kind, ref, repo })),
      };
    }),
  };
}

function patched(item: TodoItem, patch: TodoItemPatch): TodoItem {
  const next = { ...item };
  if (patch.title !== undefined) next.title = patch.title;
  if (patch.status !== undefined) Object.assign(next, { status: patch.status, completed: patch.status === "done" });
  if (patch.priority !== undefined) next.priority = patch.priority;
  if (patch.due !== undefined) next.due = patch.due || undefined;
  if (patch.notes !== undefined) next.notes = patch.notes;
  if (patch.categoryId !== undefined) next.categoryId = patch.categoryId || undefined;
  return next;
}

export function todoAccessDenied(error: unknown) {
  return error instanceof ApiError && [401, 403, 404].includes(error.status);
}

export function newTodoId() {
  const parts = crypto.getRandomValues(new Uint8Array(16));
  const bytes = Array.from(parts, (value, index) => {
    const adjusted = index === 6 ? (value & 15) | 64 : index === 8 ? (value & 63) | 128 : value;
    return adjusted.toString(16).padStart(2, "0");
  });
  return [bytes.slice(0, 4), bytes.slice(4, 6), bytes.slice(6, 8), bytes.slice(8, 10), bytes.slice(10)]
    .map((part) => part.join("")).join("-");
}

const boardKey = (viewer: string | undefined, scope: TodoScope) => ["todo", viewer, todoPath(scope)];

/** After any write: the list itself, My ToDo and the repository tab count. */
function afterWrite(client: QueryClient, viewer: string | undefined, scope: TodoScope, board?: TodoBoard) {
  if (board) client.setQueryData<TodoView>(boardKey(viewer, scope), (view) => view && { ...view, board });
  void client.invalidateQueries({ queryKey: ["todo", "mine"] });
  if (!("org" in scope)) void client.invalidateQueries({ queryKey: ["repos", "one", scope.owner, scope.name] });
}

export function useTodo(scope: TodoScope, viewer: string | undefined) {
  const path = todoPath(scope);
  const key = boardKey(viewer, scope);
  const client = useQueryClient();
  const query = useQuery({
    queryKey: key,
    enabled: !!viewer,
    queryFn: () => request<TodoView>("GET", path),
    retry: false,
    gcTime: 0,
  });
  const refresh = (error: unknown) => {
    if (todoAccessDenied(error) || (error instanceof ApiError && error.status === 409)) {
      return client.invalidateQueries({ queryKey: key });
    }
  };
  const save = useMutation({
    mutationFn: (board: TodoBoard) => request<TodoBoard>("PUT", path, writeBoard(board)),
    onMutate: async (board) => {
      await client.cancelQueries({ queryKey: key });
      // Optimistic: the list moves at once; the answer or a refresh replaces it.
      client.setQueryData<TodoView>(key, (view) => view && { ...view, board });
    },
    onSuccess: (board) => afterWrite(client, viewer, scope, board),
    // The optimistic list may be wrong now: read it again (conflicts, lost access, validation).
    onError: () => client.invalidateQueries({ queryKey: key }),
  });
  const update = useMutation({
    mutationFn: ({ id, patch }: { id: string; patch: TodoItemPatch }) =>
      request<TodoItemSaved>("PATCH", `${path}/items/${enc(id)}`, patch),
    onMutate: async ({ id, patch }) => {
      await client.cancelQueries({ queryKey: key });
      // Optimistic for the plain fields (a checkbox answers at once); the answer brings the rest.
      client.setQueryData<TodoView>(key, (view) => view && {
        ...view,
        board: { ...view.board, items: view.board.items.map((item) => (item.id === id ? patched(item, patch) : item)) },
      });
    },
    onSuccess: (saved) => afterWrite(client, viewer, scope, saved.board),
    onError: () => client.invalidateQueries({ queryKey: key }),
  });
  const create = useMutation({
    mutationFn: (item: TodoItemCreate) => request<TodoItemSaved>("POST", `${path}/items`, item),
    onMutate: () => client.cancelQueries({ queryKey: key }),
    onSuccess: (saved) => afterWrite(client, viewer, scope, saved.board),
    onError: refresh,
  });
  const preference = useMutation({
    mutationFn: (collapsed: boolean) => request("PATCH", path, { collapsed }),
    onMutate: () => client.cancelQueries({ queryKey: key }),
    onSuccess: (_, collapsed) => client.setQueryData<TodoView>(key, (view) => view && { ...view, collapsed }),
    onError: (error) => {
      if (todoAccessDenied(error)) return client.invalidateQueries({ queryKey: key });
    },
  });
  return { query, save, update, create, preference };
}

/** People who can be assigned an item of the list. */
export const useTodoPeople = (scope: TodoScope | undefined, enabled = true) =>
  useQuery({
    queryKey: ["todo", "people", scope && todoPath(scope)],
    enabled: !!scope && enabled,
    queryFn: () => request<TodoPerson[]>("GET", `${todoPath(scope as TodoScope)}/people`),
    retry: false,
    staleTime: 60_000,
  });

export const useMyTodos = (state: "open" | "done", enabled = true, poll: number | false = false) =>
  useQuery({
    queryKey: ["todo", "mine", state],
    enabled,
    refetchInterval: poll,
    queryFn: () => request<MyTodoList>("GET", `/user/todos?state=${state}`),
    retry: false,
  });

/** Adds or changes one item of any list (quick add, My ToDo), outside a mounted list. */
export function useTodoWrite() {
  const client = useQueryClient();
  const create = useMutation({
    mutationFn: ({ scope, item }: { scope: TodoScope; item: TodoItemCreate }) =>
      request<TodoItemSaved>("POST", `${todoPath(scope)}/items`, item),
    onSuccess: (_, { scope }) => refreshList(client, scope),
  });
  const update = useMutation({
    mutationFn: ({ scope, id, patch }: { scope: TodoScope; id: string; patch: TodoItemPatch }) =>
      request<TodoItemSaved>("PATCH", `${todoPath(scope)}/items/${enc(id)}`, patch),
    onSuccess: (_, { scope }) => refreshList(client, scope),
  });
  return { create, update };
}

function refreshList(client: QueryClient, scope: TodoScope) {
  const path = todoPath(scope);
  void client.invalidateQueries({ queryKey: ["todo"], predicate: (q) => q.queryKey[0] === "todo" && q.queryKey[2] === path });
  afterWrite(client, undefined, scope);
}

/* ---------- Dates: due days are local calendar days, "YYYY-MM-DD". ---------- */

export function localDay(date = new Date()) {
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** "YYYY-MM-DD" as a local date at midnight. */
export function parseDay(day: string) {
  const [y = 1970, m = 1, d = 1] = day.split("-").map(Number);
  return new Date(y, m - 1, d);
}

export function addDays(day: string, n: number) {
  const date = parseDay(day);
  date.setDate(date.getDate() + n);
  return localDay(date);
}

export type DueState = "late" | "today" | undefined;

export function dueState(item: Pick<TodoItem, "due" | "status" | "completed">, today = localDay()): DueState {
  if (!item.due || statusOf(item) === "done") return undefined;
  if (item.due < today) return "late";
  return item.due === today ? "today" : undefined;
}

export const isLate = (item: Pick<TodoItem, "due" | "status" | "completed">, today = localDay()) => dueState(item, today) === "late";
