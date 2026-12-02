import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useState } from "react";
import { useMyOrgs, useSession } from "../../api/identity.ts";
import {
  useCancelImport,
  useCreateImport,
  useImport,
  useImportPreview,
  useImports,
  type Import,
  type ImportCreate,
  type ImportKind,
  type ImportLink,
  type ImportMode,
  type ImportPreview,
  type ImportProgress as Progress,
} from "../../api/imports.ts";
import { useMyRepos, type Visibility } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import {
  Badge,
  Button,
  ConfirmDialog,
  Input,
  OptionCards,
  Page,
  Select,
  SettingRow,
  SettingsCard,
  SettingsGrid,
  SettingsSection,
  Table,
  TableBody,
  TableHead,
  Td,
  Th,
  Toggle,
  Tr,
  type SettingsNavItem,
} from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";
import { formatBytes, Gate, Pager, When } from "../code/common.tsx";
import { useProblemText } from "../auth/useProblemText.ts";
import { visibilities } from "../repos/RepoList.tsx";
import { AuthPicker, clampInterval, IntervalRow, parseRemote, progressOf, progressPercent, RemoteUrl, shortUrl, statusTone, useAuthChoices, useDebounced, type RemoteAuth } from "./common.tsx";

const visibilityIcon: Record<Visibility, SettingsNavItem["icon"]> = { public: "globe", internal: "users", private: "lock" };
const modes: ImportMode[] = ["new", "fork", "upstream"];
const modeIcon: Record<ImportMode, SettingsNavItem["icon"]> = { new: "book", fork: "fork", upstream: "link" };
const links: ImportLink[] = ["none", "mirror", "backup", "sync"];

/** Import page: the form, or the progress of one import (id), then the imports of the caller. */
export function ImportPage({ owner, id }: { owner?: string; id?: string }) {
  const t = useT("imports");
  return (
    <Page section="code" title={id ? t("progress.title") : t("page.title")}>
      <div className="im">
        {id ? <ImportProgress id={id} /> : <ImportForm initialOwner={owner} />}
        <RecentImports current={id} />
      </div>
    </Page>
  );
}

function ImportForm({ initialOwner }: { initialOwner?: string }) {
  const t = useT("imports");
  const tr = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const me = useSession().data?.username ?? "";
  const orgs = useMyOrgs().data ?? [];
  const owners = [...new Set([me, ...orgs.map((o) => o.name), ...(initialOwner ? [initialOwner] : [])])].filter(Boolean);
  const create = useCreateImport();

  const [url, setUrl] = useState("");
  const [auth, setAuth] = useState<RemoteAuth>({});
  const [owner, setOwner] = useState(initialOwner ?? "");
  const repoOwner = owner || me;
  // undefined = follow what the preview proposes.
  const [name, setName] = useState<string | undefined>(undefined);
  const [description, setDescription] = useState<string | undefined>(undefined);
  const [visibility, setVisibility] = useState<Visibility>("private");
  const [mode, setMode] = useState<ImportMode>("new");
  const [parent, setParent] = useState("");
  const [link, setLink] = useState<ImportLink>("none");
  const [autoSync, setAutoSync] = useState(true);
  const [interval, setIntervalMinutes] = useState(60);
  const [include, setInclude] = useState<ImportKind[] | undefined>(undefined);
  const [lfs, setLfs] = useState(true);

  const { pick, loading } = useAuthChoices(url, repoOwner, true);
  const chosen = pick(auth);
  const target = useDebounced(url.trim(), 500);
  const looksValid = parseRemote(target) !== undefined;
  const preview = useImportPreview({ url: target, ...chosen, ...(owner ? { owner } : {}) }, looksValid);
  const p = preview.data;

  const nameValue = name ?? p?.suggestedName ?? "";
  const descValue = description ?? p?.description ?? "";
  const kinds = p?.supported ? p.kinds : [];
  const picked = (include ?? kinds).filter((k) => kinds.includes(k));
  const hasAuth = chosen.credentialId !== undefined || chosen.githubConnectionId !== undefined;
  const linkValue: ImportLink = mode === "upstream" ? "none" : link;
  const linkNeedsAuth = (linkValue === "backup" || linkValue === "sync") && !hasAuth;
  const ready = url.trim() !== "" && !loading && !linkNeedsAuth && (mode !== "fork" || parent.trim() !== "") && !create.isPending;

  function submit() {
    const body: ImportCreate = {
      url: url.trim(),
      ...chosen,
      ...(owner ? { owner } : {}),
      ...(nameValue.trim() ? { name: nameValue.trim() } : {}),
      ...(descValue.trim() ? { description: descValue.trim().slice(0, 1000) } : {}),
      visibility,
      mode,
      ...(mode === "fork" ? { parent: parent.trim() } : {}),
      link: linkValue,
      // Explicit once the preview said what the provider has; without one the server picks what it supports.
      ...(p ? { include: picked } : {}),
      lfs,
      ...(mode === "upstream" ? { autoSync, intervalMinutes: clampInterval(interval) } : {}),
    };
    create.mutate(body, {
      onSuccess: (imp) => {
        notify.ok(t("form.started"));
        void navigate({ to: "/new/import", search: { id: imp.id } });
      },
      onError: notify.fail,
    });
  }

  return (
    <>
      <p className="im-intro">{t("page.intro")}</p>
      <SettingsSection title={t("source.title")}>
        <SettingsCard>
          <SettingRow label={t("source.url")} description={t("source.urlHint")}>
            <Input
              label={t("source.url")}
              hideLabel
              mono
              type="text"
              inputMode="url"
              autoComplete="off"
              spellCheck={false}
              maxLength={2048}
              placeholder="https://gitlab.com/group/project.git"
              value={url}
              onChange={(e) => setUrl(e.target.value)}
            />
          </SettingRow>
          {looksValid && <PreviewBox query={preview} hasAuth={hasAuth} mode={mode} parent={parent} onFork={(fullName) => (setMode(fullName ? "fork" : "new"), setParent(fullName))} />}
          <SettingRow label={t("auth.label")} description={t("auth.hint")}>
            <AuthPicker url={url} owner={repoOwner} github value={chosen} onChange={setAuth} hideLabel />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>

      <SettingsSection title={t("dest.title")}>
        <SettingsCard>
          <SettingsGrid>
            <SettingRow label={t("dest.owner")}>
              <Select label={t("dest.owner")} hideLabel value={repoOwner} onValueChange={setOwner} options={owners.map((o) => ({ value: o, label: o }))} />
            </SettingRow>
            <SettingRow label={tr("create.name")}>
              <Input label={tr("create.name")} hideLabel mono required maxLength={100} autoComplete="off" value={nameValue} onChange={(e) => setName(e.target.value)} />
            </SettingRow>
          </SettingsGrid>
          <SettingRow label={tr("create.descriptionLabel")}>
            <Input label={tr("create.descriptionLabel")} hideLabel maxLength={1000} value={descValue} onChange={(e) => setDescription(e.target.value)} />
          </SettingRow>
          <SettingRow label={tr("create.visibility")}>
            <OptionCards
              label={tr("create.visibility")}
              value={visibility}
              onChange={setVisibility}
              options={visibilities.map((x) => ({ value: x, label: tr(`visibility.${x}`), description: tr(`visibility.${x}.hint`), icon: visibilityIcon[x] }))}
            />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>

      <SettingsSection title={t("how.title")}>
        <SettingsCard>
          <SettingRow label={t("mode.label")}>
            <OptionCards
              label={t("mode.label")}
              value={mode}
              onChange={setMode}
              options={modes.map((m) => ({ value: m, label: t(`mode.${m}`), description: t(`mode.${m}.hint`), icon: modeIcon[m] }))}
            />
          </SettingRow>
          {mode === "fork" && <ParentPicker value={parent} onChange={setParent} preview={p} />}
          {mode === "upstream" ? (
            <>
              <SettingRow label={t("upstream.autoSync")} description={t("upstream.autoSyncHint")}>
                <Toggle label={t("upstream.autoSync")} checked={autoSync} onChange={setAutoSync} />
              </SettingRow>
              {autoSync && <IntervalRow value={interval} onChange={setIntervalMinutes} />}
            </>
          ) : (
            <>
              <SettingRow label={t("link.label")} description={t("link.hint")}>
                <OptionCards label={t("link.label")} value={link} onChange={setLink} options={links.map((l) => ({ value: l, label: t(`link.${l}`), description: t(`link.${l}.hint`) }))} />
              </SettingRow>
              {linkNeedsAuth && <p role="alert" className="ui-note im-warn">{t("link.needsAuth")}</p>}
            </>
          )}
        </SettingsCard>
      </SettingsSection>

      <SettingsSection title={t("data.title")} description={t("data.hint")}>
        <SettingsCard>
          {!p ? (
            <p className="ui-note">{t("data.waiting")}</p>
          ) : kinds.length === 0 ? (
            <p className="ui-note">{t("data.gitOnly", { provider: t(`provider.${p.provider}`) })}</p>
          ) : (
            <fieldset className="im-kinds">
              <legend className="sr-only">{t("data.title")}</legend>
              {kinds.map((k) => (
                <label key={k} className="im-check">
                  <input type="checkbox" checked={picked.includes(k)} onChange={() => setInclude(picked.includes(k) ? picked.filter((x) => x !== k) : [...picked, k])} />
                  <span>{t(`data.kind.${k}`)}</span>
                </label>
              ))}
            </fieldset>
          )}
          <SettingRow label={t("data.lfs")} description={t("data.lfsHint")}>
            <Toggle label={t("data.lfs")} checked={lfs} onChange={setLfs} />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>

      <div className="im-submit">
        <Button variant="primary" disabled={!ready} onClick={submit}>
          {create.isPending ? t("form.starting") : t("form.submit")}
        </Button>
        <span className="ui-note">{t("form.hint")}</span>
      </div>
    </>
  );
}

/** What the remote is, and the local repositories it could fork. */
function PreviewBox({ query, hasAuth, mode, parent, onFork }: {
  query: ReturnType<typeof useImportPreview>;
  hasAuth: boolean;
  mode: ImportMode;
  parent: string;
  onFork: (fullName: string) => void;
}) {
  const t = useT("imports");
  const problem = useProblemText();
  const group = useId();
  if (query.isPending) return <p role="status" className="ui-note im-pv">{t("preview.loading")}</p>;
  if (query.isError) return <p role="alert" className="ui-note im-pv im-warn">{problem(query.error)}</p>;
  const p = query.data;
  const asFork = mode === "fork" && p.forkOf.some((r) => r.fullName === parent);
  return (
    <div className="im-pv" aria-live="polite">
      <div className="im-pv-h">
        <Badge>{t(`provider.${p.provider}`)}</Badge>
        <span className="ui-mono im-pv-path">{p.repoPath || shortUrl(p.url)}</span>
        {p.private && <Badge icon="lock">{t("preview.private")}</Badge>}
        {p.archived && <Badge tone="warn">{t("preview.archived")}</Badge>}
      </div>
      {p.description && <p className="im-pv-d">{p.description}</p>}
      {!p.needsCredential && (
        <p className="ui-note im-pv-m">
          {p.defaultBranch && <span>{t("preview.branch")} <code>{p.defaultBranch}</code></span>}
          <span>{t("preview.branches", { count: p.branches })}</span>
          <span>{t("preview.tags", { count: p.tags })}</span>
        </p>
      )}
      {p.needsCredential && <p className="ui-note im-warn">{hasAuth ? t("preview.refused") : t("preview.needsAuth")}</p>}
      {p.fork && p.parentUrl && (
        <div className="im-fork">
          <p className="ui-note">
            {t("preview.forkOf")} <RemoteUrl url={p.parentUrl} />
          </p>
          {p.forkOf.length > 0 && (
            <div role="radiogroup" aria-label={t("preview.forkChoice")} className="im-radios">
              {p.forkOf.map((r) => (
                <label key={r.id} className="im-check">
                  <input type="radio" name={group} checked={mode === "fork" && parent === r.fullName} onChange={() => onFork(r.fullName)} />
                  <span>
                    {t("preview.asForkOf", { name: r.fullName })} <small className="ui-note">{t(`via.${r.via}`)}</small>
                  </span>
                </label>
              ))}
              <label className="im-check">
                <input type="radio" name={group} checked={!asFork} onChange={() => onFork("")} />
                <span>{t("preview.notFork")}</span>
              </label>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

/** owner/name of the local repository a fork import joins, with the caller's repositories as suggestions. */
function ParentPicker({ value, onChange, preview }: { value: string; onChange: (v: string) => void; preview?: ImportPreview }) {
  const t = useT("imports");
  const list = useId();
  const mine = useMyRepos().data ?? [];
  const names = [...new Set([...(preview?.forkOf ?? []).map((r) => r.fullName), ...mine.map((r) => r.fullName)])];
  return (
    <SettingRow label={t("mode.parent")} description={t("mode.parentHint")}>
      <Input label={t("mode.parent")} hideLabel mono required list={list} maxLength={140} autoComplete="off" placeholder="owner/name" value={value} onChange={(e) => onChange(e.target.value)} />
      <datalist id={list}>
        {names.map((n) => (
          <option key={n} value={n} />
        ))}
      </datalist>
    </SettingRow>
  );
}

/* ---------- Progress ---------- */

const isRunning = (i: Import) => i.status === "pending" || i.status === "running";

/** Steps the import goes through, in the order the server runs them. */
function stepsOf(i: Import): string[] {
  return [
    "git",
    ...(i.mode === "fork" ? ["fork"] : []),
    ...(i.mode === "upstream" ? ["upstream"] : []),
    ...(i.link !== "none" ? ["link"] : []),
    ...(i.step === "reparent" ? ["reparent"] : []),
    ...(i.include.length > 0 ? ["metadata"] : []),
    ...(i.lfs ? ["lfs"] : []),
  ];
}

function ImportProgress({ id }: { id: string }) {
  const q = useImport(id);
  return <Gate query={q}>{(imp) => <ImportCard imp={imp} />}</Gate>;
}

const nf = new Intl.NumberFormat();

/** Compact "42%" for a running import, nothing when the percentage is not known. */
export function Percent({ p }: { p: Progress | undefined }) {
  const t = useT("imports");
  const pct = progressPercent(p);
  return pct === undefined ? null : <span className="ui-note im-pct">{t("progress.percent", { percent: nf.format(pct) })}</span>;
}

/** Time of day when it is today, else date and time. */
function formatWhen(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toDateString() === new Date().toDateString() ? d.toLocaleTimeString(undefined, { timeStyle: "short" }) : d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

/** The current time, refreshed every ms milliseconds. */
function useNow(ms: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), ms);
    return () => clearInterval(timer);
  }, [ms]);
  return now;
}

/** Phase counts, bar, rate-limit wait and time left of the running step. */
function ProgressBlock({ p }: { p: Progress | undefined }) {
  const t = useT("imports");
  const now = useNow(5000);
  if (!p) return null;
  const phaseName = p.phase ? t(`phase.${p.phase}`) : t(`step.${p.step}`);
  const useBytes = (p.bytesTotal ?? 0) > 0;
  const total = p.total ?? 0;
  const count = total > 0 ? t("progress.count", { done: nf.format(Math.min(p.done, total)), total: nf.format(total) }) : t("progress.countOnly", { done: nf.format(p.done) });
  const bytes = useBytes ? t("progress.bytes", { done: formatBytes(Math.min(p.bytesDone ?? 0, p.bytesTotal ?? 0)), total: formatBytes(p.bytesTotal ?? 0) }) : "";
  const pct = progressPercent(p);
  const waiting = p.waitingFor && p.waitUntil && new Date(p.waitUntil).getTime() > now;
  const eta = p.etaSeconds;
  const minutes = eta === undefined ? 0 : Math.ceil(eta / 60);
  const etaText =
    eta === undefined
      ? ""
      : eta < 60
        ? t("progress.etaSoon")
        : minutes < 60
          ? t("progress.eta", { minutes: nf.format(minutes) })
          : t(minutes % 60 === 0 ? "progress.etaHoursOnly" : "progress.etaHours", { hours: nf.format(Math.floor(minutes / 60)), minutes: nf.format(minutes % 60) });
  const before = p.phases
    .filter((c) => c.phase !== p.phase && (c.done > 0 || (c.total ?? 0) > 0))
    .map((c) => `${t(`phase.${c.phase}`)} ${nf.format(c.done)}`)
    .join(" · ");
  return (
    <div className="im-prog" aria-live="polite">
      <div className="im-prog-h">
        <span className="im-prog-t">{phaseName}</span>
        <span className="ui-note">
          {count}
          {bytes && ` · ${bytes}`}
        </span>
      </div>
      {pct !== undefined && <progress className="rel-prog" max={100} value={pct} aria-label={phaseName} />}
      {waiting && p.waitingFor && p.waitUntil && (
        <p className="ui-note im-warn">{t("progress.waiting", { provider: t(`provider.${p.waitingFor}`), time: formatWhen(p.waitUntil) })}</p>
      )}
      {etaText && <p className="ui-note">{etaText}</p>}
      {before && <p className="ui-note">{before}</p>}
    </div>
  );
}

/** Status of one import: steps, notes, error, cancel and the way to the repository. */
export function ImportCard({ imp }: { imp: Import }) {
  const t = useT("imports");
  const notify = useNotify();
  const cancel = useCancelImport();
  const [o = "", n = ""] = imp.repoFullName.split("/");
  const steps = stepsOf(imp);
  const at = Math.max(0, steps.indexOf(imp.step));
  const live = isRunning(imp);
  const stepState = (i: number) => (imp.status === "done" || i < at ? "done" : i === at ? (live ? "now" : imp.status === "error" ? "err" : "todo") : "todo");
  return (
    <section className="im-card" aria-labelledby="im-card-h">
      <header className="im-card-h">
        <div className="im-card-t">
          <h2 id="im-card-h" className="ui-mono">{imp.repoFullName}</h2>
          <p className="ui-note">
            {t("progress.from")} <RemoteUrl url={imp.url} />
          </p>
        </div>
        <Badge tone={statusTone[imp.status]}>{t(`status.${imp.status}`)}</Badge>
      </header>
      <ol className="im-steps">
        {steps.map((s, i) => (
          <li key={s} className={`im-step im-step-${stepState(i)}`} aria-current={stepState(i) === "now" ? "step" : undefined}>
            <span className="im-dot" aria-hidden="true" />
            {t(`step.${s}`)}
          </li>
        ))}
      </ol>
      <ProgressBlock p={progressOf(imp)} />
      {imp.lastError && <p className="ui-note wk-dl-err">{imp.lastError}</p>}
      {imp.notes.length > 0 && (
        <ul className="im-notes">
          {imp.notes.map((note) => (
            <li key={note} className="ui-note">{note}</li>
          ))}
        </ul>
      )}
      <p className="ui-note im-times">
        {imp.startedAt && <span>{t("progress.started", { when: formatDate(imp.startedAt) })}</span>}
        {imp.finishedAt && <span>{t("progress.finished", { when: formatDate(imp.finishedAt) })}</span>}
      </p>
      <div className="acc-actions">
        {imp.repoId && o && n && (
          <Link to="/$owner/$name" params={{ owner: o, name: n }} className={imp.status === "done" ? "ui-btn ui-btn-primary" : "ui-btn ui-btn-secondary"}>
            {t("progress.open")}
          </Link>
        )}
        {live && (
          <ConfirmDialog
            trigger={<Button variant="ghost">{t("progress.cancel")}</Button>}
            title={t("progress.cancelTitle")}
            description={t("progress.cancelHint")}
            confirmLabel={t("progress.cancelConfirm")}
            pending={cancel.isPending}
            onConfirm={() => cancel.mutate(imp.id, { onSuccess: () => notify.ok(t("progress.cancelled")), onError: notify.fail })}
          />
        )}
        {!live && (
          <Link to="/new/import" className="ui-btn ui-btn-ghost">
            {t("progress.another")}
          </Link>
        )}
      </div>
    </section>
  );
}

/** The caller's imports, newest first; hidden until there is one. */
function RecentImports({ current }: { current?: string }) {
  const t = useT("imports");
  const [page, setPage] = useState(1);
  const list = useImports(page);
  if (page === 1 && list.data?.items.length === 0) return null;
  return (
    <SettingsSection title={t("recent.title")}>
      <Gate query={list}>
        {(res) => (
          <>
            <Table>
              <TableHead>
                <Tr>
                  <Th>{t("recent.repo")}</Th>
                  <Th>{t("recent.from")}</Th>
                  <Th>{t("recent.status")}</Th>
                  <Th>{t("recent.when")}</Th>
                </Tr>
              </TableHead>
              <TableBody>
                {res.items.map((i) => (
                  <Tr key={i.id} aria-current={i.id === current ? "true" : undefined}>
                    <Td>
                      <Link className="ui-mono" to="/new/import" search={{ id: i.id }}>
                        {i.repoFullName}
                      </Link>
                    </Td>
                    <Td>
                      <span className="ui-mono im-cell">{shortUrl(i.url)}</span>
                    </Td>
                    <Td>
                      <Badge tone={statusTone[i.status]}>{t(`status.${i.status}`)}</Badge>
                      <Percent p={progressOf(i)} />
                    </Td>
                    <Td>
                      <When iso={i.createdAt} />
                    </Td>
                  </Tr>
                ))}
              </TableBody>
            </Table>
            <Pager page={page} hasMore={res.hasMore} onPage={setPage} />
          </>
        )}
      </Gate>
    </SettingsSection>
  );
}
