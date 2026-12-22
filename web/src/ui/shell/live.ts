import { useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useSyncExternalStore } from "react";

// Live changes: one event stream per visible tab (GET /user/events) says that a run, a ToDo list or the inbox changed,
// and what is on screen is read again. Without the stream the queries ask every so often, as before.
//
// Over HTTP/1.1 a browser opens at most six connections to a server, for all its tabs: a stream kept open by each
// window would starve the pages, so there the queries keep asking.

type RunEvent = { owner: string; name: string; runId: string };
type TodoEvent = { owner?: string; name?: string; org?: string };

const URL = "/api/v1/user/events?events=runs,todos,notifications";
/** Changes that arrive together are read once. */
const GATHER = 400;
const RETRY = 60_000;

let live = false;
const listeners = new Set<() => void>();
const setLive = (now: boolean) => {
  if (live === now) return;
  live = now;
  listeners.forEach((fn) => fn());
};

/** True while the stream is open: nobody needs to ask periodically. */
export const useLive = () =>
  useSyncExternalStore(
    (fn) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
    () => live,
  );

function multiplexed(): boolean {
  const [page] = performance.getEntriesByType("navigation") as PerformanceNavigationTiming[];
  return /^h[23]/.test(page?.nextHopProtocol ?? "");
}

/** Reads the changed parts again, a moment later and never over a change of this page that is still being saved. */
function reader(qc: QueryClient) {
  const keys = new Map<string, readonly unknown[]>();
  let timer = 0;
  const flush = () => {
    if (qc.isMutating() > 0) {
      timer = window.setTimeout(flush, GATHER);
      return;
    }
    timer = 0;
    const all = [...keys.values()];
    keys.clear();
    for (const queryKey of all) void qc.invalidateQueries({ queryKey });
  };
  return {
    changed(...queryKeys: (readonly unknown[])[]) {
      for (const k of queryKeys) keys.set(JSON.stringify(k), k);
      timer ||= window.setTimeout(flush, GATHER);
    },
    stop: () => window.clearTimeout(timer),
  };
}

/** Follows the changes while the tab is visible. Mounted once by the shell, for a signed-in user. */
export function useLiveChanges(signedIn: boolean) {
  const qc = useQueryClient();
  useEffect(() => {
    if (!signedIn || typeof EventSource !== "function" || !multiplexed()) return;
    const read = reader(qc);
    const everything = () => read.changed(["runs-state"], ["todo", "mine"], ["notifications"]);
    let source: EventSource | undefined;
    let retry = 0;
    let opened = false;
    const close = () => {
      window.clearTimeout(retry);
      source?.close();
      source = undefined;
      setLive(false);
    };
    const open = () => {
      if (source || document.hidden) return;
      const s = new EventSource(URL);
      source = s;
      s.onopen = () => {
        // Events are not replayed: what changed while the stream was closed is read again.
        if (opened) everything();
        opened = true;
        setLive(true);
      };
      s.onerror = () => {
        setLive(false);
        // The browser tries again by itself after a lost connection, not after a refusal.
        if (s.readyState !== EventSource.CLOSED) return;
        close();
        retry = window.setTimeout(open, RETRY);
      };
      s.addEventListener("run", (e: MessageEvent<string>) => {
        const { owner, name, runId } = JSON.parse(e.data) as RunEvent;
        read.changed(["runs-state", `${owner}/${name}`], ["actions", owner, name, "runs"], ["actions", owner, name, "run", runId]);
      });
      s.addEventListener("todo", (e: MessageEvent<string>) => {
        const { owner, name } = JSON.parse(e.data) as TodoEvent;
        read.changed(["todo"], ...(owner && name ? [["repos", "one", owner, name]] : []));
      });
      s.addEventListener("notifications", () => read.changed(["notifications"]));
    };
    const onVisible = () => (document.hidden ? close() : open());
    open();
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      document.removeEventListener("visibilitychange", onVisible);
      close();
      read.stop();
    };
  }, [qc, signedIn]);
}
