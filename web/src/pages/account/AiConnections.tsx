import { Link } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { ACCOUNT_AREAS, REPOSITORY_AREAS, useAccessRequests, useConnections, useRevokeConnection, useTestConnection, useUpdateConnection, type Connection, type ConnectorAccessRequest, type Lifetime } from "../../api/connectors.ts";
import { useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, ConfirmDialog, SettingsSection } from "../../ui/index.ts";
import { Asked } from "../oauth/ConnectorAccess.tsx";
import { draftOfConnection, GrantEditor, grantFields, GrantSummary, grantIsComplete, ProfileFields, useConnectionName, useConnectorProblem, type GrantDraft } from "../oauth/ConnectorGrant.tsx";
import { AppLogo } from "../oauth/common.tsx";
import { Async, formatDate, useNotify } from "./common.tsx";
import { ConnectionActivity } from "./ConnectionActivity.tsx";
import { ConnectionTestResult } from "./ConnectionTest.tsx";

/** AI connectors (MCP clients such as Claude or ChatGPT) the account has connected: each can be renamed, changed, renewed, tried and revoked. */
export function AiConnections() {
  const t = useT("connectors");
  const list = useConnections();
  const requests = useAccessRequests().data ?? [];
  return (
    <>
      <PendingRequests list={requests} />
      <SettingsSection title={t("connections.title")} titled={requests.length > 0} description={t("connections.hint")}>
        <Async query={list} empty={t("connections.empty")}>
          {(rows) => <div className="st-list">{rows.map((c) => <ConnectionItem key={c.id} connection={c} />)}</div>}
        </Async>
      </SettingsSection>
    </>
  );
}

/** What the apps asked for and nobody answered yet. */
function PendingRequests({ list }: { list: ConnectorAccessRequest[] }) {
  const t = useT("connectors");
  const nameOf = useConnectionName();
  if (list.length === 0) return null;
  return (
    <SettingsSection title={t("requests.title")} description={t("requests.hint")}>
      <div className="st-list">
        {list.map((r) => (
          <div key={r.id} className="st-item cn-item">
            <AppLogo name={r.client.name} url={r.client.logoUri} />
            <div className="st-item-m">
              <div><b>{r.client.name}</b> <Badge>{nameOf({ name: r.connectionName })}</Badge></div>
              <Asked request={r} />
            </div>
            <div className="cn-acts"><Link to="/oauth/access/$id" params={{ id: r.id }} className="ui-btn ui-btn-secondary ui-btn-sm">{t("requests.review")}</Link></div>
          </div>
        ))}
      </div>
    </SettingsSection>
  );
}

type Edit = { draft: GrantDraft; name: string; lifetime: Lifetime | "" };

function ConnectionItem({ connection: c }: { connection: Connection }) {
  const t = useT("connectors");
  const notify = useNotify();
  const problem = useConnectorProblem();
  const nameOf = useConnectionName();
  const me = useSession().data;
  const update = useUpdateConnection(c.id);
  const revoke = useRevokeConnection();
  const test = useTestConnection(c.id);
  const [edit, setEdit] = useState<Edit | undefined>();
  const [refused, setRefused] = useState("");
  const row = useRef<HTMLDivElement>(null);
  const hosts = c.client.redirectHosts.join(", ");

  // An expired connection links here from the chat.
  useEffect(() => {
    if (window.location.hash === `#${c.id}`) row.current?.scrollIntoView({ block: "center" });
  }, [c.id]);

  function save() {
    if (!edit) return;
    const name = edit.name.trim();
    setRefused("");
    update.mutate({ ...grantFields(edit.draft), name: name && name !== c.name ? name : undefined, expiresIn: edit.lifetime || undefined }, {
      onSuccess: () => { setEdit(undefined); test.reset(); notify.ok(t("connections.saved")); },
      onError: (e) => setRefused(problem(e)),
    });
  }

  return (
    <div ref={row} id={c.id} className="st-item cn-item">
      <AppLogo name={c.client.name} url={c.client.logoUri} />
      <div className="st-item-m">
        <div className="cn-title">
          <b>{c.client.name}</b>
          <Badge>{nameOf(c)}</Badge>
          {c.client.unverified && <Badge tone="warn">{t("consent.unverified")}</Badge>}
          {c.expired && <Badge tone="err" icon="clock">{t("connections.expired")}</Badge>}
          {c.reconnectNeeded && <Badge tone="err" icon="alert">{t("connections.reconnect")}</Badge>}
        </div>
        {c.expired && c.expiresAt && !edit && (
          <div className="cn-renew">
            <p className="ui-note cn-note">{t("connections.expiredHint", { date: formatDate(c.expiresAt) })}</p>
            <Renew pending={update.isPending} onRenew={(expiresIn) => update.mutate({ expiresIn }, { onSuccess: () => { test.reset(); notify.ok(t("connections.renewed")); }, onError: notify.fail })} />
          </div>
        )}
        {c.reconnectNeeded && <p className="ui-note cn-note">{t("connections.reconnectHint", { app: c.client.name })}</p>}
        {hosts && <div className="ui-note auth-mono">{hosts}</div>}
        <div className="ui-note">
          {t("connections.created", { date: formatDate(c.createdAt) })}
          {" · "}
          {c.lastUsedAt ? t("connections.lastUsed", { date: formatDate(c.lastUsedAt) }) : t("connections.neverUsed")}
          {c.expiresAt && !c.expired && <>{" · "}{t("connections.expires", { date: formatDate(c.expiresAt) })}</>}
        </div>
        {edit ? (
          <>
            <ProfileFields name={edit.name} onName={(name) => setEdit({ ...edit, name })} lifetime={edit.lifetime} onLifetime={(lifetime) => setEdit({ ...edit, lifetime })} current={c} />
            <GrantEditor
              draft={edit.draft}
              onChange={(draft) => setEdit({ ...edit, draft })}
              repositoryAreas={REPOSITORY_AREAS}
              accountAreas={ACCOUNT_AREAS}
              adminAvailable={me?.role === "admin"}
              known={c}
            />
            <GrantSummary draft={edit.draft} known={c} />
            {refused && <p role="alert" className="cn-note cn-err">{refused}</p>}
            <div className="acc-actions">
              <Button variant="primary" disabled={update.isPending || !grantIsComplete(edit.draft) || (c.name !== "" && !edit.name.trim())} onClick={save}>{t("connections.save")}</Button>
              <Button disabled={update.isPending} onClick={() => { setEdit(undefined); setRefused(""); }}>{t("connections.cancel")}</Button>
            </div>
          </>
        ) : (
          <GrantSummary draft={draftOfConnection(c)} known={c} />
        )}
        {!edit && test.data && <ConnectionTestResult result={test.data} />}
        {!edit && <ConnectionActivity id={c.id} />}
      </div>
      {!edit && (
        <div className="cn-acts">
          <Button size="sm" disabled={test.isPending} onClick={() => test.mutate(undefined, { onError: notify.fail })}>{t(test.isPending ? "test.running" : "test.run")}</Button>
          <Button size="sm" icon="edit" onClick={() => setEdit({ draft: draftOfConnection(c), name: c.name, lifetime: c.expired ? "30d" : "" })}>{t("connections.edit")}</Button>
          <ConfirmDialog
            trigger={<Button size="sm" variant="danger">{t("connections.revoke")}</Button>}
            title={t("connections.revokeTitle", { app: `${c.client.name}, ${nameOf(c)}` })}
            description={t("connections.revokeHint")}
            confirmLabel={t("connections.revoke")}
            pending={revoke.isPending}
            onConfirm={() => revoke.mutate(c.id, { onSuccess: () => notify.ok(t("connections.revoked")), onError: notify.fail })}
          />
        </div>
      )}
    </div>
  );
}

/** A new duration for an expired connection: one click each. */
function Renew({ pending, onRenew }: { pending: boolean; onRenew: (v: Lifetime) => void }) {
  const t = useT("connectors");
  return (
    <div className="cn-acts" role="group" aria-label={t("connections.renew")}>
      {(["1h", "1d", "30d", "none"] as const).map((v) => (
        <Button key={v} size="sm" disabled={pending} onClick={() => onRenew(v)}>{t(`renew.${v}`)}</Button>
      ))}
    </div>
  );
}
