import { useQuery } from "@tanstack/react-query";
import { useEffect, useState, type FormEvent } from "react";
import { request } from "../../api/http.ts";
import { useMyOrgs, useSession } from "../../api/identity.ts";
import { qs } from "../../api/code.ts";
import { useCreateCredential, useRemoteCredentials, type Import, type ImportProgress, type RemoteCredential, type RemoteCredentialCreate, type RemoteProvider } from "../../api/imports.ts";
import type { GitHubConnection } from "../../api/settings.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose, Input, Select, SettingRow, type BadgeTone } from "../../ui/index.ts";
import { Secret, useNotify } from "../account/common.tsx";

export const statusTone: Record<string, BadgeTone> = { ok: "ok", done: "ok", pending: "warn", running: "info", diverged: "warn", error: "err", cancelled: "neutral" };
export const providers: RemoteProvider[] = ["git", "github", "gitlab", "gitea", "sourceforge"];

/** Live progress of a running import, only while it belongs to the step the import is on. */
export function progressOf(imp: Import): ImportProgress | undefined {
  const p = imp.progress;
  const live = imp.status === "pending" || imp.status === "running";
  return live && p && p.step === imp.step ? p : undefined;
}

/** Whole percent (0 to 100, rounded down) of the current phase, from bytes when known, else from the items; undefined when there is no total. */
export function progressPercent(p: ImportProgress | undefined): number | undefined {
  if (!p) return undefined;
  const [done, total] = p.bytesTotal && p.bytesTotal > 0 ? [p.bytesDone ?? 0, p.bytesTotal] : [p.done, p.total ?? 0];
  if (total <= 0) return undefined;
  return Math.min(100, Math.max(0, Math.floor((done / total) * 100)));
}

/** Host and transport of a Git URL (https://host/…, ssh://host/… or git@host:path); undefined when it is not one. */
export function parseRemote(raw: string): { host: string; ssh: boolean } | undefined {
  const s = raw.trim();
  const scheme = /^([a-z][a-z0-9+.-]*):\/\/(?:[^@/]*@)?(\[[^\]]+\]|[^/:?#]+)/i.exec(s);
  if (scheme) {
    const proto = scheme[1]?.toLowerCase() ?? "";
    return { host: (scheme[2] ?? "").replace(/^\[|\]$/g, "").toLowerCase(), ssh: proto === "ssh" || proto === "git+ssh" };
  }
  const scp = /^(?:[^@\s/]+@)?([^:\s/]+):(?!\/\/).+/.exec(s);
  if (scp && s.includes("@")) return { host: (scp[1] ?? "").toLowerCase(), ssh: true };
  return undefined;
}

/** The URL without scheme, user and ".git", for display. */
export const shortUrl = (url: string) =>
  url
    .trim()
    .replace(/^[a-z][a-z0-9+.-]*:\/\//i, "")
    .replace(/^[^@/]+@/, "")
    .replace(/\.git$/, "");

/** Web page of an https Git URL; ssh URLs have none we can be sure of. */
export function webUrl(url: string): string | undefined {
  return /^https?:\/\//i.test(url) ? url.replace(/\.git$/, "") : undefined;
}

/** A remote URL as a link to its web page when it has one. */
export function RemoteUrl({ url, href: given }: { url: string; href?: string | undefined }) {
  const href = given ?? webUrl(url);
  const text = shortUrl(url);
  return href ? (
    <a className="ui-mono im-url" href={href} target="_blank" rel="noreferrer">
      {text}
    </a>
  ) : (
    <span className="ui-mono">{text}</span>
  );
}

/** Value after a pause in typing. */
export function useDebounced<T>(value: T, ms: number): T {
  const [v, setV] = useState(value);
  useEffect(() => {
    const id = window.setTimeout(() => setV(value), ms);
    return () => window.clearTimeout(id);
  }, [value, ms]);
  return v;
}

/** Minutes between two automatic runs, within the bounds of the API. */
export const clampInterval = (n: number) => Math.min(10080, Math.max(10, Math.round(n) || 10));

/** Interval of an automatic sync, in minutes (clamped when saved). */
export function IntervalRow({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  const t = useT("imports");
  return (
    <SettingRow label={t("interval")} description={t("intervalHint")}>
      <Input label={t("interval")} hideLabel type="number" min={10} max={10080} value={value ? String(value) : ""} onChange={(e) => onChange(Number(e.target.value))} />
    </SettingRow>
  );
}

/** The user and the organizations the caller manages: who can own a credential. */
export function useManagedOwners(): string[] {
  const me = useSession().data?.username ?? "";
  const orgs = useMyOrgs().data ?? [];
  return [me, ...orgs.filter((o) => o.role === "owner" || o.role === "admin").map((o) => o.name)].filter(Boolean);
}

/* ---------- Credential choice ---------- */

/** How a remote is reached: a saved credential, a GitHub connection, or nothing (public). */
export type RemoteAuth = { credentialId?: string; githubConnectionId?: string };
type Choice = { key: string; label: string; auth: RemoteAuth };

const keyOf = (a: RemoteAuth) => (a.credentialId ? `c:${a.credentialId}` : a.githubConnectionId ? `g:${a.githubConnectionId}` : "none");
const hostOf = (base: string) => {
  try {
    return new URL(base).hostname.toLowerCase();
  } catch {
    return "";
  }
};

const useGitHubConnections = (owner: string | undefined, enabled: boolean) =>
  useQuery({
    queryKey: ["github", "connections", owner],
    queryFn: () => request<GitHubConnection[]>("GET", `/github/connections${qs({ owner })}`),
    enabled,
    retry: false,
  });

/**
 * Credentials that suit the remote at url for a repository of owner: the caller's and the owner's (an
 * organization), for the same host and transport; with github, the GitHub connections for that server too.
 * current is the saved choice of an upstream or a link: it stays selectable even when the caller cannot list
 * it (a credential of another admin), so saving other fields does not drop it.
 */
export function useAuthChoices(url: string, owner: string, github: boolean, current?: RemoteAuth) {
  const t = useT("imports");
  const me = useSession().data?.username ?? "";
  const other = owner !== "" && owner !== me;
  const mine = useRemoteCredentials();
  const theirs = useRemoteCredentials(owner, other);
  const myConns = useGitHubConnections(undefined, github);
  const theirConns = useGitHubConnections(owner, github && other);
  const remote = parseRemote(url);
  const seen = new Set<string>();
  const creds = [...(mine.data ?? []), ...(other ? (theirs.data ?? []) : [])].filter((c) => {
    if (seen.has(c.id)) return false;
    seen.add(c.id);
    return !remote || (c.host === remote.host && (c.kind === "ssh") === remote.ssh);
  });
  const conns = github && remote && !remote.ssh ? [...(myConns.data ?? []), ...(other ? (theirConns.data ?? []) : [])].filter((c) => hostOf(c.baseUrl) === remote.host) : [];
  const choices: Choice[] = [
    { key: "none", label: t("auth.none"), auth: {} },
    ...creds.map((c) => ({ key: `c:${c.id}`, label: c.ownerKind === "org" ? t("auth.orgCred", { name: c.name, owner: c.owner }) : c.name, auth: { credentialId: c.id } })),
    ...conns.map((c) => ({ key: `g:${c.id}`, label: t("auth.github", { name: c.name }), auth: { githubConnectionId: c.id } })),
  ];
  if (current && keyOf(current) !== "none" && !choices.some((c) => c.key === keyOf(current))) choices.push({ key: keyOf(current), label: t("auth.current"), auth: current });
  /** The choice when it still suits the remote, nothing otherwise. */
  const pick = (a: RemoteAuth): RemoteAuth => choices.find((c) => c.key === keyOf(a))?.auth ?? {};
  return { choices, pick, loading: [mine, theirs, myConns, theirConns].some((q) => q.isLoading) };
}

/** Credential select with an "Add credential" dialog; the new credential is picked at once. */
export function AuthPicker({ url, owner, github, current, value, onChange, hideLabel, hint }: {
  url: string;
  owner: string;
  github: boolean;
  /** The saved choice, kept selectable (see useAuthChoices). */
  current?: RemoteAuth;
  value: RemoteAuth;
  onChange: (a: RemoteAuth) => void;
  /** Inside a settings row, which already shows the label. */
  hideLabel?: boolean;
  hint?: string;
}) {
  const t = useT("imports");
  const { choices, pick } = useAuthChoices(url, owner, github, current);
  const [adding, setAdding] = useState(false);
  const selected = keyOf(pick(value));
  return (
    <div className="im-auth">
      <Select
        label={t("auth.label")}
        hideLabel={hideLabel}
        value={selected}
        onValueChange={(k) => onChange(choices.find((c) => c.key === k)?.auth ?? {})}
        options={choices.map((c) => ({ value: c.key, label: c.label }))}
      />
      <Button size="sm" icon="plus" className="im-auth-add" onClick={() => setAdding(true)}>
        {t("cred.add")}
      </Button>
      {hint && <p className="ui-note">{hint}</p>}
      <CredentialDialog open={adding} onOpenChange={setAdding} url={url} owner={owner} onCreated={(c) => onChange({ credentialId: c.id })} />
    </div>
  );
}

/* ---------- New credential ---------- */

/** Dialog that adds a credential; an ssh one then shows its public key to copy. */
export function CredentialDialog({ open, onOpenChange, url, owner, fixedOwner, onCreated }: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Repository URL the credential is for: fills in the host and the transport. */
  url?: string;
  /** Owner proposed first (the namespace of the repository). */
  owner?: string;
  /** The credential belongs to this owner, without a choice (settings of a user or an organization). */
  fixedOwner?: string;
  onCreated?: (c: RemoteCredential) => void;
}) {
  const t = useT("imports");
  const [created, setCreated] = useState<RemoteCredential | undefined>(undefined);
  const close = (o: boolean) => {
    if (!o) setCreated(undefined);
    onOpenChange(o);
  };
  return (
    <Dialog open={open} onOpenChange={close} title={created ? t("cred.sshTitle") : t("cred.newTitle")} description={created ? undefined : t("cred.newHint")}>
      {open &&
        (created ? (
          <div className="acc-form">
            <SshKey cred={created} />
            <div className="acc-actions">
              <DialogClose asChild>
                <Button variant="primary">{t("cred.done")}</Button>
              </DialogClose>
            </div>
          </div>
        ) : (
          <CredentialForm
            url={url}
            owner={fixedOwner ?? owner}
            fixed={fixedOwner !== undefined}
            done={(c) => {
              onCreated?.(c);
              if (c.kind === "ssh") setCreated(c);
              else close(false);
            }}
          />
        ))}
    </Dialog>
  );
}

/** Public key of an ssh credential with what to do with it. */
export function SshKey({ cred }: { cred: RemoteCredential }) {
  const t = useT("imports");
  return (
    <div className="im-key">
      <Secret label={t("cred.sshKey", { host: cred.host })} value={cred.publicKey} />
      <p className="ui-note">{t("cred.sshDeploy")}</p>
      <p className="ui-note">{cred.hostKey ? t("cred.hostKeyPinned") : t("cred.hostKeyFirst")}</p>
      {cred.hostKey && <pre className="acc-code acc-code-multi">{cred.hostKey}</pre>}
    </div>
  );
}

function CredentialForm({ url, owner, fixed, done }: { url?: string; owner?: string; fixed: boolean; done: (c: RemoteCredential) => void }) {
  const t = useT("imports");
  const notify = useNotify();
  const create = useCreateCredential();
  const owners = useManagedOwners();
  const remote = url ? parseRemote(url) : undefined;
  const [who, setWho] = useState(owner && (fixed || owners.includes(owner)) ? owner : "");
  const [name, setName] = useState(remote ? remote.host : "");
  const [host, setHost] = useState(remote?.host ?? "");
  const [kind, setKind] = useState<RemoteCredentialCreate["kind"]>(remote?.ssh ? "ssh" : "token");
  const [provider, setProvider] = useState<RemoteProvider | "auto">("auto");
  const [username, setUsername] = useState("");
  const [secret, setSecret] = useState("");
  const ownerOptions = fixed ? [] : owners;

  function submit(e: FormEvent) {
    e.preventDefault();
    // The dialog is portalled but React still bubbles submit to an enclosing form.
    e.stopPropagation();
    const h = host.trim().toLowerCase();
    const body: RemoteCredentialCreate = {
      name: name.trim(),
      kind,
      ...(who ? { owner: who } : {}),
      // With the repository URL the server also recognises the provider.
      ...(url && remote && h === remote.host ? { url: url.trim() } : { host: h }),
      ...(provider !== "auto" ? { provider } : {}),
      ...(username.trim() ? { username: username.trim() } : {}),
      ...(kind !== "ssh" ? { secret } : {}),
    };
    create.mutate(body, { onSuccess: (c) => (notify.ok(t("cred.saved")), done(c)), onError: notify.fail });
  }

  return (
    <form className="acc-form" onSubmit={submit}>
      {ownerOptions.length > 1 && (
        <Select label={t("cred.owner")} value={who || ownerOptions[0] || ""} onValueChange={setWho} options={ownerOptions.map((o) => ({ value: o, label: o }))} />
      )}
      <Input label={t("cred.name")} required maxLength={100} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
      <Input label={t("cred.host")} required mono maxLength={253} autoComplete="off" placeholder="gitlab.com" hint={t("cred.hostHint")} value={host} onChange={(e) => setHost(e.target.value)} />
      <Select
        label={t("cred.kind")}
        value={kind}
        onValueChange={(k) => setKind(k as RemoteCredentialCreate["kind"])}
        options={(["token", "basic", "ssh"] as const).map((k) => ({ value: k, label: t(`kind.${k}`) }))}
      />
      <p className="ui-note">{t(`kind.${kind}.hint`)}</p>
      <Select
        label={t("cred.provider")}
        value={provider}
        onValueChange={(v) => setProvider(v as RemoteProvider | "auto")}
        options={[{ value: "auto", label: t("provider.auto") }, ...providers.map((p) => ({ value: p, label: t(`provider.${p}`) }))]}
      />
      {kind !== "token" && (
        <Input
          label={t("cred.username")}
          required={kind === "basic"}
          mono
          maxLength={64}
          autoComplete="off"
          placeholder={kind === "ssh" ? "git" : undefined}
          value={username}
          onChange={(e) => setUsername(e.target.value)}
        />
      )}
      {kind !== "ssh" && (
        <Input
          label={kind === "token" ? t("cred.token") : t("cred.password")}
          type="password"
          required
          maxLength={4096}
          autoComplete="new-password"
          hint={t("cred.secretHint")}
          value={secret}
          onChange={(e) => setSecret(e.target.value)}
        />
      )}
      <div className="acc-actions">
        <DialogClose asChild>
          <Button variant="ghost">{t("cancel")}</Button>
        </DialogClose>
        <Button variant="primary" type="submit" disabled={create.isPending}>
          {t("cred.create")}
        </Button>
      </div>
    </form>
  );
}
