import { Link, useNavigate } from "@tanstack/react-router";
import { useId, useRef, useState, type DragEvent, type FormEvent } from "react";
import { canWrite, PAGE_SIZE } from "../../api/code.ts";
import { useSession } from "../../api/identity.ts";
import { useSetSubjectSubscription, useSubjectSubscription } from "../../api/notifications.ts";
import type { Repo } from "../../api/repos.ts";
import {
  assetDownloadUrl,
  uploadAsset,
  useCreateRelease,
  useDeleteAsset,
  useDeleteRelease,
  useInvalidateReleases,
  useLatestRelease,
  useRelease,
  useReleases,
  useUpdateRelease,
  type Release,
  type ReleaseAsset,
} from "../../api/releases.ts";
import { useT } from "../../i18n/useT.ts";
import { usePageTitle } from "../../ui/shell/title.ts";
import { Markdown } from "../../lib/markdown.tsx";
import { Button, Dialog, DialogClose, EmptyState, Icon, Input, Menu, MenuItem, Person, shownUser } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { CopyButton, formatBytes, Gate, Pager, RepoFrame, shortSha, When } from "../code/common.tsx";
import { useInAppLinks, useMarkdownContext } from "../code/Readme.tsx";
import { classify, splitAssets } from "./files.ts";
import { ExtLabel, FileExts, FileName, FilesSection, QuickDownload, SectionNav, sectionIds, SourceSection, VerifySection } from "./Sections.tsx";
import { repoPath, useStepList } from "../../ui/shell/steps.ts";
import { useTrailName } from "../../ui/shell/trail.ts";

/* Releases (redesign 2026-12-04, round 032 C "Tutto in una pagina", on round 024 B): the list opens on the
   latest release with a quick download, then files grouped by platform, source code, verification and the
   previous releases; the detail has the same shape. Two-column form. Styles: .rel-* in styles/actions.css. */

function ReleaseBadges({ r }: { r: Release }) {
  const t = useT("releases");
  return (
    <>
      {r.latest && <span className="rel-badge rel-latest">{t("badge.latest")}</span>}
      {r.prerelease && <span className="rel-badge rel-pre">{t("badge.prerelease")}</span>}
      {r.draft && <span className="rel-badge rel-draft">{t("badge.draft")}</span>}
    </>
  );
}

/** Who published a release: the original author of an imported one. */
function Author({ r }: { r: Release }) {
  const who = shownUser(r.authorUser, r.author);
  return who ? <Person user={who} size={18} /> : null;
}

/** Release notes rendered with links resolved against the tag. */
function Notes({ repo, r }: { repo: Repo; r: Release }) {
  const ctx = useMarkdownContext(repo.owner, repo.name, r.commit || r.tag, "");
  const onClick = useInAppLinks();
  if (!r.body.trim()) return null;
  return (
    <div onClick={onClick}>
      <Markdown source={r.body} ctx={ctx} className="rel-md" />
    </div>
  );
}

const day = (iso: string) => {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleDateString(undefined, { dateStyle: "medium" });
};

/** Releases / Tags segmented control. */
function RefSeg({ repo, current }: { repo: Repo; current: "releases" | "tags" }) {
  const t = useT("releases");
  const p = { owner: repo.owner, name: repo.name };
  return (
    <nav className="ui-seg" aria-label={t("list.kind")}>
      <Link className="ui-segi" to="/$owner/$name/releases" params={p} aria-current={current === "releases" ? "page" : undefined}>{t("list.releases")}</Link>
      <Link className="ui-segi" to="/$owner/$name/tags" params={p} aria-current={current === "tags" ? "page" : undefined}>{t("list.tags")}</Link>
    </nav>
  );
}

/** Paginated release list, newest first; on the first page the latest release opens the page in full. */
export function ReleasesPage({ owner, name, page = 1 }: { owner: string; name: string; page?: number }) {
  const t = useT("releases");
  return (
    <RepoFrame owner={owner} name={name} tab="releases" section="pkg">
      {(repo) => (
        <div className="rel-page rel-wide">
          <div className="rel-lh">
            <RefSeg repo={repo} current="releases" />
            {canWrite(repo.permission) && (
              <Link to="/$owner/$name/releases/new" params={{ owner, name }} className="rel-push">
                <Button variant="primary" icon="plus">{t("list.new")}</Button>
              </Link>
            )}
          </div>
          <ReleaseList repo={repo} page={page} />
        </div>
      )}
    </RepoFrame>
  );
}

function ReleaseList({ repo, page }: { repo: Repo; page: number }) {
  const t = useT("releases");
  const { owner, name } = repo;
  const navigate = useNavigate();
  const list = useReleases(owner, name, page - 1);
  useStepList(list.data?.map((r) => repoPath(owner, name, "releases", "tag", r.tag)));
  return (
    <Gate query={list}>
      {(rows) => {
        if (rows.length === 0 && page === 1) return <EmptyState icon="pkg" title={t("list.empty")} description={t("list.emptyHint")} />;
        const hasMore = rows.length === PAGE_SIZE;
        const hero = page === 1 ? rows.find((r) => r.latest) : undefined;
        const rest = rows.filter((r) => r !== hero);
        const pager = (
          <Pager
            page={page}
            hasMore={hasMore}
            onPage={(n) => void navigate({ to: "/$owner/$name/releases", params: { owner, name }, search: { page: n > 1 ? n : undefined } })}
          />
        );
        const table = rest.length > 0 && <PreviousReleases repo={repo} rows={rest} titled={!!hero || page > 1} />;
        if (!hero) {
          return (
            <>
              {table}
              {pager}
            </>
          );
        }
        return (
          <>
            <ReleaseView repo={repo} r={hero} previous={rest.length > 0 ? `${rest.length}${hasMore ? "+" : ""}` : undefined} />
            {table}
            {pager}
          </>
        );
      }}
    </Gate>
  );
}

/** Release card and quick download on top, then the section pills, files, source code and verification. */
function ReleaseView({ repo, r, detail, prev, previous, onUpload }: {
  repo: Repo;
  r: Release;
  detail?: boolean;
  /** Previous published release, the base of the comparison link (detail). */
  prev?: Release;
  /** Count of the previous releases shown below (list), for their pill. */
  previous?: string;
  onUpload?: () => void;
}) {
  const { files, verify } = splitAssets(r.assets);
  const source = !r.draft;
  const verifiable = verify.length > 0 || files.some((f) => f.asset.sha256);
  return (
    <>
      <div className="rel-top">
        <ReleaseCard repo={repo} r={r} detail={detail} prev={prev} />
        <QuickDownload repo={repo} r={r} files={files} />
      </div>
      <SectionNav files={files.length} source={source} verify={verifiable} previous={previous} />
      <FilesSection repo={repo} r={r} files={files} onUpload={onUpload} />
      {(source || verifiable) && (
        <div className="rel-two">
          {source && <SourceSection repo={repo} r={r} />}
          {verifiable && <VerifySection repo={repo} r={r} verify={verify} />}
        </div>
      )}
    </>
  );
}

function ReleaseCard({ repo, r, detail, prev }: { repo: Repo; r: Release; detail?: boolean; prev?: Release }) {
  const t = useT("releases");
  const { owner, name } = repo;
  const when = r.publishedAt ?? r.createdAt;
  const title = r.name || r.tag;
  const Heading = detail ? "h2" : "h3";
  const dot = <span className="rel-dot" aria-hidden="true">·</span>;
  return (
    <section className="ui-box rel-card" aria-label={detail ? title : t("list.latest")}>
      <div className="ui-in rel-ci">
        <div className="rel-k">
          <ReleaseBadges r={r} />
          <span className="ui-mono">{r.tag}</span>
          {dot}
          {detail && (
            <>
              {day(when)}
              {dot}
            </>
          )}
          <When iso={when} />
        </div>
        <Heading className="rel-h">
          {detail ? title : <Link to="/$owner/$name/releases/tag/$tag" params={{ owner, name, tag: r.tag }}>{title}</Link>}
        </Heading>
        <div className="rel-by">
          <Author r={r} />
          {r.commit && (
            <>
              {dot}
              <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: r.commit }} className="ui-mono">{shortSha(r.commit)}</Link>
              {detail && <CopyButton value={r.commit} label={t("detail.copy")} className="rel-cp" />}
            </>
          )}
          {detail && r.target && (
            <>
              {dot}
              <span className="rel-tgt" title={t("detail.branch")}>
                <Icon name="branch" />
                {r.target}
              </span>
            </>
          )}
        </div>
        <Notes repo={repo} r={r} />
        {detail && prev && r.commit && (
          <p className="rel-cmp">
            {t("detail.compareFull")}{" "}
            <Link to="/$owner/$name/compare" params={{ owner, name }} search={{ base: prev.tag, head: r.tag }}>{prev.tag}…{r.tag}</Link>
          </p>
        )}
      </div>
    </section>
  );
}

/** The other releases of the page: version, title with badges, file types, date and the row menu. */
function PreviousReleases({ repo, rows, titled }: { repo: Repo; rows: Release[]; titled: boolean }) {
  const t = useT("releases");
  const { owner, name } = repo;
  const writer = canWrite(repo.permission);
  const label = titled ? t("previous.title") : t("list.title");
  return (
    <section id={sectionIds.previous} className="rel-older" aria-labelledby={titled ? "rel-previous-h" : undefined}>
      {titled && <h3 id="rel-previous-h" className="rel-olderh">{label}</h3>}
      <div className="ui-box rel-tw" role="region" aria-label={label} tabIndex={0}>
        <table className="ui-in rel-t">
          <thead>
            <tr>
              <th scope="col">{t("list.version")}</th>
              <th scope="col" className="rel-tc">{t("field.name")}</th>
              <th scope="col">{t("list.assetsCol")}</th>
              <th scope="col" className="rel-r">{t("list.date")}</th>
              <th scope="col" className="rel-tx"><span className="sr-only">{t("assets.actions")}</span></th>
            </tr>
          </thead>
          <tbody data-list=".rel-v">
            {rows.map((r) => (
              <tr key={r.id}>
                <th scope="row">
                  <Link to="/$owner/$name/releases/tag/$tag" params={{ owner, name, tag: r.tag }} className={r.draft ? "rel-v rel-vd" : "rel-v"}>{r.tag}</Link>
                </th>
                <td className="rel-tc"><span className="rel-tt"><span className="rel-ell">{r.name || r.tag}</span><ReleaseBadges r={{ ...r, latest: false }} /></span></td>
                <td><FileExts assets={r.assets} /></td>
                <td className="rel-r ui-tm">{r.publishedAt ? <When iso={r.publishedAt} /> : "—"}</td>
                <td className="rel-r rel-tx">{writer && <RowMenu repo={repo} r={r} />}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

/** ⋯ of a release row: edit and delete. */
function RowMenu({ repo, r }: { repo: Repo; r: Release }) {
  const t = useT("releases");
  const navigate = useNavigate();
  const [deleting, setDeleting] = useState(false);
  const label = t("list.actionsFor", { tag: r.tag });
  return (
    <>
      <Menu align="end" label={label} trigger={<Button variant="ghost" icon="dots" className="rel-dots" aria-label={label} title={t("detail.more")} />}>
        <MenuItem icon="edit" onSelect={() => void navigate({ to: "/$owner/$name/releases/$id/edit", params: { owner: repo.owner, name: repo.name, id: r.id } })}>
          {t("detail.edit")}
        </MenuItem>
        <MenuItem icon="trash" danger onSelect={() => setDeleting(true)}>{t("detail.delete")}</MenuItem>
      </Menu>
      <DeleteRelease repo={repo} r={r} open={deleting} onOpenChange={setDeleting} stay />
    </>
  );
}

/** One release, in the same shape as the latest one on the list. */
export function ReleasePage({ owner, name, id, byTag }: { owner: string; name: string; id: string; byTag?: boolean }) {
  return (
    <RepoFrame owner={owner} name={name} tab="releases" section="pkg">
      {(repo) => <ReleaseDetail repo={repo} id={id} byTag={byTag} />}
    </RepoFrame>
  );
}

function ReleaseDetail({ repo, id, byTag }: { repo: Repo; id: string; byTag?: boolean }) {
  const t = useT("releases");
  const { owner, name } = repo;
  const rel = useRelease(owner, name, id, byTag);
  const first = useReleases(owner, name, 0);
  const latest = useLatestRelease(owner, name);
  const writer = canWrite(repo.permission);
  const [deleting, setDeleting] = useState(false);
  const [uploading, setUploading] = useState(false);
  useTrailName(rel.data && (rel.data.name || rel.data.tag));
  usePageTitle(rel.data && `${rel.data.name || rel.data.tag} · Release · ${repo.fullName}`);
  return (
    <Gate query={rel} notFound={<EmptyState icon="pkg" title={t("detail.notFound")} />}>
      {(r) => {
        // Previous published release, when it is on the first page: the base of "Compare".
        const rows = first.data ?? [];
        const at = rows.findIndex((x) => x.id === r.id);
        const prev = at >= 0 ? rows.slice(at + 1).find((x) => !x.draft) : undefined;
        const newest = latest.data && latest.data.id !== r.id ? latest.data : undefined;
        return (
          <div className="rel-page rel-wide">
            <div className="rel-crumbs">
              <nav className="rel-crumb" aria-label={t("detail.crumb")}>
                <Link to="/$owner/$name/releases" params={{ owner, name }}>{t("list.title")}</Link>
                <span aria-hidden="true">/</span>
                <span className="ui-mono" aria-current="page">{r.tag}</span>
              </nav>
              <span className="rel-push rel-acts">
                <ReleaseSubscription repo={repo} id={r.id} />
                {writer && (
                  <>
                    <Link to="/$owner/$name/releases/$id/edit" params={{ owner, name, id: r.id }}>
                      <Button icon="edit">{t("detail.edit")}</Button>
                    </Link>
                    <Menu align="end" label={t("detail.more")} trigger={<Button icon="dots" aria-label={t("detail.more")} title={t("detail.more")} />}>
                      <MenuItem icon="trash" danger onSelect={() => setDeleting(true)}>{t("detail.delete")}</MenuItem>
                    </Menu>
                  </>
                )}
              </span>
            </div>
            {newest && <NotLatest repo={repo} newest={newest} />}
            <ReleaseView repo={repo} r={r} detail prev={prev} onUpload={writer ? () => setUploading(true) : undefined} />
            {writer && <DeleteRelease repo={repo} r={r} open={deleting} onOpenChange={setDeleting} />}
            {writer && (
              <Dialog open={uploading} onOpenChange={setUploading} title={t("upload.title", { name: r.name || r.tag })}>
                <ManageAssets repo={repo} r={r} />
              </Dialog>
            )}
          </div>
        );
      }}
    </Gate>
  );
}

/** "Not the latest version: vX came out 2 days ago." with a link to it. */
function NotLatest({ repo, newest }: { repo: Repo; newest: Release }) {
  const t = useT("releases");
  const [before, after = ""] = t("detail.notLatest", { tag: newest.tag, when: "\u0001" }).split("\u0001");
  return (
    <div className="rel-old" role="note">
      <Icon name="clock" />
      <span>
        {before}
        <When iso={newest.publishedAt ?? newest.createdAt} />
        {after}
      </span>
      <Link to="/$owner/$name/releases/tag/$tag" params={{ owner: repo.owner, name: repo.name, tag: newest.tag }}>{t("detail.goLatest", { tag: newest.tag })}</Link>
    </div>
  );
}

/** The viewer's subscription to the notifications about this release. */
function ReleaseSubscription({ repo, id }: { repo: Repo; id: string }) {
  const t = useT("releases");
  const notify = useNotify();
  const signedIn = useSession().data !== undefined;
  const ref = { owner: repo.owner, name: repo.name, release: id };
  const subject = useSubjectSubscription(ref, signedIn);
  const set = useSetSubjectSubscription(ref);
  if (!subject.data) return null;
  const subscribed = subject.data.subscription.subscribed;
  return (
    <Button
      icon="bell"
      disabled={set.isPending}
      aria-pressed={subscribed}
      title={t(subscribed ? "sub.subscribedHint" : "sub.unsubscribedHint")}
      onClick={() => set.mutate(!subscribed, { onSuccess: (s) => notify.ok(t(s.subscription.subscribed ? "sub.subscribedOk" : "sub.unsubscribedOk")), onError: notify.fail })}
    >
      {t(subscribed ? "sub.unsubscribe" : "sub.subscribe")}
    </Button>
  );
}

/** Delete dialog; `stay` keeps the current page (list rows) instead of going back to the list. */
function DeleteRelease({ repo, r, open, onOpenChange, stay }: { repo: Repo; r: Release; open: boolean; onOpenChange: (o: boolean) => void; stay?: boolean }) {
  const t = useT("releases");
  const notify = useNotify();
  const navigate = useNavigate();
  const del = useDeleteRelease(repo.owner, repo.name, r.id);
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("detail.deleteTitle", { name: r.name || r.tag })}
      description={t("detail.deleteHint")}
      footer={
        <>
          <DialogClose asChild>
            <Button>{t("form.cancel")}</Button>
          </DialogClose>
          <Button
            variant="danger"
            disabled={del.isPending}
            onClick={() =>
              del.mutate(undefined, {
                onSuccess: () => {
                  notify.ok(t("detail.deleted"));
                  if (stay) onOpenChange(false);
                  else void navigate({ to: "/$owner/$name/releases", params: { owner: repo.owner, name: repo.name } });
                },
                onError: notify.fail,
              })
            }
          >
            {t("detail.delete")}
          </Button>
        </>
      }
    />
  );
}

/** Files of a release with their type label, size and a delete button (manage dialog and edit form). */
function AssetRows({ repo, r, onDelete }: { repo: Repo; r: Release; onDelete: (a: ReleaseAsset) => void }) {
  const t = useT("releases");
  return (
    <ul className="rel-rows">
      {r.assets.map((a) => (
        <li key={a.id} className="rel-r2 rel-r2s">
          <ExtLabel f={classify(a)} />
          <FileName name={a.name} href={assetDownloadUrl(repo.owner, repo.name, r.id, a.id)} />
          <span className="ui-tm">{formatBytes(a.size)}</span>
          <Button size="sm" variant="ghost" icon="trash" className="rel-dots" aria-label={t("assets.delete", { name: a.name })} onClick={() => onDelete(a)} />
        </li>
      ))}
    </ul>
  );
}


/** Existing assets with delete, plus the drop zone that uploads right away. */
function ManageAssets({ repo, r }: { repo: Repo; r: Release }) {
  const t = useT("releases");
  const notify = useNotify();
  const delAsset = useDeleteAsset(repo.owner, repo.name, r.id);
  const uploader = useUploader(repo);
  return (
    <div className="rel-manage">
      {r.assets.length > 0 && (
        <AssetRows
          repo={repo}
          r={r}
          onDelete={(a) => delAsset.mutate(a.id, { onSuccess: () => notify.ok(t("assets.deleted")), onError: notify.fail })}
        />
      )}
      <DropZone disabled={uploader.busy} onFiles={(files) => void uploader.run(r.id, files)} />
      <UploadRows items={uploader.items} onAbort={uploader.abort} />
    </div>
  );
}

type UploadItem = { file: File; progress: number | null };

/** Sequential uploads of files to a release, with progress per file and a single abort. */
function useUploader(repo: Repo) {
  const t = useT("releases");
  const notify = useNotify();
  const invalidate = useInvalidateReleases(repo.owner, repo.name);
  const [items, setItems] = useState<UploadItem[]>([]);
  const [busy, setBusy] = useState(false);
  const ctl = useRef<AbortController | null>(null);

  async function run(releaseId: string, files: File[]): Promise<boolean> {
    if (files.length === 0) return true;
    setBusy(true);
    setItems(files.map((file) => ({ file, progress: null })));
    const abort = new AbortController();
    ctl.current = abort;
    let ok = true;
    for (const [i, file] of files.entries()) {
      const set = (p: number) => setItems((xs) => xs.map((x, j) => (j === i ? { ...x, progress: p } : x)));
      set(0);
      try {
        const a = await uploadAsset(repo.owner, repo.name, releaseId, file, "", set, abort.signal);
        notify.ok(t("upload.done", { name: a.name }));
      } catch (err) {
        if (!(err instanceof DOMException && err.name === "AbortError")) notify.fail(err);
        ok = false;
        break;
      }
    }
    ctl.current = null;
    setBusy(false);
    setItems([]);
    void invalidate();
    return ok;
  }

  return { items, busy, run, abort: () => ctl.current?.abort() };
}

/** Drop area with a real file input inside its label (keyboard and screen readers use the input). */
function DropZone({ disabled, onFiles }: { disabled?: boolean; onFiles: (files: File[]) => void }) {
  const t = useT("releases");
  const id = useId();
  const [over, setOver] = useState(false);
  const drop = (e: DragEvent) => {
    e.preventDefault();
    setOver(false);
    if (!disabled) onFiles(Array.from(e.dataTransfer.files));
  };
  return (
    <label
      htmlFor={id}
      className={over ? "rel-drop rel-over" : "rel-drop"}
      onDragOver={(e) => {
        e.preventDefault();
        setOver(true);
      }}
      onDragLeave={() => setOver(false)}
      onDrop={drop}
    >
      <Icon name="upload" />
      <span>{t("upload.drop")} <b>{t("upload.choose")}</b></span>
      <input
        id={id}
        type="file"
        multiple
        className="sr-only"
        disabled={disabled}
        onChange={(e) => {
          onFiles(Array.from(e.target.files ?? []));
          e.target.value = "";
        }}
      />
    </label>
  );
}

function UploadRows({ items, onAbort, onRemove }: { items: UploadItem[]; onAbort?: () => void; onRemove?: (i: number) => void }) {
  const t = useT("releases");
  if (items.length === 0) return null;
  return (
    <ul className="rel-upl">
      {items.map((x, i) => (
        <li key={`${x.file.name}-${i}`}>
          <span className="ui-mono rel-ell">{x.file.name}</span>
          {x.progress === null ? (
            <span className="ui-tm">{formatBytes(x.file.size)}</span>
          ) : (
            <progress className="rel-prog" max={1} value={x.progress} aria-label={t("upload.progressOf", { name: x.file.name })} />
          )}
          {x.progress !== null && onAbort ? (
            <Button size="sm" variant="ghost" icon="x" aria-label={t("upload.abort")} onClick={onAbort} />
          ) : onRemove ? (
            <Button size="sm" variant="ghost" icon="x" aria-label={t("upload.remove", { name: x.file.name })} onClick={() => onRemove(i)} />
          ) : (
            <span />
          )}
        </li>
      ))}
    </ul>
  );
}

/** Create (`id` undefined) or edit a release. */
export function ReleaseFormPage({ owner, name, id }: { owner: string; name: string; id?: string }) {
  const t = useT("releases");
  return (
    <RepoFrame owner={owner} name={name} tab="releases" section="pkg">
      {(repo) =>
        !canWrite(repo.permission) ? (
          <EmptyState icon="lock" title={t("form.notAllowed")} />
        ) : id ? (
          <EditRelease repo={repo} id={id} />
        ) : (
          <ReleaseForm repo={repo} />
        )
      }
    </RepoFrame>
  );
}

function EditRelease({ repo, id }: { repo: Repo; id: string }) {
  const rel = useRelease(repo.owner, repo.name, id);
  return <Gate query={rel}>{(r) => <ReleaseForm repo={repo} existing={r} />}</Gate>;
}

/** Two columns: title, notes (Write / Preview) and assets on the left; tag, target, flags and publish on the right. */
function ReleaseForm({ repo, existing }: { repo: Repo; existing?: Release }) {
  const t = useT("releases");
  const notify = useNotify();
  const navigate = useNavigate();
  const create = useCreateRelease(repo.owner, repo.name);
  const update = useUpdateRelease(repo.owner, repo.name, existing?.id ?? "");
  const delAsset = useDeleteAsset(repo.owner, repo.name, existing?.id ?? "");
  const uploader = useUploader(repo);
  const ctx = useMarkdownContext(repo.owner, repo.name, existing?.commit || repo.defaultBranch, "");
  const [tag, setTag] = useState(existing?.tag ?? "");
  const [target, setTarget] = useState(existing?.target || repo.defaultBranch);
  const [title, setTitle] = useState(existing?.name ?? "");
  const [body, setBody] = useState(existing?.body ?? "");
  const [prerelease, setPrerelease] = useState(existing?.prerelease ?? false);
  const [preview, setPreview] = useState(false);
  const [queue, setQueue] = useState<File[]>([]);
  const pending = create.isPending || update.isPending || uploader.busy;
  // The tag of a published release is fixed; only drafts can still move it.
  const tagLocked = !!existing && !existing.draft;
  const published = !!existing && !existing.draft;

  const save = (draft: boolean) => {
    if (!tag.trim()) return;
    const fields = { name: title.trim(), body, draft, prerelease, target: target.trim() };
    const done = async (r: Release) => {
      const ok = await uploader.run(r.id, queue);
      if (ok) setQueue([]);
      notify.ok(existing ? t("form.saved") : draft ? t("form.drafted") : t("form.created"));
      void navigate({ to: "/$owner/$name/releases/tag/$tag", params: { owner: repo.owner, name: repo.name, tag: r.tag } });
    };
    const opts = { onSuccess: (r: Release) => void done(r), onError: notify.fail };
    if (existing) update.mutate({ ...fields, ...(tagLocked ? {} : { tag: tag.trim() }) }, opts);
    else create.mutate({ tag: tag.trim(), ...fields }, opts);
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    save(false);
  };
  const cancel = () =>
    void navigate(
      existing
        ? { to: "/$owner/$name/releases/tag/$tag", params: { owner: repo.owner, name: repo.name, tag: existing.tag } }
        : { to: "/$owner/$name/releases", params: { owner: repo.owner, name: repo.name } },
    );

  return (
    <form className="rel-page" onSubmit={submit}>
      <div className="rel-lh">
        <h2>{existing ? t("form.editTitle", { name: existing.name || existing.tag }) : t("form.newTitle")}</h2>
      </div>
      <div className="rel-ng">
        <div className="ui-box rel-fm">
          <Input label={t("field.name")} value={title} onChange={(e) => setTitle(e.target.value)} />
          <div className="ui-field">
            <div className="rel-nh">
              <label htmlFor="rel-body">{t("field.body")}</label>
              <span className="ui-seg rel-seg" role="group" aria-label={t("field.bodyMode")}>
                <button type="button" className="ui-segi" aria-pressed={!preview} onClick={() => setPreview(false)}>{t("field.write")}</button>
                <button type="button" className="ui-segi" aria-pressed={preview} onClick={() => setPreview(true)}>{t("field.preview")}</button>
              </span>
            </div>
            {preview ? (
              <div className="rel-prev">{body.trim() ? <Markdown source={body} ctx={ctx} className="rel-md" /> : <p className="ui-note">{t("field.nothing")}</p>}</div>
            ) : (
              <textarea id="rel-body" className="ui-input acc-area rel-ta" rows={12} value={body} onChange={(e) => setBody(e.target.value)} />
            )}
            <p className="ui-note">{t("field.bodyHint")}</p>
          </div>
          <div className="ui-field">
            <span className="rel-lbl">{t("assets.titlePlain")}</span>
            {existing && existing.assets.length > 0 && (
              <AssetRows
                repo={repo}
                r={existing}
                onDelete={(a) => delAsset.mutate(a.id, { onSuccess: () => notify.ok(t("assets.deleted")), onError: notify.fail })}
              />
            )}
            <DropZone disabled={pending} onFiles={(files) => setQueue((q) => q.concat(files))} />
            <UploadRows
              items={uploader.busy ? uploader.items : queue.map((file) => ({ file, progress: null }))}
              onAbort={uploader.abort}
              onRemove={(i) => setQueue((q) => q.filter((_, j) => j !== i))}
            />
          </div>
        </div>
        <aside className="rel-side">
          <div className="ui-box rel-sb">
            <Input label={t("field.tag")} hint={tagLocked ? undefined : t("field.tagHint")} mono required disabled={tagLocked} value={tag} onChange={(e) => setTag(e.target.value)} />
            <Input label={t("field.target")} hint={tagLocked ? undefined : t("field.targetHint")} mono disabled={tagLocked} value={target} onChange={(e) => setTarget(e.target.value)} />
          </div>
          <div className="ui-box rel-sb">
            <label className="rel-chk">
              <input type="checkbox" checked={prerelease} onChange={(e) => setPrerelease(e.target.checked)} />
              <span>{t("field.prerelease")}<small>{t("field.prereleaseHint")}</small></span>
            </label>
          </div>
          <div className="rel-pub">
            <Button type="submit" variant="primary" disabled={pending || !tag.trim()}>
              {published ? t("form.save") : t("form.publish")}
            </Button>
            {!published && (
              <Button disabled={pending || !tag.trim()} onClick={() => save(true)}>{t("form.saveDraft")}</Button>
            )}
            <Button variant="ghost" onClick={cancel}>{t("form.cancel")}</Button>
          </div>
        </aside>
      </div>
    </form>
  );
}
