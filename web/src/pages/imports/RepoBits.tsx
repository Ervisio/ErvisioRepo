import { Link } from "@tanstack/react-router";
import { canWrite } from "../../api/code.ts";
import { useRepoImportState } from "../../api/imports.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../../ui/index.ts";
import { progressOf, progressPercent, RemoteUrl } from "./common.tsx";

/** "Forked from owner/name" for a local fork, or "fork of <url>" for a repository that follows an external upstream. */
export function ForkLine({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const { parent, upstream } = repo;
  if (!parent && !upstream) return null;
  return (
    <p className="rh-from">
      <Icon name="fork" />
      {parent ? (
        <>
          <span>{t("head.forkedFrom")}</span>
          <Link to="/$owner/$name" params={{ owner: parent.owner, name: parent.name }}>
            {parent.fullName}
          </Link>
        </>
      ) : (
        upstream && (
          <>
            <span>{t("head.forkOf")}</span>
            <RemoteUrl url={upstream.url} href={upstream.webUrl} />
          </>
        )
      )}
    </p>
  );
}

/** Progress of the import that is filling this repository, for the people who can push to it; a failure shows for a few days. */
export function RepoImportBanner({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const imp = repo.import;
  const live = imp !== undefined && (imp.status === "pending" || imp.status === "running");
  const writer = canWrite(repo.permission);
  const state = useRepoImportState(repo.owner, repo.name, live && writer);
  if (!imp || !writer) return null;
  if (live) {
    const d = state.data;
    if (!d) return null;
    const pct = progressPercent(progressOf(d));
    const step = t(`step.${d.step || "git"}`) + (pct === undefined ? "" : ` ${t("progress.percent", { percent: pct })}`);
    return (
      <div className="im-banner" role="status">
        <Icon name="download" />
        <span className="im-banner-t">
          {t("banner.running", { step })} <RemoteUrl url={d.url} />
        </span>
        <Link to="/new/import" search={{ id: imp.id }}>
          {t("banner.details")}
        </Link>
      </div>
    );
  }
  if (imp.status !== "error") return null;
  return (
    <div className="im-banner im-banner-err" role="status">
      <Icon name="alert" />
      <span className="im-banner-t">{t("banner.failed")}</span>
      <Link to="/new/import" search={{ id: imp.id }}>
        {t("banner.details")}
      </Link>
    </div>
  );
}
