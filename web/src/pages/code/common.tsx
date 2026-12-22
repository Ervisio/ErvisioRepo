import type { UseQueryResult } from "@tanstack/react-query";
import { Link, useLocation, useParams } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { canMaintain, isHydrating, useBranches, useHydration, usePrefetchRefs, useTags, type CommitUser } from "../../api/code.ts";
import { ApiError } from "../../api/http.ts";
import { keepsData } from "../../api/keepsData.ts";
import { isFullSha } from "../../api/queryClient.ts";
import { isUnauthenticated, useSession } from "../../api/identity.ts";
import { repoSize, useRepo, type Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, Icon, Menu, MenuItem, MenuLabel, MenuSeparator, Page, Person } from "../../ui/index.ts";
import type { Section } from "../../ui/shell/nav.tsx";
import { useNotify } from "../account/common.tsx";
import { useProblemText } from "../auth/useProblemText.ts";
import { RepoHead } from "./RepoHead.tsx";

export type RepoTab = "code" | "issues" | "pulls" | "todo" | "commits" | "branches" | "tags" | "releases" | "actions" | "search";

export const shortSha = (sha: string) => sha.slice(0, 7);

/**
 * Repository pages: the repository query and its states. The top bar carries the name and the sections, so only
 * the Code home (`head`) opens with the repository header.
 */
export function RepoFrame({ owner, name, tab, section = "code", actions, head = false, children }: {
  owner: string;
  name: string;
  tab: RepoTab;
  section?: Section;
  actions?: ReactNode;
  /** The repository header with Pin, Watch, Fork and Star. */
  head?: boolean;
  children: (repo: Repo) => ReactNode;
}) {
  const t = useT("code");
  const repo = useRepo(owner, name);
  const full = repo.data?.fullName ?? `${owner}/${name}`;
  const title = tab === "code" ? full : `${t(`nav.${tab}`)} · ${full}`;
  if (repo.isPending || repo.isError) {
    return (
      <Page section={section} title={title} quiet>
        <Gate query={repo} notFound={<SignInToView />}>{() => null}</Gate>
      </Page>
    );
  }
  const r = repo.data;
  return (
    <Page section={section} title={title} quiet>
      {head && <RepoHead repo={r} />}
      {actions && <div className="page-actions rh-page-act">{actions}</div>}
      {children(r)}
    </Page>
  );
}

/** Loading, "repository is being prepared", error and not-found states around a query. */
/** A missing repository seen by an anonymous caller: it may be private, so offer to sign in. */
function SignInToView() {
  const t = useT("code");
  const tc = useT("common");
  const problem = useProblemText();
  const session = useSession();
  const next = useLocation({ select: (l) => l.pathname + (l.searchStr ?? "") });
  if (session.data !== undefined) {
    return (
      <div role="alert">
        <EmptyState icon="alert" title={t("state.notFound")} />
      </div>
    );
  }
  if (session.isPending) return <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>;
  if (session.isError && !isUnauthenticated(session.error)) return <EmptyState icon="alert" title={t("state.error")} description={problem(session.error)} />;
  return (
    <EmptyState
      icon="lock"
      title={t("state.signInTitle")}
      description={t("state.signInBody")}
      action={<Link to="/login" search={{ next }} className="ui-btn ui-btn-primary">{t("state.signIn")}</Link>}
    />
  );
}

/** "Preparing the repository…" with the hydration progress of the repository in the URL. */
function Hydrating({ slow }: { slow?: boolean }) {
  const t = useT("code");
  const params = useParams({ strict: false }) as { owner?: string; name?: string };
  const ev = useHydration(params.owner ?? "", params.name ?? "", true);
  const pct = ev && ev.phase !== "start" && ev.phase !== "done" ? ev.percent ?? 0 : undefined;
  const label = slow ? t("state.hydratingSlow") : t("state.hydrating");
  return (
    <div role="status" className="ui-note acc-pad">
      <p>{pct !== undefined ? t("state.hydratingPct", { percent: pct }) : label}</p>
      {pct !== undefined && <progress max={100} value={pct} aria-label={label} />}
      <p>{t("state.hydratingHint")}</p>
    </div>
  );
}

export function Gate<T>({ query, notFound, children }: {
  query: UseQueryResult<T>;
  notFound?: ReactNode;
  children: (data: T) => ReactNode;
}) {
  const t = useT("code");
  const tc = useT("common");
  const problem = useProblemText();
  if (query.isPending) {
    if (query.fetchStatus === "idle") return null;
    if (isHydrating(query.failureReason)) return <Hydrating />;
    return <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>;
  }
  if (query.isError && !keepsData(query)) {
    if (notFound !== undefined && query.error instanceof ApiError && query.error.status === 404) return <>{notFound}</>;
    return (
      <div role="alert">
        <EmptyState
          icon="alert"
          title={isHydrating(query.error) ? t("state.hydratingSlow") : t("state.error")}
          description={problem(query.error)}
          action={<Button onClick={() => void query.refetch()}>{tc("action.retry")}</Button>}
        />
      </div>
    );
  }
  return <>{children(query.data)}</>;
}

const MENU_REFS = 10;

/** Branch/tag picker. `onPick` receives the chosen ref name. The names load when the menu opens, or a little earlier when the pointer reaches it. */
export function RefSwitcher({ owner, name, current, onPick }: { owner: string; name: string; current: string; onPick: (ref: string) => void }) {
  const t = useT("code");
  const prefetch = usePrefetchRefs(owner, name, MENU_REFS);
  const label = isFullSha(current) ? shortSha(current) : current;
  return (
    <Menu
      trigger={
        <Button icon="branch" aria-label={t("ref.switch", { ref: label })} onPointerEnter={prefetch} onFocus={prefetch}>
          <span className="rp-ref">{label}</span>
          <Icon name="down" />
        </Button>
      }
    >
      <RefItems owner={owner} name={name} current={current} onPick={onPick} />
    </Menu>
  );
}

function RefItems({ owner, name, current, onPick }: { owner: string; name: string; current: string; onPick: (ref: string) => void }) {
  const t = useT("code");
  const tc = useT("common");
  const branches = useBranches(owner, name, 0, MENU_REFS);
  const tags = useTags(owner, name, 0, MENU_REFS);
  const state = (q: { isPending: boolean; isError: boolean }) =>
    q.isPending ? <MenuLabel>{tc("state.loading")}</MenuLabel> : q.isError ? <MenuLabel>{t("state.error")}</MenuLabel> : null;
  return (
    <>
      <MenuLabel>{t("ref.branches")}</MenuLabel>
      {state(branches)}
      {branches.data?.items.map((b) => (
        <MenuItem key={`b-${b.name}`} icon={b.name === current ? "check" : "branch"} onSelect={() => onPick(b.name)}>
          {b.name}
        </MenuItem>
      ))}
      {branches.data?.hasMore && (
        <MenuItem asChild>
          <Link to="/$owner/$name/branches" params={{ owner, name }}>
            {t("ref.allBranches")}
          </Link>
        </MenuItem>
      )}
      <MenuSeparator />
      <MenuLabel>{t("ref.tags")}</MenuLabel>
      {state(tags)}
      {tags.data?.items.length === 0 && <MenuLabel>{t("ref.noTags")}</MenuLabel>}
      {tags.data?.items.map((g) => (
        <MenuItem key={`t-${g.name}`} icon={g.name === current ? "check" : "tag"} onSelect={() => onPick(g.name)}>
          {g.name}
        </MenuItem>
      ))}
      {tags.data?.hasMore && (
        <MenuItem asChild>
          <Link to="/$owner/$name/tags" params={{ owner, name }}>
            {t("ref.allTags")}
          </Link>
        </MenuItem>
      )}
    </>
  );
}

/** Breadcrumb path: repository root, then each directory, the last segment as plain text. */
export function Crumb({ owner, name, refName, path, trailing, linkLast }: {
  owner: string;
  name: string;
  refName: string;
  path: string;
  /** Ends with a separator (a folder, or the directory of a file name being edited). */
  trailing?: boolean;
  /** Every segment is a link (the editor: the last segment is the directory, not the page). */
  linkLast?: boolean;
}) {
  const t = useT("code");
  const parts = path.split("/").filter(Boolean);
  return (
    <nav className="rp-crumb" aria-label={t("crumb.label")}>
      {parts.length === 0 ? (
        <span>{name}</span>
      ) : (
        <Link to="/$owner/$name" params={{ owner, name }} search={{ ref: refName }}>
          {name}
        </Link>
      )}
      {parts.map((p, i) => {
        const sub = parts.slice(0, i + 1).join("/");
        return (
          <span key={sub} className="rp-crumb-seg">
            <span className="rp-crumb-sep" aria-hidden="true">
              /
            </span>
            {i === parts.length - 1 && !linkLast ? (
              <span aria-current="page">{p}</span>
            ) : (
              <Link to="/$owner/$name" params={{ owner, name }} search={{ ref: refName, path: sub }}>
                {p}
              </Link>
            )}
          </span>
        );
      })}
      {trailing && (
        <span className="rp-crumb-sep" aria-hidden="true">
          /
        </span>
      )}
    </nav>
  );
}

/** Icon button that copies `value` and confirms with a toast (the toast region announces it). */
export function CopyButton({ value, label, className = "rp-ib" }: { value: string; label: string; className?: string }) {
  const ta = useT("account");
  const notify = useNotify();
  return (
    <Button
      icon="copy"
      variant="ghost"
      className={className}
      aria-label={label}
      title={label}
      onClick={() => navigator.clipboard.writeText(value).then(() => notify.ok(ta("copied")), (e: unknown) => notify.fail(e))}
    />
  );
}

/**
 * Avatar of a commit author: the image of the account the address resolves to (here or on another
 * provider), the initial otherwise. Decorative: the name next to it carries the link.
 */
export function AuthorAvatar({ name, user, size = 20 }: { name: string; user?: CommitUser; size?: number }) {
  return <Person show="avatar" tile="initial" name={name} user={user} size={size} />;
}

/** Name of a commit author: the git name for a local user, the provider login for an external account, with its mark. */
export function AuthorName({ name, user, title }: { name: string; user?: CommitUser; title?: string }) {
  return <Person show="name" name={name} user={user} title={title} />;
}

/** "Today", "Yesterday" or the date, for grouping lists by day. */
export function dayLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const day = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((day(new Date()) - day(d)) / 86400000);
  if (diff === 0 || diff === 1) {
    const s = rtf.format(-diff, "day");
    return s.charAt(0).toLocaleUpperCase() + s.slice(1);
  }
  return d.toLocaleDateString(undefined, { day: "numeric", month: "long", year: diff > 300 ? "numeric" : undefined });
}

/** Previous / next buttons for offset pagination. `page` is 1-based. */
export function Pager({ page, hasMore, onPage }: { page: number; hasMore: boolean; onPage: (page: number) => void }) {
  const t = useT("code");
  if (page <= 1 && !hasMore) return null;
  return (
    <div className="acc-actions rp-pager">
      <Button size="sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        {t("pager.prev")}
      </Button>
      <span className="ui-note">{t("pager.page", { page })}</span>
      <Button size="sm" disabled={!hasMore} onClick={() => onPage(page + 1)}>
        {t("pager.next")}
      </Button>
    </div>
  );
}

/** Relative time ("3 days ago") with the absolute date as a tooltip. */
export function When({ iso }: { iso: string }) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return <span className="rp-when">{iso}</span>;
  return (
    <time className="rp-when" dateTime={iso} title={d.toLocaleString()}>
      {relative(d)}
    </time>
  );
}

const rtf = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });
const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ["year", 365 * 86400],
  ["month", 30 * 86400],
  ["week", 7 * 86400],
  ["day", 86400],
  ["hour", 3600],
  ["minute", 60],
];

function relative(d: Date): string {
  const s = (d.getTime() - Date.now()) / 1000;
  for (const [unit, secs] of steps) if (Math.abs(s) >= secs) return rtf.format(Math.round(s / secs), unit);
  return rtf.format(Math.round(s), "second");
}

/** Size in B / KiB / MiB / GiB. */
export function formatBytes(n: number): string {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${i === 0 ? v : v.toFixed(1)} ${units[i]}`;
}

/**
 * Size of a repository as shown to users: Git + LFS, with a hint naming both, and the Actions cache
 * apart. The cache figure is left out when it is empty, unless the caller can manage Actions.
 */
export function useRepoSize(repo: Repo) {
  const tr = useT("repos");
  const s = repo.sizes;
  const manage = canMaintain(repo.permission);
  return {
    text: tr("size.value", { size: formatBytes(repoSize(s)) }),
    hint: tr("size.hint", { git: formatBytes(s.git), lfs: formatBytes(s.lfs) }),
    cache: s.actionsCache > 0 || manage ? tr("size.cache", { size: formatBytes(s.actionsCache) }) : undefined,
    cacheHint: tr("size.cache.hint"),
    manage,
  };
}

/** Parent directory of a path ("" for top-level entries). */
export const dirOf = (path: string) => path.split("/").slice(0, -1).join("/");
