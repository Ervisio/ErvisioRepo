import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, useState } from "react";
import { decideConnectorConsent, getConnectorConsent, parseConnectorQuery, type ConnectorConsent as Consent } from "../../api/connectors.ts";
import { isUnconfirmed } from "../../api/http.ts";
import { isUnauthenticated, useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, EmptyState } from "../../ui/index.ts";
import { Avatar } from "../../ui/shell/ConsoleShell.tsx";
import { AuthFrame } from "../auth/AuthFrame.tsx";
import { useProblemText } from "../auth/useProblemText.ts";
import { AppLogo } from "./common.tsx";
import { draftOfConnection, draftOfRequest, GrantEditor, grantFields, GrantSummary, grantIsComplete, type GrantDraft } from "./ConnectorGrant.tsx";

export const CONSENT_PATH = "/oauth/consent";

// The router re-serializes search params on its first render, so the raw authorize query is captured
// when the bundle loads, before that can happen.
const bootQuery = typeof window !== "undefined" && window.location.pathname === CONSENT_PATH ? window.location.search : undefined;

type Phase = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ask"; consent: Consent } | { kind: "leaving" };

const hostOf = (url: string) => {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
};

/**
 * Consent of an AI connector (MCP client) to act on the account. The server sends the browser here from
 * /oauth/authorize with the authorize query; the page asks what to allow and answers with the redirect
 * back to the client. A request the server rejects never redirects.
 */
export function ConnectorConsent() {
  const t = useT("connectors");
  const tc = useT("common");
  const problem = useProblemText();
  const session = useSession();
  const navigate = useNavigate();
  const [raw] = useState(() => (bootQuery !== undefined && window.location.pathname === CONSENT_PATH ? bootQuery : window.location.search));
  const [query] = useState(() => parseConnectorQuery(raw));
  const [phase, setPhase] = useState<Phase>(() => (query.clientId ? { kind: "loading" } : { kind: "error", message: t("consent.noClient") }));
  const [draft, setDraft] = useState<GrantDraft | undefined>();
  const [busy, setBusy] = useState(false);
  const started = useRef(false);
  const user = session.data;
  const anonymous = session.isError && isUnauthenticated(session.error);

  // Sign in first, coming back to this exact URL.
  useEffect(() => {
    if (anonymous) void navigate({ to: "/login", search: { next: CONSENT_PATH + raw }, replace: true });
  }, [anonymous, navigate, raw]);

  useEffect(() => {
    if (!user || !query.clientId || started.current) return;
    started.current = true;
    (async () => {
      try {
        const found = await getConnectorConsent(raw);
        if (found.kind === "redirect") {
          setPhase({ kind: "leaving" });
          window.location.assign(found.url);
          return;
        }
        const { consent } = found;
        setDraft(consent.existing ? draftOfConnection(consent.existing) : draftOfRequest(consent.permissions));
        setPhase({ kind: "ask", consent });
      } catch (e) {
        setPhase({ kind: "error", message: problem(e) });
      }
    })();
  }, [user, query, raw, problem]);

  async function decide(consent: Consent, approve: boolean) {
    setBusy(true);
    try {
      const base = { ...query, redirectUri: query.redirectUri ?? consent.redirectUri, resource: query.resource ?? consent.resource, approve };
      const { url } = await decideConnectorConsent(approve && draft ? { ...base, ...grantFields(draft) } : base);
      setPhase({ kind: "leaving" });
      window.location.assign(url);
    } catch (e) {
      setBusy(false);
      if (!isUnconfirmed(e)) setPhase({ kind: "error", message: problem(e) });
    }
  }

  const home = <Link to="/">{t("consent.home")}</Link>;
  if (session.isError && !anonymous) {
    return (
      <AuthFrame title={t("consent.errorTitle")} footer={home}>
        <div role="alert"><EmptyState icon="alert" title={t("consent.errorTitle")} description={session.error.message} /></div>
      </AuthFrame>
    );
  }
  if (!user || phase.kind === "loading" || phase.kind === "leaving") {
    return (
      <AuthFrame title={t("consent.title")}>
        <p role="status" className="auth-sub">{phase.kind === "leaving" ? t("consent.redirecting") : tc("state.loading")}</p>
      </AuthFrame>
    );
  }
  if (phase.kind === "error") {
    return (
      <AuthFrame title={t("consent.errorTitle")} footer={home}>
        <div role="alert"><EmptyState icon="alert" title={t("consent.errorTitle")} description={phase.message} /></div>
      </AuthFrame>
    );
  }

  const { consent } = phase;
  const { client } = consent;
  const host = hostOf(consent.redirectUri);
  const ready = draft !== undefined && grantIsComplete(draft);
  return (
    <AuthFrame wide title={t("consent.authorize", { app: client.name })} subtitle={t("consent.account", { user: user.username })}>
      <div className="cn-wrap">
        <div className="auth-pair">
          <AppLogo name={client.name} url={client.logoUri} size="xl" />
          <span className="auth-pair-d" aria-hidden="true"><i /><i /><i /></span>
          <Avatar user={user} size="xl" />
        </div>
        <div className="cn-client">
          <b>{client.name}</b>
          {client.unverified && <Badge tone="warn">{t("consent.unverified")}</Badge>}
        </div>
        <p className="auth-note">{t("consent.redirectTo")}</p>
        <p className="cn-host auth-mono" title={consent.redirectUri}>{host}</p>
        {client.unverified && <p className="auth-note cn-warn">{t("consent.unverifiedHint")}</p>}
        {consent.existing && <p className="auth-note">{t("consent.existing")}</p>}
        {draft && (
          <>
            <h2 className="cn-h">{t("consent.permissions")}</h2>
            <GrantEditor
              draft={draft}
              onChange={setDraft}
              repositoryAreas={consent.repositoryAreas}
              accountAreas={consent.accountAreas}
              adminAvailable={consent.adminAvailable}
              known={consent.existing}
            />
            <h2 className="cn-h">{t("consent.summary")}</h2>
            <GrantSummary draft={draft} known={consent.existing} />
          </>
        )}
        <p className="auth-note">{t("consent.ceiling")}</p>
        <div className="auth-actions">
          <Button disabled={busy} onClick={() => void decide(consent, false)}>{t("consent.cancel")}</Button>
          <Button variant="primary" disabled={busy || !ready} onClick={() => void decide(consent, true)}>{t("consent.approve")}</Button>
        </div>
      </div>
    </AuthFrame>
  );
}
