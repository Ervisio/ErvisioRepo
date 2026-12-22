import { useQueryClient } from "@tanstack/react-query";
import { Suspense, useCallback, useEffect, useRef, useState } from "react";
import { guardSensitive, request } from "../api/http.ts";
import { confirmation, type Confirmation, type User } from "../api/identity.ts";
import { useT } from "../i18n/useT.ts";
import { lazyPage } from "../lib/lazyPage.tsx";
import { DialogBoundary } from "../pages/RouteStates.tsx";
import { Dialog } from "../ui/index.ts";

// Rarely needed, so not part of the first load: the shell brings it after the page (prepareConfirm).
const loadForm = () => import("../pages/auth/ConfirmForm.tsx");
const ConfirmForm = lazyPage(loadForm, "ConfirmForm");
export const prepareConfirm = () => void loadForm().then(ConfirmForm.preload, () => undefined);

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
      await ConfirmForm.preload(); // again after a failure: the dialog tells of one that lasts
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
    <DialogBoundary onClose={() => settle(false)}>
      <Dialog open onOpenChange={(o) => { if (!o) settle(false); }} title={t("confirm.title")} description={t("confirm.body")} className="auth-dialog">
        <div className="auth-in">
          <Suspense fallback={null}>
            <ConfirmForm user={asked.user} methods={asked.methods} onDone={() => settle(true)} />
          </Suspense>
        </div>
      </Dialog>
    </DialogBoundary>
  );
}
