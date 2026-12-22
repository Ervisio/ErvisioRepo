import { useState, type FormEvent, type ReactNode } from "react";
import {
  useForgetTrustedDevice,
  useRenameSession,
  useRenameTrustedDevice,
  useRevokeOtherSessions,
  useRevokeSession,
  useSessions,
  useTrustedDevices,
  type SessionInfo,
  type TrustedDevice,
} from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { relativeTime } from "../../lib/duration.ts";
import { parseUserAgent } from "../../lib/userAgent.ts";
import { Badge, Button, Card, ConfirmDialog, Dialog, DialogClose, Icon, Input } from "../../ui/index.ts";
import { Async, formatDate, useNotify } from "./common.tsx";

/** The browsers signed in to the account and the ones that skip its second factor. */
export function Sessions() {
  return (
    <>
      <SignedIn />
      <Trusted />
    </>
  );
}

/** The server notes the use of a session once a minute. */
const justNow = (iso: string) => Date.now() - Date.parse(iso) < 2 * 60_000;

function SignedIn() {
  const t = useT("account");
  const notify = useNotify();
  const sessions = useSessions();
  const revoke = useRevokeSession();
  const revokeOthers = useRevokeOtherSessions();
  const rename = useRenameSession();
  const describe = useDevice();
  const [asking, setAsking] = useState(false);
  const others = (sessions.data ?? []).some((s) => !s.current);

  const facts = (s: SessionInfo) => [
    s.ip,
    s.current || justNow(s.lastSeenAt) ? t("sessions.now") : t("sessions.active", { when: relativeTime(new Date(s.lastSeenAt)) }),
    t("sessions.since", { date: formatDate(s.createdAt) }),
    s.remembered === false ? t("sessions.temporary") : "",
  ];
  return (
    <Card
      title={t("sessions.title")}
      actions={others && (
        <ConfirmDialog
          open={asking}
          onOpenChange={setAsking}
          trigger={<Button size="sm" variant="danger">{t("sessions.revokeOthers")}</Button>}
          title={t("sessions.revokeOthersTitle")}
          description={t("sessions.revokeOthersBody")}
          confirmLabel={t("sessions.revokeOthers")}
          pending={revokeOthers.isPending}
          onConfirm={() =>
            revokeOthers.mutate(undefined, {
              onSuccess: () => { setAsking(false); notify.ok(t("sessions.revokedOthers")); },
              onError: (e) => { setAsking(false); notify.fail(e); },
            })
          }
        />
      )}
    >
      <p className="ui-note acc-pad">{t("sessions.hint")}</p>
      <Async query={sessions} empty={t("sessions.empty")}>
        {(rows) =>
          // This device first, then the last used.
          [...rows].sort((a, b) => Number(b.current) - Number(a.current)).map((s) => (
            <DeviceRow key={s.id} device={s} facts={facts(s)} rename={(name) => rename.mutateAsync({ id: s.id, name })}>
              {!s.current && (
                <Button
                  size="sm"
                  disabled={revoke.isPending && revoke.variables === s.id}
                  aria-label={t("sessions.revokeFor", { name: describe(s) })}
                  onClick={() => revoke.mutate(s.id, { onSuccess: () => notify.ok(t("sessions.revoked")), onError: notify.fail })}
                >
                  {t("sessions.revoke")}
                </Button>
              )}
            </DeviceRow>
          ))
        }
      </Async>
    </Card>
  );
}

function Trusted() {
  const t = useT("account");
  const notify = useNotify();
  const devices = useTrustedDevices();
  const forget = useForgetTrustedDevice();
  const rename = useRenameTrustedDevice();
  const describe = useDevice();
  const [asking, setAsking] = useState(false);

  const facts = (d: TrustedDevice) => [d.ip, t("trusted.used", { when: relativeTime(new Date(d.lastUsedAt)) }), t("trusted.until", { date: formatDate(d.expiresAt) })];
  return (
    <Card
      title={t("trusted.title")}
      actions={(devices.data?.length ?? 0) > 1 && (
        <ConfirmDialog
          open={asking}
          onOpenChange={setAsking}
          trigger={<Button size="sm" variant="danger">{t("trusted.forgetAll")}</Button>}
          title={t("trusted.forgetAllTitle")}
          description={t("trusted.forgetAllBody")}
          confirmLabel={t("trusted.forgetAll")}
          pending={forget.isPending}
          onConfirm={() =>
            forget.mutate(undefined, {
              onSuccess: () => { setAsking(false); notify.ok(t("trusted.forgotten")); },
              onError: (e) => { setAsking(false); notify.fail(e); },
            })
          }
        />
      )}
    >
      <p className="ui-note acc-pad">{t("trusted.hint")}</p>
      <Async query={devices} empty={t("trusted.empty")}>
        {(rows) =>
          rows.map((d) => (
            <DeviceRow key={d.id} device={d} facts={facts(d)} rename={(name) => rename.mutateAsync({ id: d.id, name })}>
              <Button
                size="sm"
                disabled={forget.isPending}
                aria-label={t("trusted.forgetFor", { name: describe(d) })}
                onClick={() => forget.mutate(d.id, { onSuccess: () => notify.ok(t("trusted.forgotten")), onError: notify.fail })}
              >
                {t("trusted.forget")}
              </Button>
            </DeviceRow>
          ))
        }
      </Async>
    </Card>
  );
}

type Device = { name?: string; userAgent: string; current: boolean };

/** "Chrome on Windows", or the name the user gave to the device. */
function useDevice(): (d: Device, given?: boolean) => string {
  const t = useT("account");
  return (d, given = true) => {
    if (given && d.name) return d.name;
    const { browser, system, program } = parseUserAgent(d.userAgent);
    if (browser && system) return t("device.on", { browser, system });
    return browser ?? system ?? program ?? t("device.unknown");
  };
}

function DeviceRow({ device, facts, rename, children }: { device: Device; facts: string[]; rename: (name: string) => Promise<void>; children: ReactNode }) {
  const t = useT("account");
  const describe = useDevice();
  const detected = describe(device, false);
  return (
    <div className="ui-row acc-wrap acc-device">
      <Icon name={parseUserAgent(device.userAgent).icon} />
      <div className="acc-grow">
        <div className="acc-title">
          <span title={device.userAgent}>{describe(device)}</span>
          {device.current && <Badge tone="ok">{t("device.current")}</Badge>}
        </div>
        <div className="ui-note">{[device.name ? detected : "", ...facts].filter(Boolean).join(" · ")}</div>
      </div>
      <Rename current={device.name ?? ""} detected={detected} label={describe(device)} save={rename} />
      {children}
    </div>
  );
}

function Rename({ current, detected, label, save }: { current: string; detected: string; label: string; save: (name: string) => Promise<void> }) {
  const t = useT("account");
  const notify = useNotify();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState(current);
  const [busy, setBusy] = useState(false);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    try {
      await save(name.trim());
      setOpen(false);
      notify.ok(t("device.renamed"));
    } catch (err) {
      notify.fail(err);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => { setOpen(o); if (o) setName(current); }}
      trigger={<Button size="sm" variant="ghost" icon="edit" aria-label={t("device.renameFor", { name: label })} title={t("device.rename")} />}
      title={t("device.renameTitle")}
    >
      <form className="acc-form" onSubmit={(e) => void submit(e)}>
        <Input label={t("device.name")} autoFocus maxLength={64} value={name} onChange={(e) => setName(e.target.value)} hint={t("device.nameHint", { name: detected })} />
        <div className="acc-actions">
          <DialogClose asChild><Button>{t("cancel")}</Button></DialogClose>
          <Button variant="primary" type="submit" disabled={busy}>{t("device.save")}</Button>
        </div>
      </form>
    </Dialog>
  );
}
