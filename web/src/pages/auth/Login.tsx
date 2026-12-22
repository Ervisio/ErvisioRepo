import { useQueryClient } from "@tanstack/react-query";
import { Link, useRouter } from "@tanstack/react-router";
import { useEffect } from "react";
import { useSession, type User } from "../../api/identity.ts";
import { useMeta } from "../../api/useMeta.ts";
import { nextOf, safeNext } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { AuthFrame } from "./AuthFrame.tsx";
import { SignInForm } from "./SignInForm.tsx";

/** Sign-in page. Signed-in users go straight on to where they were heading. */
export function Login({ next, oidcError, expired }: { next?: string; oidcError?: string; expired?: boolean }) {
  const t = useT("auth");
  const router = useRouter();
  const qc = useQueryClient();
  const meta = useMeta();
  const target = safeNext(next);
  const signedIn = useSession().data !== undefined;

  // replace: the Back button must not lead to a sign-in form.
  useEffect(() => {
    if (signedIn) router.history.replace(target);
  }, [signedIn, router, target]);
  if (signedIn) return null;

  const registration = meta.data?.registration;
  return (
    <AuthFrame
      title={t("login.title")}
      subtitle={t("login.subtitle")}
      footer={
        registration && registration !== "closed" ? (
          <>
            {t("login.noAccount")} <Link to="/register" search={nextOf(target)}>{t("login.register")}</Link>
          </>
        ) : undefined
      }
    >
      <SignInForm
        target={target}
        notice={expired ? t("twofactor.expired") : undefined}
        initialError={oidcError ? oidcErrorText(t, oidcError) : undefined}
        onUser={(user: User) => qc.setQueryData(["user"], user)}
        onChallenge={() => void router.navigate({ to: "/login/2fa", search: nextOf(target), replace: true })}
      />
    </AuthFrame>
  );
}

const OIDC_ERRORS = ["unknown_provider", "invalid_state", "provider_error", "not_linked", "email_taken", "email_unverified", "linked_elsewhere", "already_linked", "link_session", "rate_limited"];

/** Text for the oidc_error code the server appends when an OIDC flow fails. */
export function oidcErrorText(t: (key: string) => string, code: string): string {
  return t(OIDC_ERRORS.includes(code) ? `oidc.${code}` : "oidc.server_error");
}
