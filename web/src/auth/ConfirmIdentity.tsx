import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { guardSensitive, request } from "../api/http.ts";
import { confirmation, confirmSession, oidcLoginURL, passkeyConfirmBegin, useProviders, type Confirmation, type User } from "../api/identity.ts";
import { useT } from "../i18n/useT.ts";
import { getCredential, webauthnSupported, type RequestOptionsJSON } from "../lib/webauthn.ts";
import { AttemptError, ProofNote, useAttempt } from "../pages/auth/attempt.tsx";
import { Or } from "../pages/auth/parts.tsx";
import { useSignInProof } from "../pages/auth/useSignInProof.ts";
import { Button, Dialog, Input } from "../ui/index.ts";

/**
 * Asks who is there before a sensitive change, over the page: the request that was refused waits and is
 * repeated, so nothing typed is lost. One answer is good for the next minutes (auth.confirm_ttl).
 */
export function ConfirmIdentity() {
  const t = useT("auth");
  const qc = useQueryClient();
  const [asked, setAsked] = useState<{ user: User; methods: Confirmation["methods"] }>();
  const waiting = useRef<((confirmed: boolean) => void)[]>([]);

  const settle = useCallback((confirmed: boolean) => {
    const all = waiting.current;
    waiting.current = [];
    setAsked(undefined);
    for (const resolve of all) resolve(confirmed);
  }, []);

  useEffect(() => {
    guardSensitive(async () => {
      const user = qc.getQueryData<User>(["user"]);
      if (!user) return false;
      const state = await confirmation();
      if (state.confirmedUntil) return true; // confirmed meanwhile, by another request or tab
      return new Promise<boolean>((resolve) => {
        waiting.current.push(resolve);
        setAsked({ user, methods: state.methods });
      });
    });
    return () => guardSensitive(undefined);
  }, [qc]);

  // Confirmed in another tab: with an external provider there is no other way.
  useEffect(() => {
    if (!asked) return;
    const check = () => {
      Promise.all([confirmation(), request<User>("GET", "/user")]).then(([state, now]) => {
        // Someone else: nothing of this page may be sent in their name.
        if (now.id !== asked.user.id) window.location.assign("/");
        else if (state.confirmedUntil) settle(true);
      }, () => undefined);
    };
    window.addEventListener("focus", check);
    return () => window.removeEventListener("focus", check);
  }, [asked, settle]);

  if (!asked) return null;
  return (
    <Dialog open onOpenChange={(o) => { if (!o) settle(false); }} title={t("confirm.title")} description={t("confirm.body")} className="auth-dialog">
      <div className="auth-in">
        <Form user={asked.user} methods={asked.methods} onDone={() => settle(true)} />
      </div>
    </Dialog>
  );
}

function Form({ user, methods, onDone }: { user: User; methods: Confirmation["methods"]; onDone: () => void }) {
  const t = useT("auth");
  const attempt = useAttempt();
  const proof = useSignInProof();
  const [withCode, setWithCode] = useState(!methods.includes("password") && methods.includes("code"));
  const [value, setValue] = useState("");
  const blocked = attempt.busy || attempt.wait > 0;
  const typed = methods.includes("password") || methods.includes("code");
  const passkey = methods.includes("passkey") && webauthnSupported();

  function submit(e: FormEvent) {
    e.preventDefault();
    if (blocked) return;
    void attempt.run(async () => {
      if (withCode) await confirmSession({ code: value.trim() });
      else await proof.attempt(user.username, (p) => confirmSession({ password: value, proof: p }));
      onDone();
    }, () => {
      if (withCode) setValue(""); // a wrong code is never right the second time
      return false;
    });
  }

  const usePasskey = () =>
    void attempt.run(async () => {
      const { challenge, options } = await passkeyConfirmBegin();
      const credential = await getCredential((options as { publicKey: RequestOptionsJSON }).publicKey);
      await confirmSession({ challenge, credential });
      onDone();
    });

  if (!typed && !passkey) return <Elsewhere />;
  return (
    <form className="auth-form" onSubmit={submit}>
      {/* Tells the password manager whose password this is. */}
      <input className="sr-only" type="text" name="username" autoComplete="username" tabIndex={-1} aria-hidden="true" readOnly value={user.username} />
      {typed && (withCode ? (
        <Input key="code" label={t("confirm.code")} name="code" mono required autoFocus autoComplete="one-time-code" autoCapitalize="none" spellCheck={false} value={value} onChange={(e) => setValue(e.target.value)} />
      ) : (
        <Input key="password" label={t("field.password")} name="password" type="password" required autoFocus autoComplete="current-password" value={value} onChange={(e) => setValue(e.target.value)} />
      ))}
      {!withCode && <ProofNote proof={proof} waiting={attempt.busy} />}
      <AttemptError attempt={attempt} />
      {typed && <Button variant="primary" type="submit" disabled={blocked}>{t("confirm.submit")}</Button>}
      {(passkey || (methods.includes("password") && methods.includes("code"))) && (
        <>
          {typed && <Or>{t("login.or")}</Or>}
          <div className="auth-alt">
            {passkey && <Button icon="lock" disabled={attempt.busy} onClick={usePasskey}>{t("confirm.passkey")}</Button>}
            {methods.includes("password") && methods.includes("code") && (
              <Button onClick={() => { setWithCode(!withCode); setValue(""); attempt.setError(undefined); }}>
                {t(withCode ? "confirm.usePassword" : "confirm.useCode")}
              </Button>
            )}
          </div>
        </>
      )}
    </form>
  );
}

/** An account without a password or second factor signs in again with its provider, in a new tab. */
function Elsewhere() {
  const t = useT("auth");
  const providers = useProviders().data ?? [];
  return (
    <div className="auth-form">
      <p className="ui-note">{t("confirm.elsewhere")}</p>
      <div className="auth-alt">
        {providers.map((p) => (
          <a key={p.name} className="ui-btn ui-btn-secondary" href={oidcLoginURL(p.name, "/")} target="_blank" rel="noreferrer">{t("login.provider", { name: p.label })}</a>
        ))}
      </div>
      <p className="ui-note">{t("expired.newTabHint")}</p>
    </div>
  );
}
