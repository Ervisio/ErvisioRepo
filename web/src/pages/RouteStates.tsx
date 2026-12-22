import { Link, useRouter, type ErrorComponentProps } from "@tanstack/react-router";
import { Component, useEffect, useState, type ReactNode } from "react";
import { errorMessage } from "../api/http.ts";
import { useT } from "../i18n/useT.ts";
import { ChunkError, releaseChanged } from "../lib/lazyPage.tsx";
import { Button } from "../ui/Button.tsx";
import { Dialog } from "../ui/Dialog.tsx";
import { EmptyState } from "../ui/EmptyState.tsx";
import { Page } from "../ui/shell/Page.tsx";
import { usePageTitle } from "../ui/shell/title.ts";

/** Shown while the script of a page takes more than a second. */
export function RoutePending() {
  const tc = useT("common");
  return <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>;
}

/** Any address without a page. */
export function RouteNotFound() {
  const t = useT("ui");
  usePageTitle(t("notFound.title"));
  return (
    <Page title={t("notFound.title")} quiet>
      <EmptyState
        icon="search"
        title={t("notFound.title")}
        description={t("notFound.body")}
        action={
          <div className="acc-actions">
            <Link to="/" className="ui-btn ui-btn-primary">{t("notFound.home")}</Link>
            <Link to="/explore" className="ui-btn ui-btn-secondary">{t("notFound.explore")}</Link>
          </div>
        }
      />
    </Page>
  );
}

/**
 * A page that failed. When its script is gone because the server was upgraded while the tab was open,
 * the page reloads by itself: the address is already the new one and nothing was being edited in it.
 */
export function RouteError({ error }: ErrorComponentProps) {
  const t = useT("ui");
  const router = useRouter();
  const missing = error instanceof ChunkError;
  const [checking, setChecking] = useState(missing);
  usePageTitle(t("pageError.title"));
  useEffect(() => {
    if (!missing) return;
    let live = true;
    void releaseChanged().then((changed) => {
      if (!live) return;
      if (changed) window.location.reload();
      else setChecking(false);
    });
    return () => {
      live = false;
    };
  }, [missing]);
  if (checking) return <RoutePending />;
  return (
    <Page title={t("pageError.title")} quiet>
      <div role="alert">
        <EmptyState
          icon="alert"
          title={t(missing ? "pageError.offline" : "pageError.title")}
          description={missing ? t("pageError.offlineBody") : t("pageError.body", { message: errorMessage(error) })}
          action={
            <div className="acc-actions">
              <Button variant="primary" onClick={() => void router.invalidate()}>{t("pageError.retry")}</Button>
              <Button onClick={() => window.location.reload()}>{t("pageError.reload")}</Button>
            </div>
          }
        />
      </div>
    </Page>
  );
}

function DialogFailed({ onClose }: { onClose: () => void }) {
  const t = useT("ui");
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={t("pageError.offline")}
      description={t("pageError.dialogBody")}
      footer={<Button variant="primary" onClick={() => window.location.reload()}>{t("pageError.reload")}</Button>}
    />
  );
}

/**
 * Around a dialog that is loaded when it opens: a failure is told in a dialog and never touches the
 * page under it, which may hold unsaved text.
 */
export class DialogBoundary extends Component<{ onClose: () => void; children: ReactNode }, { failed: boolean }> {
  override state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  override render() {
    return this.state.failed ? <DialogFailed onClose={this.props.onClose} /> : this.props.children;
  }
}
