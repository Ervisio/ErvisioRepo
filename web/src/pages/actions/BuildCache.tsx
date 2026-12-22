import { Link } from "@tanstack/react-router";
import { useState } from "react";
import {
  useBuildCache,
  useClearBuildCache,
  useDeleteBuildCacheEntry,
  usePutBuildCache,
  type ActionsBuildCacheEntry,
  type ActionsBuildCacheSettings,
  type ActionsJob,
} from "../../api/actions.ts";
import { useT } from "../../i18n/useT.ts";
import {
  Button, ConfirmDialog, EmptyState, SaveBar, Select, SettingRow, SettingsCard, SettingsSection, Table, TableBody, TableHead, Td, Th, Toggle, Tr, useDraft,
} from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { formatBytes, Gate, When } from "../code/common.tsx";

type T = ReturnType<typeof useT>;

/** Days offered to everybody (up to the maximum the server gives) and, besides, to the staff; 0 is no limit. */
const STAFF_DAYS = [14, 30, 90, 0];

/** Outside of the repository, Git's own folder, or a pattern instead of a path; the server has the last word. */
const WRONG_FOLDER = /^[/~]|(^|\/)(\.\.|\.git)(\/|$)|[\\*?[\]{}$:"<>|]/i;

const daysLabel = (t: T, n: number) => (n === 0 ? t("bc.forever") : t(n === 1 ? "bc.days.one" : "bc.days.other", { n }));

/** Who uses an entry: a branch, a pull request, the tags. */
export function scopeLabel(t: T, scope: string): string {
  const i = scope.indexOf(":");
  const kind = i < 0 ? scope : scope.slice(0, i);
  const name = scope.slice(i + 1);
  if (kind === "branch") return name;
  if (kind === "pull") return t("bc.scope.pull", { n: name });
  return kind === "protected-tags" ? t("bc.scope.protectedTags") : t("bc.scope.tags");
}

/** Settings > Actions > Build cache: the choices of the repository, then what the runners keep. */
export function BuildCacheSection({ owner, name }: { owner: string; name: string }) {
  const t = useT("actions");
  const query = useBuildCache(owner, name);
  return (
    <>
      <SettingsSection title={t("bc.title")} description={t("bc.hint")}>
        <Gate query={query}>{(d) => <Settings key={JSON.stringify(d.settings)} owner={owner} name={name} settings={d.settings} />}</Gate>
      </SettingsSection>
      <SettingsSection title={t("bc.list.title")} description={t("bc.list.hint")}>
        <RunnerCaches owner={owner} name={name} />
      </SettingsSection>
    </>
  );
}

function Settings({ owner, name, settings: s }: { owner: string; name: string; settings: ActionsBuildCacheSettings }) {
  const t = useT("actions");
  const notify = useNotify();
  const put = usePutBuildCache(owner, name);
  const [off, setOff] = useState(false);
  const draft = useDraft({ keep: String(s.keepDays), folders: s.folders.join("\n") });
  const v = draft.value;
  const days = Array.from({ length: s.maxKeepDays }, (_, i) => i + 1);
  if (s.canExtend) days.push(...STAFF_DAYS);
  if (!days.includes(s.keepDays)) days.push(s.keepDays);
  const toggle = (enabled: boolean) =>
    put.mutate({ enabled }, {
      onSuccess: () => {
        notify.ok(t(enabled ? "bc.turnedOn" : "bc.turnedOff"));
        setOff(false);
      },
      onError: notify.fail,
    });

  function save() {
    const folders = v.folders.split("\n").map((x) => x.trim()).filter(Boolean);
    const wrong = folders.find((f) => WRONG_FOLDER.test(f));
    if (wrong) {
      notify.fail(new Error(t("bc.foldersInvalid", { path: wrong })));
      return;
    }
    put.mutate({ keepDays: Number(v.keep), folders }, { onSuccess: () => notify.ok(t("bc.saved")), onError: notify.fail });
  }

  if (!s.available) return <SettingsCard><p className="ui-note">{t("bc.unavailable")}</p></SettingsCard>;
  return (
    <>
      <SettingsCard>
        <SettingRow label={t("bc.enabled")} description={t("bc.enabledHint")}>
          <Toggle label={t("bc.enabled")} checked={s.enabled} disabled={put.isPending} onChange={(on) => (on ? toggle(true) : setOff(true))} />
        </SettingRow>
        {s.enabled && (
          <>
            <SettingRow label={t("bc.keep")} description={t(s.canExtend ? "bc.keepStaff" : "bc.keepHint", { n: s.maxKeepDays })} dirty={draft.isDirty("keep")} was={daysLabel(t, s.keepDays)}>
              <Select label={t("bc.keep")} hideLabel value={v.keep} onValueChange={(x) => draft.set("keep", x)} options={days.map((n) => ({ value: String(n), label: daysLabel(t, n) }))} />
            </SettingRow>
            <SettingRow label={t("bc.folders")} description={t("bc.foldersHint")} htmlFor="bc-folders" dirty={draft.isDirty("folders")} was={s.folders.join(", ")}>
              <textarea id="bc-folders" className="ui-input ui-mono acc-area" rows={3} spellCheck={false} placeholder={"app/build\n.turbo"} value={v.folders} onChange={(e) => draft.set("folders", e.target.value)} />
            </SettingRow>
          </>
        )}
      </SettingsCard>
      {s.enabled && (
        <SaveBar
          draft={draft}
          labels={{ keep: t("bc.keep"), folders: t("bc.folders") }}
          saving={put.isPending}
          onSave={save}
        />
      )}
      <ConfirmDialog open={off} onOpenChange={setOff} title={t("bc.offTitle")} description={t("bc.offHint")} confirmLabel={t("bc.offConfirm")} pending={put.isPending} onConfirm={() => toggle(false)} />
    </>
  );
}

/** What each runner keeps for the repository, with size and last use; delete one entry or everything. */
export function RunnerCaches({ owner, name }: { owner: string; name: string }) {
  const t = useT("actions");
  const notify = useNotify();
  const query = useBuildCache(owner, name);
  const clear = useClearBuildCache(owner, name);
  const del = useDeleteBuildCacheEntry(owner, name);
  const [pick, setPick] = useState<ActionsBuildCacheEntry | null>(null);
  const [all, setAll] = useState(false);
  const data = query.data;
  const runners = new Set(data?.items.map((e) => e.runnerId)).size;

  return (
    <section className="ui-box" aria-label={t("bc.list.title")}>
      <div className="ax-bxh">
        <b>{data && data.items.length > 0 ? t(runners === 1 ? "bc.total.one" : "bc.total.other", { size: formatBytes(data.totalBytes), n: runners }) : t("bc.list.title")}</b>
        {data && data.items.length > 0 && <Button size="sm" variant="danger" icon="trash" onClick={() => setAll(true)}>{t("bc.clear")}</Button>}
      </div>
      <Gate query={query}>
        {(d) =>
          d.items.length === 0 ? (
            <div className="ui-in">
              <EmptyState icon="db" title={t("bc.empty")} description={t(!d.settings.available ? "bc.unavailable" : d.settings.enabled ? "bc.emptyHint" : "bc.emptyOff")} />
            </div>
          ) : (
            <div className="ui-in">
              <Table>
                <TableHead>
                  <Tr>
                    <Th>{t("bc.col.what")}</Th>
                    <Th>{t("caches.col.branch")}</Th>
                    <Th>{t("bc.col.runner")}</Th>
                    <Th className="ui-num">{t("caches.col.size")}</Th>
                    <Th>{t("caches.col.lastUsed")}</Th>
                    <Th className="ax-rel"><span className="sr-only">{t("cfg.actions")}</span></Th>
                  </Tr>
                </TableHead>
                <TableBody>
                  {d.items.map((e) => <Row key={`${e.runnerId}/${e.id}`} owner={owner} name={name} entry={e} onDelete={() => setPick(e)} />)}
                </TableBody>
              </Table>
            </div>
          )
        }
      </Gate>
      <ConfirmDialog
        open={pick !== null}
        onOpenChange={(o) => !o && setPick(null)}
        title={t("bc.deleteTitle")}
        description={pick ? t("bc.deleteHint", { what: pick.job || pick.parts.map((p) => p.name).join(", "), runner: pick.runner, size: formatBytes(pick.bytes) }) : undefined}
        confirmLabel={t("caches.delete")}
        pending={del.isPending}
        onConfirm={() => pick && del.mutate(pick, { onSuccess: () => (notify.ok(t("bc.deleted")), setPick(null)), onError: notify.fail })}
      />
      <ConfirmDialog
        open={all}
        onOpenChange={setAll}
        title={t("bc.clearTitle")}
        description={data ? t("bc.clearHint", { size: formatBytes(data.totalBytes) }) : undefined}
        confirmLabel={t("bc.clear")}
        pending={clear.isPending}
        onConfirm={() => clear.mutate(undefined, { onSuccess: () => (notify.ok(t("bc.cleared")), setAll(false)), onError: notify.fail })}
      />
    </section>
  );
}

function Row({ owner, name, entry: e, onDelete }: { owner: string; name: string; entry: ActionsBuildCacheEntry; onDelete: () => void }) {
  const t = useT("actions");
  const parts = e.parts.map((p) => p.name).join(", ");
  return (
    <Tr>
      <Td>
        <span className="ui-mono" title={e.parts.map((p) => `${p.name} ${formatBytes(p.bytes)}`).join("\n")}>{parts}</span>
        <br />
        <span className="ui-tm ax-bc">
          {e.kind === "folders" ? e.job : t("bc.tools")}
          {e.runNumber > 0 && (
            <>
              {" · "}
              {e.runId ? (
                <Link to="/$owner/$name/actions/runs/$runId" params={{ owner, name, runId: e.runId }}>{t("bc.savedBy", { run: `${e.workflow} #${e.runNumber}` })}</Link>
              ) : t("bc.savedBy", { run: `${e.workflow} #${e.runNumber}` })}
            </>
          )}
        </span>
      </Td>
      <Td><code className="ax-ref">{scopeLabel(t, e.scope)}</code></Td>
      <Td>{e.runner}{!e.runnerOnline && <span className="ui-tm"> · {t("runners.sum.offline")}</span>}</Td>
      <Td className="ui-num">{formatBytes(e.bytes)}</Td>
      <Td><When iso={e.usedAt} /></Td>
      <Td>
        {e.deleting ? (
          <span className="ui-chip" title={t(e.runnerOnline ? "bc.deletingHint" : "bc.deletingOffline")}>{t("bc.deleting")}</span>
        ) : (
          <Button size="sm" variant="ghost" icon="trash" aria-label={t("bc.deleteOf", { what: `${parts} (${e.runner})` })} onClick={onDelete} />
        )}
      </Td>
    </Tr>
  );
}

const COLD = ["first", "expired", "cleared", "space"];
const OFF = ["disabled", "instance_disabled", "fork", "runner_old", "runner_off", "ephemeral", "unsupported", "error"];

/** One line at the top of a job: the run whose build cache it started from, or why there was none. */
export function BuildCacheLine({ owner, name, job }: { owner: string; name: string; job: ActionsJob }) {
  const t = useT("actions");
  const c = job.buildCache;
  if (!c) return null;
  const parts = c.parts.map((p) => `${p.name} ${formatBytes(p.bytes)}`).join(", ");
  const run = `${c.workflow} #${c.runNumber}`;
  return (
    <p className="ax-jobact ax-info">
      <span title={c.detail || parts || undefined}>
        {c.state === "warm" && (
          <>
            {t("bc.job.warm")}{" "}
            {c.runId ? <Link to="/$owner/$name/actions/runs/$runId" params={{ owner, name, runId: c.runId }}>{run}</Link> : run}
            {` (${scopeLabel(t, c.scope)}) · ${formatBytes(c.bytes)}`}
          </>
        )}
        {c.state === "cold" && t(`bc.job.cold.${COLD.includes(c.reason) ? c.reason : "first"}`)}
        {c.state === "off" && t(`bc.job.off.${OFF.includes(c.reason) ? c.reason : "error"}`)}
        {c.state === "off" && c.detail ? ` ${c.detail}` : ""}
        {c.saved && ` · ${t("bc.job.saved", { size: formatBytes(c.savedBytes) })}`}
        {c.readOnly && ` · ${t("bc.job.readOnly")}`}
      </span>
    </p>
  );
}
