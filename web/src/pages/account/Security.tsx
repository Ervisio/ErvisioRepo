import { useQueryClient } from "@tanstack/react-query";
import { useState, type FormEvent } from "react";
import {
  passkeyDelete,
  passkeyRegisterBegin,
  passkeyRegisterFinish,
  regenerateRecoveryCodes,
  totpBegin,
  totpConfirm,
  totpDisable,
  useSecurity,
  type SecurityStatus,
  type TotpSetup,
} from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { createCredential, webauthnSupported, type CreationOptionsJSON } from "../../lib/webauthn.ts";
import { Badge, Button, Card, ConfirmDialog, Input } from "../../ui/index.ts";
import { formatDate, Secret, useNotify } from "./common.tsx";
import { QrCode } from "./QrCode.tsx";

function RecoveryCodes({ codes }: { codes: string[] }) {
  const t = useT("account");
  return (
    <div className="acc-block" role="status">
      <p className="ui-note">{t("recovery.once")}</p>
      <Secret label={t("recovery.codes")} value={codes.join("\n")} multiline />
    </div>
  );
}

/** Runs one change at a time and shows its error; the caller finds it again in `busy`. */
function useChange(): { busy: boolean; run: (action: () => Promise<void>) => Promise<void> } {
  const t = useT("account");
  const notify = useNotify();
  const [busy, setBusy] = useState(false);
  return {
    busy,
    run: async (action) => {
      setBusy(true);
      try {
        await action();
      } catch (e) {
        if (e instanceof DOMException) notify.ok(t("passkeys.cancelled"));
        else notify.fail(e);
      } finally {
        setBusy(false);
      }
    },
  };
}

function Totp({ status, refresh }: { status: SecurityStatus; refresh: () => Promise<unknown> }) {
  const t = useT("account");
  const notify = useNotify();
  const [setup, setSetup] = useState<TotpSetup>();
  const [code, setCode] = useState("");
  const [codes, setCodes] = useState<string[]>();
  const [asking, setAsking] = useState<"disable" | "regenerate">();
  const { busy, run } = useChange();

  const confirm = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      const res = await totpConfirm(code.trim());
      setSetup(undefined);
      setCodes(res.codes);
      notify.ok(t("totp.enabled"));
      await refresh();
    });
  };
  const begin = () =>
    void run(async () => {
      setSetup(await totpBegin());
      setCode("");
    });
  const disable = () =>
    void run(async () => {
      setAsking(undefined);
      await totpDisable();
      setCodes(undefined);
      notify.ok(t("totp.disabled"));
      await refresh();
    });
  const regenerate = () =>
    void run(async () => {
      setAsking(undefined);
      setCodes((await regenerateRecoveryCodes()).codes);
      await refresh();
    });

  return (
    <Card
      title={t("totp.title")}
      actions={
        setup ? undefined : status.totp ? (
          <ConfirmDialog
            open={asking === "disable"}
            onOpenChange={(o) => setAsking(o ? "disable" : undefined)}
            trigger={<Button size="sm" variant="danger" disabled={busy}>{t("totp.disable")}</Button>}
            title={t("totp.disableTitle")}
            description={t("totp.disableBody")}
            confirmLabel={t("totp.disable")}
            onConfirm={disable}
          />
        ) : (
          <Button size="sm" variant="primary" disabled={busy} onClick={begin}>{t("totp.enable")}</Button>
        )
      }
    >
      <div className="acc-block">
        <p className="ui-inline">
          <Badge tone={status.totp ? "ok" : "neutral"}>{status.totp ? t("totp.on") : t("totp.off")}</Badge>
          {status.required && !status.totp && <Badge tone="warn">{t("totp.required")}</Badge>}
          <span>{t("totp.hint")}</span>
        </p>
        {setup && (
          <form className="acc-setup" onSubmit={confirm}>
            <QrCode value={setup.uri} label={t("totp.qr")} />
            <div className="acc-form">
              <p className="ui-note">{t("totp.scan")}</p>
              <Secret label={t("totp.secret")} value={setup.secret} />
              <Input label={t("totp.code")} mono required inputMode="numeric" autoComplete="one-time-code" maxLength={8} value={code} onChange={(e) => setCode(e.target.value)} />
              <div className="acc-actions">
                <Button onClick={() => setSetup(undefined)}>{t("cancel")}</Button>
                <Button variant="primary" type="submit" disabled={busy}>{t("totp.confirm")}</Button>
              </div>
            </div>
          </form>
        )}
        {codes && <RecoveryCodes codes={codes} />}
        {(status.totp || status.passkeys.length > 0) && !codes && (
          <p className="ui-inline">
            <span>{t("recovery.left", { count: status.recoveryCodesLeft })}</span>
            <ConfirmDialog
              open={asking === "regenerate"}
              onOpenChange={(o) => setAsking(o ? "regenerate" : undefined)}
              trigger={<Button size="sm" disabled={busy}>{t("recovery.regenerate")}</Button>}
              title={t("recovery.regenerateTitle")}
              description={t("recovery.regenerateBody")}
              confirmLabel={t("recovery.regenerate")}
              onConfirm={regenerate}
            />
          </p>
        )}
      </div>
    </Card>
  );
}

function Passkeys({ status, refresh }: { status: SecurityStatus; refresh: () => Promise<unknown> }) {
  const t = useT("account");
  const notify = useNotify();
  const [name, setName] = useState("");
  const [removing, setRemoving] = useState<string>();
  const { busy, run } = useChange();

  function add(e: FormEvent) {
    e.preventDefault();
    const label = name.trim();
    void run(async () => {
      const { challenge, options } = await passkeyRegisterBegin();
      const credential = await createCredential((options as { publicKey: CreationOptionsJSON }).publicKey);
      await passkeyRegisterFinish({ challenge, name: label, credential });
      setName("");
      notify.ok(t("passkeys.added"));
      await refresh();
    });
  }

  const remove = (id: string) =>
    void run(async () => {
      setRemoving(undefined);
      await passkeyDelete(id);
      notify.ok(t("passkeys.removed"));
      await refresh();
    });

  return (
    <Card title={t("passkeys.title")}>
      {status.passkeys.length === 0 ? (
        <p className="ui-note acc-pad">{t("passkeys.empty")}</p>
      ) : (
        status.passkeys.map((p) => (
          <div key={p.id} className="ui-row">
            <span className="acc-grow">{p.name}</span>
            <span className="ui-note">{p.lastUsedAt ? t("passkeys.lastUsed", { date: formatDate(p.lastUsedAt) }) : t("passkeys.never")}</span>
            <ConfirmDialog
              open={removing === p.id}
              onOpenChange={(o) => setRemoving(o ? p.id : undefined)}
              trigger={<Button size="sm" variant="ghost" disabled={busy} aria-label={t("passkeys.remove", { name: p.name })}>{t("remove")}</Button>}
              title={t("passkeys.remove", { name: p.name })}
              description={t("passkeys.removeBody")}
              confirmLabel={t("remove")}
              onConfirm={() => remove(p.id)}
            />
          </div>
        ))
      )}
      {!status.webauthnAvailable ? (
        <p className="ui-note acc-pad">{t("passkeys.disabled")}</p>
      ) : webauthnSupported() ? (
        <form className="acc-inline" onSubmit={add}>
          <Input label={t("passkeys.name")} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
          <Button type="submit" icon="plus" disabled={busy}>{t("passkeys.add")}</Button>
        </form>
      ) : (
        <p className="ui-note acc-pad">{t("passkeys.unsupported")}</p>
      )}
    </Card>
  );
}

export function Security() {
  const t = useT("account");
  const qc = useQueryClient();
  const security = useSecurity();
  // Every change of the second factors also forgets the trusted devices.
  const refresh = () => Promise.all([qc.invalidateQueries({ queryKey: ["user", "security"] }), qc.invalidateQueries({ queryKey: ["user", "trusted-devices"] })]);

  if (security.isPending) return <p role="status" className="ui-note acc-pad">…</p>;
  if (security.isError) return <p role="alert" className="ui-note acc-pad">{t("error.load")}: {security.error.message}</p>;
  return (
    <>
      <Totp status={security.data} refresh={refresh} />
      <Passkeys status={security.data} refresh={refresh} />
    </>
  );
}
