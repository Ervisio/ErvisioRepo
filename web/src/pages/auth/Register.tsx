import { Link } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import { nextOf } from "../../auth/next.ts";
import { request } from "../../api/http.ts";
import { useMeta } from "../../api/useMeta.ts";
import type { components } from "../../api/schema";
import { useT } from "../../i18n/useT.ts";
import { currentLocale } from "../../i18n/locale.ts";
import { Button, EmptyState, Input } from "../../ui/index.ts";
import { AttemptError, useAttempt, usePasswordRule } from "./attempt.tsx";
import { AuthFrame } from "./AuthFrame.tsx";

type Accepted = components["schemas"]["RegisterAccepted"];

export function Register({ invite, next }: { invite?: string; next?: string }) {
  const t = useT("auth");
  const attempt = useAttempt();
  const rule = usePasswordRule();
  const meta = useMeta();
  const [username, setUsername] = useState("");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [inviteToken, setInviteToken] = useState(invite ?? "");
  const [accepted, setAccepted] = useState<Accepted>();

  const needsInvite = meta.data?.registration === "invite";

  const blocked = attempt.busy || attempt.wait > 0;

  function submit(e: FormEvent) {
    e.preventDefault();
    const weak = rule.check(password);
    if (blocked) return;
    if (weak) return attempt.setError(weak);
    void attempt.run(async () => {
      const body: components["schemas"]["RegisterRequest"] = { username: username.trim(), email: email.trim(), password, locale: currentLocale() };
      if (inviteToken.trim()) body.inviteToken = inviteToken.trim();
      setAccepted(await request<Accepted>("POST", "/auth/register", body));
    });
  }

  const toLogin = <Link to="/login" search={nextOf(next)}>{t("register.toLogin")}</Link>;
  if (accepted) {
    return (
      <AuthFrame title={t("register.doneTitle")} footer={toLogin}>
        <div role="status">
          <EmptyState
            icon="check"
            title={accepted.verificationRequired ? t("register.checkMail") : t("register.ready")}
            description={accepted.verificationRequired ? t("register.checkMailBody", { email }) : t("register.readyBody")}
          />
        </div>
      </AuthFrame>
    );
  }

  if (meta.data?.registration === "closed") {
    return (
      <AuthFrame title={t("register.title")} footer={toLogin}>
        <EmptyState icon="lock" title={t("register.closed")} description={t("register.closedBody")} />
      </AuthFrame>
    );
  }

  return (
    <AuthFrame
      title={t("register.title")}
      subtitle={needsInvite ? t("register.inviteOnly") : t("register.subtitle")}
      footer={
        <>
          {t("register.haveAccount")} {toLogin}
        </>
      }
    >
      <form className="auth-form" onSubmit={submit}>
        <Input label={t("field.username")} name="username" hint={t("field.username.hint")} autoComplete="username" autoCapitalize="none" spellCheck={false} maxLength={39} required value={username} onChange={(e) => setUsername(e.target.value)} />
        <Input label={t("field.email")} name="email" type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} />
        <Input label={t("field.password")} name="password" type="password" autoComplete="new-password" hint={rule.hint} required value={password} onChange={(e) => setPassword(e.target.value)} />
        {needsInvite && (
          <Input label={t("field.invite")} name="invite" mono required value={inviteToken} onChange={(e) => setInviteToken(e.target.value)} />
        )}
        <AttemptError attempt={attempt} />
        <Button variant="primary" type="submit" disabled={blocked}>{t("register.submit")}</Button>
      </form>
    </AuthFrame>
  );
}
