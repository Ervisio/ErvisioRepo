import { useState, type FormEvent } from "react";
import { useSession } from "../../api/identity.ts";
import {
  useCheckCredential,
  useDeleteCredential,
  useRemoteCredentials,
  useUpdateCredential,
  type RemoteCredential,
  type RemoteCredentialCheck,
  type RemoteCredentialUpdate,
} from "../../api/imports.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, Card, Dialog, DialogClose, Input } from "../../ui/index.ts";
import { Async, formatDate, useNotify } from "../account/common.tsx";
import { CredentialDialog, SshKey } from "./common.tsx";

/** Saved credentials for Git remotes of the signed-in user, or of an organization (org). */
export function RemoteCredentials({ org }: { org?: string }) {
  const t = useT("imports");
  const notify = useNotify();
  const me = useSession().data?.username ?? "";
  const list = useRemoteCredentials(org);
  const remove = useDeleteCredential();
  const check = useCheckCredential();
  const [adding, setAdding] = useState(false);
  const [editing, setEditing] = useState<RemoteCredential | undefined>(undefined);
  const [showKey, setShowKey] = useState<string | undefined>(undefined);
  // The API keeps no check history: results live for this visit.
  const [results, setResults] = useState<Record<string, RemoteCredentialCheck>>({});

  const runCheck = (c: RemoteCredential) =>
    check.mutate(
      { id: c.id },
      {
        onSuccess: (r) => {
          setResults((x) => ({ ...x, [c.id]: r }));
          if (r.ok) notify.ok(t("cred.checkOk"));
        },
        onError: notify.fail,
      },
    );

  return (
    <>
      <Card
        title={t("cred.title")}
        actions={
          <Button variant="primary" icon="plus" onClick={() => setAdding(true)}>
            {t("cred.add")}
          </Button>
        }
      >
        <p className="ui-note acc-pad">{org ? t("cred.hintOrg", { org }) : t("cred.hintUser")}</p>
        <Async query={list} empty={t("cred.empty")}>
          {(rows) => (
            <ul className="rp-list wk-rules">
              {rows.map((c) => {
                const r = results[c.id];
                return (
                  <li key={c.id} className="wk-rule">
                    <span className="wk-hook-main">
                      <span className="wk-rule-pat">{c.name}</span>
                      <span className="wk-rule-sum">
                        <span className="ui-mono">{c.username ? `${c.username}@${c.host}` : c.host}</span>
                        <Badge>{t(`kind.${c.kind}`)}</Badge>
                        <Badge>{t(`provider.${c.provider}`)}</Badge>
                        {c.kind === "ssh" && !c.hostKey && <Badge tone="warn">{t("cred.hostKeyNone")}</Badge>}
                        {r && <Badge tone={r.ok ? "ok" : "err"}>{r.ok ? t("cred.works") : t("cred.fails")}</Badge>}
                        <span>{c.lastUsedAt ? t("cred.lastUsed", { when: formatDate(c.lastUsedAt) }) : t("cred.neverUsed")}</span>
                      </span>
                      {r && !r.ok && r.detail && <span className="ui-note wk-dl-err">{r.detail}</span>}
                    </span>
                    <span className="acc-grow" />
                    <span className="wk-rowbtns">
                      {c.kind === "ssh" && (
                        <Button size="sm" aria-expanded={showKey === c.id} onClick={() => setShowKey(showKey === c.id ? undefined : c.id)}>
                          {t("cred.publicKey")}
                        </Button>
                      )}
                      <Button size="sm" disabled={check.isPending} onClick={() => runCheck(c)}>
                        {t("cred.check")}
                      </Button>
                      <Button size="sm" icon="edit" onClick={() => setEditing(c)}>
                        {t("cred.edit")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        icon="trash"
                        aria-label={t("cred.deleteOf", { name: c.name })}
                        onClick={() => window.confirm(t("cred.deleteConfirm", { name: c.name })) && remove.mutate(c.id, { onSuccess: () => notify.ok(t("cred.deleted")), onError: notify.fail })}
                      />
                    </span>
                    {showKey === c.id && (
                      <div className="im-keyrow">
                        <SshKey cred={c} />
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          )}
        </Async>
      </Card>
      <CredentialDialog open={adding} onOpenChange={setAdding} fixedOwner={org ?? me} />
      <Dialog open={editing !== undefined} onOpenChange={(o) => !o && setEditing(undefined)} title={t("cred.editTitle")} description={t("cred.editHint")}>
        {editing && <EditCredential key={editing.id} cred={editing} close={() => setEditing(undefined)} />}
      </Dialog>
    </>
  );
}

/** Rename, change the user name, replace the secret; for ssh, a new key pair or forgetting the host key. */
function EditCredential({ cred, close }: { cred: RemoteCredential; close: () => void }) {
  const t = useT("imports");
  const notify = useNotify();
  const update = useUpdateCredential();
  const [name, setName] = useState(cred.name);
  const [username, setUsername] = useState(cred.username);
  const [secret, setSecret] = useState("");
  const [regenerate, setRegenerate] = useState(false);
  const [resetHost, setResetHost] = useState(false);
  const [updated, setUpdated] = useState<RemoteCredential | undefined>(undefined);

  function submit(e: FormEvent) {
    e.preventDefault();
    e.stopPropagation();
    const body: RemoteCredentialUpdate = {
      ...(name.trim() !== cred.name ? { name: name.trim() } : {}),
      ...(cred.kind !== "token" && username.trim() !== cred.username ? { username: username.trim() } : {}),
      ...(cred.kind !== "ssh" && secret ? { secret } : {}),
      ...(regenerate ? { regenerateKey: true } : {}),
      ...(resetHost ? { resetHostKey: true } : {}),
    };
    update.mutate(
      { id: cred.id, body },
      {
        onSuccess: (c) => {
          notify.ok(t("cred.saved"));
          // A new key pair has to be added to the remote again.
          if (regenerate) setUpdated(c);
          else close();
        },
        onError: notify.fail,
      },
    );
  }

  if (updated) {
    return (
      <div className="acc-form">
        <SshKey cred={updated} />
        <div className="acc-actions">
          <Button variant="primary" onClick={close}>
            {t("cred.done")}
          </Button>
        </div>
      </div>
    );
  }
  return (
    <form className="acc-form" onSubmit={submit}>
      <Input label={t("cred.name")} required maxLength={100} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      {cred.kind !== "token" && (
        <Input label={t("cred.username")} required={cred.kind === "basic"} mono maxLength={64} autoComplete="off" value={username} onChange={(e) => setUsername(e.target.value)} />
      )}
      {cred.kind !== "ssh" ? (
        <Input
          label={cred.kind === "token" ? t("cred.newToken") : t("cred.newPassword")}
          type="password"
          maxLength={4096}
          autoComplete="new-password"
          hint={t("cred.keepSecret")}
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
        />
      ) : (
        <>
          <label className="im-check">
            <input type="checkbox" checked={regenerate} onChange={(e) => setRegenerate(e.target.checked)} />
            <span>{t("cred.regenerate")}</span>
          </label>
          {cred.hostKey && (
            <label className="im-check">
              <input type="checkbox" checked={resetHost} onChange={(e) => setResetHost(e.target.checked)} />
              <span>{t("cred.resetHostKey")}</span>
            </label>
          )}
        </>
      )}
      <div className="acc-actions">
        <DialogClose asChild>
          <Button variant="ghost">{t("cancel")}</Button>
        </DialogClose>
        <Button variant="primary" type="submit" disabled={update.isPending}>
          {t("cred.save")}
        </Button>
      </div>
    </form>
  );
}
