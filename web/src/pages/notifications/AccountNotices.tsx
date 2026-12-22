import { Link } from "@tanstack/react-router";
import { useEffect } from "react";
import { useAccountNotices, useReadAccountNotices, useRenewToken } from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { relativeTime } from "../../lib/duration.ts";
import { Button, Icon } from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";

/** What the account needs attention for, above the inbox: access tokens about to expire, until they are renewed. */
export function AccountNotices() {
  const t = useT("notifications");
  const ta = useT("account");
  const notify = useNotify();
  const notices = useAccountNotices().data ?? [];
  const { mutate: read } = useReadAccountNotices();
  const renew = useRenewToken();
  const unread = notices.some((n) => n.unread);

  // Seen here: the bell goes quiet, the notice stays as long as it matters.
  useEffect(() => {
    if (unread) read();
  }, [unread, read]);

  if (notices.length === 0) return null;
  return (
    <section className="nt-own" aria-label={t("notice.title")}>
      {notices.map(({ id, token }) => (
        <div key={id} className="nt-own-i">
          <Icon name="clock" />
          <div>
            <p title={formatDate(token.expiresAt)}>{t("notice.token", { name: token.name, when: relativeTime(new Date(token.expiresAt)) })}</p>
            <div className="acc-actions">
              <Button
                size="sm"
                variant="primary"
                disabled={renew.isPending && renew.variables === token.id}
                onClick={() => renew.mutate(token.id, { onSuccess: (n) => notify.ok(ta("tokens.renewed", { date: formatDate(n.expiresAt) })), onError: notify.fail })}
              >
                {ta("tokens.renew")}
              </Button>
              <Link to="/settings" search={{ section: "tokens" }} className="ui-btn ui-btn-ghost ui-btn-sm">{t("notice.tokens")}</Link>
            </div>
          </div>
        </div>
      ))}
    </section>
  );
}
