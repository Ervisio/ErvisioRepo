import { Link } from "@tanstack/react-router";
import { useState, type FormEvent } from "react";
import { request } from "../../api/http.ts";
import { useMeta } from "../../api/useMeta.ts";
import { nextOf } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Input } from "../../ui/index.ts";
import { AttemptError, useAttempt, usePasswordRule } from "./attempt.tsx";
import { AuthFrame } from "./AuthFrame.tsx";

/**
 * Asks for a reset mail. The answer is the same whether or not the address exists. An instance that
 * sends no mail says so: only an administrator can hand out a link there.
 */
export function ForgotPassword({ next }: { next?: string }) {
  const t = useT("auth");
  const meta = useMeta();
  const attempt = useAttempt();
  const [email, setEmail] = useState("");
  const [sent, setSent] = useState(false);
  const blocked = attempt.busy || attempt.wait > 0;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (blocked) return;
    void attempt.run(async () => {
      await request("POST", "/auth/password/reset", { email: email.trim() });
      setSent(true);
    });
  }

  const back = <Link to="/login" search={nextOf(next)}>{t("twofactor.back")}</Link>;
  if (meta.data?.mailEnabled === false) {
    return (
      <AuthFrame title={t("forgot.title")} footer={back}>
        <EmptyState icon="mail" title={t("forgot.noMail")} description={t("forgot.noMailBody")} />
      </AuthFrame>
    );
  }
  return (
    <AuthFrame title={t("forgot.title")} subtitle={sent ? undefined : t("forgot.subtitle")} footer={back}>
      {sent ? (
        <div role="status">
          <EmptyState icon="check" title={t("forgot.sent")} description={t("forgot.sentBody")} />
        </div>
      ) : (
        <form className="auth-form" onSubmit={submit}>
          <Input label={t("field.email")} type="email" autoComplete="email" autoFocus required value={email} onChange={(e) => setEmail(e.target.value)} />
          <AttemptError attempt={attempt} />
          <Button variant="primary" type="submit" disabled={blocked || meta.isPending}>{t("forgot.submit")}</Button>
        </form>
      )}
    </AuthFrame>
  );
}

/** Sets the new password with ?token= from the mail, or from a link made by an administrator. */
export function ResetPassword({ token }: { token?: string }) {
  const t = useT("auth");
  const attempt = useAttempt();
  const rule = usePasswordRule();
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [done, setDone] = useState(false);
  const blocked = attempt.busy || attempt.wait > 0;

  function submit(e: FormEvent) {
    e.preventDefault();
    if (blocked) return;
    const wrong = rule.check(password) ?? (password !== again ? t("reset.mismatch") : undefined);
    if (wrong) return attempt.setError(wrong);
    void attempt.run(async () => {
      await request("POST", "/auth/password/reset/confirm", { token, password });
      setDone(true);
    });
  }

  const toLogin = <Link to="/login">{t("register.toLogin")}</Link>;
  if (!token) {
    return (
      <AuthFrame title={t("reset.title")} footer={<Link to="/forgot-password">{t("forgot.title")}</Link>}>
        <div role="alert">
          <EmptyState icon="alert" title={t("reset.noToken")} description={t("reset.noTokenBody")} />
        </div>
      </AuthFrame>
    );
  }
  if (done) {
    return (
      <AuthFrame title={t("reset.title")} footer={toLogin}>
        <div role="status">
          <EmptyState icon="check" title={t("reset.done")} description={t("reset.doneBody")} />
        </div>
      </AuthFrame>
    );
  }
  return (
    <AuthFrame title={t("reset.title")} subtitle={t("reset.subtitle")} footer={toLogin}>
      <form className="auth-form" onSubmit={submit}>
        <Input label={t("field.newPassword")} type="password" autoComplete="new-password" autoFocus required hint={rule.hint} value={password} onChange={(e) => setPassword(e.target.value)} />
        <Input label={t("field.passwordAgain")} type="password" autoComplete="new-password" required value={again} onChange={(e) => setAgain(e.target.value)} />
        <AttemptError attempt={attempt} />
        <Button variant="primary" type="submit" disabled={blocked}>{t("reset.submit")}</Button>
      </form>
    </AuthFrame>
  );
}
