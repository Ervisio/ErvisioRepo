import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { canWrite, useTree, useTreeLevels, useTreeNames, type CommitUser, type Tree, type TreeEntry } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Icon, Menu, MenuItem, MenuSeparator } from "../../ui/index.ts";
import { usePageTitle } from "../../ui/shell/title.ts";
import { EmptyRepoCard } from "../repos/RepoPage.tsx";
import { RepoImportBanner } from "../imports/RepoBits.tsx";
import { TodoDock } from "../todo/TodoDock.tsx";
import { AuthorAvatar, AuthorName, Crumb, dirOf, Gate, RefSwitcher, RepoFrame, shortSha, When } from "./common.tsx";
import { CodeLayout } from "./FileTree.tsx";
import { Readme, RepoDocs } from "./Readme.tsx";
import { CloneMenu } from "./RepoHead.tsx";
import { RepoSidebar } from "./RepoSidebar.tsx";

/** Rows of the file list on the repository home before "show all": the README has to be near. */
const HOME_ROWS = 12;

/** Repository home and directory browsing: tree, last commit, README. */
export function TreePage({ owner, name, refName, path = "" }: { owner: string; name: string; refName?: string; path?: string }) {
  return (
    <RepoFrame owner={owner} name={name} tab="code" head={path === ""}>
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
  return (
    <>
      <div className="rp-home">
        <div className="rp-main">
          <RepoImportBanner repo={repo} />
          <div className="rp-bar">
            <RefSwitcher owner={owner} name={name} current={refName} onPick={(ref) => void navigate({ to: "/$owner/$name", params: { owner, name }, search: { ref } })} />
            <span className="acc-grow" />
            <CloneMenu repo={repo} refName={refName} />
            <RepoMore repo={repo} refName={refName} path="" />
          </div>
          <Gate query={query} notFound={notFound}>
            {(data) => <FileBox key={refName} repo={repo} tree={data} commits={commits} refName={refName} path="" rows={HOME_ROWS} />}
          </Gate>
          {!query.isError && <RepoDocs key={refName} repo={repo} refName={refName} tree={tree} />}
        </div>
        <RepoSidebar repo={repo} refName={refName} hasReadme={!!tree?.readme} />
      </div>
      <TodoDock repo={repo} />
    </>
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
          <Crumb owner={owner} name={name} refName={refName} path={path} trailing />
          <span className="acc-grow" />
          {canWrite(repo.permission) && tree?.ref.kind === "branch" && (
            <Link to="/$owner/$name/new" params={{ owner, name }} search={{ ref: refName, path }} className="ui-btn ui-btn-secondary">
              <Icon name="plus" />
              <span className="cx-lbl">{t("tree.addFile")}</span>
            </Link>
          )}
          <RepoMore repo={repo} refName={refName} path={path} />
        </>
      }
    >
      <Gate query={query} notFound={<EmptyState icon="folder" title={t("tree.notFound")} description={t("tree.notFoundHint", { ref: refName })} />}>
        {(data) => (
          <>
            <FileBox repo={repo} tree={data} commits={commits} refName={refName} path={path} />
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

/** Repository actions behind one menu: history, add file, settings. Pin, Watch, Fork and Star sit in the header. */
function RepoMore({ repo, refName, path }: { repo: Repo; refName: string; path: string }) {
  const t = useT("code");
  const tr = useT("repos");
  const { owner, name } = repo;
  const writable = canWrite(repo.permission);
  return (
    <Menu
      align="end"
      label={t("more.actions")}
      trigger={<Button icon="dots" className="rp-ib" aria-label={t("more.actions")} title={t("more.actions")} />}
    >
      <MenuItem asChild>
        <Link to="/$owner/$name/commits" params={{ owner, name }} search={{ ref: refName, path: path || undefined }}>
          <Icon name="clock" />
          {t("tree.history")}
        </Link>
      </MenuItem>
      {writable && (
        <MenuItem asChild>
          <Link to="/$owner/$name/new" params={{ owner, name }} search={{ ref: refName, path: path || undefined }}>
            <Icon name="plus" />
            {t("tree.addFile")}
          </Link>
        </MenuItem>
      )}
      {repo.permission === "admin" && (
        <>
          <MenuSeparator />
          <MenuItem asChild>
            <Link to="/$owner/$name/settings" params={{ owner, name }}>
              <Icon name="gear" />
              {tr("settings.link")}
            </Link>
          </MenuItem>
        </>
      )}
    </Menu>
  );
}

/**
 * File list (rounds 015 B / 018 A): a surface with the latest commit as a strip over the rows on --bg. `commits`:
 * see useDirectory; its strip keeps its place while it loads. `rows` limits the list, with a button for the rest.
 */
function FileBox({ repo, tree, commits, refName, path, rows }: { repo: Repo; tree: Tree; commits: TreeEntry["lastCommit"] | null; refName: string; path: string; rows?: number }) {
  const t = useT("code");
  const { owner, name } = repo;
  const [all, setAll] = useState(false);
  const total = tree.entries.length;
  // Two rows more than the limit are shown anyway: a button to reveal them would take the same space.
  const cut = rows !== undefined && !all && total > rows + 2;
  const entries = cut ? tree.entries.slice(0, rows) : tree.entries;
  return (
    <div className="ui-box rp-files">
      {commits ? <LastCommit repo={repo} commit={commits} refName={refName} path={path} /> : commits === undefined && total > 0 && <div className="ui-box-h rp-lc rp-lc-wait" aria-hidden="true"><i /></div>}
      <div className="ui-in">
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
        {total === 0 && <p className="ui-note acc-pad">{t("tree.empty")}</p>}
        {rows !== undefined && total > rows + 2 && (
          <button type="button" className="rp-all" aria-expanded={!cut} onClick={() => setAll(cut)}>
            <Icon name="down" className={cut ? "ui-icon" : "ui-icon rp-all-up"} />
            {cut ? t("tree.showAll", { count: total }) : t("tree.showLess")}
          </button>
        )}
        {tree.truncated && !cut && <p className="ui-note acc-pad">{t("tree.truncated")}</p>}
      </div>
    </div>
  );
}

/** Strip with the latest commit of a folder or file: author, message, sha, time, History. */
export function LastCommit({ repo, commit: c, refName, path }: { repo: Repo; commit: { sha: string; summary: string; author: string; authorUser?: CommitUser; date: string }; refName: string; path: string }) {
  const t = useT("code");
  const { owner, name } = repo;
  return (
    <div className="ui-box-h rp-lc">
      <AuthorAvatar name={c.author} user={c.authorUser} size={22} />
      <span className="rp-lcm">
        <AuthorName name={c.author} user={c.authorUser} />
        <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: c.sha }}>
          {c.summary}
        </Link>
      </span>
      <Link className="rp-hash" to="/$owner/$name/commit/$sha" params={{ owner, name, sha: c.sha }}>
        {shortSha(c.sha)}
      </Link>
      <span className="ui-tm rp-lct">
        <When iso={c.date} />
      </span>
      <Link className="ui-btn ui-btn-ghost rp-hist" to="/$owner/$name/commits" params={{ owner, name }} search={{ ref: refName, path: path || undefined }}>
        <Icon name="clock" />
        <span className="cx-lbl">{t("tree.history")}</span>
      </Link>
    </div>
  );
}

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
