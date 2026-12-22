import { useState, type FormEvent } from "react";
import { confirmSession, oidcLoginURL, passkeyConfirmBegin, useProviders, type Confirmation, type User } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { getCredential, webauthnSupported, type RequestOptionsJSON } from "../../lib/webauthn.ts";
import { Button, Input } from "../../ui/index.ts";
import { AttemptError, ProofNote, useAttempt } from "./attempt.tsx";
import { Or } from "./parts.tsx";
import { useSignInProof } from "./useSignInProof.ts";

/** What auth/ConfirmIdentity.tsx asks: the password, a code or a passkey. */
export function ConfirmForm({ user, methods, onDone }: { user: User; methods: Confirmation["methods"]; onDone: () => void }) {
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
