import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { useMyOrgs, useSession } from "../../api/identity.ts";
import {
  isNotFound,
  useCompareUpstream,
  useImportUpstream,
  usePutUpstream,
  useSyncUpstream,
  useUpstream,
  type RepoUpstream,
  type UpstreamBranchResult,
} from "../../api/imports.ts";
import type { Repo, Visibility } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import {
  Badge,
  Button,
  ConfirmDialog,
  DangerRow,
  DangerZone,
  Dialog,
  DialogClose,
  Input,
  Select,
  SettingRow,
  SettingsCard,
  SettingsSection,
  Table,
  TableBody,
  TableHead,
  Td,
  Th,
  Toggle,
  Tr,
  type BadgeTone,
} from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";
import { visibilities } from "../repos/RepoList.tsx";
import { AuthPicker, clampInterval, IntervalRow, RemoteUrl, shortUrl, statusTone, useAuthChoices, type RemoteAuth } from "./common.tsx";

const resultTone: Record<UpstreamBranchResult["result"], BadgeTone> = { up_to_date: "neutral", fast_forward: "ok", ahead: "info", diverged: "warn", refused: "err" };

/** Repository settings, Upstream: follow an external repository, sync with it, compare, import it, stop following. */
export function UpstreamSettings({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const tc = useT("common");
  const up = useUpstream(repo.owner, repo.name);
  if (up.isPending) return <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>;
  if (up.isError && !isNotFound(up.error)) return <p role="alert" className="ui-note acc-pad">{up.error.message}</p>;
  const u = up.data;
  if (!u) {
    return (
      <SettingsSection title={t("upstream.title")} description={t("upstream.intro")}>
        <UpstreamForm repo={repo} />
      </SettingsSection>
    );
  }
  return <Following repo={repo} up={u} />;
}

function Following({ repo, up }: { repo: Repo; up: RepoUpstream }) {
  const t = useT("imports");
  const notify = useNotify();
  const sync = useSyncUpstream(repo.owner, repo.name);
  const put = usePutUpstream(repo.owner, repo.name);
  const [results, setResults] = useState<UpstreamBranchResult[] | undefined>(undefined);
  const shown = results ?? up.lastResult;

  return (
    <>
      <SettingsSection
        title={t("upstream.title")}
        description={
          <>
            {t("upstream.following")} <RemoteUrl url={up.url} />
          </>
        }
        actions={
          <Button
            icon="download"
            disabled={sync.isPending}
            onClick={() =>
              sync.mutate(undefined, {
                onSuccess: (r) => {
                  setResults(r);
                  notify.ok(t("upstream.synced"));
                },
                onError: notify.fail,
              })
            }
          >
            {sync.isPending ? t("upstream.syncing") : t("upstream.sync")}
          </Button>
        }
      >
        <div className="wk-gh-status">
          <Badge tone={statusTone[up.status]}>{t(`linkStatus.${up.status}`)}</Badge>
          <Badge>{t(`provider.${up.provider}`)}</Badge>
          {up.lastSuccessAt && <span className="ui-note">{t("upstream.lastSync", { when: formatDate(up.lastSuccessAt) })}</span>}
          {up.autoSync && up.nextAttemptAt && <span className="ui-note">{t("upstream.next", { when: formatDate(up.nextAttemptAt) })}</span>}
          {!up.autoSync && <span className="ui-note">{t("upstream.manual")}</span>}
        </div>
        {up.lastError && <p className="ui-note wk-dl-err">{t("upstream.error", { error: up.lastError, count: up.failures })}</p>}
        {shown.length > 0 && (
          <div className="im-block">
            <h3 className="im-h3">{results ? t("upstream.results") : t("upstream.lastResults")}</h3>
            <Table>
              <TableHead>
                <Tr>
                  <Th>{t("upstream.branch")}</Th>
                  <Th>{t("upstream.result")}</Th>
                  <Th>
                    <span className="sr-only">{t("upstream.message")}</span>
                  </Th>
                </Tr>
              </TableHead>
              <TableBody>
                {shown.map((r) => (
                  <Tr key={r.branch}>
                    <Td className="ui-mono">{r.branch}</Td>
                    <Td>
                      <Badge tone={resultTone[r.result]}>{t(`result.${r.result}`)}</Badge>
                    </Td>
                    <Td className="ui-note">{r.message || (r.sha ? <code>{r.sha.slice(0, 7)}</code> : null)}</Td>
                  </Tr>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </SettingsSection>

      <Compare repo={repo} />

      <SettingsSection title={t("upstream.settings")}>
        <UpstreamForm key={up.updatedAt} repo={repo} up={up} />
      </SettingsSection>

      <SettingsSection title={t("upstream.importTitle")} description={t("upstream.importHint")}>
        <div>
          <ImportUpstream repo={repo} up={up} />
        </div>
      </SettingsSection>

      <DangerZone title={t("upstream.danger")}>
        <DangerRow
          title={t("upstream.unlink")}
          description={t("upstream.unlinkHint")}
          action={
            <ConfirmDialog
              trigger={<Button variant="danger">{t("upstream.unlink")}</Button>}
              title={t("upstream.unlinkTitle")}
              description={t("upstream.unlinkHint")}
              confirmLabel={t("upstream.unlinkConfirm")}
              pending={put.isPending}
              onConfirm={() => put.mutate(null, { onSuccess: () => notify.ok(t("upstream.unlinked")), onError: notify.fail })}
            />
          }
        />
      </DangerZone>
    </>
  );
}

/** Ahead and behind per branch, as of the last sync; branches that differ first. */
function Compare({ repo }: { repo: Repo }) {
  const t = useT("imports");
  const cmp = useCompareUpstream(repo.owner, repo.name, true);
  const rows = [...(cmp.data ?? [])].sort((a, b) => Number(b.ahead + b.behind > 0) - Number(a.ahead + a.behind > 0) || a.branch.localeCompare(b.branch));
  return (
    <SettingsSection title={t("compare.title")} description={t("compare.hint")}>
      {cmp.isPending ? (
        <p role="status" className="ui-note">{t("compare.loading")}</p>
      ) : cmp.isError ? (
        <p role="alert" className="ui-note wk-dl-err">{cmp.error.message}</p>
      ) : rows.length === 0 ? (
        <p className="ui-note">{t("compare.empty")}</p>
      ) : (
        <Table>
          <TableHead>
            <Tr>
              <Th>{t("upstream.branch")}</Th>
              <Th className="im-num">{t("compare.ahead")}</Th>
              <Th className="im-num">{t("compare.behind")}</Th>
            </Tr>
          </TableHead>
          <TableBody>
            {rows.map((r) => (
              <Tr key={r.branch}>
                <Td>
                  <span className="ui-mono">{r.branch}</span>
                  {!r.localSha && <span className="ui-note im-aside">{t("compare.upstreamOnly")}</span>}
                  {!r.upstreamSha && <span className="ui-note im-aside">{t("compare.localOnly")}</span>}
                </Td>
                <Td className="im-num ui-num">{r.ahead}</Td>
                <Td className="im-num ui-num">{r.behind}</Td>
              </Tr>
            ))}
          </TableBody>
        </Table>
      )}
    </SettingsSection>
  );
}

/** URL, credential and automatic sync; creates the upstream when up is undefined. */
function UpstreamForm({ repo, up }: { repo: Repo; up?: RepoUpstream }) {
  const t = useT("imports");
  const notify = useNotify();
  const put = usePutUpstream(repo.owner, repo.name);
  const [url, setUrl] = useState(up?.url ?? "");
  const saved: RemoteAuth = up?.credentialId ? { credentialId: up.credentialId } : up?.githubConnectionId ? { githubConnectionId: up.githubConnectionId } : {};
  const [auth, setAuth] = useState<RemoteAuth>(saved);
  const [autoSync, setAutoSync] = useState(up?.autoSync ?? true);
  const [interval, setIntervalMinutes] = useState(up?.intervalMinutes ?? 60);
  const { pick, loading } = useAuthChoices(url, repo.owner, true, saved);

  function save() {
    put.mutate(
      { url: url.trim(), ...pick(auth), autoSync, intervalMinutes: clampInterval(interval) },
      { onSuccess: () => notify.ok(up ? t("upstream.saved") : t("upstream.followed")), onError: notify.fail },
    );
  }

  return (
    <SettingsCard>
      <SettingRow label={t("upstream.url")} description={t("upstream.urlHint")}>
        <Input label={t("upstream.url")} hideLabel mono required maxLength={2048} autoComplete="off" spellCheck={false} placeholder="https://github.com/owner/repo.git" value={url} onChange={(e) => setUrl(e.target.value)} />
      </SettingRow>
      <SettingRow label={t("auth.label")} description={t("auth.hintFollow")}>
        <AuthPicker url={url} owner={repo.owner} github current={saved} value={auth} onChange={setAuth} hideLabel />
      </SettingRow>
      <SettingRow label={t("upstream.autoSync")} description={t("upstream.autoSyncHint")}>
        <Toggle label={t("upstream.autoSync")} checked={autoSync} onChange={setAutoSync} />
      </SettingRow>
      {autoSync && <IntervalRow value={interval} onChange={setIntervalMinutes} />}
      <div className="st-save">
        <Button variant="primary" disabled={put.isPending || loading || url.trim() === ""} onClick={save}>
          {up ? t("upstream.save") : t("upstream.follow")}
        </Button>
      </div>
    </SettingsCard>
  );
}

/** Imports the upstream as a local repository; when done this repository becomes its fork. */
function ImportUpstream({ repo, up }: { repo: Repo; up: RepoUpstream }) {
  const t = useT("imports");
  const tr = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const start = useImportUpstream(repo.owner, repo.name);
  const me = useSession().data?.username ?? "";
  const orgs = useMyOrgs().data ?? [];
  const owners = [...new Set([repo.owner, me, ...orgs.map((o) => o.name)])].filter(Boolean);
  const [open, setOpen] = useState(false);
  const [owner, setOwner] = useState(repo.owner);
  const [name, setName] = useState(shortUrl(up.url).split(/[/:]/).pop() ?? "");
  const [visibility, setVisibility] = useState<Visibility>(repo.visibility);

  function submit() {
    start.mutate(
      { owner, ...(name.trim() ? { name: name.trim() } : {}), visibility },
      {
        onSuccess: (imp) => {
          setOpen(false);
          notify.ok(t("form.started"));
          void navigate({ to: "/new/import", search: { id: imp.id } });
        },
        onError: notify.fail,
      },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      trigger={<Button icon="fork">{t("upstream.import")}</Button>}
      title={t("upstream.importTitle")}
      description={t("upstream.importConfirm", { repo: repo.fullName })}
      footer={
        <>
          <DialogClose asChild>
            <Button variant="ghost">{t("cancel")}</Button>
          </DialogClose>
          <Button variant="primary" disabled={start.isPending || owner === ""} onClick={submit}>
            {t("upstream.importSubmit")}
          </Button>
        </>
      }
    >
      <div className="acc-form">
        <Select label={t("dest.owner")} value={owner} onValueChange={setOwner} options={owners.map((o) => ({ value: o, label: o }))} />
        <Input label={tr("create.name")} mono maxLength={100} autoComplete="off" hint={t("upstream.importNameHint")} value={name} onChange={(e) => setName(e.target.value)} />
        <Select label={tr("create.visibility")} value={visibility} onValueChange={(v) => setVisibility(v as Visibility)} options={visibilities.map((v) => ({ value: v, label: tr(`visibility.${v}`) }))} />
      </div>
    </Dialog>
  );
}
