import { useQueryClient } from "@tanstack/react-query";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { ApiError, guardSession, sendJSON, toError } from "../api/http.ts";
import type { User } from "../api/identity.ts";
import { useT } from "../i18n/useT.ts";
import { lazyPage } from "../lib/lazyPage.tsx";
import { DialogBoundary } from "../pages/RouteStates.tsx";
import { Button, Dialog, Icon } from "../ui/index.ts";

// Rarely needed, so not part of the first load: the shell brings them after the page (prepareSignIn).
const loadSignIn = () => import("../pages/auth/SignInForm.tsx");
const loadSecond = () => import("../pages/auth/SecondFactor.tsx");
const SignInForm = lazyPage(loadSignIn, "SignInForm");
const SecondFactor = lazyPage(loadSecond, "SecondFactor");
export const prepareSignIn = () => {
  void loadSignIn().then(SignInForm.preload, () => undefined);
  void loadSecond().then(SecondFactor.preload, () => undefined);
};

type Step = "password" | "code";

/** Same user, asked directly: null while nobody is signed in. */
async function currentUser(): Promise<User | null> {
  const res = await sendJSON("GET", "/user");
  if (res.ok) return (await res.json()) as User;
  if (res.status === 401) return null;
  throw await toError(res);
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
  const probe = useRef<Promise<User | null>>(undefined);

  const settle = useCallback((again: boolean) => {
    const all = waiting.current;
    waiting.current = [];
    for (const resolve of all) resolve(again);
  }, []);

  /** Goes on with the page; false when it was somebody else's, and is left. */
  const signedIn = useCallback((next: User): boolean => {
    const known = qc.getQueryData<User>(["user"]);
    if (known && known.id !== next.id) {
      // Someone else: nothing of this page may be sent in their name.
      window.location.assign("/");
      return false;
    }
    dismissed.current = false;
    qc.setQueryData(["user"], next);
    setOpen(false);
    setUser(undefined);
    setStep("password");
    setNotice(undefined);
    settle(true);
    void qc.invalidateQueries({ predicate: (q) => q.state.error instanceof ApiError && q.state.error.status === 401 });
    return true;
  }, [qc, settle]);

  useEffect(() => {
    guardSession({
      signedIn: () => qc.getQueryData<User>(["user"]) !== undefined,
      signInAgain: async (method) => {
        if (dismissed.current && method === "GET") return false;
        // Asked once for all the requests that failed together. The session may be there after all: started
        // again in another tab, or the answer was an old one kept by the browser.
        probe.current ??= currentUser().finally(() => { probe.current = undefined; });
        const now = await probe.current.catch(() => undefined);
        const known = qc.getQueryData<User>(["user"]);
        if (now === undefined || !known) return false; // no answer, or signed out on purpose meanwhile
        if (now) return signedIn(now);
        await SignInForm.preload(); // again after a failure: the dialog tells of one that lasts
        dismissed.current = false;
        setUser(known);
        setOpen(true);
        return new Promise((resolve) => waiting.current.push(resolve));
      },
    });
    return () => guardSession(undefined);
  }, [qc, signedIn]);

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
      {open && (
        <DialogBoundary onClose={close}>
          <Dialog open onOpenChange={(o) => { if (!o) close(); }} title={t("expired.title")} description={t("expired.body")} className="auth-dialog">
            <div className="auth-in">
              <Suspense fallback={null}>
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
              </Suspense>
            </div>
          </Dialog>
        </DialogBoundary>
      )}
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
