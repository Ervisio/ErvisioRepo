import { useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useRouter } from "@tanstack/react-router";
import { Fragment, type ReactNode } from "react";
import { canWrite } from "../../api/code.ts";
import { request } from "../../api/http.ts";
import { useT } from "../../i18n/useT.ts";
import { Avatar } from "../Avatar.tsx";
import { Icon } from "../Icon.tsx";
import { Menu, MenuItem, MenuLabel, MenuSeparator } from "../Menu.tsx";
import { useShell } from "./context.ts";
import { forgetAccount, useCounts, useViewer } from "./data.ts";
import { importItem, inboxItem, NavLink, reposItem, siteItems, todoItem, usePageSearch, useShellContext } from "./nav.tsx";
import { usePrefs } from "./prefs.ts";
import { Badge } from "./Rail.tsx";
import { RepoActions } from "./RepoActions.tsx";
import { useOrgPlace, useRepoPlace } from "./sections.tsx";
import { ShellLink } from "./ShellLink.tsx";
import { IconButton, Logo, SignInLinks } from "./Sidebar.tsx";
import { useSteps } from "./steps.ts";
import { useTrail, type Trail } from "./trail.ts";

/** One row: where you are, the actions of the repository, search, New and the account. */
export function Header() {
  const t = useT("shell");
  const { mode, phone, settings, repo, toggleSidebar, openPalette } = useShell();
  const { user, known } = useViewer();
  return (
    <header className="sh-hdr">
      <div className="sh-hdr-in">
        {phone ? (
          <PhoneWhere />
        ) : (
          <>
            {mode === "rail" && <IconButton icon="sidebar" label={t("sidebar.show")} onClick={toggleSidebar} data-bar-toggle />}
            <Where />
          </>
        )}
        <span className="sh-grow" />
        {!phone && repo && !settings && <RepoActions repo={repo} />}
        <SearchButton onClick={openPalette} iconOnly={phone} />
        {user ? (
          <>
            {!phone && settings && <Bell />}
            <NewMenu />
            {phone && <Bell />}
            <UserMenu user={user} />
          </>
        ) : (
          known && <SignInLinks inHeader />
        )}
      </div>
    </header>
  );
}

/* ---------- Where you are ---------- */

/** The title of a top-level page, or the way to a nested one. The repository leads only while the sidebar does not show its name. */
function Where() {
  const t = useT("shell");
  const { mode, missingRepo } = useShell();
  const place = useRepoPlace();
  const org = useOrgPlace();
  const ctx = useShellContext();
  const { settings } = useShell();
  const { ref } = usePageSearch();
  const trail = useTrail();
  if (missingRepo && ctx.kind === "repo") return <div className="sh-where"><h1>{`${ctx.owner}/${ctx.name}`}</h1></div>;
  const collapsed = mode !== "open";
  return (
    <div className="sh-where">
      {/* On the way to a file the name is the root of the same branch: no other link leads there. */}
      {(collapsed || trail.mono === "all") && place && (
        <>
          <ShellLink to="/$owner/$name" params={{ owner: place.owner, name: place.name }} search={{ ref: trail.mono === "all" ? ref : undefined }} title={`${place.owner} / ${place.name}`}><b>{place.name}</b></ShellLink>
          <i aria-hidden="true">/</i>
        </>
      )}
      {collapsed && org && settings && (
        <>
          <ShellLink to="/orgs/$org" params={{ org: org.org }}><b>{org.title}</b></ShellLink>
          <i aria-hidden="true">/</i>
        </>
      )}
      <Crumbs trail={trail} label={t("where.label")} />
      <Steps />
    </div>
  );
}

function Crumbs({ trail, label }: { trail: Trail; label: string }) {
  const cls = trail.mono === "all" ? "sh-mono" : undefined;
  return (
    <>
      {trail.crumbs.length > 0 && (
        <nav className="sh-crumbs" aria-label={label}>
          {trail.crumbs.map((c, i) => (
            <Fragment key={i}>
              {c.link ? <Link {...c.link} className={cls} activeProps={{ "aria-current": undefined }}>{c.label}</Link> : <span>{c.label}</span>}
              <i aria-hidden="true">/</i>
            </Fragment>
          ))}
        </nav>
      )}
      {trail.top ? trail.now && <h1>{trail.now}</h1> : <span className={trail.mono ? "sh-now sh-mono" : "sh-now"}>{trail.now}</span>}
    </>
  );
}

/** Previous and next, on a page opened from a list. */
function Steps() {
  const t = useT("shell");
  const steps = useSteps();
  const router = useRouter();
  if (!steps) return null;
  const go = (path: string | undefined) => path && void router.navigate({ href: path });
  return (
    <span className="sh-steps">
      <IconButton icon="up" label={t("step.prev")} disabled={!steps.prev} onClick={() => go(steps.prev)} />
      <IconButton icon="down" label={t("step.next")} disabled={!steps.next} onClick={() => go(steps.next)} />
    </span>
  );
}

/** Phones: the logo and a button with the repository (or the page), which opens the sidebar over the page. */
function PhoneWhere() {
  const t = useT("shell");
  const { toggleSidebar } = useShell();
  const ctx = useShellContext();
  const org = useOrgPlace();
  const trail = useTrail();
  const [small, name] =
    ctx.kind === "repo" ? [ctx.owner, ctx.name]
    : org ? [t("group.organization"), org.title]
    : [undefined, trail.crumbs[0]?.label ?? trail.now];
  return (
    <>
      <Logo />
      <button type="button" className="sh-who" onClick={toggleSidebar} aria-label={t("sidebar.openFrom", { name: [small, name || t("brand.name")].filter(Boolean).join(" ") })}>
        <span>
          {small && <small>{small}</small>}
          <b>{name || t("brand.name")}</b>
        </span>
        <Icon name="down" />
      </button>
    </>
  );
}

/**
 * Phones: the first row of the page, which scrolls away with it. The title or the way back, then the actions of the
 * repository.
 */
export function PhoneRow() {
  const t = useT("shell");
  const tr = useT("repos");
  const { repo, settings, missingRepo } = useShell();
  const place = useRepoPlace();
  const ctx = useShellContext();
  const { ref } = usePageSearch();
  const trail = useTrail();
  if (missingRepo && ctx.kind === "repo") return <h1 className="sr-only">{`${ctx.owner}/${ctx.name}`}</h1>;
  const inPlace = ctx.kind === "repo" || ctx.kind === "org" || settings;
  // Elsewhere the header has the name of the page: the title is only for assistive technology.
  if (!inPlace) return trail.top && trail.now ? <h1 className="sr-only">{trail.now}</h1> : null;
  const parent = trail.top ? undefined : trail.crumbs.at(-1) ?? { label: t("repo.code") };
  if (ctx.kind === "org" && parent) return null;
  const home = place?.sub === "" && trail.top;
  return (
    <div className="sh-first">
      {parent ? (
        <>
          <Link {...(parent.link ?? { to: "/$owner/$name", params: { owner: place?.owner, name: place?.name }, search: { ref } })} className="ui-btn ui-btn-ghost sh-back" activeProps={{ "aria-current": undefined }}>
            <Icon name="back" />
            <span>{parent.label}</span>
          </Link>
          <Steps />
        </>
      ) : home && repo ? (
        <h1 className="sh-vis">
          <span className="sr-only">{trail.now}, </span>
          <Icon name={repo.visibility === "public" ? "globe" : "lock"} />
          {tr(`visibility.${repo.visibility}`)}
        </h1>
      ) : (
        trail.now && <h1>{trail.now}</h1>
      )}
      <span className="sh-grow" />
      {repo && !settings && (
        <>
          <RepoActions repo={repo} />
          {place?.nav.settings && (
            <ShellLink to="/$owner/$name/settings" params={{ owner: place.owner, name: place.name }} className="sh-ib" aria-label={t("repo.settings")} title={t("repo.settings")}>
              <Icon name="gear" />
            </ShellLink>
          )}
        </>
      )}
    </div>
  );
}

/* ---------- Search ---------- */

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.userAgent);
export const paletteKey = isMac ? "⌘K" : "Ctrl K";

function SearchButton({ onClick, iconOnly }: { onClick: () => void; iconOnly: boolean }) {
  const t = useT("shell");
  return (
    <button type="button" className={iconOnly ? "sh-ib" : "sh-find"} onClick={onClick} aria-label={iconOnly ? t("search.open") : undefined} title={t("search.shortcut", { key: paletteKey })} aria-keyshortcuts="/ Control+K Meta+K">
      <Icon name="search" />
      {!iconOnly && (
        <>
          <span>{t("search.pill")}</span>
          <kbd aria-hidden="true">{paletteKey}</kbd>
        </>
      )}
    </button>
  );
}

export function Bell() {
  const t = useT("shell");
  const { unread = 0 } = useCounts();
  const label = unread ? t(unread === 1 ? "bell.unreadOne" : "bell.unread", { count: unread }) : t("nav.notifications");
  return (
    <NavLink item={inboxItem} className="sh-ib" aria-label={label} title={label}>
      <Icon name="bell" />
      <Badge n={unread} />
    </NavLink>
  );
}

/* ---------- New ---------- */

function Go({ icon, children, ...link }: { icon: Parameters<typeof Icon>[0]["name"]; children: ReactNode } & NonNullable<Trail["crumbs"][number]["link"]>) {
  return (
    <MenuItem asChild>
      <Link {...link} activeProps={{ "aria-current": undefined }}><Icon name={icon} />{children}</Link>
    </MenuItem>
  );
}

function NewMenu() {
  const t = useT("shell");
  const { create, repo } = useShell();
  const org = useOrgPlace();
  const { singleKeys } = usePrefs();
  const params = repo && { owner: repo.owner, name: repo.name };
  const writes = canWrite(repo?.permission);
  const canInvite = org?.tabs.some((x) => x.tab === "invites");
  return (
    <Menu
      align="end"
      label={t("new.menu")}
      trigger={
        <button type="button" className="sh-new" aria-label={t("new.menu")} title={t("new.menu")}>
          <Icon name="plus" />
          <span>{t("new.button")}</span>
        </button>
      }
    >
      <MenuItem icon="todo" onSelect={() => create("todo")}>
        {t("new.todo")}
        {singleKeys && <kbd className="sh-r" aria-hidden="true">N</kbd>}
      </MenuItem>
      <MenuSeparator />
      <MenuItem icon="book" onSelect={() => create("repo")}>{t("new.repo")}</MenuItem>
      <Go icon={importItem.icon} to={importItem.to} search={org ? { owner: org.org } : {}}>{t(importItem.labelKey)}</Go>
      <MenuItem icon="users" onSelect={() => create("org")}>{t("new.org")}</MenuItem>
      {repo && (
        <>
          <MenuSeparator />
          <MenuLabel>{t("new.in", { name: repo.name })}</MenuLabel>
          <Go icon="issue" to="/$owner/$name/issues/new" params={params}>{t("new.issue")}</Go>
          {writes && (
            <>
              <Go icon="pr" to="/$owner/$name/pulls" params={params} search={{ compare: true }}>{t("new.pull")}</Go>
              <Go icon="pkg" to="/$owner/$name/releases/new" params={params}>{t("new.release")}</Go>
              <Go icon="file" to="/$owner/$name/new" params={params}>{t("new.file")}</Go>
              <Go icon="play" to="/$owner/$name/actions" params={params} search={{ start: true }}>{t("new.run")}</Go>
            </>
          )}
        </>
      )}
      {org && canInvite && (
        <>
          <MenuSeparator />
          <MenuLabel>{t("new.in", { name: org.title })}</MenuLabel>
          <Go icon="mail" to="/orgs/$org" params={{ org: org.org }} search={{ tab: "invites" }}>{t("new.invite")}</Go>
          <Go icon="layers" to="/orgs/$org" params={{ org: org.org }} search={{ tab: "teams" }}>{t("new.team")}</Go>
        </>
      )}
    </Menu>
  );
}

/* ---------- Account ---------- */

/** Signs out and forgets what this browser kept about the account. */
export function useSignOut() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  return async () => {
    try {
      await request("POST", "/auth/logout");
    } finally {
      forgetAccount();
      qc.clear();
      await navigate({ to: "/login" });
    }
  };
}

function UserMenu({ user }: { user: NonNullable<ReturnType<typeof useViewer>["user"]> }) {
  const t = useT("shell");
  const { openKeys } = useShell();
  const { singleKeys } = usePrefs();
  const signOut = useSignOut();
  const appearance = usePageSearch().section === "appearance";
  return (
    <Menu
      align="end"
      className="tb-pop"
      label={t("user.menu")}
      trigger={<button type="button" className="sh-me" title={t("user.menu")} aria-label={t("user.menu")}><Avatar user={user} size="md" /></button>}
    >
      <div className="tb-ph">
        <Avatar user={user} size="xl" />
        <span className="tb-ph-t">
          <b>{user.displayName || user.username}</b>
          <small>@{user.username}</small>
        </span>
      </div>
      <Go icon="user" to="/$owner" params={{ owner: user.username }}>{t("user.profile")}</Go>
      <Go icon="gear" to="/settings">{t("user.settings")}</Go>
      {!appearance && <Go icon="palette" to="/settings" search={{ section: "appearance" }}>{t("user.appearance")}</Go>}
      <MenuItem icon="info" onSelect={openKeys}>
        {t("keys.title")}
        {singleKeys && <kbd className="sh-r" aria-hidden="true">?</kbd>}
      </MenuItem>
      <MenuSeparator />
      {/* The settings take the place of the navigation in the sidebar: everything is also here. */}
      {[todoItem, reposItem, ...siteItems(user.role === "admin")].map((it) => <Go key={it.to} icon={it.icon} to={it.to}>{t(it.labelKey)}</Go>)}
      <MenuSeparator />
      <MenuItem icon="logout" onSelect={() => void signOut()}>{t("user.signOut")}</MenuItem>
    </Menu>
  );
}
