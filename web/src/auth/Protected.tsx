import { useLocation, useNavigate } from "@tanstack/react-router";
import { useEffect, useRef, type ReactNode } from "react";
import { isUnauthenticated, useSession } from "../api/identity.ts";
import { useT } from "../i18n/useT.ts";
import { nextOf } from "./next.ts";
import { Button, EmptyState, Page } from "../ui/index.ts";

/**
 * Renders children for a signed-in user (or admin); anonymous visitors go to /login. Once the user is
 * known the page stays, also when a later refresh fails: text being written must survive a server
 * restart, and an expired session is signed in again over the page (SessionExpired).
 */
export function Protected({ admin, children }: { admin?: boolean; children: ReactNode }) {
  const t = useT("auth");
  const tc = useT("common");
  const session = useSession();
  const navigate = useNavigate();
  const here = useLocation({ select: (l) => l.pathname + (l.searchStr ?? "") });
  const user = session.data;
  const anonymous = !user && session.isError && isUnauthenticated(session.error);

  // Redirect once: the location already points at /login while this page is still unmounting.
  const redirected = useRef(false);
  useEffect(() => {
    if (!anonymous || redirected.current) return;
    redirected.current = true;
    void navigate({ to: "/login", search: nextOf(here), replace: true });
  }, [anonymous, here, navigate]);

  if (session.isPending) {
    return (
      <Page title={tc("app.name")}>
        <p role="status">{tc("state.loading")}</p>
      </Page>
    );
  }
  if (!user) {
    if (anonymous) return null;
    return (
      <Page title={tc("app.name")}>
        <div role="alert">
          <EmptyState
            icon="alert"
            title={t("session.error")}
            description={session.error?.message}
            action={<Button onClick={() => void session.refetch()}>{tc("action.retry")}</Button>}
          />
        </div>
      </Page>
    );
  }
  if (admin && user.role !== "admin") {
    return (
      <Page title={t("forbidden.title")}>
        <EmptyState icon="lock" title={t("forbidden.title")} description={t("forbidden.description")} />
      </Page>
    );
  }
  return <>{children}</>;
}
