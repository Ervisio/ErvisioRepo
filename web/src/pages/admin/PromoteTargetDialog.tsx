import { useState } from "react";
import { ApiError } from "../../api/http.ts";
import { usePromoteStorageTarget, useStorageConfig } from "../../api/useStorage.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose, Select } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";

const STEPS = ["restart", "manifests", "move", "readable", "oldPrimary", "cache"] as const;

function PromoteForm({ targets, policies, onDone }: { targets: string[]; policies: string[]; onDone: () => void }) {
  const t = useT("admin");
  const tu = useT("ui");
  const notify = useNotify();
  const promote = usePromoteStorageTarget();
  const config = useStorageConfig().data;
  const [target, setTarget] = useState(targets[0] ?? "");
  const [picked, setPicked] = useState<string[]>(policies);
  const toggle = (name: string, on: boolean) => setPicked((p) => (on ? [...p, name] : p.filter((n) => n !== name)));
  const kinds = new Map((config?.targets ?? []).map((x) => [x.name, x.kind]));
  const primaries = new Map((config?.policies ?? []).map((p) => [p.name, p.primary]));

  const problems = promote.error instanceof ApiError ? (promote.error.errors ?? []) : [];
  const messages = [
    ...problems.map((p) => p.msg),
    ...(promote.error && !(promote.error instanceof ApiError && promote.error.errors?.length) ? [promote.error.message] : []),
  ];

  return (
    <form
      className="acc-form"
      onSubmit={(e) => {
        e.preventDefault();
        promote.mutate(
          { target, policies: policies.filter((n) => picked.includes(n)) },
          { onSuccess: () => { notify.ok(t("storage.promote.done")); onDone(); } },
        );
      }}
    >
      {targets.length > 1 && (
        <Select
          label={t("storage.promote.target")}
          value={target}
          onValueChange={setTarget}
          options={targets.map((n) => ({ value: n, label: kinds.has(n) ? `${n} (${kinds.get(n)})` : n }))}
        />
      )}
      <fieldset className="as-pick">
        <legend>{t("storage.promote.policies")}</legend>
        {policies.map((name) => {
          const old = primaries.get(name);
          return (
            <label key={name} className="acc-check">
              <input type="checkbox" checked={picked.includes(name)} onChange={(e) => toggle(name, e.target.checked)} />
              <span>
                <b className="ui-mono">{name}</b>
                {old && picked.includes(name) && (
                  <span className="ui-note"> {t(kinds.get(old) === "local" ? "storage.promote.old.local" : "storage.promote.old.remote", { primary: old })}</span>
                )}
              </span>
            </label>
          );
        })}
      </fieldset>
      <ul className="as-steps ui-note">
        {STEPS.map((k) => <li key={k}>{t(`storage.promote.step.${k}`)}</li>)}
      </ul>
      {messages.length > 0 && (
        <div role="alert">{messages.map((m) => <p key={m} className="adm-err">{m}</p>)}</div>
      )}
      <div className="ui-dialog-foot">
        <DialogClose asChild><Button variant="ghost" type="button">{tu("dialog.cancel")}</Button></DialogClose>
        <Button type="submit" variant="primary" disabled={promote.isPending || picked.length === 0 || target === ""}>{t("storage.promote.confirm")}</Button>
      </div>
    </form>
  );
}

/**
 * Confirms making a replica the primary of the chosen data types; the objects
 * move in the background after a restart. With one target it is fixed (from
 * the target list); with several (the replicas of one data type) the admin
 * picks one.
 */
export function PromoteTargetDialog({ targets, policies, open, onOpenChange }: {
  targets: string[];
  /** Data types that hold the target as a replica. */
  policies: string[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT("admin");
  const fixed = targets.length === 1 ? targets[0] : undefined;
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={fixed ? t("storage.promote.title", { name: fixed }) : t("storage.promote.titlePolicy", { policy: policies.join(", ") })}
      description={fixed ? t("storage.promote.hint", { name: fixed }) : t("storage.promote.hintPolicy")}
    >
      {open && <PromoteForm targets={targets} policies={policies} onDone={() => onOpenChange(false)} />}
    </Dialog>
  );
}
