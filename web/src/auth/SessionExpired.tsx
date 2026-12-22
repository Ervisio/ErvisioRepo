import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError, onSessionExpired, sendJSON } from "../api/http.ts";
import type { User } from "../api/identity.ts";
import { useT } from "../i18n/useT.ts";
import { SecondFactor } from "../pages/auth/SecondFactor.tsx";
import { SignInForm } from "../pages/auth/SignInForm.tsx";
import { Button, Dialog, Icon } from "../ui/index.ts";

type Step = "password" | "code";

/** Same user, asked directly: null while nobody is signed in. */
async function currentUser(): Promise<User | null> {
  const res = await sendJSON("GET", "/user");
  return res.ok ? ((await res.json()) as User) : null;
}

/**
 * Signs in again over the page when the session of a signed-in user ends, so that nothing written on it
 * is lost: the requests that found the session gone wait and are repeated. Closing the dialog leaves the
 * page readable with a reminder; the next change asks again. Anonymous visitors never see it.
 */
export function SessionExpired() {
  const t = useT("auth");
  const qc = useQueryClient();
  const [user, setUser] = useState<User>();
  const [open, setOpen] = useState(false);
  const [step, setStep] = useState<Step>("password");
  const [notice, setNotice] = useState<string>();
  const waiting = useRef<((again: boolean) => void)[]>([]);
  const dismissed = useRef(false);

  const settle = useCallback((again: boolean) => {
    const all = waiting.current;
    waiting.current = [];
    for (const resolve of all) resolve(again);
  }, []);

  useEffect(() => {
    onSessionExpired((method) => {
      const known = qc.getQueryData<User>(["user"]);
      if (!known) return Promise.resolve(false);
      if (dismissed.current && method === "GET") return Promise.resolve(false);
      dismissed.current = false;
      setUser(known);
      setOpen(true);
      return new Promise((resolve) => waiting.current.push(resolve));
    });
    return () => onSessionExpired(undefined);
  }, [qc]);

  const signedIn = useCallback((next: User) => {
    const known = qc.getQueryData<User>(["user"]);
    if (known && known.id !== next.id) {
      // Someone else: nothing of this page may be sent in their name.
      window.location.assign("/");
      return;
    }
    dismissed.current = false;
    qc.setQueryData(["user"], next);
    setOpen(false);
    setUser(undefined);
    setStep("password");
    setNotice(undefined);
    settle(true);
    void qc.invalidateQueries({ predicate: (q) => q.state.error instanceof ApiError && q.state.error.status === 401 });
  }, [qc, settle]);

  // Signed in from another tab meanwhile (an external provider, for example).
  useEffect(() => {
    if (!user) return;
    const check = () => {
      currentUser().then((u) => { if (u) signedIn(u); }, () => undefined);
    };
    window.addEventListener("focus", check);
    return () => window.removeEventListener("focus", check);
  }, [user, signedIn]);

  function close() {
    dismissed.current = true;
    setOpen(false);
    setStep("password");
    settle(false);
  }

  if (!user) return null;
  const elsewhere = (
    <>
      <a className="ui-btn ui-btn-secondary" href="/login" target="_blank" rel="noreferrer">{t("expired.newTab")}</a>
      <p className="ui-note">{t("expired.newTabHint")}</p>
    </>
  );
  return (
    <>
      <Dialog open={open} onOpenChange={(o) => { if (!o) close(); }} title={t("expired.title")} description={t("expired.body")} className="auth-dialog">
        <div className="auth-in">
          {step === "password" ? (
            <SignInForm target="/" username={user.username} notice={notice} onUser={signedIn} onChallenge={() => setStep("code")}>{elsewhere}</SignInForm>
          ) : (
            <SecondFactor
              frame={(title, subtitle, content) => (
                <div className="auth-form">
                  <h3 className="auth-step">{title}</h3>
                  {subtitle && <p className="ui-note">{subtitle}</p>}
                  {content}
                </div>
              )}
              onUser={signedIn}
              onExpired={() => { setNotice(t("twofactor.expired")); setStep("password"); }}
              enrollElsewhere={elsewhere}
            />
          )}
        </div>
      </Dialog>
      {!open && (
        <div className="auth-expired" role="status">
          <Icon name="lock" />
          <span>{t("expired.reminder")}</span>
          <Button size="sm" variant="primary" onClick={() => { dismissed.current = false; setOpen(true); }}>{t("login.submit")}</Button>
        </div>
      )}
    </>
  );
}
