import { useState } from "react";
import { artifactUrl, useDeleteArtifact, useRunArtifacts, useRunSummaries, type ActionsArtifact, type ActionsRun } from "../../api/actions.ts";
import { canWrite } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, ConfirmDialog, Icon } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { formatBytes } from "../code/common.tsx";
import { Body } from "../work/common.tsx";

const day = new Intl.DateTimeFormat(undefined, { dateStyle: "medium" });

/** Artifacts of a run: size, days left, download and, for writers, delete. */
export function RunArtifacts({ repo, run, attempt }: { repo: Repo; run: ActionsRun; attempt?: number }) {
  const t = useT("actions");
  const notify = useNotify();
  const { owner, name } = repo;
  const list = useRunArtifacts(owner, name, run.id, run, attempt);
  const del = useDeleteArtifact(owner, name);
  const [pick, setPick] = useState<ActionsArtifact | null>(null);
  if (!list.data || list.data.length === 0) return null;
  const total = list.data.reduce((n, a) => n + a.sizeBytes, 0);
  return (
    <section className="ui-box ax-jc" aria-label={t("artifacts.title")}>
      <div className="ax-jh">
        <h2 className="ax-jt">{t("artifacts.title")}</h2>
        <span className="ui-tm">{t(list.data.length === 1 ? "artifacts.count.one" : "artifacts.count.other", { n: list.data.length, size: formatBytes(total) })}</span>
      </div>
      <ul className="ui-in ax-arts">
        {list.data.map((a) => (
          <li key={a.id} className="ui-li">
            <Icon name="pkg" />
            {a.expired ? <span className="ax-ell ax-art">{a.name}</span> : <a className="ax-ell ax-art" href={artifactUrl(owner, name, a.id)} title={a.digest} download>{a.name}</a>}
            {a.attempt < (attempt ?? run.attempt) && <span className="ui-chip">{t("run.attempt", { n: a.attempt })}</span>}
            <span className="ui-tm ax-push">{formatBytes(a.sizeBytes)}</span>
            <span className="ui-tm ax-exp">{a.expired ? t("artifacts.expired") : t("artifacts.expires", { date: day.format(new Date(a.expiresAt)) })}</span>
            {canWrite(repo.permission) && (
              <Button size="sm" variant="ghost" icon="trash" aria-label={t("artifacts.deleteOf", { name: a.name })} title={t("artifacts.delete")} onClick={() => setPick(a)} />
            )}
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={pick !== null}
        onOpenChange={(o) => !o && setPick(null)}
        title={t("artifacts.deleteTitle")}
        description={pick ? t("artifacts.deleteHint", { name: pick.name, size: formatBytes(pick.sizeBytes) }) : undefined}
        confirmLabel={t("artifacts.delete")}
        pending={del.isPending}
        onConfirm={() => pick && del.mutate(pick.id, { onSuccess: () => (notify.ok(t("artifacts.deleted")), setPick(null)), onError: notify.fail })}
      />
    </section>
  );
}

/** What the steps wrote to GITHUB_STEP_SUMMARY, one card per job. */
export function RunSummaries({ repo, run, attempt }: { repo: Repo; run: ActionsRun; attempt?: number }) {
  const t = useT("actions");
  const list = useRunSummaries(repo.owner, repo.name, run.id, run, attempt);
  const jobs = new Map<string, { name: string; parts: { step: number; markdown: string }[] }>();
  for (const s of list.data?.summaries ?? []) {
    const j = jobs.get(s.jobId) ?? { name: s.jobName, parts: [] };
    j.parts.push({ step: s.stepIndex, markdown: s.markdown });
    jobs.set(s.jobId, j);
  }
  return (
    <>
      {[...jobs].map(([id, j]) => (
        <section key={id} className="ui-box ax-jc" aria-label={t("summary.of", { job: j.name })}>
          <div className="ax-jh">
            <h2 className="ax-jt">{t("summary.of", { job: j.name })}</h2>
          </div>
          <div className="ui-in ax-md">
            {j.parts.map((p) => <Body key={p.step} owner={repo.owner} name={repo.name} refName={run.sha} source={p.markdown} />)}
          </div>
        </section>
      ))}
      {list.data?.truncated && <p className="ui-note">{t("summary.truncated")}</p>}
    </>
  );
}
