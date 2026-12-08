import { useState } from "react";
import { useUserIssues, useUserRuns } from "../../api/personal.ts";
import { dueState, useMyTodos } from "../../api/todos.ts";

const rows = 4;
// There is no global runs list: older failures are history, not something to act on today.
export const failedDays = 7;
export const failedPage = 20;

/** What is waiting for the signed-in user; shared by the summary line and the three columns. */
export function useBrief() {
  const review = useUserIssues({ filter: "review_requested", state: "open", perPage: rows });
  const mentioned = useUserIssues({ filter: "mentioned", state: "open", perPage: rows });
  const assigned = useUserIssues({ filter: "assigned", type: "issue", state: "open", perPage: rows });
  const mine = useUserIssues({ filter: "created", type: "pr", state: "open", perPage: rows });
  const runs = useUserRuns({ status: "failure", perPage: failedPage });
  const todos = useMyTodos("open");

  // Fixed at mount: render stays pure and the window does not matter to the minute.
  const [since] = useState(() => Date.now() - failedDays * 86_400_000);
  const failed = (runs.data?.runs ?? []).filter((r) => Date.parse(r.updatedAt) >= since);
  const due = (todos.data?.items ?? []).filter((row) => dueState(row.item) !== undefined);
  const late = due.some((row) => dueState(row.item) === "late");

  const queries = [review, assigned, mine, runs, todos];
  const waiting = (review.data?.totalCount ?? 0) + (assigned.data?.totalCount ?? 0) + (mine.data?.totalCount ?? 0) + failed.length + due.length;
  return {
    review,
    mentioned,
    assigned,
    mine,
    runs,
    todos,
    failed,
    /** The loaded page holds only recent failures, so there may be more. */
    failedMore: failed.length === failedPage && (runs.data?.totalCount ?? 0) > failedPage,
    due,
    late,
    waiting,
    pending: queries.some((q) => q.isPending),
    failing: queries.some((q) => q.isError),
  };
}

export type Brief = ReturnType<typeof useBrief>;
