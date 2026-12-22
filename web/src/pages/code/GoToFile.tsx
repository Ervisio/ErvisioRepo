import { useNavigate } from "@tanstack/react-router";
import { useDeferredValue, useId, useMemo, useState, type ComponentProps, type KeyboardEvent } from "react";
import { isHydrating, useFiles } from "../../api/code.ts";
import { useRepo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { fuzzyFind } from "../../lib/fuzzy.ts";
import { Dialog } from "../../ui/Dialog.tsx";
import { Icon } from "../../ui/Icon.tsx";
import type { GoToFileDialog } from "../../ui/shell/GoToFileKey.tsx";

const SHOWN = 50;

/** "Go to file" (t) on every page of a repository: the full list of paths of the ref, filtered while typing. */
export function GoToFile({ owner, name, refName, onOpenChange }: ComponentProps<GoToFileDialog>) {
  const onClose = () => onOpenChange(false);
  const t = useT("code");
  const ts = useT("shell");
  const navigate = useNavigate();
  const listId = useId();
  const repo = useRepo(owner, name).data;
  const ref = refName || repo?.defaultBranch || "";
  const files = useFiles(owner, name, ref);
  const [q, setQ] = useState("");
  const query = useDeferredValue(q);
  const [active, setActive] = useState(0);
  const hits = useMemo(() => fuzzyFind(files.data?.paths ?? [], query, SHOWN), [files.data, query]);
  const at = Math.min(active, hits.length - 1);
  const go = (path: string | undefined) => {
    if (!path) return;
    onClose();
    void navigate({ to: "/$owner/$name/blob", params: { owner, name }, search: { ref, path } });
  };
  const move = (by: number) => {
    const next = hits.length ? (at + by + hits.length) % hits.length : 0;
    setActive(next);
    document.getElementById(`${listId}-${next}`)?.scrollIntoView({ block: "nearest" });
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      move(e.key === "ArrowDown" ? 1 : -1);
    } else if (e.key === "Enter") {
      e.preventDefault();
      go(hits[at]);
    }
  };
  const status = files.isError
    ? t("goto.error")
    : files.isPending
      ? isHydrating(files.failureReason) ? t("state.hydrating") : t("goto.loading")
      : hits.length === 0 ? t("tree.noMatch") : files.data.truncated ? t("goto.truncated", { count: files.data.paths.length }) : "";
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t("goto.title", { ref })}>
      <div className="pl">
        <label className="pl-in">
          <Icon name="search" />
          <input
            className="ui-input"
            type="search"
            role="combobox"
            aria-label={t("tree.goToFile")}
            aria-expanded={hits.length > 0}
            aria-controls={listId}
            aria-activedescendant={hits.length ? `${listId}-${at}` : undefined}
            placeholder={t("goto.placeholder")}
            autoFocus
            value={q}
            onChange={(e) => {
              setQ(e.target.value);
              setActive(0);
            }}
            onKeyDown={onKey}
          />
        </label>
        <ul id={listId} role="listbox" className="pl-list" aria-label={ts("search.results")}>
          {hits.map((path, i) => {
            const slash = path.lastIndexOf("/") + 1;
            return (
              <li key={path} id={`${listId}-${i}`} role="option" aria-selected={i === at} className="pl-item" onMouseEnter={() => setActive(i)} onClick={() => go(path)}>
                <Icon name="file" />
                <b>{path.slice(slash)}</b>
                {slash > 0 && <span className="pl-desc">{path.slice(0, slash - 1)}</span>}
              </li>
            );
          })}
        </ul>
        {status && <p className="pl-st" role="status">{status}</p>}
        <p className="pl-keys" aria-hidden="true">
          <span><kbd>↑</kbd><kbd>↓</kbd> {ts("search.keyMove")}</span>
          <span><kbd>↵</kbd> {ts("search.keyOpen")}</span>
          <span><kbd>Esc</kbd> {ts("search.keyClose")}</span>
        </p>
      </div>
    </Dialog>
  );
}
