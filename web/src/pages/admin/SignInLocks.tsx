import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { useAdminSignIn, useInstanceSettings, useUnlockSignIn, useUpdateInstanceSettings, type SignInLock } from "../../api/admin.ts";
import { useT } from "../../i18n/useT.ts";
import { formatSeconds } from "../../lib/duration.ts";
import { Badge, Button, Icon, SettingsSection, Table, TableBody, TableHead, Td, Th, Tr } from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";

function useNow(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(id);
  }, []);
  return now;
}

/** "Chrome, Windows" for a browser, the program as it calls itself otherwise. */
function clientName(agent: string): string {
  if (!agent.startsWith("Mozilla/")) return agent;
  const browser = [["Edg/", "Edge"], ["OPR/", "Opera"], ["Firefox/", "Firefox"], ["Chrome/", "Chrome"], ["Safari/", "Safari"]].find(([k]) => k && agent.includes(k))?.[1];
  const system = [["Android", "Android"], ["iPhone", "iOS"], ["iPad", "iOS"], ["Windows", "Windows"], ["Mac OS", "macOS"], ["Linux", "Linux"]].find(([k]) => k && agent.includes(k))?.[1];
  return [browser, system].filter(Boolean).join(", ") || agent;
}

/** Accounts and addresses that wait after repeated failures, with what failed last and a button to let them in. */
export function SignInLocks() {
  const t = useT("admin");
  const notify = useNotify();
  const query = useAdminSignIn(true);
  const unlock = useUnlockSignIn();
  const now = useNow();
  const data = query.data;
  if (data?.enabled === false && data.total === 0) return null;

  const remove = (l: SignInLock) =>
    unlock.mutate(l.id, { onSuccess: () => notify.ok(t("locks.unlocked")), onError: notify.fail });
  return (
    <SettingsSection title={t("locks.title")} description={t("locks.hint")}>
      {query.isError && <p className="ui-note adm-err" role="alert">{query.error.message}</p>}
      {data && data.locks.length === 0 && <p className="ui-note">{t("locks.none")}</p>}
      {data && data.locks.length > 0 && (
        <Table aria-label={t("locks.title")} className="adm-locks">
          <TableHead>
            <Tr><Th>{t("locks.who")}</Th><Th>{t("locks.channel")}</Th><Th>{t("locks.last")}</Th><Th>{t("locks.wait")}</Th><Th><span className="sr-only">{t("locks.unlock")}</span></Th></Tr>
          </TableHead>
          <TableBody>
            {data.locks.map((l) => <LockRow key={l.id} lock={l} now={now} pending={unlock.isPending && unlock.variables === l.id} onUnlock={() => remove(l)} />)}
          </TableBody>
        </Table>
      )}
      {data && data.total > data.locks.length && <p className="ui-note">{t("locks.more", { count: data.total - data.locks.length })}</p>}
    </SettingsSection>
  );
}

function LockRow({ lock, now, pending, onUnlock }: { lock: SignInLock; now: number; pending: boolean; onUnlock: () => void }) {
  const t = useT("admin");
  const left = Math.ceil((Date.parse(lock.until) - now) / 1000);
  const where = lock.kind === "account_all" ? t("locks.everywhere") : lock.address;
  return (
    <Tr>
      <Td>
        <span className="adm-lk">
          {lock.kind === "address" ? (
            <b className="ui-mono">{lock.address}</b>
          ) : (
            <b>{lock.username ? <Link to="/admin/users/$login" params={{ login: lock.username }}>{lock.username}</Link> : t("locks.unknownAccount", { name: lock.name ?? "" })}</b>
          )}
          {lock.kind !== "address" && where && <small className="ui-mono">{where}</small>}
        </span>
      </Td>
      <Td><Badge>{t(`locks.channel.${lock.channel}`)}</Badge></Td>
      <Td>
        <span className="adm-lk">
          <span>{t(`locks.reason.${lock.reason}`)}{lock.kind === "address" && lock.name ? <> <span className="ui-mono">{lock.name}</span></> : null}</span>
          <small title={lock.agent}>{t("locks.count", { count: lock.failures })} · {formatDate(lock.lastFailure)}{lock.agent ? ` · ${clientName(lock.agent)}` : ""}</small>
        </span>
      </Td>
      <Td>{left > 0 ? formatSeconds(left) : <span className="ui-note">{t("locks.ready")}</span>}</Td>
      <Td><Button size="sm" disabled={pending} onClick={onUnlock}>{t("locks.unlock")}</Button></Td>
    </Tr>
  );
}

/**
 * Warning of the whole administration area: a proxy on a private address forwards the address of its
 * visitors and the server does not trust it, so everybody shares one set of sign-in limits.
 */
export function ProxyWarning() {
  const t = useT("admin");
  const notify = useNotify();
  const proxy = useAdminSignIn().data?.untrustedProxy;
  const setting = useInstanceSettings().data?.settings.find((s) => s.key === "server.trusted_proxies");
  const update = useUpdateInstanceSettings();
  if (!proxy || !setting) return null;
  const trusted = Array.isArray(setting.value) ? setting.value.map(String) : [];
  const added = trusted.includes(proxy.suggested);
  return (
    <div className="adm-notice" role="status">
      <Icon name="alert" />
      <div>
        <b>{t("proxy.title")}</b>
        <p className="ui-note">{t("proxy.body", { peer: proxy.peer })}</p>
        <p className="ui-note">
          {added ? t("proxy.restart") : setting.locked ? t("proxy.locked", { cidr: proxy.suggested }) : t("proxy.check")}
        </p>
        {!added && !setting.locked && (
          <Button
            size="sm"
            disabled={update.isPending}
            onClick={() => update.mutate({ "server.trusted_proxies": [...trusted, proxy.suggested] }, { onSuccess: () => notify.ok(t("proxy.done")), onError: notify.fail })}
          >
            {t("proxy.trust", { cidr: proxy.suggested })}
          </Button>
        )}
      </div>
    </div>
  );
}
