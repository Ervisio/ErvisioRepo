import { useCallback, useId, useMemo, useState } from "react";
import { LEVELS, LIFETIMES, WRITE_ONLY_AREAS, type Connection, type ConnectionUpdate, type ConnectorPermissions, type Level, type Lifetime } from "../../api/connectors.ts";
import { useRepoSearch } from "../../api/code.ts";
import { ApiError } from "../../api/http.ts";
import { useMyOrgs, useSession } from "../../api/identity.ts";
import { useMyRepos } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, Input, Select, SettingRow, Toggle } from "../../ui/index.ts";
import { formatDate } from "../account/common.tsx";
import { useProblemText } from "../auth/useProblemText.ts";

/** What a connection is allowed to do, as edited on the consent page and in the settings. */
export type GrantDraft = {
  /** Area to level; an absent area means none. */
  permissions: ConnectorPermissions;
  repoSelection: "all" | "selected";
  repoIds: string[];
  ownerIds: string[];
  destructive: boolean;
  /** Temporary credentials for Git over HTTPS. */
  gitAccess: boolean;
};

/** Draft of a saved connection. */
export const draftOfConnection = (c: Connection): GrantDraft => ({
  permissions: { ...c.permissions },
  repoSelection: c.repoSelection,
  repoIds: c.repos.map((r) => r.id),
  ownerIds: c.owners.map((o) => o.id),
  destructive: c.destructive,
  gitAccess: c.gitAccess,
});

/** Draft for a new request: what the client asked for, all repositories, nothing destructive. */
export const draftOfRequest = (permissions: ConnectorPermissions): GrantDraft => ({
  permissions: { ...permissions },
  repoSelection: "all",
  repoIds: [],
  ownerIds: [],
  destructive: false,
  gitAccess: false,
});

/** The request body fields of a draft; repositories and owners only travel when the selection is "selected". */
export function grantFields(d: GrantDraft): Required<Pick<ConnectionUpdate, "permissions" | "repoSelection" | "destructive" | "gitAccess">> & Pick<ConnectionUpdate, "repoIds" | "ownerIds"> {
  const selected = d.repoSelection === "selected";
  return {
    permissions: d.permissions,
    repoSelection: d.repoSelection,
    destructive: d.destructive,
    gitAccess: d.gitAccess,
    repoIds: selected ? d.repoIds : undefined,
    ownerIds: selected ? d.ownerIds : undefined,
  };
}

/** A "selected" scope with nothing chosen would grant access to no repository at all. */
export const grantIsComplete = (d: GrantDraft) => d.repoSelection === "all" || d.repoIds.length + d.ownerIds.length > 0;

/** True when no area is granted at all. */
export const grantIsEmpty = (d: GrantDraft) => !Object.values(d.permissions).some((l) => l === "read" || l === "write");

const levelOf = (p: ConnectorPermissions, area: string): Level => p[area] ?? "none";

/** The text of a failed request, with the errors of the connections translated. */
export function useConnectorProblem() {
  const t = useT("connectors");
  const other = useProblemText();
  return useCallback((e: unknown) => {
    const key = e instanceof ApiError && e.code ? `problem.${e.code}` : "";
    const text = key && t(key);
    return text && text !== key ? text : other(e);
  }, [t, other]);
}

/** The name of a connection: the ones made before they had a name show a common one. */
export function useConnectionName() {
  const t = useT("connectors");
  return (c: Pick<Connection, "name">) => c.name || t("profile.unnamed");
}

/** The translated name of an area; areas this build does not know are shown as the server names them. */
export function useAreaText() {
  const t = useT("connectors");
  return (area: string, hint = false) => {
    const key = hint ? `area.${area}.hint` : `area.${area}`;
    const text = t(key);
    return text === key ? (hint ? "" : area) : text;
  };
}

/** Name and duration of a connection. "" keeps the current expiry, which a new connection does not have. */
export function ProfileFields({ name, onName, lifetime, onLifetime, current }: {
  name: string;
  onName: (v: string) => void;
  lifetime: Lifetime | "";
  onLifetime: (v: Lifetime | "") => void;
  current?: Pick<Connection, "expiresAt" | "expired">;
}) {
  const t = useT("connectors");
  const keep = current && !current.expired;
  const options = LIFETIMES.map((v) => ({ value: v as string, label: t(`lifetime.${v}`) }));
  // The select has no empty value: "keep" stands for it.
  if (keep) options.unshift({ value: "keep", label: current.expiresAt ? t("lifetime.keep", { date: formatDate(current.expiresAt) }) : t("lifetime.keepNone") });
  return (
    <div className="cn-fields">
      <Input label={t("profile.name")} value={name} maxLength={60} autoComplete="off" onChange={(e) => onName(e.target.value)} />
      <Select label={t("lifetime.label")} value={lifetime || "keep"} options={options} onValueChange={(v) => onLifetime(v === "keep" ? "" : (v as Lifetime))} />
    </div>
  );
}

/** The permission matrix (unless a ready-made choice stands for it), the repository scope, the two switches. */
export function GrantEditor({ draft, onChange, repositoryAreas, accountAreas, adminAvailable, known, matrix = true }: {
  draft: GrantDraft;
  onChange: (next: GrantDraft) => void;
  repositoryAreas: readonly string[];
  accountAreas: readonly string[];
  adminAvailable: boolean;
  /** Labels of repositories and owners already in the grant, so they show by name before any list loads. */
  known?: Pick<Connection, "repos" | "owners">;
  matrix?: boolean;
}) {
  const t = useT("connectors");
  const set = <K extends keyof GrantDraft>(key: K, value: GrantDraft[K]) => onChange({ ...draft, [key]: value });
  const account = accountAreas.filter((a) => a !== "admin" || adminAvailable);
  return (
    <div className="cn-grant">
      {matrix && <section className="cn-sec">
        <PermissionMatrix
          draft={draft}
          groups={[
            { title: t("matrix.repos"), areas: repositoryAreas },
            { title: t("matrix.account"), areas: account },
          ]}
          onLevel={(area, level) => {
            const next = { ...draft.permissions };
            if (level === "none") delete next[area];
            else next[area] = level;
            set("permissions", next);
          }}
        />
        <p className="ui-note">{t("matrix.metadata")}</p>
      </section>}
      <RepoScope draft={draft} onChange={onChange} known={known} />
      <div className="cn-sec">
        <SettingRow label={t("git.title")} description={t("git.hint")}>
          <Toggle label={t("git.title")} checked={draft.gitAccess} onChange={(v) => set("gitAccess", v)} />
        </SettingRow>
        <SettingRow label={t("destructive.title")} description={t("destructive.hint")}>
          <Toggle label={t("destructive.title")} checked={draft.destructive} onChange={(v) => set("destructive", v)} />
        </SettingRow>
      </div>
    </div>
  );
}

function PermissionMatrix({ draft, groups, onLevel }: {
  draft: GrantDraft;
  groups: { title: string; areas: readonly string[] }[];
  onLevel: (area: string, level: Level) => void;
}) {
  const t = useT("connectors");
  const area = useAreaText();
  const name = useId();
  return (
    <table className="cn-matrix">
      <thead>
        <tr>
          <th scope="col">{t("matrix.area")}</th>
          {LEVELS.map((l) => <th key={l} scope="col" className="cn-lv">{t(`level.${l}`)}</th>)}
        </tr>
      </thead>
      {groups.filter((g) => g.areas.length > 0).map((g) => (
        <tbody key={g.title}>
          <tr><th scope="colgroup" colSpan={LEVELS.length + 1} className="cn-grp">{g.title}</th></tr>
          {g.areas.map((a) => {
            const current = levelOf(draft.permissions, a);
            const hint = area(a, true);
            return (
              <tr key={a}>
                <th scope="row">
                  <span className="cn-area">{area(a)}</span>
                  {hint && <small>{hint}</small>}
                </th>
                {LEVELS.map((l) => (
                  <td key={l} className="cn-lv">
                    {(l !== "read" || !WRITE_ONLY_AREAS.includes(a)) && (
                      <input
                        type="radio"
                        name={`${name}-${a}`}
                        checked={current === l}
                        onChange={() => onLevel(a, l)}
                        aria-label={`${area(a)}: ${t(`level.${l}`)}`}
                      />
                    )}
                  </td>
                ))}
              </tr>
            );
          })}
        </tbody>
      ))}
    </table>
  );
}

function RepoScope({ draft, onChange, known }: { draft: GrantDraft; onChange: (next: GrantDraft) => void; known?: Pick<Connection, "repos" | "owners"> }) {
  const t = useT("connectors");
  const name = useId();
  const selected = draft.repoSelection === "selected";
  return (
    <fieldset className="cn-sec cn-scope">
      <legend>{t("scope.title")}</legend>
      <label className="cn-pick">
        <input type="radio" name={name} checked={!selected} onChange={() => onChange({ ...draft, repoSelection: "all" })} />
        <span><b>{t("scope.all")}</b><small>{t("scope.allHint")}</small></span>
      </label>
      <label className="cn-pick">
        <input type="radio" name={name} checked={selected} onChange={() => onChange({ ...draft, repoSelection: "selected" })} />
        <span><b>{t("scope.selected")}</b><small>{t("scope.selectedHint")}</small></span>
      </label>
      {selected && <Pickers draft={draft} onChange={onChange} known={known} />}
    </fieldset>
  );
}

const toggled = (list: string[], id: string) => (list.includes(id) ? list.filter((x) => x !== id) : [...list, id]);

/** Owners (the account and its organizations) and repositories to choose from. */
function Pickers({ draft, onChange, known }: { draft: GrantDraft; onChange: (next: GrantDraft) => void; known?: Pick<Connection, "repos" | "owners"> }) {
  const t = useT("connectors");
  const me = useSession().data;
  const orgs = useMyOrgs();
  const mine = useMyRepos();
  const [q, setQ] = useState("");
  const found = useRepoSearch(q);
  const searching = q.trim() !== "";
  const repos = (searching ? found.data : mine.data) ?? [];

  const owners = useMemo(() => {
    const list = new Map<string, string>();
    for (const o of known?.owners ?? []) list.set(o.id, o.name);
    if (me) list.set(me.id, me.username);
    for (const o of orgs.data ?? []) list.set(o.id, o.name);
    return list;
  }, [known, me, orgs.data]);
  const repoNames = useMemo(() => {
    const list = new Map<string, string>();
    for (const r of known?.repos ?? []) list.set(r.id, `${r.owner}/${r.name}`);
    for (const r of mine.data ?? []) list.set(r.id, r.fullName);
    for (const r of found.data ?? []) list.set(r.id, r.fullName);
    return list;
  }, [known, mine.data, found.data]);

  const chip = (id: string, label: string, onRemove: () => void) => (
    <li key={id} className="cn-chip">
      <span>{label}</span>
      <button type="button" aria-label={t("pick.remove", { name: label })} onClick={onRemove}><Icon name="x" /></button>
    </li>
  );
  const none = draft.repoIds.length + draft.ownerIds.length === 0;
  return (
    <div className="cn-pickers">
      <h3>{t("pick.owners")}</h3>
      <p className="ui-note">{t("pick.ownersHint")}</p>
      <ul className="cn-opts">
        {[...owners].map(([id, label]) => (
          <li key={id}>
            <label>
              <input type="checkbox" checked={draft.ownerIds.includes(id)} onChange={() => onChange({ ...draft, ownerIds: toggled(draft.ownerIds, id) })} />
              <span>{label}{me?.id === id && <small> {t("pick.you")}</small>}</span>
            </label>
          </li>
        ))}
      </ul>
      <h3>{t("pick.repos")}</h3>
      <Input label={t("pick.search")} hideLabel type="search" placeholder={t("pick.search")} value={q} onChange={(e) => setQ(e.target.value)} />
      <ul className="cn-opts" aria-busy={searching ? found.isFetching : mine.isFetching}>
        {repos.map((r) => (
          <li key={r.id}>
            <label>
              <input type="checkbox" checked={draft.repoIds.includes(r.id)} onChange={() => onChange({ ...draft, repoIds: toggled(draft.repoIds, r.id) })} />
              <span>{r.fullName}</span>
            </label>
          </li>
        ))}
        {repos.length === 0 && <li className="ui-note">{t(searching ? "pick.noMatch" : "pick.noRepos")}</li>}
      </ul>
      {!none && (
        <ul className="cn-chips" aria-label={t("pick.chosen")}>
          {draft.ownerIds.map((id) => chip(`o-${id}`, owners.get(id) ?? id, () => onChange({ ...draft, ownerIds: draft.ownerIds.filter((x) => x !== id) })))}
          {draft.repoIds.map((id) => chip(`r-${id}`, repoNames.get(id) ?? id, () => onChange({ ...draft, repoIds: draft.repoIds.filter((x) => x !== id) })))}
        </ul>
      )}
      {none && <p className="ui-note cn-warn" role="status">{t("pick.empty")}</p>}
    </div>
  );
}

/** The grant in a few lines: what can change, what can be read, where, and whether destructive actions are allowed. */
export function GrantSummary({ draft, known }: { draft: GrantDraft; known?: Pick<Connection, "repos" | "owners"> }) {
  const t = useT("connectors");
  const area = useAreaText();
  const me = useSession().data;
  const orgs = useMyOrgs();
  const entries = Object.entries(draft.permissions);
  const writes = entries.filter(([, l]) => l === "write").map(([a]) => area(a));
  const reads = entries.filter(([, l]) => l === "read").map(([a]) => area(a));
  const ownerNames = new Map<string, string>();
  for (const o of known?.owners ?? []) ownerNames.set(o.id, o.name);
  if (me) ownerNames.set(me.id, me.username);
  for (const o of orgs.data ?? []) ownerNames.set(o.id, o.name);
  const repoCount = draft.repoIds.length;
  const owners = draft.ownerIds.map((id) => ownerNames.get(id) ?? id);
  return (
    <ul className="cn-summary" aria-label={t("summary.title")}>
      {writes.length > 0 && <li><Icon name="edit" /><span>{t("summary.write", { areas: writes.join(", ") })}</span></li>}
      {reads.length > 0 && <li><Icon name="eye" /><span>{t("summary.read", { areas: reads.join(", ") })}</span></li>}
      {writes.length + reads.length === 0 && <li><Icon name="info" /><span>{t("summary.nothing")}</span></li>}
      <li>
        <Icon name="book" />
        <span>
          {draft.repoSelection === "all" ? t("summary.reposAll") : t("summary.reposSelected", {
            owners: owners.length > 0 ? owners.join(", ") : t("summary.noOwners"),
            count: repoCount,
          })}
        </span>
      </li>
      {draft.gitAccess && <li><Icon name="terminal" /><span>{t("summary.git")}</span></li>}
      <li>
        <Icon name={draft.destructive ? "alert" : "lock"} />
        <span>{draft.destructive ? t("summary.destructiveOn") : t("summary.destructiveOff")}</span>
      </li>
    </ul>
  );
}
