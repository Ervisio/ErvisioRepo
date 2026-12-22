import { useLocation } from "@tanstack/react-router";

/** Same-origin path from ?next=, or "/" when it is missing or looks external. */
export function safeNext(next: unknown): string {
  return typeof next === "string" && next.startsWith("/") && !next.startsWith("//") && !next.includes("\\") ? next : "/";
}

/** Pages reached before signing in: going back to them after a sign-in makes no sense. */
const signedOutPages = ["/login", "/login/2fa", "/register", "/forgot-password", "/reset-password", "/verify-email"];

/** Search of a link to a sign-in page, so that the user comes back to `path` afterwards. */
export function nextOf(path: string | undefined): { next?: string } {
  const next = safeNext(path);
  return next === "/" || signedOutPages.includes(next.split("?")[0] ?? "") ? {} : { next };
}

/** nextOf the current page, for sign-in links outside the sign-in pages. */
export function useNextHere(): { next?: string } {
  return nextOf(useLocation({ select: (l) => l.pathname + (l.searchStr ?? "") }));
}
