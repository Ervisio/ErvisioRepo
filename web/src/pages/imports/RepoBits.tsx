import { Link } from "@tanstack/react-router";
import { canWrite } from "../../api/code.ts";
import { useRepoImportState, useUpstream } from "../../api/imports.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../../ui/index.ts";
import { RemoteUrl } from "./common.tsx";

const DAY = 86_400_000;
/** A failed import stays visible for a few days, then the repository page forgets it. */
const recent = (iso: string | undefined) => iso !== undefined && Date.now() - new Date(iso).getTime() < 3 * DAY;

/** "Fork of <url>" under the repository name, for a repository that follows an external upstream. */
export function UpstreamLine({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const up = useUpstream(repo.owner, repo.name);
  if (!up.data) return null;
  return (
    <p className="rh-from">
      <Icon name="fork" />
      <span>{t("head.forkOf")}</span>
      <RemoteUrl url={up.data.url} />
    </p>
  );
}

/** Progress of the import that is filling this repository, for the people who can push to it. */
export function RepoImportBanner({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const q = useRepoImportState(repo.owner, repo.name, canWrite(repo.permission));
  const imp = q.data;
  if (!imp) return null;
  const live = imp.status === "pending" || imp.status === "running";
  const failed = imp.status === "error" && recent(imp.finishedAt);
  if (!live && !failed) return null;
  return (
    <div className={failed ? "im-banner im-banner-err" : "im-banner"} role="status">
      <Icon name={failed ? "alert" : "download"} />
      <span className="im-banner-t">
        {live ? t("banner.running", { step: t(`step.${imp.step || "git"}`) }) : t("banner.failed")} <RemoteUrl url={imp.url} />
      </span>
      <Link to="/new/import" search={{ id: imp.id }}>
        {t("banner.details")}
      </Link>
    </div>
  );
}
