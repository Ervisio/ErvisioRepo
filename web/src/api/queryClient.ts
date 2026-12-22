import { MutationCache, QueryClient } from "@tanstack/react-query";
import { ApiError } from "./http.ts";

/** Data addressed by a full commit id never changes: it is fetched once and kept. */
export const IMMUTABLE = { staleTime: Infinity, gcTime: 30 * 60_000 } as const;
export const isFullSha = (ref: string) => /^([0-9a-f]{40}|[0-9a-f]{64})$/.test(ref);

/** Longest wait announced by the server that is worth keeping the page waiting for. */
const MAX_WAIT = 10;

/**
 * Failures that may go away by themselves are tried again: network errors, 5xx, and a 429 with a short
 * Retry-After. A 401, 403 or 404 is an answer: asking again only delays it (it took 7 s before).
 */
export function shouldRetry(count: number, err: Error): boolean {
  if (count >= 3) return false;
  if (!(err instanceof ApiError)) return true;
  if (err.status === 429) return err.retryAfter !== undefined && err.retryAfter <= MAX_WAIT;
  return err.status >= 500;
}

export const queryClient: QueryClient = new QueryClient({
  defaultOptions: {
    queries: {
      // Going back to a page or to the tab within half a minute shows what is there, without asking again.
      staleTime: 30_000,
      retry: shouldRetry,
      retryDelay: (count, err) => (err instanceof ApiError && err.retryAfter ? Math.min(err.retryAfter, MAX_WAIT) * 1000 : Math.min(1000 * 2 ** count, 8000)),
    },
  },
  mutationCache: new MutationCache({
    // A change may show up in lists its own invalidation does not name (a merge moves a branch, a release makes
    // a tag): mark everything as old, so that the next page that needs it asks again. Nothing is fetched here.
    onSuccess: () => void queryClient.invalidateQueries({ refetchType: "none" }),
  }),
});
