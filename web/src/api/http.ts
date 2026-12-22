import { CSRF_HEADER, csrfToken, needsCSRF } from "./csrf.ts";

/** Problem document (RFC 9457) returned by the API, as a thrown error. */
export class ApiError extends Error {
  readonly status: number;
  readonly title: string;
  readonly detail?: string;
  readonly retryAfter?: number;
  /** Per-field problems of a 422 answer. */
  readonly errors?: { path: string; msg: string }[];
  /** Stable reason of the error, for translated messages ("invalid_credentials", "session_expired"...). */
  readonly code?: string;

  constructor(status: number, title: string, detail?: string, retryAfter?: number, errors?: { path: string; msg: string }[], code?: string) {
    super(detail ?? title);
    this.name = "ApiError";
    this.status = status;
    this.title = title;
    this.detail = detail;
    this.retryAfter = retryAfter;
    this.errors = errors;
    this.code = code;
  }
}

/** What happens when the session of the signed-in user ends (auth/SessionExpired.tsx). */
type SessionGuard = {
  /** The page belongs to somebody who signed in. */
  signedIn: () => boolean;
  /** Asks the user to sign in again over the current page; false when they do not. */
  signInAgain: (method: string) => Promise<boolean>;
};
let guard: SessionGuard | undefined;

export function guardSession(g: SessionGuard | undefined) {
  guard = g;
}

/** Asks the user to prove who they are over the current page (auth/ConfirmIdentity.tsx); false when they do not. */
let confirmIdentity: (() => Promise<boolean>) | undefined;

export function guardSensitive(ask: (() => Promise<boolean>) | undefined) {
  confirmIdentity = ask;
}

/** The user closed that question: the page stays as it is, ready for another try. */
export const isUnconfirmed = (e: unknown) => e instanceof ApiError && e.code === "confirmation_required";

/** The server wants a recent proof of who is there before a sensitive change. */
async function needsConfirmation(res: Response): Promise<boolean> {
  if (res.status !== 403) return false;
  const p = (await res.clone().json().catch(() => undefined)) as { code?: string } | undefined;
  return p?.code === "confirmation_required";
}

/**
 * Runs a request and, when the session ended meanwhile, repeats it once after the user signed in again.
 * The server then answers as to a stranger (X-Session: none), often with a 200 with less in it or a 404:
 * such an answer never reaches the page, which would change and lose what is being written on it.
 * A sensitive change that has to be confirmed first is repeated once in the same way.
 */
async function fetchWithSession(method: string, path: string, send: () => Promise<Response>): Promise<Response> {
  const watch = !path.startsWith("/auth/") && guard?.signedIn() ? guard : undefined;
  let res = await send();
  if (watch && res.headers.get("X-Session") === "none") {
    if (!(await watch.signInAgain(method))) throw new ApiError(401, "Unauthorized", undefined, undefined, undefined, "session_expired");
    res = await send();
  }
  if (confirmIdentity && (await needsConfirmation(res)) && (await confirmIdentity())) res = await send();
  if (res.ok) return res;
  throw await toError(res);
}

/**
 * JSON request against /api/v1 for endpoints that are not (yet) in the generated client.
 * Sends the CSRF header on unsafe methods; throws ApiError on any non-2xx answer.
 */
export async function request<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  return (await requestWithHeaders<T>(method, path, body)).data;
}

/**
 * The CSRF token to echo. The server sets it with its first answer: a change asked before that one has
 * arrived (the passkey suggestions of the sign-in page) gets a token of its own first.
 */
async function currentToken(): Promise<string | undefined> {
  const token = csrfToken(document.cookie);
  if (token) return token;
  await fetch("/api/v1/meta", { credentials: "same-origin" }).catch(() => undefined);
  return csrfToken(document.cookie);
}

/** One JSON request as it is, whatever the state of the session. */
export async function sendJSON(method: string, path: string, body?: unknown): Promise<Response> {
  const headers: Record<string, string> = { Accept: "application/json, application/problem+json" };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (needsCSRF(method) && typeof document !== "undefined") {
    const token = await currentToken();
    if (token) headers[CSRF_HEADER] = token;
  }
  return fetch(`/api/v1${path}`, {
    method,
    headers,
    credentials: "same-origin",
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

/** Like request, also returning the response headers (for X-Has-More and the like). */
export async function requestWithHeaders<T = void>(method: string, path: string, body?: unknown): Promise<{ data: T; headers: Headers }> {
  const res = await fetchWithSession(method, path, () => sendJSON(method, path, body));
  if (res.status === 204) return { data: undefined as T, headers: res.headers };
  const text = await res.text();
  return { data: (text ? JSON.parse(text) : undefined) as T, headers: res.headers };
}

/** Sends a file as the raw request body (Content-Type from the file); throws ApiError on any non-2xx answer. */
export async function uploadBlob<T>(method: string, path: string, body: Blob): Promise<T> {
  const res = await fetchWithSession(method, path, () => {
    const headers: Record<string, string> = {
      Accept: "application/json, application/problem+json",
      "Content-Type": body.type || "application/octet-stream",
    };
    const token = typeof document === "undefined" ? undefined : csrfToken(document.cookie);
    if (token) headers[CSRF_HEADER] = token;
    return fetch(`/api/v1${path}`, { method, headers, credentials: "same-origin", body });
  });
  return (await res.json()) as T;
}

export async function toError(res: Response): Promise<ApiError> {
  const retry = Number(res.headers.get("Retry-After"));
  let title = `HTTP ${res.status}`;
  let detail: string | undefined;
  let code: string | undefined;
  let errors: { path: string; msg: string }[] | undefined;
  try {
    const p = (await res.json()) as { title?: string; detail?: string; code?: string; errors?: { path: string; msg: string }[] };
    if (p.title) title = p.title;
    detail = p.detail;
    if (typeof p.code === "string" && p.code) code = p.code;
    if (Array.isArray(p.errors)) errors = p.errors;
  } catch {
    // not a JSON problem document
  }
  return new ApiError(res.status, title, detail, Number.isFinite(retry) && retry > 0 ? retry : undefined, errors, code);
}

export function errorMessage(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
