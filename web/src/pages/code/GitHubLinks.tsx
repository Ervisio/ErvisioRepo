import { useQuery } from "@tanstack/react-query";
import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { splitRefQuery } from "../../api/code.ts";
import { useLatestRelease } from "../../api/releases.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { EmptyState } from "../../ui/index.ts";
import type { BlobMode } from "./BlobPage.tsx";
import { Gate, RepoFrame } from "./common.tsx";

// Addresses written like on GitHub (/blob/<ref>/<path>, /tree/<ref>/<path>, ...): links in READMEs, tools and
// answers of AI assistants keep working. They are replaced by the address of the page they stand for.

export type RefPathKind = "blob" | "tree" | "blame" | "edit" | "commits";

/** /<kind>/<ref>/<path>: branch names may contain slashes, so the server says where the ref ends. */
export function RefPathRedirect({ owner, name, value, kind }: { owner: string; name: string; value: string; kind: RefPathKind }) {
  return (
    <RepoFrame owner={owner} name={name} tab="code">
      {(repo) => <Split repo={repo} value={value} kind={kind} />}
    </RepoFrame>
  );
}

function Split({ repo, value, kind }: { repo: Repo; value: string; kind: RefPathKind }) {
  const t = useT("code");
  const { owner, name } = repo;
  const navigate = useNavigate();
  const hash = useLocation({ select: (l) => l.hash });
  const split = useQuery(splitRefQuery(owner, name, value));
  const target = split.data;
  useEffect(() => {
    if (!target) return;
    const ref = target.ref.ref;
    const path = target.path || undefined;
    const common = { params: { owner, name }, replace: true, hash } as const;
    if (kind === "commits") void navigate({ to: "/$owner/$name/commits", search: { ref, path }, ...common });
    else if (target.type === "tree") void navigate({ to: "/$owner/$name", search: { ref: ref === repo.defaultBranch && !path ? undefined : ref, path }, ...common });
    else if (kind === "edit") void navigate({ to: "/$owner/$name/edit", search: { ref, path }, ...common });
    else {
      const view: BlobMode | undefined = kind === "blame" ? "blame" : undefined;
      void navigate({ to: "/$owner/$name/blob", search: { ref, path, view }, ...common });
    }
  }, [target, kind, owner, name, hash, navigate, repo.defaultBranch]);
  return (
    <Gate query={split} notFound={<EmptyState icon="branch" title={t("tree.notFound")} description={t("ref.notFound", { ref: value })} />}>
      {() => null}
    </Gate>
  );
}

/** /releases/latest: the page of the newest stable release. */
export function LatestRelease({ owner, name }: { owner: string; name: string }) {
  return (
    <RepoFrame owner={owner} name={name} tab="releases" section="pkg">
      {(repo) => <Latest repo={repo} />}
    </RepoFrame>
  );
}

function Latest({ repo }: { repo: Repo }) {
  const { owner, name } = repo;
  const navigate = useNavigate();
  const latest = useLatestRelease(owner, name);
  const tag = latest.data?.tag;
  useEffect(() => {
    if (!latest.isSuccess) return;
    if (tag) void navigate({ to: "/$owner/$name/releases/tag/$tag", params: { owner, name, tag }, replace: true });
    else void navigate({ to: "/$owner/$name/releases", params: { owner, name }, replace: true });
  }, [latest.isSuccess, tag, owner, name, navigate]);
  return <Gate query={latest}>{() => null}</Gate>;
}
