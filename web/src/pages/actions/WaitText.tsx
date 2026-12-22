import { Link } from "@tanstack/react-router";
import type { ActionsJob, ActionsWait } from "../../api/actions.ts";
import { useT } from "../../i18n/useT.ts";
import { duration } from "./common.tsx";

type Holder = NonNullable<ActionsWait["holder"]>;

/** Why a job has not started, in a sentence, with a link to what holds it. */
export function WaitText({ owner, name, job, short }: { owner: string; name: string; job: ActionsJob; short?: boolean }) {
  const t = useT("actions");
  const w = job.wait;
  if (!w) return null;
  const labels = (w.missingLabels ?? job.runsOn).join(", ");
  const since = duration(w.since);
  return (
    <span>
      {t(`wait.${w.reason}${w.reason === "busy" && !w.position ? ".any" : ""}`, { labels, runsOn: job.runsOn.join(", "), n: w.position ?? 0, env: job.environment })}
      {w.holder && <> {t("wait.holder")} <HolderLink owner={owner} name={name} holder={w.holder} /></>}
      {!short && since && w.reason !== "needs" && <> · {t("wait.since", { duration: since })}</>}
    </span>
  );
}

export function HolderLink({ owner, name, holder: h }: { owner: string; name: string; holder: Holder }) {
  return (
    <Link to="/$owner/$name/actions/runs/$runId" params={{ owner, name, runId: h.runId }} search={{ job: h.jobId }}>
      {[`${h.workflowName} #${h.runNumber}`, h.jobName].filter(Boolean).join(" / ")}
    </Link>
  );
}
