import { useQueryClient } from "@tanstack/react-query";
import { Link, useRouter } from "@tanstack/react-router";
import { nextOf, safeNext } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { AuthFrame } from "./AuthFrame.tsx";
import { SecondFactor } from "./SecondFactor.tsx";

/** Second step of the sign-in page; without a pending sign-in it goes back to the first one. */
export function TwoFactor({ next }: { next?: string }) {
  const t = useT("auth");
  const router = useRouter();
  const qc = useQueryClient();
  const target = safeNext(next);
  return (
    <SecondFactor
      frame={(title, subtitle, content) => (
        <AuthFrame title={title} subtitle={subtitle} footer={<Link to="/login" search={nextOf(target)}>{t("twofactor.back")}</Link>}>{content}</AuthFrame>
      )}
      onUser={(user) => {
        qc.setQueryData(["user"], user);
        router.history.replace(target);
      }}
      onExpired={() => void router.navigate({ to: "/login", search: { ...nextOf(target), expired: true }, replace: true })}
    />
  );
}
