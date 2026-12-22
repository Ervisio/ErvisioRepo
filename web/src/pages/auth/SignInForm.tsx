import { Link } from "@tanstack/react-router";
import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { request } from "../../api/http.ts";
import { isChallenge, oidcLoginURL, passkeyLoginBegin, passkeyLoginFinish, useProviders, type LoginResult, type User } from "../../api/identity.ts";
import { nextOf } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { getCredential, webauthnSupported, type RequestOptionsJSON } from "../../lib/webauthn.ts";
import { Button, Input } from "../../ui/index.ts";
import { AttemptError, ProofNote, useAttempt } from "./attempt.tsx";
import { Check, Or } from "./parts.tsx";
import { useRemember } from "./remember.ts";
import { usePasskeyAutofill } from "./usePasskeyAutofill.ts";
import { useSignInProof } from "./useSignInProof.ts";

/**
 * First step of a sign-in: password, passkey or external provider. Used by the sign-in page and, with
 * a fixed `username`, by the dialog that signs an expired session in again.
 */
export function SignInForm({ target, username, notice, initialError, onUser, onChallenge, children }: {
  /** Local path an external provider returns to. */
  target: string;
  username?: string;
  notice?: string;
  initialError?: string;
  onUser: (user: User) => void;
  /** The password was right, a second factor is due. */
  onChallenge: () => void;
  /** Replaces the external providers, which leave the page. */
  children?: ReactNode;
}) {
  const t = useT("auth");
  const providers = useProviders();
  const attempt = useAttempt(initialError);
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [remember, setRemember] = useRemember();
  const proof = useSignInProof();
  const name = username ?? login.trim();
  const { prepare } = proof;
  useEffect(() => {
    if (username !== undefined) prepare(username);
  }, [username, prepare]);
  const stopAutofill = usePasskeyAutofill(remember, onUser, (e) => void attempt.run(() => Promise.reject(e)));
  const blocked = attempt.busy || attempt.wait > 0;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (blocked) return;
    void attempt.run(async () => {
      const res = await proof.attempt(name, (p) => request<LoginResult>("POST", "/auth/login", { login: name, password, remember, proof: p }));
      if (isChallenge(res)) onChallenge();
      else onUser(res);
    });
  }

  const withPasskey = () =>
    void attempt.run(async () => {
      stopAutofill();
      const { challenge, options } = await passkeyLoginBegin();
      const credential = await getCredential((options as { publicKey: RequestOptionsJSON }).publicKey);
      onUser(await passkeyLoginFinish({ challenge, credential, remember }));
    });

  const external = children === undefined ? (providers.data ?? []) : [];
  const passkeys = webauthnSupported();
  return (
    <form className="auth-form" onSubmit={submit}>
      {notice && !attempt.error && attempt.wait === 0 && <p className="auth-notice" role="status">{notice}</p>}
      <Input
        label={t("field.login")}
        name="login"
        autoComplete="username webauthn"
        autoCapitalize="none"
        spellCheck={false}
        autoFocus={username === undefined}
        required
        readOnly={username !== undefined}
        value={username ?? login}
        onChange={(e) => setLogin(e.target.value)}
        onBlur={() => prepare(name)}
      />
      <div className="auth-pw">
        <Input label={t("field.password")} name="password" type="password" autoComplete="current-password" autoFocus={username !== undefined} required value={password} onChange={(e) => setPassword(e.target.value)} />
        {username === undefined && <Link to="/forgot-password" search={nextOf(target)} className="auth-link">{t("login.forgot")}</Link>}
      </div>
      <Check checked={remember} onChange={setRemember} hint={t("login.remember.hint")}>{t("login.remember")}</Check>
      <ProofNote proof={proof} waiting={attempt.busy} />
      <AttemptError attempt={attempt} />
      <Button variant="primary" type="submit" disabled={blocked}>{t("login.submit")}</Button>
      {(passkeys || external.length > 0 || children) && (
        <>
          <Or>{t("login.or")}</Or>
          <div className="auth-alt">
            {passkeys && <Button icon="lock" disabled={attempt.busy} onClick={withPasskey}>{t("login.passkey")}</Button>}
            {external.map((p) => (
              <a key={p.name} className="ui-btn ui-btn-secondary" href={oidcLoginURL(p.name, target, remember)}>
                {t("login.provider", { name: p.label })}
              </a>
            ))}
            {children}
          </div>
        </>
      )}
    </form>
  );
}
