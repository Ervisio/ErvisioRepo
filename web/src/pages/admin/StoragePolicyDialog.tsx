import { useState } from "react";
import { usePutStoragePolicy, type StoragePolicyConfig, type StorageTargetConfig } from "../../api/useStorage.ts";
import { ApiError } from "../../api/http.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose, Input, Select } from "../../ui/index.ts";

/** Radix Select rejects an empty item value, so the automatic cache has a stand-in. */
const AUTO_CACHE = "__auto__";
/** Cache value that disables the cache of a data type. */
const NO_CACHE = "none";
const DAY = 86400;

/** What the note under the primary says: why it is locked, or how to change it. */
function primaryNote(policy: StoragePolicyConfig): string {
  const moving = (policy.draining ?? []).length > 0;
  if (!policy.primaryLocked) return "storage.policy.primary.free";
  if (policy.primary !== policy.runningPrimary) return moving ? "storage.policy.primary.promoted" : "storage.policy.primary.undo";
  return moving ? "storage.policy.primary.moving" : "storage.policy.primary.locked";
}

function PolicyForm({ policy, targets, onSaved, onClose, onPromote }: {
  policy: StoragePolicyConfig;
  targets: StorageTargetConfig[];
  onSaved: () => void;
  onClose: () => void;
  onPromote: (policy: StoragePolicyConfig) => void;
}) {
  const t = useT("admin");
  const tu = useT("ui");
  const [primary, setPrimary] = useState(policy.primary);
  const [replicas, setReplicas] = useState<string[]>(policy.replicas);
  const [cache, setCache] = useState(policy.cache || AUTO_CACHE);
  const [ttl, setTtl] = useState(policy.cacheTtlOverrideSeconds > 0 ? String(Math.round(policy.cacheTtlOverrideSeconds / DAY)) : "");
  const ttlDays = ttl.trim() === "" ? 0 : Number(ttl);
  const ttlValid = Number.isInteger(ttlDays) && ttlDays >= 0 && ttlDays <= 3650;
  const put = usePutStoragePolicy();

  const problems = put.error instanceof ApiError ? (put.error.errors ?? []) : [];
  const fieldMsg = (prefix: string) => problems.find((p) => p.path.startsWith(prefix))?.msg;
  const cacheMsg = problems.find((p) => p.path === "cache")?.msg;
  const general = [
    ...problems.filter((p) => !["primary", "replicas", "cache", "cacheTtl"].some((k) => p.path.startsWith(k))).map((p) => p.msg),
    ...(put.error && !(put.error instanceof ApiError && put.error.errors?.length) ? [put.error.message] : []),
  ];

  const label = (x: StorageTargetConfig) => `${x.name} (${x.kind})`;
  // With objects stored, only the primary the server runs with is allowed: the pending one can always be undone.
  const primaryOptions = targets
    .filter((x) => !policy.primaryLocked || x.name === policy.runningPrimary || x.name === policy.primary)
    .map((x) => ({ value: x.name, label: label(x) }));
  const cacheOptions = [
    { value: AUTO_CACHE, label: t("storage.policy.cache.auto") },
    { value: NO_CACHE, label: t("storage.policy.cache.none") },
    ...targets.filter((x) => x.kind === "local").map((x) => ({ value: x.name, label: label(x) })),
  ];
  const replicaChoices = targets.filter((x) => x.name !== primary);
  const note = primaryNote(policy);
  // Promotion moves the objects of a locked primary to one of the saved replicas.
  const canPromote = note === "storage.policy.primary.locked";
  const toggle = (name: string, on: boolean) => setReplicas((r) => (on ? [...r.filter((n) => n !== name), name] : r.filter((n) => n !== name)));

  return (
    <form
      className="acc-form"
      onSubmit={(e) => {
        e.preventDefault();
        put.mutate(
          {
            policy: policy.name,
            input: {
              primary,
              replicas: replicas.filter((n) => n !== primary),
              cache: cache === AUTO_CACHE ? undefined : cache,
              cacheTtlSeconds: ttlDays * DAY,
            },
          },
          { onSuccess: onSaved },
        );
      }}
    >
      <div className="ui-field">
        <Select label={t("storage.primary")} value={primary} onValueChange={setPrimary} options={primaryOptions} disabled={policy.primaryLocked && policy.primary === policy.runningPrimary} />
        <p className={fieldMsg("primary") ? "ui-note adm-err" : "ui-note"} role={fieldMsg("primary") ? "alert" : undefined}>
          {fieldMsg("primary") ?? t(note, { objects: policy.objects, primary: policy.runningPrimary, next: policy.primary })}
        </p>
        {canPromote && (
          <div className="acc-inline">
            <Button size="sm" type="button" icon="layers" disabled={policy.replicas.length === 0} onClick={() => onPromote(policy)}>
              {t("storage.policy.promote")}
            </Button>
            {policy.replicas.length === 0 && <span className="ui-note">{t("storage.policy.promote.noReplica")}</span>}
          </div>
        )}
      </div>
      <fieldset className="acc-scopes">
        <legend>{t("storage.replicas")}</legend>
        {replicaChoices.length === 0 && <p className="ui-note">{t("storage.policy.replicas.none")}</p>}
        {replicaChoices.map((x) => (
          <label key={x.name} className="acc-check">
            <input type="checkbox" checked={replicas.includes(x.name)} onChange={(e) => toggle(x.name, e.target.checked)} />
            {label(x)}
          </label>
        ))}
      </fieldset>
      <p className={fieldMsg("replicas") ? "ui-note adm-err" : "ui-note"} role={fieldMsg("replicas") ? "alert" : undefined}>
        {fieldMsg("replicas") ?? t("storage.policy.replicas.hint")}
      </p>
      <div className="ui-field">
        <Select label={t("storage.cache")} value={cache} onValueChange={setCache} options={cacheOptions} />
        <p className={cacheMsg ? "ui-note adm-err" : "ui-note"} role={cacheMsg ? "alert" : undefined}>
          {cacheMsg ?? t("storage.policy.cache.hint")}
        </p>
      </div>
      <Input
        label={t("storage.policy.ttl")}
        type="number"
        inputMode="numeric"
        min={0}
        max={3650}
        placeholder={t("storage.hot.ttl.default")}
        disabled={cache === NO_CACHE}
        value={ttl}
        error={fieldMsg("cacheTtl") ?? (ttlValid ? undefined : t("storage.hot.ttl.invalid"))}
        hint={t("storage.policy.ttl.hint", { days: Math.round(policy.cacheTtlSeconds / DAY) })}
        onChange={(e) => setTtl(e.target.value)}
      />
      {general.length > 0 && (
        <div role="alert">{general.map((m) => <p key={m} className="adm-err">{m}</p>)}</div>
      )}
      <div className="ui-dialog-foot">
        <DialogClose asChild><Button variant="ghost" onClick={onClose}>{tu("dialog.cancel")}</Button></DialogClose>
        <Button type="submit" variant="primary" disabled={put.isPending || !ttlValid}>{t("storage.target.save")}</Button>
      </div>
    </form>
  );
}

/**
 * Edit where one data type lives: primary (directly only while empty, by
 * promoting a replica otherwise), replicas and cache.
 */
export function StoragePolicyDialog({ policy, targets, onOpenChange, onSaved, onPromote }: {
  policy: StoragePolicyConfig | undefined;
  targets: StorageTargetConfig[];
  onOpenChange: (open: boolean) => void;
  onSaved: () => void;
  /** Opens the promotion of one of the policy's replicas. */
  onPromote: (policy: StoragePolicyConfig) => void;
}) {
  const t = useT("admin");
  return (
    <Dialog
      open={policy !== undefined}
      onOpenChange={onOpenChange}
      title={t("storage.policy.edit", { policy: policy?.name ?? "" })}
      description={t("storage.policy.edit.hint")}
    >
      {policy && <PolicyForm key={policy.name} policy={policy} targets={targets} onSaved={onSaved} onClose={() => onOpenChange(false)} onPromote={onPromote} />}
    </Dialog>
  );
}
