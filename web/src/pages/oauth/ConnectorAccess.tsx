import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect } from "react";
import { useAccessRequest, useDecideAccessRequest, type ConnectorAccessRequest } from "../../api/connectors.ts";
import { ApiError } from "../../api/http.ts";
import { isUnauthenticated, useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, EmptyState, Icon } from "../../ui/index.ts";
import { AuthFrame } from "../auth/AuthFrame.tsx";
import { AppLogo } from "./common.tsx";
import { useAreaText, useConnectionName, useConnectorProblem } from "./ConnectorGrant.tsx";

/**
 * The link an AI app gives when a call was refused: what the connection lacks, to add with one click.
 * Nothing changes without it.
 */
export function ConnectorAccess({ id }: { id: string }) {
  const t = useT("connectors");
  const tc = useT("common");
  const problem = useConnectorProblem();
  const navigate = useNavigate();
  const session = useSession();
  const anonymous = session.isError && isUnauthenticated(session.error);
  const query = useAccessRequest(id, session.data !== undefined);
  const decide = useDecideAccessRequest(id);
  const nameOf = useConnectionName();

  useEffect(() => {
    if (anonymous) void navigate({ to: "/login", search: { next: `/oauth/access/${id}` }, replace: true });
  }, [anonymous, navigate, id]);

  const settings = <Link to="/settings" search={{ section: "ai-connections" }}>{t("access.settings")}</Link>;
  const failed = query.error ?? (anonymous ? null : session.error);
  if (failed) {
    // A link cut short is a bad request, one of another account is not found.
    const notHere = failed instanceof ApiError && (failed.status === 400 || failed.status === 404);
    return (
      <AuthFrame title={t("access.title")} footer={settings}>
        <div role="alert"><EmptyState icon="alert" title={t("access.missing")} description={notHere ? t("access.missingHint") : problem(failed)} /></div>
      </AuthFrame>
    );
  }
  if (!query.data || !session.data) {
    return <AuthFrame title={t("access.title")}><p role="status" className="auth-sub">{tc("state.loading")}</p></AuthFrame>;
  }
  const r = query.data;
  if (r.state !== "pending") {
    return (
      <AuthFrame title={t(`access.${r.state}.title`)} footer={settings}>
        <div role="status">
          <EmptyState icon={r.state === "approved" ? "check" : "info"} title={t(`access.${r.state}.title`)} description={t(`access.${r.state}.hint`, { app: r.client.name })} />
        </div>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame wide title={t("access.heading", { app: r.client.name })} subtitle={t("consent.account", { user: session.data.username })} footer={settings}>
      <div className="cn-wrap">
        <div className="auth-pair"><AppLogo name={r.client.name} url={r.client.logoUri} size="xl" /></div>
        <div className="cn-client">
          <b>{r.client.name}</b>
          <Badge>{nameOf({ name: r.connectionName })}</Badge>
          {r.client.unverified && <Badge tone="warn">{t("consent.unverified")}</Badge>}
        </div>
        <h2 className="cn-h">{t("access.adds")}</h2>
        <Asked request={r} />
        {r.reason && (
          <figure className="cn-quote">
            <figcaption>{t("access.reason", { app: r.client.name })}</figcaption>
            <blockquote>{r.reason}</blockquote>
          </figure>
        )}
        <p className="auth-note">{t("access.note")}</p>
        {decide.isError && <p role="alert" className="auth-note cn-err">{problem(decide.error)}</p>}
        <div className="auth-actions">
          <Button disabled={decide.isPending} onClick={() => decide.mutate(false)}>{t("access.deny")}</Button>
          <Button variant="primary" disabled={decide.isPending || !grantsSomething(r)} onClick={() => decide.mutate(true)}>{t("access.allow")}</Button>
        </div>
      </div>
    </AuthFrame>
  );
}

const grantsSomething = (r: ConnectorAccessRequest) =>
  Object.keys(r.permissions).length > 0 || r.destructive || r.gitAccess || r.repos.some((x) => x.found);

/** What a request would add, one line each. */
export function Asked({ request: r }: { request: ConnectorAccessRequest }) {
  const t = useT("connectors");
  const area = useAreaText();
  return (
    <ul className="cn-summary" aria-label={t("access.adds")}>
      {Object.entries(r.permissions).map(([name, level]) => (
        <li key={name}><Icon name={level === "write" ? "edit" : "eye"} /><span>{t(level === "write" ? "access.write" : "access.read", { area: area(name) })}</span></li>
      ))}
      {r.repos.map((x) => (
        <li key={x.name}>
          <Icon name={x.found ? "book" : "alert"} />
          <span>{x.found ? t("access.repo") : t("access.repoMissing")} <span className="auth-mono">{x.name}</span></span>
        </li>
      ))}
      {r.gitAccess && <li><Icon name="terminal" /><span>{t("summary.git")}</span></li>}
      {r.destructive && <li className="cn-warn"><Icon name="alert" /><span>{t("access.destructive")}</span></li>}
    </ul>
  );
}
