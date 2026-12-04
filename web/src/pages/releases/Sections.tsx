import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { archiveUrl } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { assetDownloadUrl, type Release, type ReleaseAsset } from "../../api/releases.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Icon, type IconName } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { CopyButton, formatBytes, shortSha } from "../code/common.tsx";
import { cloneUrls } from "../repos/RepoPage.tsx";
import {
  archiveName,
  desktops,
  detectPlatform,
  isSha256Sums,
  platforms,
  preferred,
  rowExts,
  sha256Sums,
  shellQuote,
  shortHash,
  splitName,
  type Platform,
  type ReleaseFile,
} from "./files.ts";

/* Release sections (round 032 C "Tutto in una pagina"): quick download, section pills, files grouped by
   platform, source code and verification. Styles: .rel-* in styles/actions.css. */

/** The visitor's platform, read once from the browser. */
const visitor = detectPlatform();

const osIcon: Record<Platform, IconName> = { mac: "apple", win: "windows", linux: "linux", other: "pkg" };

/** Anchors of the sections, for the pills and "All N files". */
export const sectionIds = { files: "rel-files", source: "rel-source", verify: "rel-verify", previous: "rel-previous" } as const;

const counted = (t: ReturnType<typeof useT>, key: string, count: number) =>
  t(count === 1 ? `${key}.one` : key, { count: count.toLocaleString() });

/** Lowercase extension with a coloured bar: stays readable however long the name is. */
export function ExtLabel({ f }: { f: Pick<ReleaseFile, "ext" | "family"> }) {
  const t = useT("releases");
  const label = f.ext ? `.${f.ext}` : f.family === "sig" ? t("ext.sums") : t("ext.none");
  return <span className={`rel-xt rel-xt-${f.family}`}>{label}</span>;
}

/** File name truncated in the middle: the head takes the ellipsis, the tail keeps the extension. */
export function FileName({ name, href, title }: { name: string; href?: string; title?: string }) {
  const [head, tail] = splitName(name);
  const body = (
    <>
      <span className="rel-fn-h">{head}</span>
      {tail && <span className="rel-fn-t">{tail}</span>}
    </>
  );
  return href ? (
    <a className="rel-fn" href={href} download={name} title={title ?? name}>{body}</a>
  ) : (
    <span className="rel-fn" title={title ?? name}>{body}</span>
  );
}

function DownloadLink({ href, name, label }: { href: string; name?: string; label: string }) {
  return (
    <a className="rel-dlb" href={href} download={name ?? true} aria-label={label} title={label}>
      <Icon name="download" />
    </a>
  );
}

/** A shell command on one line with a copy button. */
function Command({ value, label }: { value: string; label: string }) {
  return (
    <div className="rel-cmd">
      <span className="rel-cmdp" aria-hidden="true">$</span>
      <code title={value}>{value}</code>
      <CopyButton value={value} label={label} className="rel-cp" />
    </div>
  );
}

function SectionHead({ id, icon, title, sub, ok, children }: { id: string; icon: IconName; title: string; sub?: ReactNode; ok?: boolean; children?: ReactNode }) {
  return (
    <div className="rel-sh">
      <span className={ok ? "rel-si rel-si-ok" : "rel-si"}>
        <Icon name={icon} />
      </span>
      <div className="rel-st">
        <h3 id={id}>{title}</h3>
        {sub && <small>{sub}</small>}
      </div>
      {children && <div className="rel-sa">{children}</div>}
    </div>
  );
}

/** One button for the visitor's platform, one row per other platform, then a link to the file table. */
export function QuickDownload({ repo, r, files }: { repo: Repo; r: Release; files: ReleaseFile[] }) {
  const t = useT("releases");
  const picks = desktops.map((p) => ({ p, f: preferred(files, p) }));
  if (picks.every((x) => !x.f)) return null;
  const order = visitor ? [...picks.filter((x) => x.p === visitor), ...picks.filter((x) => x.p !== visitor)] : picks;
  const main = order.find((x) => x.f)?.p;
  return (
    <aside className="ui-box rel-card rel-qk" aria-labelledby="rel-qk-h">
      <h3 id="rel-qk-h" className="rel-qkl">{t("quick.title")}</h3>
      {order.map(({ p, f }) => {
        const os = t(`os.${p}`);
        if (!f) {
          return (
            <div key={p} className="rel-alt rel-off">
              <Icon name={osIcon[p]} />
              {os}
              <span className="ui-tm">{t("quick.unavailable")}</span>
            </div>
          );
        }
        const href = assetDownloadUrl(repo.owner, repo.name, r.id, f.asset.id);
        if (p === main) {
          return (
            <a key={p} className="ui-btn ui-btn-primary rel-qp" href={href} download={f.asset.name} title={f.asset.name}>
              <Icon name={osIcon[p]} />
              {t("quick.primary", { os, size: formatBytes(f.asset.size) })}
            </a>
          );
        }
        return (
          <a key={p} className="rel-alt" href={href} download={f.asset.name} title={`${f.asset.name} · ${formatBytes(f.asset.size)}`} aria-label={t("quick.other", { name: f.asset.name, os })}>
            <Icon name={osIcon[p]} />
            {os}
            <ExtLabel f={f} />
          </a>
        );
      })}
      <a className="rel-more" href={`#${sectionIds.files}`}>{files.length === 1 ? t("quick.all.one") : t("quick.all", { count: files.length })}</a>
    </aside>
  );
}

/** Pills that jump to the sections of the page. */
export function SectionNav({ files, source, verify, previous }: { files: number; source: boolean; verify: boolean; previous?: string }) {
  const t = useT("releases");
  return (
    <nav className="rel-nav" aria-label={t("nav.label")}>
      <a href={`#${sectionIds.files}`}>
        {t("files.title")}
        <span className="rel-nn">{files}</span>
      </a>
      {source && (
        <a href={`#${sectionIds.source}`}>
          <Icon name="code" />
          {t("source.title")}
        </a>
      )}
      {verify && (
        <a href={`#${sectionIds.verify}`}>
          <Icon name="shield" />
          {t("verify.title")}
        </a>
      )}
      {previous && (
        <a href={`#${sectionIds.previous}`}>
          {t("previous.title")}
          <span className="rel-nn">{previous}</span>
        </a>
      )}
    </nav>
  );
}

/** Binaries grouped by platform: type, name, arch, size, downloads, SHA256 and download. */
export function FilesSection({ repo, r, files, onUpload }: { repo: Repo; r: Release; files: ReleaseFile[]; onUpload?: () => void }) {
  const t = useT("releases");
  const notify = useNotify();
  const sums = sha256Sums(files);
  const size = files.reduce((n, f) => n + f.asset.size, 0);
  const downloads = files.reduce((n, f) => n + f.asset.downloadCount, 0);
  const groups = platforms.map((p) => ({ p, rows: files.filter((f) => f.platform === p) })).filter((g) => g.rows.length > 0);
  const sub = files.length > 0 ? [counted(t, "files.count", files.length), formatBytes(size), counted(t, "files.downloads", downloads)].join(" · ") : undefined;
  const copySums = () => void navigator.clipboard.writeText(sums).then(() => notify.ok(t("detail.copied")), notify.fail);
  return (
    <section id={sectionIds.files} className="ui-box rel-sec" aria-labelledby="rel-files-h">
      <SectionHead id="rel-files-h" icon="pkg" title={t("files.title")} sub={sub}>
        {onUpload && <Button icon="upload" onClick={onUpload}>{t("upload.submit")}</Button>}
        {sums && <Button icon="copy" onClick={copySums}>{t("files.copySums")}</Button>}
      </SectionHead>
      <div className="ui-in rel-sin">
        {files.length === 0 ? (
          <p className="ui-note rel-none">{t("assets.empty")}</p>
        ) : (
          <table className="rel-ft">
            <thead>
              <tr>
                <th scope="col" className="rel-ct">{t("files.col.type")}</th>
                <th scope="col" className="rel-cn">{t("assets.name")}</th>
                <th scope="col" className="rel-ca">{t("files.col.arch")}</th>
                <th scope="col" className="rel-cs rel-r">{t("assets.size")}</th>
                <th scope="col" className="rel-cd rel-r">{t("assets.downloads")}</th>
                <th scope="col" className="rel-ch">{t("files.col.sha")}</th>
                <th scope="col" className="rel-cx"><span className="sr-only">{t("files.col.download")}</span></th>
              </tr>
            </thead>
            {groups.map(({ p, rows }) => (
              <tbody key={p}>
                <tr className="rel-gh">
                  <th scope="rowgroup" colSpan={7}>
                    <span className="rel-ghi">
                      <Icon name={osIcon[p]} />
                      {t(`os.${p}`)}
                      <span className="rel-ghn">{rows.length}</span>
                      {p === visitor && <span className="rel-you">{t("files.you")}</span>}
                    </span>
                  </th>
                </tr>
                {rows.map((f) => (
                  <FileRow key={f.asset.id} repo={repo} r={r} f={f} />
                ))}
              </tbody>
            ))}
          </table>
        )}
      </div>
    </section>
  );
}

function FileRow({ repo, r, f }: { repo: Repo; r: Release; f: ReleaseFile }) {
  const t = useT("releases");
  const a = f.asset;
  const href = assetDownloadUrl(repo.owner, repo.name, r.id, a.id);
  return (
    <tr>
      <td className="rel-ct"><ExtLabel f={f} /></td>
      <th scope="row" className="rel-cn">
        <FileName name={a.name} href={href} title={a.label ? `${a.name}\n${a.label}` : a.name} />
        <span className="rel-msz ui-tm">{formatBytes(a.size)}</span>
      </th>
      <td className="rel-ca">{f.arch && <span className="rel-arch">{f.arch}</span>}</td>
      <td className="rel-cs rel-r ui-tm">{formatBytes(a.size)}</td>
      <td className="rel-cd rel-r ui-tm">{a.downloadCount.toLocaleString()}</td>
      <td className="rel-ch">
        {a.sha256 ? (
          <span className="rel-sha">
            <span title={a.sha256}>{shortHash(a.sha256)}</span>
            <CopyButton value={a.sha256} label={t("files.copySha", { name: a.name })} className="rel-cp" />
          </span>
        ) : (
          <span className="ui-tm">—</span>
        )}
      </td>
      <td className="rel-cx"><DownloadLink href={href} name={a.name} label={t("assets.download", { name: a.name })} /></td>
    </tr>
  );
}

const archiveFormats = ["zip", "tar.gz"] as const;

/** Tag, commit, the two source archives of the tag and the clone command. */
export function SourceSection({ repo, r }: { repo: Repo; r: Release }) {
  const t = useT("releases");
  const meta = useMeta();
  const { owner, name } = repo;
  const url = cloneUrls(meta.data?.publicUrl ?? window.location.origin, owner, name).http;
  const sub = (
    <>
      {t("source.tag")} <span className="ui-mono">{r.tag}</span>
      {r.commit && (
        <>
          {" · "}
          {t("source.commit")} <Link to="/$owner/$name/commit/$sha" params={{ owner, name, sha: r.commit }} className="ui-mono">{shortSha(r.commit)}</Link>
        </>
      )}
    </>
  );
  return (
    <section id={sectionIds.source} className="ui-box rel-sec" aria-labelledby="rel-source-h">
      <SectionHead id="rel-source-h" icon="code" title={t("source.title")} sub={sub}>
        <Link to="/$owner/$name" params={{ owner, name }} search={{ ref: r.tag }} className="ui-btn ui-btn-ghost">
          <Icon name="folder" />
          {t("source.browse")}
        </Link>
      </SectionHead>
      <div className="ui-in rel-sin">
        <ul className="rel-rows">
          {archiveFormats.map((format) => {
            const href = archiveUrl(owner, name, r.tag, format);
            return (
              <li key={format} className="rel-r2">
                <ExtLabel f={{ ext: format, family: "src" }} />
                <FileName name={archiveName(name, r.tag, format)} href={href} />
                <DownloadLink href={href} label={t("assets.source", { format })} />
              </li>
            );
          })}
        </ul>
        <Command value={`git clone --branch ${shellQuote(r.tag)} ${shellQuote(url)}`} label={t("source.clone")} />
      </div>
    </section>
  );
}

/** Checksum and signature files, with the `shasum` command when a SHA256SUMS file is attached. */
export function VerifySection({ repo, r, verify }: { repo: Repo; r: Release; verify: ReleaseFile[] }) {
  const t = useT("releases");
  const sums = verify.find((f) => isSha256Sums(f.asset.name));
  return (
    <section id={sectionIds.verify} className="ui-box rel-sec" aria-labelledby="rel-verify-h">
      <SectionHead id="rel-verify-h" icon="shield" ok title={t("verify.title")} sub={verify.length > 0 ? t("verify.sub") : t("verify.subNone")} />
      <div className="ui-in rel-sin">
        {verify.length > 0 ? (
          <ul className="rel-rows">
            {verify.map((f) => {
              const href = assetDownloadUrl(repo.owner, repo.name, r.id, f.asset.id);
              return (
                <li key={f.asset.id} className="rel-r2 rel-r2s">
                  <ExtLabel f={f} />
                  <FileName name={f.asset.name} href={href} />
                  <span className="ui-tm">{formatBytes(f.asset.size)}</span>
                  <DownloadLink href={href} name={f.asset.name} label={t("assets.download", { name: f.asset.name })} />
                </li>
              );
            })}
          </ul>
        ) : (
          <p className="ui-note rel-vnote">{t("verify.none")}</p>
        )}
        {sums && <Command value={`shasum -a 256 -c ${shellQuote(sums.asset.name)} --ignore-missing`} label={t("verify.copyCmd")} />}
      </div>
    </section>
  );
}

/** Up to three distinct extension labels of a release, then "+N" for the files left out. */
export function FileExts({ assets }: { assets: ReleaseAsset[] }) {
  const t = useT("releases");
  if (assets.length === 0) return <span className="ui-tm">{t("list.noFiles")}</span>;
  const { shown, more } = rowExts(assets);
  return (
    <span className="rel-exs" title={counted(t, "files.count", assets.length)}>
      {shown.map((f) => (
        <ExtLabel key={f.asset.id} f={f} />
      ))}
      {more > 0 && <span className="ui-tm">{t("list.more", { count: more })}</span>}
    </span>
  );
}
