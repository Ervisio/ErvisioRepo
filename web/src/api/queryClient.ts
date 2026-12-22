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
    // What never changes (IMMUTABLE and other staleTime: Infinity) stays as it is.
    onSuccess: (_data, _vars, _result, mutation) => {
      if (mutation.meta?.keepsPages) return;
      void queryClient.invalidateQueries({ refetchType: "none", predicate: (q) => (q.options as { staleTime?: unknown }).staleTime !== Infinity });
    },
  }),
});

// Another person at the same tab (a sign-in, a different account) may see more or less of the same pages: what was
// loaded for the previous one is old at once, not in half a minute.
let who: string | undefined;
queryClient.getQueryCache().subscribe(({ type, query }) => {
  if (type !== "updated" || query.queryKey.length !== 1 || query.queryKey[0] !== "user") return;
  const now = (query.state.data as { id?: string } | undefined)?.id ?? (query.state.status === "error" ? "" : undefined);
  if (now === undefined || now === who) return;
  const first = who === undefined;
  who = now;
  if (!first) void queryClient.invalidateQueries({ predicate: (q) => q !== query });
});
