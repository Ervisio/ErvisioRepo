import { useState, type FormEvent } from "react";
import {
  isNotFound,
  usePutRemoteLink,
  useRemoteLink,
  useRemoteLinkRefs,
  useResolveRemoteLink,
  useRunRemoteLink,
  type RemoteLink,
  type RemoteLinkPut,
} from "../../api/imports.ts";
import { useSyncLink } from "../../api/settings.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, Card, Input, Select, Table, TableBody, TableHead, Td, Th, Tr } from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";
import { splitList } from "../repos/RulesSettings.tsx";
import { AuthPicker, clampInterval, RemoteUrl, statusTone, useAuthChoices, type RemoteAuth } from "./common.tsx";

const modes = ["mirror", "backup", "sync"] as const;

/** Repository settings, Remote link: mirror, backup or sync with a Git remote on any server (same engine as GitHub sync). */
export function RemoteLinkSettings({ owner, name }: { owner: string; name: string }) {
  const t = useT("imports");
  const tc = useT("common");
  const link = useRemoteLink(owner, name);
  const github = useSyncLink(owner, name);
  if (link.isPending) return <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>;
  if (link.isError && !isNotFound(link.error)) return <p role="alert" className="ui-note acc-pad">{link.error.message}</p>;
  const l = link.data;
  return (
    <Card title={t("rlink.title")}>
      <p className="ui-note acc-pad">{t("rlink.hint")}</p>
      {l && <LinkStatus owner={owner} name={name} link={l} />}
      {!l && github.data ? (
        <p className="ui-note acc-pad">{t("rlink.github")}</p>
      ) : (
        <LinkForm key={l?.updatedAt ?? "new"} owner={owner} name={name} link={l} />
      )}
    </Card>
  );
}

function LinkStatus({ owner, name, link }: { owner: string; name: string; link: RemoteLink }) {
  const t = useT("imports");
  const notify = useNotify();
  const run = useRunRemoteLink(owner, name);
  const refs = useRemoteLinkRefs(owner, name, true);
  const resolve = useResolveRemoteLink(owner, name);
  const [all, setAll] = useState(false);
  const rows = refs.data ?? [];
  const bad = rows.filter((r) => r.status !== "ok");

  return (
    <div className="wk-gh-sync">
      <div className="wk-gh-status">
        <Badge tone={statusTone[link.status]}>{t(`linkStatus.${link.status}`)}</Badge>
        <Badge>{t(`rlink.mode.${link.mode}`)}</Badge>
        {!link.enabled && <Badge tone="warn">{t("rlink.paused")}</Badge>}
        {link.readOnly && <Badge>{t("rlink.readOnly")}</Badge>}
        <RemoteUrl url={link.url} />
        <span className="acc-grow" />
        <Button size="sm" icon="upload" disabled={run.isPending} onClick={() => run.mutate(undefined, { onSuccess: () => notify.ok(t("rlink.queued")), onError: notify.fail })}>
          {t("rlink.run")}
        </Button>
      </div>
      <p className="ui-note im-times">
        {link.lastRunAt && <span>{t("rlink.lastRun", { when: formatDate(link.lastRunAt) })}</span>}
        {link.lastSuccessAt && <span>{t("rlink.lastOk", { when: formatDate(link.lastSuccessAt) })}</span>}
        {link.nextAttemptAt && <span>{t("rlink.next", { when: formatDate(link.nextAttemptAt) })}</span>}
      </p>
      {link.lastError && <p className="ui-note wk-dl-err">{t("rlink.error", { error: link.lastError, count: link.failures })}</p>}
      {link.lfsSkipped && <p className="ui-note">{t("rlink.lfs")}</p>}
      {bad.length > 0 && (
        <ul className="rp-list wk-rules">
          {bad.map((r) => (
            <li key={r.ref} className="wk-rule">
              <Badge tone={statusTone[r.status]}>{t(`linkStatus.${r.status}`)}</Badge>
              <span className="ui-mono">{r.ref}</span>
              <span className="ui-note">{r.lastError || t("rlink.refShas", { local: r.localSha.slice(0, 7), remote: r.remoteSha.slice(0, 7) })}</span>
              {r.resolution === "merge_request" && <Badge tone="info">{t("rlink.toMerge")}</Badge>}
              <span className="acc-grow" />
              {r.status === "diverged" && (
                <span className="im-resolve">
                  {(["keep_ervisio", "keep_remote", "merge_request"] as const).map((res) => (
                  <Button
                    key={res}
                    size="sm"
                    disabled={resolve.isPending}
                    onClick={() =>
                      (res === "merge_request" || window.confirm(t(`rlink.resolve.${res}.confirm`, { ref: r.ref }))) &&
                      resolve.mutate({ ref: r.ref, resolution: res }, { onSuccess: () => notify.ok(t("rlink.resolved")), onError: notify.fail })
                    }
                  >
                    {t(`rlink.resolve.${res}`)}
                  </Button>
                  ))}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      {rows.length > 0 && (
        <div>
          <Button size="sm" variant="ghost" aria-expanded={all} onClick={() => setAll(!all)}>
            {all ? t("rlink.refsHide") : t("rlink.refsShow", { count: rows.length })}
          </Button>
          {all && (
            <Table>
              <TableHead>
                <Tr>
                  <Th>{t("rlink.ref")}</Th>
                  <Th>{t("rlink.here")}</Th>
                  <Th>{t("rlink.there")}</Th>
                  <Th>{t("rlink.state")}</Th>
                </Tr>
              </TableHead>
              <TableBody>
                {rows.map((r) => (
                  <Tr key={r.ref}>
                    <Td className="ui-mono">{r.ref}</Td>
                    <Td className="ui-mono">{r.localSha.slice(0, 7)}</Td>
                    <Td className="ui-mono">{r.remoteSha.slice(0, 7)}</Td>
                    <Td>
                      <Badge tone={statusTone[r.status]}>{t(`linkStatus.${r.status}`)}</Badge>
                    </Td>
                  </Tr>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
      )}
    </div>
  );
}

function LinkForm({ owner, name, link }: { owner: string; name: string; link?: RemoteLink }) {
  const t = useT("imports");
  const notify = useNotify();
  const put = usePutRemoteLink(owner, name);
  const [url, setUrl] = useState(link?.url ?? "");
  const saved: RemoteAuth = link?.credentialId ? { credentialId: link.credentialId } : {};
  const [auth, setAuth] = useState<RemoteAuth>(saved);
  const [v, setV] = useState({
    mode: link?.mode ?? ("backup" as RemoteLinkPut["mode"]),
    prune: link?.prune ?? false,
    intervalMinutes: link?.intervalMinutes ?? 10,
    enabled: link?.enabled ?? true,
    runActions: link?.runActions ?? false,
  });
  const [trust, setTrust] = useState((link?.trustRemote ?? []).join(", "));
  const set = (p: Partial<typeof v>) => setV((x) => ({ ...x, ...p }));
  const { pick, loading } = useAuthChoices(url, owner, false, saved);
  const chosen = pick(auth);
  const needsAuth = v.mode !== "mirror" && !chosen.credentialId;

  function submit(e: FormEvent) {
    e.preventDefault();
    const body: RemoteLinkPut = {
      url: url.trim(),
      ...(chosen.credentialId ? { credentialId: chosen.credentialId } : {}),
      ...v,
      intervalMinutes: clampInterval(v.intervalMinutes),
      trustRemote: v.mode === "sync" ? splitList(trust) : [],
    };
    put.mutate(body, { onSuccess: () => notify.ok(t("rlink.saved")), onError: notify.fail });
  }

  return (
    <form className="acc-form acc-pad" onSubmit={submit}>
      <Input label={t("rlink.url")} required mono maxLength={2048} autoComplete="off" spellCheck={false} placeholder="git@gitlab.com:group/project.git" value={url} onChange={(e) => setUrl(e.target.value)} />
      <AuthPicker url={url} owner={owner} github={false} current={saved} value={auth} onChange={setAuth} />
      <Select label={t("rlink.modeLabel")} value={v.mode} onValueChange={(m) => set({ mode: m as RemoteLinkPut["mode"] })} options={modes.map((m) => ({ value: m, label: t(`rlink.mode.${m}`) }))} />
      <p className="ui-note">{t(`rlink.mode.${v.mode}.hint`)}</p>
      {needsAuth && <p className="ui-note im-warn">{t("link.needsAuth")}</p>}
      <Input label={t("interval")} type="number" min={10} max={10080} value={v.intervalMinutes ? String(v.intervalMinutes) : ""} onChange={(e) => set({ intervalMinutes: Number(e.target.value) })} />
      {v.mode === "sync" && <Input label={t("rlink.trust")} hint={t("rlink.trustHint")} mono value={trust} onChange={(e) => setTrust(e.target.value)} />}
      <label className="im-check">
        <input type="checkbox" checked={v.prune} onChange={(e) => set({ prune: e.target.checked })} />
        <span>{t("rlink.prune")}</span>
      </label>
      {v.mode !== "backup" && (
        <label className="im-check">
          <input type="checkbox" checked={v.runActions} onChange={(e) => set({ runActions: e.target.checked })} />
          <span>
            {t("rlink.runActions")}
            <small className="ui-note im-sub">{t("rlink.runActionsHint")}</small>
          </span>
        </label>
      )}
      <label className="im-check">
        <input type="checkbox" checked={v.enabled} onChange={(e) => set({ enabled: e.target.checked })} />
        <span>{t("rlink.enabled")}</span>
      </label>
      <div className="acc-actions">
        {link && (
          <Button variant="ghost" disabled={put.isPending} onClick={() => window.confirm(t("rlink.unlinkConfirm")) && put.mutate(null, { onSuccess: () => notify.ok(t("rlink.unlinked")), onError: notify.fail })}>
            {t("rlink.unlink")}
          </Button>
        )}
        <Button variant="primary" type="submit" disabled={put.isPending || loading || url.trim() === "" || needsAuth}>
          {link ? t("rlink.save") : t("rlink.link")}
        </Button>
      </div>
    </form>
  );
}
