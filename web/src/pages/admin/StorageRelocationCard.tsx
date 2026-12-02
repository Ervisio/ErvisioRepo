import type { StorageRelocationPolicy } from "../../api/useStorage.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Card } from "../../ui/index.ts";
import { formatBytes, When } from "../code/common.tsx";

const TONE = { pending_restart: "warn", running: "info", done: "ok" } as const;

function RelocationRow({ r }: { r: StorageRelocationPolicy }) {
  const t = useT("admin");
  const pct = r.objectsTotal > 0 ? Math.round(((r.objectsTotal - r.objectsLeft) / r.objectsTotal) * 100) : 100;

  return (
    <li className="as-rl">
      <div className="as-rl-h">
        <b className="ui-mono">{r.policy}</b>
        <span className="ui-mono ui-tm">{r.from.join(", ")} → {r.to}</span>
        <span className="ui-tm">{t(r.keep ? "storage.relocation.kept" : "storage.relocation.emptied", { from: r.from.join(", ") })}</span>
        <Badge tone={TONE[r.state]}>{t(`storage.relocation.state.${r.state}`)}</Badge>
      </div>
      <span className="as-bar" role="progressbar" aria-label={r.policy} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
        <i style={{ width: `${pct}%` }} />
      </span>
      <div className="ui-tm as-rl-s">
        <span>{pct}%</span>
        <span>{t("storage.objectsN", { n: r.objectsLeft })} · {t("storage.relocation.left", { size: formatBytes(r.bytesLeft) })}</span>
        <span>{t("storage.relocation.moved", { n: r.moved, size: formatBytes(r.movedBytes) })}</span>
        {r.lastRunAt && <span>{t("storage.relocation.lastRun")} <When iso={r.lastRunAt} /></span>}
        {r.failed > 0 && <span className="ui-chip ui-chip-err">{t("storage.relocation.failed", { n: r.failed })}</span>}
      </div>
      {r.state === "pending_restart" && <p className="ui-note">{t("storage.relocation.pendingHint")}</p>}
      {r.lastError && <p className="ui-note adm-err" role="alert">{r.lastError}</p>}
    </li>
  );
}

/** Progress of the moves from an old primary to a new one, one row per data type. */
export function StorageRelocationCard({ items }: { items: StorageRelocationPolicy[] }) {
  const t = useT("admin");
  return (
    <Card title={t("storage.relocation.title")}>
      <p className="ui-note acc-pad">{t("storage.relocation.hint")}</p>
      <ul className="as-rls">
        {items.map((r) => <RelocationRow key={r.policy} r={r} />)}
      </ul>
    </Card>
  );
}
