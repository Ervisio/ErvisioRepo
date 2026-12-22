import { useState, type FormEvent } from "react";
import { changePassword, useSession } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Card, Input } from "../../ui/index.ts";
import { usePasswordRule } from "../auth/attempt.tsx";
import { useNotify } from "./common.tsx";

/** Password change; the server asks to confirm who is there, then signs out every other session. */
export function Password() {
  const t = useT("account");
  const notify = useNotify();
  const username = useSession().data?.username;
  const [next, setNext] = useState("");
  const [again, setAgain] = useState("");
  const [busy, setBusy] = useState(false);
  const rule = usePasswordRule();
  const mismatch = again !== "" && again !== next;

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (next !== again) return;
    setBusy(true);
    try {
      await changePassword({ newPassword: next });
      setNext("");
      setAgain("");
      notify.ok(t("password.changed"));
    } catch (err) {
      notify.fail(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card title={t("password.title")}>
      <form className="acc-form" onSubmit={(e) => void submit(e)}>
        <p className="ui-note">{t("password.hint")}</p>
        {/* Tells the password manager which account to update. */}
        <input className="sr-only" type="text" autoComplete="username" tabIndex={-1} aria-hidden="true" readOnly value={username ?? ""} />
        <Input label={t("password.new")} type="password" autoComplete="new-password" required maxLength={1024} hint={rule.hint} value={next} onChange={(e) => setNext(e.target.value)} />
        <Input label={t("password.again")} type="password" autoComplete="new-password" required maxLength={1024} value={again} onChange={(e) => setAgain(e.target.value)} error={mismatch ? t("password.mismatch") : undefined} />
        <div className="acc-actions">
          <Button variant="primary" type="submit" disabled={busy || mismatch}>{t("password.change")}</Button>
        </div>
      </form>
    </Card>
  );
}
