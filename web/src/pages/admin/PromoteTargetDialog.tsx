import { useState } from "react";
import { ApiError } from "../../api/http.ts";
import { usePromoteStorageTarget } from "../../api/useStorage.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";

const STEPS = ["restart", "manifests", "move", "readable", "oldPrimary", "cache"] as const;

function PromoteForm({ target, policies, onDone }: { target: string; policies: string[]; onDone: () => void }) {
  const t = useT("admin");
  const tu = useT("ui");
  const notify = useNotify();
  const promote = usePromoteStorageTarget();
  const [picked, setPicked] = useState<string[]>(policies);
  const toggle = (name: string, on: boolean) => setPicked((p) => (on ? [...p, name] : p.filter((n) => n !== name)));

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
      <fieldset className="acc-scopes">
        <legend>{t("storage.promote.policies")}</legend>
        {policies.map((name) => (
          <label key={name} className="acc-check">
            <input type="checkbox" checked={picked.includes(name)} onChange={(e) => toggle(name, e.target.checked)} />
            {name}
          </label>
        ))}
      </fieldset>
      <ul className="as-steps ui-note">
        {STEPS.map((k) => <li key={k}>{t(`storage.promote.step.${k}`)}</li>)}
      </ul>
      {messages.length > 0 && (
        <div role="alert">{messages.map((m) => <p key={m} className="adm-err">{m}</p>)}</div>
      )}
      <div className="ui-dialog-foot">
        <DialogClose asChild><Button variant="ghost" type="button">{tu("dialog.cancel")}</Button></DialogClose>
        <Button type="submit" variant="primary" disabled={promote.isPending || picked.length === 0}>{t("storage.promote.confirm")}</Button>
      </div>
    </form>
  );
}

/** Confirms making a replica the primary of the chosen data types; the objects move in the background after a restart. */
export function PromoteTargetDialog({ target, policies, open, onOpenChange }: {
  target: string;
  /** Data types that hold the target as a replica. */
  policies: string[];
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const t = useT("admin");
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("storage.promote.title", { name: target })}
      description={t("storage.promote.hint", { name: target })}
    >
      {open && <PromoteForm target={target} policies={policies} onDone={() => onOpenChange(false)} />}
    </Dialog>
  );
}
