import { Link } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import {
  useCodeBuild,
  useCodeBuildBuilds,
  useDeleteCodeBuild,
  useSaveCodeBuild,
  useTestCodeBuild,
  type ActionsCodeBuild,
  type ActionsCodeBuildBuild,
  type ActionsCodeBuildSettings,
  type ActionsCodeBuildSize,
  type ActionsCodeBuildTest,
} from "../../api/actions.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useT } from "../../i18n/useT.ts";
import {
  Badge, Button, ConfirmDialog, Dialog, DialogClose, Input, Select, SettingsSection, Table, TableBody, TableHead, Td, Th, Tr,
  type BadgeTone, type IconName,
} from "../../ui/index.ts";
import { Async, formatDate, useNotify } from "../account/common.tsx";
import { useProblemText } from "../auth/useProblemText.ts";
import { When } from "../code/common.tsx";
import { duration } from "./common.tsx";

// AWS CodeBuild reserve of runners (instance admin): status, settings, connection test and the latest builds.

type Size = ActionsCodeBuildSize;
type Build = ActionsCodeBuildBuild;

/** CodeBuild compute types, smallest first (BUILD_GENERAL1_*). */
const SIZES: { size: Size; cpu: number; ram: number }[] = [
  { size: "small", cpu: 2, ram: 3 },
  { size: "medium", cpu: 4, ram: 7 },
  { size: "large", cpu: 8, ram: 15 },
  { size: "xlarge", cpu: 36, ram: 72 },
  { size: "2xlarge", cpu: 72, ram: 144 },
];

const BUILD_STATUS: Record<Build["status"], { tone: BadgeTone; icon: IconName }> = {
  starting: { tone: "info", icon: "clock" },
  running: { tone: "warn", icon: "play" },
  succeeded: { tone: "ok", icon: "check" },
  failed: { tone: "err", icon: "x" },
  stopped: { tone: "neutral", icon: "stop" },
};

const inFuture = (iso?: string | null) => !!iso && Date.parse(iso) > Date.now();

/** Whole number in [min, max], or undefined. */
function intIn(s: string, min: number, max: number): number | undefined {
  if (!/^\d+$/.test(s.trim())) return undefined;
  const n = Number(s);
  return n >= min && n <= max ? n : undefined;
}

export function CodeBuild() {
  const t = useT("actions");
  const tc = useT("common");
  const notify = useNotify();
  const cfg = useCodeBuild();
  const test = useTestCodeBuild();
  const del = useDeleteCodeBuild();
  const [dialog, setDialog] = useState<"edit" | "remove" | null>(null);
  const close = () => setDialog(null);
  const c = cfg.data;
  const configured = c?.configured ?? false;

  const remove = () =>
    del.mutate(undefined, {
      onSuccess: () => {
        test.reset();
        notify.ok(t("codebuild.removed"));
        close();
      },
      onError: notify.fail,
    });

  return (
    <>
      <SettingsSection
        title={t("codebuild.title")}
        description={t("codebuild.hint")}
        actions={
          c && (
            <>
              {configured && (
                <Button size="sm" variant="ghost" icon="trash" onClick={() => setDialog("remove")}>
                  {t("codebuild.remove")}
                </Button>
              )}
              {configured && (
                <Button size="sm" icon="link" disabled={test.isPending} onClick={() => test.mutate(undefined, { onError: notify.fail })}>
                  {test.isPending ? t("codebuild.testing") : t("codebuild.test")}
                </Button>
              )}
              <Button size="sm" icon="gear" onClick={() => setDialog("edit")}>{t("codebuild.configure")}</Button>
            </>
          )
        }
      >
        {cfg.isPending && <p role="status" className="ui-note">{tc("state.loading")}</p>}
        {cfg.isError && <p role="alert" className="ui-note">{cfg.error.message}</p>}
        {c && <Status cfg={c} />}
        {test.data && <TestResult result={test.data} />}
        <Dialog open={dialog === "edit"} onOpenChange={(o) => !o && close()} title={t("codebuild.configureTitle")} description={t("codebuild.configureHint")} className="cb-dlg">
          {dialog === "edit" && c && (
            <ConfigForm
              cfg={c}
              onSaved={() => {
                test.reset();
                close();
              }}
            />
          )}
        </Dialog>
        <ConfirmDialog
          open={dialog === "remove"}
          onOpenChange={(o) => !o && close()}
          title={t("codebuild.removeTitle")}
          description={t("codebuild.removeHint")}
          confirmLabel={t("codebuild.remove")}
          pending={del.isPending}
          onConfirm={remove}
        />
      </SettingsSection>
      {configured && <Builds />}
    </>
  );
}

/** On/off, builds running now, pause after an AWS error and the last error. */
function Status({ cfg: c }: { cfg: ActionsCodeBuild }) {
  const t = useT("actions");
  const on = c.configured && c.enabled;
  const paused = on && inFuture(c.pausedUntil);
  const state = !c.configured
    ? t("codebuild.notConfigured")
    : !c.enabled
      ? t("codebuild.off")
      : paused
        ? t("codebuild.pausedUntil", { when: formatDate(c.pausedUntil ?? undefined) })
        : t("codebuild.on");
  return (
    <>
      <p className="rn-sum">
        <span>
          <i className={on ? (paused ? "rn-dot rn-dot-busy" : "rn-dot rn-dot-ok") : "rn-dot"} aria-hidden="true" />
          <b>{state}</b>
        </span>
        {on && <span><b>{c.liveBuilds}</b> {t("codebuild.running", { max: c.maxBuilds })}</span>}
        {on && <span>{c.overflow ? t("codebuild.overflowAfter", { seconds: c.overflowAfterSeconds }) : t("codebuild.labelOnly")}</span>}
        {c.configured && <span className="ui-mono">{[c.region, c.project].filter(Boolean).join(" · ")}</span>}
      </p>
      {c.lastError && (
        <p className="cb-err" role="alert">
          <b>{t("codebuild.lastError")}</b>
          {c.lastErrorAt && <> · <When iso={c.lastErrorAt} /></>}: {c.lastError}
        </p>
      )}
    </>
  );
}

/** Outcome of the connection test: the project settings AWS reported, or why it failed. */
function TestResult({ result: r }: { result: ActionsCodeBuildTest }) {
  const t = useT("actions");
  const privileged = r.privileged === undefined ? "" : r.privileged ? t("codebuild.privileged") : t("codebuild.notPrivileged");
  const details = [r.environmentType, r.image, r.computeType, privileged].filter(Boolean).join(" · ");
  return (
    <div role="status" className="ui-inline">
      <Badge tone={r.ok ? "ok" : "err"} icon={r.ok ? "check" : "alert"}>{r.ok ? t("codebuild.testOk") : t("codebuild.testFailed")}</Badge>
      <span>{r.message}</span>
      {r.ok && details && <span className="ui-mono">{details}</span>}
    </div>
  );
}

type Form = {
  enabled: boolean;
  region: string;
  project: string;
  accessKeyId: string;
  secret: string;
  sizes: Size[];
  defaultSize: Size;
  overflow: boolean;
  wait: string;
  labels: string;
  maxBuilds: string;
  hostMode: boolean;
  image: string;
  runnerVersion: string;
};

const toForm = (c: ActionsCodeBuild): Form => ({
  enabled: c.configured ? c.enabled : true,
  region: c.region,
  project: c.project,
  accessKeyId: c.accessKeyId,
  secret: "",
  sizes: c.sizes,
  defaultSize: c.defaultSize,
  overflow: c.overflow,
  wait: String(c.overflowAfterSeconds),
  labels: c.overflowLabels.join(", "),
  maxBuilds: String(c.maxBuilds),
  hostMode: c.hostMode,
  image: c.image,
  runnerVersion: c.runnerVersion,
});

/** Settings of the reserve; the secret key is write-only (an empty field keeps the stored one). */
function ConfigForm({ cfg: c, onSaved }: { cfg: ActionsCodeBuild; onSaved: () => void }) {
  const t = useT("actions");
  const meta = useMeta();
  const notify = useNotify();
  const problem = useProblemText();
  const save = useSaveCodeBuild();
  const [v, setV] = useState(() => toForm(c));
  const set = <K extends keyof Form>(k: K, x: Form[K]) => setV((cur) => ({ ...cur, [k]: x }));
  const toggleSize = (s: Size) => set("sizes", SIZES.map((x) => x.size).filter((x) => (x === s ? !v.sizes.includes(s) : v.sizes.includes(x))));

  const wait = intIn(v.wait, 0, 3600);
  const max = intIn(v.maxBuilds, 1, 100);
  const def = v.sizes.includes(v.defaultSize) ? v.defaultSize : v.sizes[0];
  const valid = wait !== undefined && max !== undefined && def !== undefined;
  const rangeError = (s: string, n: number | undefined, min: number, hi: number) => (s.trim() && n === undefined ? t("codebuild.range", { min, max: hi }) : undefined);

  function submit(e: FormEvent) {
    e.preventDefault();
    if (wait === undefined || max === undefined || def === undefined) return;
    const secret = v.secret.trim();
    const body: ActionsCodeBuildSettings = {
      enabled: v.enabled,
      region: v.region.trim(),
      project: v.project.trim(),
      accessKeyId: v.accessKeyId.trim(),
      ...(secret ? { secretAccessKey: secret } : {}),
      defaultSize: def,
      sizes: v.sizes,
      overflow: v.overflow,
      overflowAfterSeconds: wait,
      overflowLabels: v.labels.split(",").map((l) => l.trim()).filter(Boolean),
      maxBuilds: max,
      hostMode: v.hostMode,
      image: v.image.trim(),
      runnerVersion: v.runnerVersion.trim(),
    };
    save.mutate(body, {
      onSuccess: () => {
        notify.ok(t("codebuild.saved"));
        onSaved();
      },
    });
  }

  return (
    <form className="acc-form" onSubmit={submit}>
      <label className="acc-check">
        <input type="checkbox" checked={v.enabled} onChange={(e) => set("enabled", e.target.checked)} />
        <span>{t("codebuild.enabled")}</span>
      </label>
      <div className="rn-fields">
        <Input label={t("codebuild.region")} required={v.enabled} mono autoComplete="off" placeholder="eu-west-3" value={v.region} onChange={(e) => set("region", e.target.value)} />
        <Input label={t("codebuild.project")} required={v.enabled} mono autoComplete="off" placeholder="ervisio-runner" value={v.project} onChange={(e) => set("project", e.target.value)} />
      </div>
      <div className="rn-fields">
        <Input label={t("codebuild.accessKeyId")} required={v.enabled} mono autoComplete="off" value={v.accessKeyId} onChange={(e) => set("accessKeyId", e.target.value)} />
        <Input
          label={t("codebuild.secret")}
          type="password"
          autoComplete="new-password"
          required={v.enabled && !c.hasSecret}
          placeholder={c.hasSecret ? t("codebuild.secretKeep") : undefined}
          hint={t("codebuild.secretHint")}
          value={v.secret}
          onChange={(e) => set("secret", e.target.value)}
        />
      </div>
      <fieldset className="wk-fieldset">
        <legend>{t("codebuild.sizes")}</legend>
        <div className="wk-evgrid">
          {SIZES.map((s) => (
            <label key={s.size} className="acc-check">
              <input type="checkbox" checked={v.sizes.includes(s.size)} onChange={() => toggleSize(s.size)} />
              <span>{s.size}</span>
              <span className="rn-dim">{t("codebuild.sizeSpec", { cpu: s.cpu, ram: s.ram })}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <Select
        label={t("codebuild.defaultSize")}
        value={def ?? ""}
        disabled={v.sizes.length === 0}
        onValueChange={(x) => set("defaultSize", x as Size)}
        options={SIZES.filter((s) => v.sizes.includes(s.size)).map((s) => ({ value: s.size, label: `${s.size} · ${t("codebuild.sizeSpec", { cpu: s.cpu, ram: s.ram })}` }))}
      />
      <p className="ui-note">{t("codebuild.runsOnHelp")}</p>
      <fieldset className="wk-fieldset">
        <legend>{t("codebuild.overflowTitle")}</legend>
        <label className="acc-check">
          <input type="checkbox" checked={v.overflow} onChange={(e) => set("overflow", e.target.checked)} />
          <span>{t("codebuild.overflow")}</span>
        </label>
        <Input
          label={t("codebuild.wait")}
          inputMode="numeric"
          mono
          disabled={!v.overflow}
          hint={t("codebuild.waitHint")}
          error={rangeError(v.wait, wait, 0, 3600)}
          value={v.wait}
          onChange={(e) => set("wait", e.target.value)}
        />
        <Input label={t("codebuild.labels")} mono autoComplete="off" disabled={!v.overflow} hint={t("codebuild.labelsHint")} value={v.labels} onChange={(e) => set("labels", e.target.value)} />
      </fieldset>
      <Input
        label={t("codebuild.maxBuilds")}
        inputMode="numeric"
        mono
        hint={t("codebuild.maxBuildsHint")}
        error={rangeError(v.maxBuilds, max, 1, 100)}
        value={v.maxBuilds}
        onChange={(e) => set("maxBuilds", e.target.value)}
      />
      <details className="rn-adv">
        <summary>{t("codebuild.advanced")}</summary>
        <div className="cb-adv">
          <label className="acc-check">
            <input type="checkbox" checked={v.hostMode} onChange={(e) => set("hostMode", e.target.checked)} />
            <span>{t("codebuild.hostMode")}</span>
          </label>
          <p className="ui-note">{t("codebuild.hostModeHint")}</p>
          <Input label={t("codebuild.image")} mono autoComplete="off" placeholder="aws/codebuild/standard:7.0" hint={t("codebuild.imageHint")} value={v.image} onChange={(e) => set("image", e.target.value)} />
          <Input
            label={t("codebuild.runnerVersion")}
            mono
            autoComplete="off"
            placeholder={meta.data?.version}
            hint={t("codebuild.runnerVersionHint")}
            value={v.runnerVersion}
            onChange={(e) => set("runnerVersion", e.target.value)}
          />
        </div>
      </details>
      {save.isError && <p className="cb-err" role="alert">{problem(save.error)}</p>}
      <div className="acc-actions">
        <DialogClose asChild>
          <Button variant="ghost">{t("codebuild.cancel")}</Button>
        </DialogClose>
        <Button variant="primary" type="submit" disabled={save.isPending || !valid}>
          {t("codebuild.save")}
        </Button>
      </div>
    </form>
  );
}

/** Latest builds, newest first, with the job each one ran. */
function Builds() {
  const t = useT("actions");
  const builds = useCodeBuildBuilds();
  return (
    <SettingsSection title={t("codebuild.builds")} description={t("codebuild.buildsHint")}>
      <Async query={builds} empty={t("codebuild.noBuilds")}>
        {(rows) => (
          <Table>
            <TableHead>
              <Tr>
                <Th>{t("codebuild.col.created")}</Th>
                <Th>{t("codebuild.col.job")}</Th>
                <Th>{t("codebuild.col.size")}</Th>
                <Th>{t("codebuild.col.reason")}</Th>
                <Th>{t("codebuild.col.status")}</Th>
                <Th><span className="sr-only">{t("codebuild.col.console")}</span></Th>
              </Tr>
            </TableHead>
            <TableBody>
              {rows.map((b) => <BuildRow key={b.id} build={b} />)}
            </TableBody>
          </Table>
        )}
      </Async>
    </SettingsSection>
  );
}

function BuildRow({ build: b }: { build: Build }) {
  const t = useT("actions");
  const j = b.job;
  const st = BUILD_STATUS[b.status];
  const title = `${j.owner}/${j.repo} · ${j.name} #${j.runNumber}`;
  return (
    <Tr>
      <Td>
        <When iso={b.createdAt} />
        {b.finishedAt && <div className="ui-note">{t("codebuild.took", { duration: duration(b.createdAt, b.finishedAt) })}</div>}
      </Td>
      <Td>
        {j.owner && j.repo && j.runId ? (
          <Link to="/$owner/$name/actions/runs/$runId" params={{ owner: j.owner, name: j.repo, runId: j.runId }} className="rn-job-t">{title}</Link>
        ) : (
          <span>{j.name || "—"}</span>
        )}
        {b.error && <div className="cb-berr">{b.error}</div>}
      </Td>
      <Td className="ui-mono">{b.size}</Td>
      <Td>{t(`codebuild.reason.${b.reason}`)}</Td>
      <Td>
        <Badge tone={st.tone} icon={st.icon}>{t(`codebuild.st.${b.status}`)}</Badge>
      </Td>
      <Td>
        {b.consoleUrl && (
          <a href={b.consoleUrl} target="_blank" rel="noreferrer">{t("codebuild.console")}</a>
        )}
      </Td>
    </Tr>
  );
}
