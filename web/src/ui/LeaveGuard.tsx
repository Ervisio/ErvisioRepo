import { useBlocker } from "@tanstack/react-router";
import { useT } from "../i18n/useT.ts";
import { Button } from "./Button.tsx";
import { Dialog } from "./Dialog.tsx";

/**
 * Asks before the page is left (a link, a key, the browser) while `pending` finds something typed and not saved.
 * What the page does by itself, after a save or a cancel, navigates with `ignoreBlocker`.
 */
export function LeaveGuard({ pending }: { pending: () => boolean }) {
  const t = useT("ui");
  const blocker = useBlocker({
    // A link inside the page (an anchor, a comment) leaves everything where it is.
    shouldBlockFn: ({ current, next }) => pending() && (current.pathname !== next.pathname || JSON.stringify(current.search) !== JSON.stringify(next.search)),
    enableBeforeUnload: pending,
    withResolver: true,
  });
  return (
    <Dialog
      open={blocker.status === "blocked"}
      onOpenChange={(o) => { if (!o) blocker.reset?.(); }}
      title={t("settings.leave.title")}
      description={t("settings.leave.description")}
      footer={
        <>
          <Button variant="ghost" onClick={() => blocker.reset?.()}>{t("settings.leave.stay")}</Button>
          <Button variant="danger" onClick={() => blocker.proceed?.()}>{t("settings.leave.go")}</Button>
        </>
      }
    />
  );
}
