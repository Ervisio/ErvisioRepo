import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { ApiError } from "../../api/http.ts";
import { canWrite, useTree, useTreeLevels, useTreeNames, type CommitUser, type Tree, type TreeEntry } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Icon } from "../../ui/index.ts";
import { useShell } from "../../ui/shell/context.ts";
import { usePageTitle } from "../../ui/shell/title.ts";
import { EmptyRepoCard } from "../repos/RepoPage.tsx";
import { RepoImportBanner } from "../imports/RepoBits.tsx";
import { AuthorAvatar, AuthorName, dirOf, Gate, RefSwitcher, RepoFrame, shortSha, When } from "./common.tsx";
import { CodeLayout } from "./FileTree.tsx";
import { Readme, RepoDocs } from "./Readme.tsx";
import { CloneMenu } from "./CloneMenu.tsx";
import { RepoSidebar } from "./RepoSidebar.tsx";

/** Rows of the file list on the repository home before "show all": the README has to be near. */
const HOME_ROWS = 12;

/** Repository home and directory browsing: tree, last commit, README. */
export function TreePage({ owner, name, refName, path = "" }: { owner: string; name: string; refName?: string; path?: string }) {
  return (
    <RepoFrame owner={owner} name={name} tab="code">
      {(repo) =>
        path === "" ? <HomeBody repo={repo} refName={refName || repo.defaultBranch} /> : <FolderBody repo={repo} refName={refName || repo.defaultBranch} path={path} />
      }
    </RepoFrame>
  );
}

/**
 * A directory in two steps: the plain listing shows the files at once, the second answer fills in the last
 * commits, whose history walk can take seconds. `commits` is undefined while it runs, null when it failed.
 */
function useDirectory(repo: Repo, refName: string, path: string, enabled = true) {
  const names = useTreeNames(repo.owner, repo.name, refName, path, enabled);
  const full = useTree(repo.owner, repo.name, refName, path);
  // Whichever arrives first shows the files; a full listing kept in the cache is never replaced by a bare one.
  const query = full.data ? full : names;
  return { query, tree: query.data, commits: full.data ? latest(full.data.entries) ?? null : full.isError ? null : undefined };
}

/** The root of a ref: header, branch picker, files, documents and the side column. */
function HomeBody({ repo, refName }: { repo: Repo; refName: string }) {
  const t = useT("code");
  const { owner, name } = repo;
  const navigate = useNavigate();
  const { query, tree, commits } = useDirectory(repo, refName, "");
  const notFound =
    refName === repo.defaultBranch ? <EmptyRepoCard repo={repo} /> : <EmptyState icon="folder" title={t("tree.notFound")} description={t("tree.notFoundHint", { ref: refName })} />;
  const { goToFile } = useShell();
  const empty = refName === repo.defaultBranch && query.error instanceof ApiError && query.error.status === 404;
  return (
    <div className="rp-home">
      <div className="rp-main">
        <RepoImportBanner repo={repo} />
        {!empty && (
          <div className="ui-tools rp-tools">
            <RefSwitcher owner={owner} name={name} current={refName} onPick={(ref) => void navigate({ to: "/$owner/$name", params: { owner, name }, search: { ref } })} />
            <Button variant="ghost" icon="search" aria-label={t("tree.goToFile")} aria-keyshortcuts="T" title={`${t("tree.goToFile")} (T)`} onClick={goToFile}>
              <span className="cx-lbl">{t("tree.goToFile")}</span>
            </Button>
            <span className="ui-grow" />
            <HistoryLink repo={repo} refName={refName} path="" />
            <AddFileLink repo={repo} tree={tree} refName={refName} path="" />
            <CloneMenu repo={repo} refName={refName} />
          </div>
        )}
        <Gate query={query} notFound={notFound}>
          {(data) => <FileList key={refName} repo={repo} tree={data} commits={commits} refName={refName} path="" rows={HOME_ROWS} />}
        </Gate>
        {!query.isError && <RepoDocs key={refName} repo={repo} refName={refName} tree={tree} />}
      </div>
      <RepoSidebar repo={repo} refName={refName} />
    </div>
  );
}

function HistoryLink({ repo, refName, path }: { repo: Repo; refName: string; path: string }) {
  const t = useT("code");
  return (
    <Link className="ui-btn ui-btn-ghost" to="/$owner/$name/commits" params={{ owner: repo.owner, name: repo.name }} search={{ ref: refName, path: path || undefined }} aria-label={t("tree.history")} title={t("tree.history")}>
      <Icon name="clock" />
      <span className="cx-lbl">{t("tree.history")}</span>
    </Link>
  );
}

/** Only on a branch, for the people who can write. */
function AddFileLink({ repo, tree, refName, path }: { repo: Repo; tree: Tree | undefined; refName: string; path: string }) {
  const t = useT("code");
  if (!canWrite(repo.permission) || tree?.ref.kind !== "branch") return null;
  return (
    <Link className="ui-btn ui-btn-ghost rp-ib" to="/$owner/$name/new" params={{ owner: repo.owner, name: repo.name }} search={{ ref: refName, path: path || undefined }} aria-label={t("tree.addFile")} title={t("tree.addFile")}>
      <Icon name="plus" />
    </Link>
  );
}

/** A folder: the file tree on the left, the path and its actions on top (round 018 A). */
function FolderBody({ repo, refName, path }: { repo: Repo; refName: string; path: string }) {
  const t = useT("code");
  const { owner, name } = repo;
  const navigate = useNavigate();
  // The file tree needs every level above this folder, and this folder: one request brings them all.
  const levels = useTreeLevels(owner, name, refName, path);
  const { query, tree, commits } = useDirectory(repo, refName, path, levels);
  usePageTitle(`${path} · ${repo.fullName}`);
  return (
    <CodeLayout
      repo={repo}
      refName={refName}
      path={path}
      isDir
      onPickRef={(ref) => void navigate({ to: "/$owner/$name", params: { owner, name }, search: { ref, path } })}
      top={
        <>
          <h2 className="cx-name">{path.split("/").pop()}</h2>
          {tree && <span className="cx-meta">{t(tree.entries.length === 1 ? "tree.count.one" : "tree.count.other", { count: tree.entries.length })}</span>}
          <span className="ui-grow" />
          <HistoryLink repo={repo} refName={refName} path={path} />
          <AddFileLink repo={repo} tree={tree} refName={refName} path={path} />
        </>
      }
    >
      <Gate query={query} notFound={<EmptyState icon="folder" title={t("tree.notFound")} description={t("tree.notFoundHint", { ref: refName })} />}>
        {(data) => (
          <>
            <FileList repo={repo} tree={data} commits={commits} refName={refName} path={path} />
            {data.readme && <Readme owner={owner} name={name} refName={refName} path={data.readme} />}
          </>
        )}
      </Gate>
    </CodeLayout>
  );
}

function latest(entries: TreeEntry[]) {
  let best: TreeEntry["lastCommit"];
  for (const e of entries) if (e.lastCommit && (!best || e.lastCommit.date > best.date)) best = e.lastCommit;
  return best;
}

/** Files people look for first, in this order; the other entries wait behind "show all". */
const KEY_FILES = ["readme.md", "readme.it.md", "changelog.md", "license", "license.md", "claude.md", "agents.md", "package.json", "go.mod", "cargo.toml", "makefile", "contributing.md"];

/** The rows of a cut list, in the order of the folder: folders without a dot, then the files people look for. */
function firstRows(entries: TreeEntry[], rows: number): TreeEntry[] {
  const key = (e: TreeEntry) => KEY_FILES.indexOf(e.name.toLowerCase());
  const plain = (e: TreeEntry) => !e.name.startsWith(".");
  const chosen = new Set([
    ...entries.filter((e) => e.type === "tree" && plain(e)),
    ...entries.filter((e) => key(e) >= 0).sort((a, b) => key(a) - key(b)),
    ...entries.filter(plain),
    ...entries,
  ].filter((e, i, all) => all.indexOf(e) === i).slice(0, rows));
  return entries.filter((e) => chosen.has(e));
}

/**
 * File list, flat on the page: the latest commit on a line over the rows. `commits`: see useDirectory; its strip
 * keeps its place while it loads. `rows` limits the list, with a button for the rest.
 */
function FileList({ repo, tree, commits, refName, path, rows }: { repo: Repo; tree: Tree; commits: TreeEntry["lastCommit"] | null; refName: string; path: string; rows?: number }) {
  const t = useT("code");
  const { owner, name } = repo;
  const [all, setAll] = useState(false);
  const total = tree.entries.length;
  // Two rows more than the limit are shown anyway: a button to reveal them would take the same space.
  const cut = rows !== undefined && !all && total > rows + 2;
  const entries = cut ? firstRows(tree.entries, rows) : tree.entries;
  const hidden = cut ? tree.entries.filter((e) => !entries.includes(e)) : [];
  return (
    <div className="rp-files">
      {commits ? <LastCommit repo={repo} commit={commits} /> : commits === undefined && total > 0 && <LastCommitWait />}
      <div>
        <table className="rp-tbl">
          <caption className="sr-only">{t("tree.files")}</caption>
          <colgroup>
            <col className="rp-c1" />
            <col className="rp-c2" />
            <col className="rp-c3" />
          </colgroup>
          <thead className="sr-only">
            <tr>
              <th scope="col">{t("tree.colName")}</th>
              <th scope="col">{t("tree.colMessage")}</th>
              <th scope="col">{t("tree.colDate")}</th>
            </tr>
          </thead>
          <tbody>
            {path !== "" && (
              <tr className="k-folder">
                <td className="rp-n">
                  <Link to="/$owner/$name" params={{ owner, name }} search={{ ref: refName, path: dirOf(path) || undefined }} className="rp-nm">
                    <Icon name="folder" className="ui-icon rp-i" />
                    <span>..</span>
                  </Link>
                </td>
                <td className="rp-cm" />
                <td className="rp-tm" />
              </tr>
            )}
            {entries.map((e) => (
              <tr key={e.path} className={e.type === "tree" ? "k-folder" : undefined}>
                <td className="rp-n">
                  <EntryLink owner={owner} name={name} refName={refName} entry={e} lead={<Icon name={e.type === "tree" || e.type === "submodule" ? "folder" : "file"} className="ui-icon rp-i" />} />
                </td>
                <td className="rp-cm">
                  {e.lastCommit && (
                    <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: e.lastCommit.sha }}>
                      {e.lastCommit.summary}
                    </Link>
                  )}
                </td>
                <td className="rp-tm">{e.lastCommit && <When iso={e.lastCommit.date} />}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {total === 0 && <p className="ui-note rp-pad">{t("tree.empty")}</p>}
        {rows !== undefined && total > rows + 2 && (
          <button type="button" className="rp-all" aria-expanded={!cut} onClick={() => setAll(cut)}>
            <Icon name={cut ? "down" : "up"} />
            <b>{cut ? t("tree.showAll", { count: total }) : t("tree.showLess")}</b>
            {cut && <span>{t("tree.others", { count: hidden.length, names: hidden.slice(0, 3).map((e) => e.name).join(", ") })}</span>}
          </button>
        )}
        {tree.truncated && !cut && <p className="ui-note rp-pad">{t("tree.truncated")}</p>}
      </div>
    </div>
  );
}

/** The latest commit of a folder or of a file, on one line: author, message, sha, time. */
export function LastCommit({ repo, commit: c }: { repo: Repo; commit: { sha: string; summary: string; author: string; authorUser?: CommitUser; date: string } }) {
  const to = { to: "/$owner/$name/commit/$sha", params: { owner: repo.owner, name: repo.name, sha: c.sha } } as const;
  return (
    <div className="rp-lc">
      <AuthorAvatar name={c.author} user={c.authorUser} size={20} />
      <span className="rp-lcm">
        <AuthorName name={c.author} user={c.authorUser} />
        <Link {...to}>{c.summary}</Link>
      </span>
      <Link className="rp-hash" {...to}>{shortSha(c.sha)}</Link>
      <When iso={c.date} />
    </div>
  );
}

/** Its place while it is being looked up. */
export const LastCommitWait = () => <div className="rp-lc rp-lc-wait" aria-hidden="true"><i /></div>;

function EntryLink({ owner, name, refName, entry: e, lead }: { owner: string; name: string; refName: string; entry: TreeEntry; lead?: ReactNode }) {
  const t = useT("code");
  if (e.type === "tree") {
    return (
      <Link to="/$owner/$name" params={{ owner, name }} search={{ ref: refName, path: e.path }} className="rp-nm">
        {lead}
        <span>{e.name}</span>
      </Link>
    );
  }
  if (e.type === "submodule") {
    return (
      <span className="rp-nm" title={t("tree.submodule")}>
        {lead}
        <span>
          {e.name} <code className="ui-mono">@{shortSha(e.oid)}</code>
        </span>
      </span>
    );
  }
  return (
    <Link to="/$owner/$name/blob" params={{ owner, name }} search={{ ref: refName, path: e.path }} className="rp-nm">
      {lead}
      <span>{e.name}</span>
    </Link>
  );
}
