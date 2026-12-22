import { useState } from "react";
import { ACCOUNT_AREAS, REPOSITORY_AREAS, useConnections, useRevokeConnection, useUpdateConnection, type Connection } from "../../api/connectors.ts";
import { useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, ConfirmDialog, SettingsSection } from "../../ui/index.ts";
import { draftOfConnection, GrantEditor, grantFields, GrantSummary, grantIsComplete, type GrantDraft } from "../oauth/ConnectorGrant.tsx";
import { AppLogo } from "../oauth/common.tsx";
import { Async, formatDate, useNotify } from "./common.tsx";
import { ConnectionActivity } from "./ConnectionActivity.tsx";

/** AI connectors (MCP clients such as Claude or ChatGPT) the account has connected, each editable and revocable. */
export function AiConnections() {
  const t = useT("connectors");
  const list = useConnections();
  return (
    <SettingsSection title={t("connections.title")} description={t("connections.hint")}>
      <Async query={list} empty={t("connections.empty")}>
        {(rows) => <div className="st-list">{rows.map((c) => <ConnectionItem key={c.id} connection={c} />)}</div>}
      </Async>
    </SettingsSection>
  );
}

function ConnectionItem({ connection: c }: { connection: Connection }) {
  const t = useT("connectors");
  const notify = useNotify();
  const me = useSession().data;
  const update = useUpdateConnection(c.id);
  const revoke = useRevokeConnection();
  const [draft, setDraft] = useState<GrantDraft | undefined>();
  const hosts = c.client.redirectHosts.join(", ");

  function save() {
    if (!draft) return;
    update.mutate(grantFields(draft), {
      onSuccess: () => { setDraft(undefined); notify.ok(t("connections.saved")); },
      onError: notify.fail,
    });
  }

  return (
    <div className="st-item cn-item">
      <AppLogo name={c.client.name} url={c.client.logoUri} />
      <div className="st-item-m">
        <div>
          <b>{c.client.name}</b>{" "}
          {c.client.unverified && <Badge tone="warn">{t("consent.unverified")}</Badge>}{" "}
          {c.reconnectNeeded && <Badge tone="err" icon="alert">{t("connections.reconnect")}</Badge>}
        </div>
        {c.reconnectNeeded && <p className="ui-note cn-note">{t("connections.reconnectHint", { app: c.client.name })}</p>}
        {hosts && <div className="ui-note auth-mono">{hosts}</div>}
        <div className="ui-note">
          {t("connections.created", { date: formatDate(c.createdAt) })}
          {" · "}
          {c.lastUsedAt ? t("connections.lastUsed", { date: formatDate(c.lastUsedAt) }) : t("connections.neverUsed")}
        </div>
        {draft ? (
          <>
            <GrantEditor
              draft={draft}
              onChange={setDraft}
              repositoryAreas={REPOSITORY_AREAS}
              accountAreas={ACCOUNT_AREAS}
              adminAvailable={me?.role === "admin"}
              known={c}
            />
            <GrantSummary draft={draft} known={c} />
            <div className="acc-actions">
              <Button variant="primary" disabled={update.isPending || !grantIsComplete(draft)} onClick={save}>{t("connections.save")}</Button>
              <Button disabled={update.isPending} onClick={() => setDraft(undefined)}>{t("connections.cancel")}</Button>
            </div>
          </>
        ) : (
          <GrantSummary draft={draftOfConnection(c)} known={c} />
        )}
        {!draft && <ConnectionActivity id={c.id} />}
      </div>
      {!draft && (
        <div className="cn-acts">
          <Button size="sm" icon="edit" onClick={() => setDraft(draftOfConnection(c))}>{t("connections.edit")}</Button>
          <ConfirmDialog
            trigger={<Button size="sm" variant="danger">{t("connections.revoke")}</Button>}
            title={t("connections.revokeTitle", { app: c.client.name })}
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
