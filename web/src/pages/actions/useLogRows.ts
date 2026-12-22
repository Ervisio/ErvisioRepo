import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { fetchLogPage, LOG_PAGE, logStreamUrl, type ActionsLogPage } from "../../api/actions.ts";
import { parseRow, type LogRow } from "./logtext.ts";

const MAX_RETRIES = 5;
/** Rows of a running job read at once before the stream takes over. */
const LIVE_TAIL = 500;

export type LogRows = {
  /** The loaded rows of [from, to), in order; gaps are left out. */
  slice: (from: number, to: number) => LogRow[];
  /** Whether every row of [from, to) is loaded. */
  has: (from: number, to: number) => boolean;
  /** Reads the missing rows of [from, to). */
  load: (from: number, to: number) => void;
  /** Rows the log has as far as is known. */
  length: number;
  failed: boolean;
  retry: () => void;
  /** Changes whenever rows arrive. */
  version: number;
};

/**
 * Rows of one job log, read by range: the viewer opens on any part of it (the end of a failed step)
 * without reading what comes before. A running job is read from its last rows and then followed over
 * server-sent events ("log" and "end"); the browser resumes the stream with Last-Event-ID, and a
 * stream that was closed is reopened from the next row.
 */
export function useLogRows(owner: string, name: string, jobId: string, known: number, live: boolean, onEnd: () => void): LogRows {
  const rows = useRef<(LogRow | undefined)[]>([]);
  const pending = useRef(new Set<number>());
  const [version, setVersion] = useState(0);
  const [failed, setFailed] = useState(false);
  const [end, setEnd] = useState(known);
  const wanted = useRef<[number, number][]>([]);
  const start = useRef(known);
  const onEndRef = useRef(onEnd);
  useEffect(() => {
    onEndRef.current = onEnd;
  }, [onEnd]);

  const add = useCallback((p: ActionsLogPage) => {
    const last = p.lines[p.lines.length - 1];
    if (!last) return;
    for (const l of p.lines) rows.current[l.index] = parseRow(l);
    setEnd((n) => Math.max(n, last.index + 1));
    setVersion((v) => v + 1);
  }, []);

  const load = useCallback((from: number, to: number) => {
    for (let at = from; at < to; ) {
      while (at < to && rows.current[at]) at++;
      if (at >= to) break;
      let stop = at;
      while (stop < to && stop - at < LOG_PAGE && !rows.current[stop]) stop++;
      const first = at;
      at = stop;
      if (pending.current.has(first)) continue;
      pending.current.add(first);
      fetchLogPage(owner, name, jobId, first, stop - first)
        .then(add, () => {
          wanted.current.push([first, stop]);
          setFailed(true);
        })
        .finally(() => pending.current.delete(first));
    }
  }, [owner, name, jobId, add]);

  const retry = useCallback(() => {
    const again = wanted.current;
    wanted.current = [];
    setFailed(false);
    for (const [from, to] of again) load(from, to);
  }, [load]);

  useEffect(() => {
    if (!live) return;
    let closed = false;
    let source: EventSource | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let retries = 0;
    let next = Math.max(0, start.current - LIVE_TAIL);

    function follow() {
      if (closed) return;
      const src = new EventSource(logStreamUrl(owner, name, jobId, next));
      source = src;
      src.addEventListener("log", (ev) => {
        retries = 0;
        const page = JSON.parse((ev as MessageEvent<string>).data) as ActionsLogPage;
        next = Math.max(next, page.next);
        add(page);
      });
      src.addEventListener("end", () => {
        src.close();
        onEndRef.current();
      });
      src.onerror = () => {
        if (src.readyState !== EventSource.CLOSED) return; // the browser is reconnecting with Last-Event-ID
        if (retries++ >= MAX_RETRIES) {
          setFailed(true);
          return;
        }
        timer = setTimeout(follow, 3000);
      };
    }
    follow();
    return () => {
      closed = true;
      source?.close();
      clearTimeout(timer);
    };
  }, [owner, name, jobId, live, add]);

  return useMemo(
    () => ({
      slice: (from, to) => rows.current.slice(from, to).filter((r): r is LogRow => r !== undefined),
      has: (from, to) => {
        for (let i = from; i < to; i++) if (!rows.current[i]) return false;
        return true;
      },
      load,
      length: Math.max(end, known),
      failed,
      retry,
      version,
    }),
    [load, end, known, failed, retry, version],
  );
}
