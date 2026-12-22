import * as RTabs from "@radix-ui/react-tabs";
import type { UseQueryResult } from "@tanstack/react-query";
import { Link, useRouter } from "@tanstack/react-router";
import { useState, type MouseEvent, type ReactNode } from "react";
import { canWrite, rawUrl, useBlob, useReadme, type BlobFile, type Tree } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { joinPath, Markdown, type MarkdownContext } from "../../lib/markdown.tsx";
import { Icon, type IconName } from "../../ui/index.ts";
import { dirOf, Gate } from "./common.tsx";

export const isMarkdown = (path: string) => /\.(md|markdown|mdown|mkd)$/i.test(path);

/**
 * Link and image resolution for Markdown stored at `path`: relative targets open the
 * file (or directory, with a trailing slash) at the same ref; images load from /raw.
 */
export function useMarkdownContext(owner: string, name: string, refName: string, path: string): MarkdownContext {
  const router = useRouter();
  const dir = dirOf(path);
  const split = (href: string) => {
    const i = href.search(/[?#]/);
    return i < 0 ? [href, ""] : [href.slice(0, i), href.slice(i)];
  };
  return {
    resolveLink: (href) => {
      const [target = "", rest = ""] = split(href);
      if (target === "") return href;
      const p = joinPath(dir, decodeURIComponentSafe(target));
      const hash = rest.startsWith("#") ? rest.slice(1) : undefined;
      const loc = target.endsWith("/")
        ? router.buildLocation({ to: "/$owner/$name", params: { owner, name }, search: { ref: refName, path: p || undefined } })
        : router.buildLocation({ to: "/$owner/$name/blob", params: { owner, name }, search: { ref: refName, path: p }, hash });
      return loc.href;
    },
    resolveImage: (src) => {
      const [target = ""] = split(src);
      return target ? rawUrl(owner, name, refName, joinPath(dir, decodeURIComponentSafe(target))) : undefined;
    },
  };
}

function decodeURIComponentSafe(s: string): string {
  try {
    return decodeURIComponent(s);
  } catch {
    return s;
  }
}

/** Click handler that keeps same-origin links inside the single-page app. */
export function useInAppLinks() {
  const router = useRouter();
  return (e: MouseEvent<HTMLElement>) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = (e.target as HTMLElement).closest("a");
    if (!a || a.target || a.hasAttribute("download")) return;
    const url = new URL(a.href, window.location.href);
    if (url.origin !== window.location.origin || serverPath.test(url.pathname)) return;
    if (url.pathname === window.location.pathname && url.search === window.location.search && url.hash) return;
    e.preventDefault();
    router.history.push(url.pathname + url.search + url.hash);
  };
}

/** Links that are files or downloads of the server, not pages of this app (internal/httpapi/weblinks.go). */
const serverPath = /^\/(?:api|avatars)\/|^\/[^/]+\/[^/]+\/(?:raw\/|archive\/|releases\/(?:download|latest\/download)\/|pulls?\/\d+\.(?:diff|patch)$)/;

/** Content of a document of the repository: Markdown rendered, anything else as text. */
function DocBody({ blob, owner, name, refName, path }: { blob: UseQueryResult<BlobFile>; owner: string; name: string; refName: string; path: string }) {
  const t = useT("code");
  const ctx = useMarkdownContext(owner, name, refName, path);
  const onClick = useInAppLinks();
  return (
    <Gate query={blob}>
      {(b) =>
        b.binary || b.content === undefined ? (
          <p className="ui-note">{t(b.truncated ? "docs.tooLarge" : "blob.binary")}</p>
        ) : isMarkdown(path) ? (
          <div onClick={onClick}>
            <Markdown source={b.content} ctx={ctx} className="rp-md" />
          </div>
        ) : (
          <pre className="rp-pre">{b.content}</pre>
        )
      }
    </Gate>
  );
}

/** README of a folder or of a profile: the file name over a thin line, then the text, with no box around it. */
export function Readme({ owner, name, refName, path, label, action }: { owner: string; name: string; refName: string; path: string; label?: string; action?: ReactNode }) {
  const blob = useBlob(owner, name, refName, path);
  const file = path.split("/").pop();
  return (
    <section id="readme" className="rp-doc" aria-label={label ?? file}>
      <div className="rp-doc-h">
        <Icon name="book" />
        <h2>{label ?? file}</h2>
        {action && <span className="rp-doc-a">{action}</span>}
      </div>
      <div className="rp-doc-b">
        <DocBody blob={blob} owner={owner} name={name} refName={refName} path={path} />
      </div>
    </section>
  );
}

const docKinds: { match: RegExp; icon: IconName; max: number }[] = [
  { match: /^(?:changelog|changes|history)(?:\.(?:md|markdown|rst|txt))?$/i, icon: "clock", max: 1 },
  { match: /^(?:licen[cs]e|copying)(?:[.-].+)?$/i, icon: "shield", max: 2 },
  { match: /^claude\.md$/i, icon: "terminal", max: 1 },
  { match: /^agents\.md$/i, icon: "terminal", max: 1 },
];

/** The documents of the root folder that get a tab: README first, then the ones people and agents look for. */
export function docsOf(tree: Tree | undefined, readme: string | undefined): { path: string; icon: IconName }[] {
  // Not symlinks: their text is only the name of another file (CLAUDE.md -> AGENTS.md), which has its own tab.
  const files = (tree?.entries ?? []).filter((e) => e.type === "blob");
  return [
    ...(readme ? [{ path: readme, icon: "book" as const }] : []),
    ...docKinds.flatMap((k) => files.filter((e) => k.match.test(e.name)).slice(0, k.max).map((e) => ({ path: e.path, icon: k.icon }))),
  ];
}

/**
 * The documents of a repository under its files: one tab per file, flat on the page. The README is asked for
 * together with the file list, the other files when their tab opens.
 */
export function RepoDocs({ repo, refName, tree }: { repo: Repo; refName: string; tree: Tree | undefined }) {
  const t = useT("code");
  const { owner, name } = repo;
  const readme = useReadme(owner, name, refName, "", tree === undefined || !!tree.readme);
  const docs = docsOf(tree, tree ? tree.readme : readme.data?.path);
  const [picked, setPicked] = useState("");
  const current = docs.find((d) => d.path === picked) ?? docs[0];
  const isReadme = !!current && current.path === (tree?.readme ?? readme.data?.path);
  const file = useBlob(owner, name, refName, current?.path ?? "", !!current && !isReadme);
  if (!current) return null;
  return (
    <RTabs.Root value={current.path} onValueChange={setPicked} asChild>
      <section id="readme" className="rp-doc" aria-label={t("docs.label")}>
        <div className="rp-doc-h rp-doc-tabs">
          <RTabs.List className="rp-doc-l" aria-label={t("docs.label")}>
            {docs.map((d) => (
              <RTabs.Trigger key={d.path} value={d.path} className="rp-doc-t">
                <Icon name={d.icon} />
                {d.path}
              </RTabs.Trigger>
            ))}
          </RTabs.List>
          <span className="ui-grow" />
          {canWrite(repo.permission) && tree?.ref.kind === "branch" && (
            <Link to="/$owner/$name/edit" params={{ owner, name }} search={{ ref: refName, path: current.path }} className="ui-btn ui-btn-ghost rp-ib" aria-label={t("docs.edit", { file: current.path })} title={t("docs.edit", { file: current.path })}>
              <Icon name="edit" />
            </Link>
          )}
          <Link
            to="/$owner/$name/blob"
            params={{ owner, name }}
            search={{ ref: refName, path: current.path }}
            className="ui-btn ui-btn-ghost rp-ib"
            aria-label={t("docs.open", { file: current.path })}
            title={t("docs.open", { file: current.path })}
          >
            <Icon name="expand" />
          </Link>
        </div>
        <RTabs.Content value={current.path} className="rp-doc-b" tabIndex={-1}>
          <DocBody key={current.path} blob={isReadme ? readme : file} owner={owner} name={name} refName={refName} path={current.path} />
        </RTabs.Content>
      </section>
    </RTabs.Root>
  );
}
