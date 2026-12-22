import { Link } from "@tanstack/react-router";
import { useDeferredValue, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { canWrite, isHydrating, useFiles, useTreeLevels, useTreeNames, type Tree, type TreeEntry } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { fuzzyFind } from "../../lib/fuzzy.ts";
import { Button, Icon } from "../../ui/index.ts";
import { RefSwitcher } from "./common.tsx";
import { useNarrow } from "../../ui/shell/width.ts";

const TREE_KEY = "erepo.codeTree";
/** The tree goes away when the room for the page is less (code.css has the same number). */
const NARROW = 900;
const FILTER_LIMIT = 50;

function readClosed(): boolean {
  try {
    return localStorage.getItem(TREE_KEY) === "closed";
  } catch {
    return false;
  }
}

/** Directories that contain `path` ("a", "a/b" for "a/b/c"). */
function ancestors(path: string): string[] {
  const parts = path.split("/").filter(Boolean);
  return parts.slice(0, -1).map((_, i) => parts.slice(0, i + 1).join("/"));
}

/**
 * Code pages with the file tree on the left, at the edge of the page and as tall as it: the branch picker, close,
 * "Go to file" (T) and the folders. The ones that lead to the open path come in one request, the others when they are
 * opened. Below 900 px the tree opens from a button in the top row. `top` is that row's content: the name of the
 * folder or of the file (the way to it is in the header of the shell) and its actions.
 */
export function CodeLayout({ repo, refName, path, isDir, onPickRef, minimal, top, children }: {
  repo: Repo;
  refName: string;
  path: string;
  isDir: boolean;
  onPickRef?: (ref: string) => void;
  /** The editor: no picker, no Add file, no filter. */
  minimal?: boolean;
  top: ReactNode;
  children: ReactNode;
}) {
  const t = useT("code");
  const narrow = useNarrow(NARROW);
  const [closed, setClosed] = useState(readClosed);
  const [mobileOpen, setMobileOpen] = useState(false);
  const shown = narrow ? mobileOpen : !closed;
  const toggle = (open: boolean) => {
    if (narrow) {
      setMobileOpen(open);
      return;
    }
    setClosed(!open);
    try {
      localStorage.setItem(TREE_KEY, open ? "open" : "closed");
    } catch {
      // storage unavailable: the choice lasts for this page only
    }
  };
  return (
    <div className="cx" data-tree={shown ? "open" : "closed"}>
      {shown && (
        <FileTree
          repo={repo}
          refName={refName}
          path={path}
          isDir={isDir}
          onPickRef={onPickRef}
          minimal={minimal}
          onClose={() => toggle(false)}
        />
      )}
      <div className="cx-main">
        <div className="cx-top">
          {!shown && (
            <Button icon="sidebar" variant="ghost" className="rp-ib" aria-label={t("tree.open")} title={t("tree.open")} aria-expanded={false} onClick={() => toggle(true)} />
          )}
          {top}
        </div>
        {children}
      </div>
    </div>
  );
}

function FileTree({ repo, refName, path, isDir, onPickRef, minimal, onClose }: {
  repo: Repo;
  refName: string;
  path: string;
  isDir: boolean;
  onPickRef?: (ref: string) => void;
  minimal?: boolean;
  onClose: () => void;
}) {
  const t = useT("code");
  const { owner, name } = repo;
  const levels = useTreeLevels(owner, name, refName, path);
  const root = useTreeNames(owner, name, refName, "", levels);
  const [filter, setFilter] = useState("");
  const openByDefault = new Set([...ancestors(path), ...(isDir && path ? [path] : [])]);
  const [toggled, setToggled] = useState<Map<string, boolean>>(() => new Map());
  const isOpen = (dir: string) => toggled.get(dir) ?? openByDefault.has(dir);
  const flip = (dir: string) => setToggled((m) => new Map(m).set(dir, !isOpen(dir)));
  const writable = canWrite(repo.permission) && root.data?.ref.kind === "branch";
  // The open file is on screen in a long tree too: every level above it is already there.
  const box = useRef<HTMLUListElement>(null);
  const loaded = levels && root.isSuccess;
  useLayoutEffect(() => {
    const el = box.current?.querySelector<HTMLElement>("[aria-current]");
    if (!loaded || !box.current || !el) return;
    const top = el.getBoundingClientRect().top - box.current.getBoundingClientRect().top;
    if (top < 0 || top > box.current.clientHeight - 40) box.current.scrollTop += top - box.current.clientHeight / 2;
  }, [path, loaded]);

  return (
    <aside className="cx-tree" aria-label={t("tree.files")}>
      <div className="cx-th">
        {onPickRef && !minimal ? <RefSwitcher owner={owner} name={name} current={refName} onPick={onPickRef} /> : <b>{t("tree.files")}</b>}
        <span className="ui-grow" />
        {!minimal && !isDir && writable && (
          <Link
            to="/$owner/$name/new"
            params={{ owner, name }}
            search={{ ref: refName, path: path.split("/").slice(0, -1).join("/") || undefined }}
            className="ui-btn ui-btn-ghost rp-ib"
            aria-label={t("tree.addFile")}
            title={t("tree.addFile")}
          >
            <Icon name="plus" />
          </Link>
        )}
        <Button icon="sidebar" variant="ghost" className="rp-ib" aria-label={t("tree.close")} title={t("tree.close")} aria-expanded onClick={onClose} />
      </div>
      {!minimal && (
        <label className="cx-find">
          <Icon name="search" />
          <input data-goto-file="" type="search" value={filter} placeholder={t("tree.goToFile")} aria-label={t("tree.goToFile")} onChange={(e) => setFilter(e.target.value)} />
          <kbd aria-hidden="true">T</kbd>
        </label>
      )}
      {filter.trim() ? (
        <Filtered repo={repo} refName={refName} filter={filter} current={path} />
      ) : (
        <ul className="cx-tl" role="list" ref={box}>
          {root.data && <Entries repo={repo} refName={refName} tree={root.data} level={0} current={path} ready={levels} isOpen={isOpen} onFlip={flip} />}
        </ul>
      )}
      {root.isPending && root.fetchStatus !== "idle" && <p className="ui-note acc-pad">…</p>}
    </aside>
  );
}

function Entries({ repo, refName, tree, level, current, ready, isOpen, onFlip }: {
  repo: Repo;
  refName: string;
  tree: Tree;
  level: number;
  current: string;
  /** False while the levels that lead to the open path are on their way: they must not be asked for one by one. */
  ready: boolean;
  isOpen: (dir: string) => boolean;
  onFlip: (dir: string) => void;
}) {
  return (
    <>
      {tree.entries.map((e) =>
        e.type === "tree" ? (
          <Dir key={e.path} repo={repo} refName={refName} entry={e} level={level} current={current} ready={ready} isOpen={isOpen} onFlip={onFlip} />
        ) : (
          <li key={e.path}>
            <Node repo={repo} refName={refName} entry={e} level={level} current={current} />
          </li>
        ),
      )}
    </>
  );
}

function Dir({ repo, refName, entry, level, current, ready, isOpen, onFlip }: {
  repo: Repo;
  refName: string;
  entry: TreeEntry;
  level: number;
  current: string;
  /** False while the levels that lead to the open path are on their way: they must not be asked for one by one. */
  ready: boolean;
  isOpen: (dir: string) => boolean;
  onFlip: (dir: string) => void;
}) {
  const t = useT("code");
  const open = isOpen(entry.path);
  const sub = useTreeNames(repo.owner, repo.name, refName, entry.path, open && ready);
  return (
    <li>
      <div className="cx-tn" style={{ paddingLeft: 4 + level * 16 }}>
        <button
          type="button"
          className="cx-cv"
          aria-expanded={open}
          aria-label={open ? t("tree.collapse", { name: entry.name }) : t("tree.expand", { name: entry.name })}
          onClick={() => onFlip(entry.path)}
        >
          <Icon name={open ? "down" : "right"} />
        </button>
        <Link
          to="/$owner/$name"
          params={{ owner: repo.owner, name: repo.name }}
          search={{ ref: refName, path: entry.path }}
          className="cx-tlink"
          aria-current={current === entry.path ? "page" : undefined}
        >
          <Icon name="folder" className="ui-icon cx-dir" />
          <span>{entry.name}</span>
        </Link>
      </div>
      {open && sub.data && (
        <ul className="cx-tl" role="list">
          <Entries repo={repo} refName={refName} tree={sub.data} level={level + 1} current={current} ready={ready} isOpen={isOpen} onFlip={onFlip} />
        </ul>
      )}
    </li>
  );
}

function Node({ repo, refName, entry: e, level, current }: { repo: Repo; refName: string; entry: TreeEntry; level: number; current: string }) {
  const pad = { paddingLeft: 4 + level * 16 + 22 };
  if (e.type === "submodule") {
    return (
      <div className="cx-tn" style={pad}>
        <span className="cx-tlink">
          <Icon name="folder" className="ui-icon" />
          <span>{e.name}</span>
        </span>
      </div>
    );
  }
  return (
    <div className="cx-tn" style={pad}>
      <FileLink repo={repo} refName={refName} path={e.path} label={e.name} current={current} />
    </div>
  );
}

function FileLink({ repo, refName, path, label, current }: { repo: Repo; refName: string; path: string; label: string; current: string }) {
  return (
    <Link
      to="/$owner/$name/blob"
      params={{ owner: repo.owner, name: repo.name }}
      search={{ ref: refName, path }}
      className="cx-tlink"
      title={label}
      aria-current={current === path ? "page" : undefined}
    >
      <Icon name="file" className="ui-icon" />
      <span>{label}</span>
    </Link>
  );
}

/** "Go to file" in the tree: matches among all the files of the ref. */
function Filtered({ repo, refName, filter, current }: { repo: Repo; refName: string; filter: string; current: string }) {
  const t = useT("code");
  const files = useFiles(repo.owner, repo.name, refName);
  const q = useDeferredValue(filter.trim());
  const hits = useMemo(() => fuzzyFind(files.data?.paths ?? [], q, FILTER_LIMIT), [files.data, q]);
  if (files.isPending) return <p className="ui-note acc-pad" role="status">{isHydrating(files.failureReason) ? t("state.hydrating") : t("goto.loading")}</p>;
  if (files.isError) return <p className="ui-note acc-pad" role="alert">{t("goto.error")}</p>;
  if (hits.length === 0) return <p className="ui-note acc-pad">{t("tree.noMatch")}</p>;
  return (
    <ul className="cx-tl" role="list">
      {hits.map((path) => (
        <li key={path} className="cx-tn">
          <FileLink repo={repo} refName={refName} path={path} label={path} current={current} />
        </li>
      ))}
    </ul>
  );
}
