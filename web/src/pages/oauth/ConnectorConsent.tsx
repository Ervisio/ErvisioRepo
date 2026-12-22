import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { decideConnectorConsent, getConnectorConsent, parseConnectorQuery, type Connection, type ConnectorConsent as Consent, type Lifetime } from "../../api/connectors.ts";
import { isUnconfirmed } from "../../api/http.ts";
import { isUnauthenticated, useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, EmptyState } from "../../ui/index.ts";
import { Avatar } from "../../ui/shell/ConsoleShell.tsx";
import { formatDate } from "../account/common.tsx";
import { AuthFrame } from "../auth/AuthFrame.tsx";
import { AppLogo } from "./common.tsx";
import { draftOfConnection, draftOfRequest, GrantEditor, grantFields, GrantSummary, grantIsComplete, ProfileFields, useConnectionName, useConnectorProblem, type GrantDraft } from "./ConnectorGrant.tsx";

export const CONSENT_PATH = "/oauth/consent";

// The router re-serializes search params on its first render, so the raw authorize query is captured
// when the bundle loads, before that can happen.
const bootQuery = typeof window !== "undefined" && window.location.pathname === CONSENT_PATH ? window.location.search : undefined;

/** The ready-made choices of a new connection: those of the server, the one made last, or anything. */
const presetIds = ["read", "code", "full", "last", "custom"] as const;
type Preset = (typeof presetIds)[number];

/** What the page is about to save: `target` is the connection to update, "" for a new one. */
type Choice = { target: string; preset: Preset; draft: GrantDraft; name: string; named: boolean; lifetime: Lifetime | ""; editing: boolean };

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
  const problem = useConnectorProblem();
  const session = useSession();
  const navigate = useNavigate();
  const [raw] = useState(() => (bootQuery !== undefined && window.location.pathname === CONSENT_PATH ? bootQuery : window.location.search));
  const [query] = useState(() => parseConnectorQuery(raw));
  const [phase, setPhase] = useState<Phase>(() => (query.clientId ? { kind: "loading" } : { kind: "error", message: t("consent.noClient") }));
  const [choice, setChoice] = useState<Choice | undefined>();
  const [refused, setRefused] = useState("");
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
        setChoice(consent.existing ? choiceOf(consent.existing) : newChoice(consent, consent.requestedScopes.includes("repo:write") ? "code" : "read", t));
        setPhase({ kind: "ask", consent });
      } catch (e) {
        setPhase({ kind: "error", message: problem(e) });
      }
    })();
  }, [user, query, raw, problem, t]);

  async function decide(consent: Consent, approve: boolean) {
    setBusy(true);
    setRefused("");
    try {
      const base = { ...query, redirectUri: query.redirectUri ?? consent.redirectUri, resource: query.resource ?? consent.resource, approve };
      const { url } = await decideConnectorConsent(approve && choice ? {
        ...base,
        ...grantFields(choice.draft),
        connectionId: choice.target || undefined,
        name: choice.name.trim() || undefined,
        expiresIn: choice.lifetime || undefined,
      } : base);
      setPhase({ kind: "leaving" });
      window.location.assign(url);
    } catch (e) {
      // The choices stay on the page: a name already taken is one change away.
      setBusy(false);
      if (!isUnconfirmed(e)) setRefused(problem(e));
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
  // A new connection needs a name; the ones made before they had one may keep going without.
  const ready = choice !== undefined && grantIsComplete(choice.draft) && (choice.target !== "" || choice.name.trim() !== "");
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
        {choice && <ChoiceEditor consent={consent} choice={choice} onChange={setChoice} />}
        <p className="auth-note">{t("consent.ceiling")}</p>
        {refused && <p role="alert" className="auth-note cn-err">{refused}</p>}
        <div className="auth-actions">
          <Button disabled={busy} onClick={() => void decide(consent, false)}>{t("consent.cancel")}</Button>
          <Button variant="primary" disabled={busy || !ready} onClick={() => void decide(consent, true)}>{t("consent.approve")}</Button>
        </div>
      </div>
    </AuthFrame>
  );
}

type Translate = ReturnType<typeof useT>;

/** An existing connection as it is; an expired one needs a new duration. */
const choiceOf = (c: Connection): Choice => ({
  target: c.id, preset: "custom", draft: draftOfConnection(c), name: c.name, named: true, lifetime: c.expired ? "30d" : "", editing: false,
});

/** A new connection from a ready-made choice, with a name no other one of the app has. */
function newChoice(consent: Consent, preset: Preset, t: Translate): Choice {
  const taken = new Set((consent.profiles ?? []).map((p) => p.name.toLowerCase()));
  const label = t(`preset.${preset}`);
  let name = label;
  for (let n = 2; taken.has(name.toLowerCase()); n++) name = `${label} ${n}`;
  const last = preset === "last" ? consent.lastChoice : undefined;
  const permissions = consent.presets?.find((p) => p.id === preset)?.permissions ?? consent.permissions;
  return { target: "", preset, draft: last ? draftOfConnection(last) : draftOfRequest(permissions), name, named: false, lifetime: "none", editing: preset === "custom" };
}

/** Which connection to use, or what a new one may do. */
function ChoiceEditor({ consent, choice, onChange }: { consent: Consent; choice: Choice; onChange: (c: Choice) => void }) {
  const t = useT("connectors");
  const nameOf = useConnectionName();
  const group = useId();
  const profiles = consent.profiles ?? [];
  const current = profiles.find((p) => p.id === choice.target);
  const last = consent.lastChoice;
  const known = current ?? (choice.preset === "last" ? last : undefined);
  const presets = presetIds.filter((p) => p !== "last" || last);
  const pick = (name: string, checked: boolean, select: () => void, title: ReactNode, hint: string) => (
    <label className="cn-pick">
      <input type="radio" name={`${group}-${name}`} checked={checked} onChange={select} />
      <span><b>{title}</b><small>{hint}</small></span>
    </label>
  );
  return (
    <>
      {profiles.length > 0 && (
        <fieldset className="cn-sec cn-scope">
          <legend>{t("consent.which")}</legend>
          {profiles.map((p) => (
            <div key={p.id}>
              {pick("t", choice.target === p.id, () => onChange(choiceOf(p)),
                <>{nameOf(p)} {p.expired && <Badge tone="warn">{t("connections.expired")}</Badge>}</>,
                p.lastUsedAt ? t("connections.lastUsed", { date: formatDate(p.lastUsedAt) }) : t("connections.neverUsed"))}
            </div>
          ))}
          {pick("t", choice.target === "", () => onChange(newChoice(consent, "code", t)), t("consent.new"), t("consent.newHint"))}
        </fieldset>
      )}
      {!current && (
        <fieldset className="cn-sec cn-scope">
          <legend>{t("consent.permissions")}</legend>
          {presets.map((p) => (
            <div key={p}>
              {pick("p", choice.preset === p, () => {
                // Own choices start from what is on the page, the others from scratch.
                const next = p === "custom" ? { ...choice, preset: p, editing: true } : newChoice(consent, p, t);
                onChange({ ...next, name: choice.named ? choice.name : newChoice(consent, p, t).name, named: choice.named, lifetime: choice.lifetime });
              }, t(`preset.${p}`), p === "last" && last ? t("preset.last.hint", { name: nameOf(last), app: last.client.name }) : t(`preset.${p}.hint`))}
            </div>
          ))}
        </fieldset>
      )}
      {(!current || choice.editing) && (
        <GrantEditor
          draft={choice.draft}
          onChange={(draft) => onChange({ ...choice, draft })}
          repositoryAreas={consent.repositoryAreas}
          accountAreas={consent.accountAreas}
          adminAvailable={consent.adminAvailable}
          known={known}
          matrix={choice.editing}
        />
      )}
      {(!current || choice.editing || current.expired) && (
        <ProfileFields
          name={choice.name}
          onName={(name) => onChange({ ...choice, name, named: true })}
          lifetime={choice.lifetime}
          onLifetime={(lifetime) => onChange({ ...choice, lifetime })}
          current={current}
        />
      )}
      <h2 className="cn-h">{t("consent.summary")}</h2>
      <GrantSummary draft={choice.draft} known={known} />
      {current && !choice.editing && (
        <div><Button size="sm" icon="edit" onClick={() => onChange({ ...choice, editing: true })}>{t("consent.change")}</Button></div>
      )}
    </>
  );
}
