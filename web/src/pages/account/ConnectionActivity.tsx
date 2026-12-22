import { useState } from "react";
import { useConnectionActivity, type ConnectionEvent } from "../../api/connectors.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, type BadgeTone } from "../../ui/index.ts";
import { When } from "../code/common.tsx";

const outcomeTone: Record<string, BadgeTone> = { ok: "ok", error: "err", denied: "warn", rate_limited: "warn" };
const grantEvents = ["connector.grant_created", "connector.grant_updated", "connector.refresh_reuse"];

/** What an AI connection did lately: usage of the hourly limit and, on demand, its calls. */
export function ConnectionActivity({ id }: { id: string }) {
  const t = useT("connectors");
  const tc = useT("common");
  const log = useConnectionActivity(id);
  const [open, setOpen] = useState(false);
  const n = (v: number) => v.toLocaleString();
  const usage = log.data?.pages[0]?.usage;
  const events = log.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <details className="cn-log" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        <span>{t("activity.title")}</span>
        {usage && (
          <span className="ui-note">
            {t("activity.hour", { count: n(usage.lastHour), limit: n(usage.hourlyLimit) })}
            {" · "}
            {t("activity.day", { count: n(usage.lastDay), failed: n(usage.failedLastDay) })}
          </span>
        )}
      </summary>
      {open && log.isPending && <p role="status" className="ui-note">{tc("state.loading")}</p>}
      {open && log.isError && (
        <p role="alert" className="ui-note">
          {t("activity.error")} <Button size="sm" onClick={() => void log.refetch()}>{tc("action.retry")}</Button>
        </p>
      )}
      {open && log.data && events.length === 0 && <p className="ui-note">{t("activity.empty")}</p>}
      {open && events.length > 0 && <ul>{events.map((e) => <EventRow key={e.id} event={e} />)}</ul>}
      {open && log.hasNextPage && (
        <Button size="sm" disabled={log.isFetchingNextPage} onClick={() => void log.fetchNextPage()}>{t("activity.more")}</Button>
      )}
    </details>
  );
}

function EventRow({ event: e }: { event: ConnectionEvent }) {
  const t = useT("connectors");
  return (
    <li>
      {e.tool ? (
        <>
          <span className="auth-mono">{e.tool}</span>
          <span className="cn-log-repo">{e.repo}</span>
          {outcomeTone[e.outcome] ? <Badge tone={outcomeTone[e.outcome]}>{t(`outcome.${e.outcome}`)}</Badge> : <Badge>{e.outcome}</Badge>}
        </>
      ) : (
        <span className="cn-log-ev">{grantEvents.includes(e.action) ? t(`event.${e.action.slice("connector.".length)}`) : e.action}</span>
      )}
      <When iso={e.at} />
    </li>
  );
}
