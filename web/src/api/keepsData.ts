import type { UseQueryResult } from "@tanstack/react-query";
import { ApiError } from "./http.ts";

/**
 * Whether a failed query still has something to show. A refresh that fails for a passing reason (the server
 * restarts, the session is over) must not take away a page somebody may be writing on; "forbidden" and "not
 * found" are answers, and the page changes.
 */
export function keepsData<T>(q: UseQueryResult<T>): q is UseQueryResult<T> & { data: T } {
  return q.data !== undefined && !(q.error instanceof ApiError && (q.error.status === 403 || q.error.status === 404));
}
