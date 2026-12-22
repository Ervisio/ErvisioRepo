import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { useMyRepos, useOwnerRepos } from "../../api/repos.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useNextHere } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { AvatarImg } from "../AvatarImg.tsx";
import { BrandMark } from "../BrandMark.tsx";
import { Icon, type IconName } from "../Icon.tsx";
import { useShell } from "./context.ts";
import { useBuilds, useCounts, usePinned, useRecent, useViewer, type RepoRef } from "./data.ts";
import { exploreItem, inboxItem, mainItems, NavLink, reposItem, siteItems, todoItem, type NavItem } from "./nav.tsx";
import { RepoMark } from "./RepoMark.tsx";
import { ShellLink } from "./ShellLink.tsx";
import { OrgLink, SectionLink, useOrgPlace, useRepoPlace, type OrgPlace, type RepoPlace } from "./sections.tsx";

/** Recent repositories shown: with a block above them there is less room; over the page there is more. */
const RECENT = { beside: 3, alone: 5, over: 8 };

export function Logo() {
  const t = useT("shell");
  const signedIn = !!useViewer().user;
  return (
    <ShellLink to={signedIn ? "/" : "/explore"} className="sh-logo" title={t("brand.home")} aria-label={t("brand.home")}>
      <BrandMark />
    </ShellLink>
  );
}

export function IconButton({ icon, label, onClick, className = "sh-ib", ...rest }: { icon: IconName; label: string; onClick?: () => void; className?: string; disabled?: boolean; "data-bar-toggle"?: boolean }) {
  return (
    <button type="button" className={className} aria-label={label} title={label} onClick={onClick} {...rest}>
      <Icon name={icon} />
    </button>
  );
}

/** The full sidebar: the column beside the page, or (`over`) a panel over it. */
export function Sidebar({ over }: { over?: boolean }) {
  const t = useT("shell");
  const { toggleSidebar } = useShell();
  const { user } = useViewer();
  const place = useRepoPlace();
  const org = useOrgPlace();
  return (
    <aside className="sh-bar" aria-label={t("sidebar.label")}>
      <div className="sh-top">
        <Logo />
        <b>{t("brand.name")}</b>
        <IconButton icon="sidebar" label={over ? t("sidebar.close") : t("sidebar.reduce")} onClick={toggleSidebar} data-bar-toggle={!over} />
      </div>
      <div className="sh-scroll">
        {user ? <MainNav /> : <PublicNav />}
        {place && <RepoBlock place={place} />}
        {org && <OrgBlock place={org} />}
        {user ? <MyRepos open={place?.fullName} limit={over ? RECENT.over : place || org ? RECENT.beside : RECENT.alone} /> : place && <OwnerRepos place={place} />}
      </div>
      <Foot />
    </aside>
  );
}

function Item({ item, count, children }: { item: NavItem; count?: number; children?: ReactNode }) {
  const t = useT("shell");
  return (
    <NavLink item={item} className="sh-i">
      <Icon name={item.icon} />
      <span className="sh-t">{t(item.labelKey)}</span>
      {!!count && <span className="ui-n">{count}</span>}
      {children}
    </NavLink>
  );
}

function MainNav() {
  const t = useT("shell");
  const counts = useCounts();
  return (
    <nav aria-label={t("nav.main")}>
      {mainItems.map((it) => <Item key={it.to} item={it} count={it === inboxItem ? counts.unread : it === todoItem ? counts.todos : undefined} />)}
    </nav>
  );
}

const PublicNav = () => {
  const t = useT("shell");
  return <nav aria-label={t("nav.main")}><Item item={exploreItem} /></nav>;
};

/* ---------- The open repository or organization ---------- */

/** Always in the same place, above the lists: who it is, its sections, and the button that changes repository. */
function RepoBlock({ place }: { place: RepoPlace }) {
  const t = useT("shell");
  const { openSwitcher } = useShell();
  const { owner, name, repo, nav, sub, build } = place;
  const params = { owner, name };
  const inHidden = nav.hidden.some((i) => i.sub === sub);
  const [asked, setAsked] = useState(false);
  const open = asked || inHidden;
  const waiting = nav.hidden.reduce((n, i) => n + place.count(i.sub), 0);
  return (
    <section className="sh-cur" aria-label={t("current.repo")}>
      <div className="sh-cur-h">
        <ShellLink to="/$owner/$name" params={params} className="sh-cur-a" aria-label={`${owner}/${name}, ${build.label}`} title={build.label}>
          <RepoMark repo={repo ?? { owner, name, ownerKind: "user", avatarUrl: "", ownerAvatarUrl: "" }} size={28} build={build} />
        </ShellLink>
        <span className="sh-cur-t">
          <small>
            {repo?.ownerKind === "org" ? <ShellLink to="/orgs/$org" params={{ org: owner }}>{owner}</ShellLink> : <ShellLink to="/$owner" params={{ owner }}>{owner}</ShellLink>}
            {repo && repo.visibility !== "public" && <span>, {t(`visibility.${repo.visibility}`)}</span>}
          </small>
          <ShellLink to="/$owner/$name" params={params} title={`${owner}/${name}`}><b>{name}</b></ShellLink>
        </span>
        <IconButton icon="swap" label={t("switch.key")} onClick={openSwitcher} />
      </div>
      <nav aria-label={t("current.sections")}>
        {nav.main.map((it) => (
          <div key={it.sub}>
            <Section place={place} item={it} />
            {it.sub === "" && (
              <div className="sh-mini">
                {nav.code.map((c) => <SectionLink key={c.sub} place={place} item={c}>{t(c.shortKey ?? c.labelKey)}</SectionLink>)}
              </div>
            )}
          </div>
        ))}
        {nav.hidden.length > 0 && (
          <button type="button" className="sh-i" aria-expanded={open} onClick={() => setAsked(!open)}>
            <Icon name={open ? "down" : "right"} />
            <span className="sh-t">{t("section.others")}</span>
            {waiting > 0 && <span className="ui-n">{waiting}</span>}
          </button>
        )}
        {open && nav.hidden.map((it) => <Section key={it.sub} place={place} item={it} hidden />)}
        {nav.settings && <Section place={place} item={nav.settings} />}
      </nav>
    </section>
  );
}

function Section({ place, item, hidden }: { place: RepoPlace; item: RepoPlace["nav"]["main"][number]; hidden?: boolean }) {
  const t = useT("shell");
  const n = place.count(item.sub);
  return (
    <SectionLink place={place} item={item} className={hidden ? "sh-i sh-i-hid" : "sh-i"} aria-label={place.label(item)}>
      <Icon name={item.icon} />
      <span className="sh-t">{t(item.labelKey)}</span>
      {item.sub === "actions" && place.build.mark === "running" && <span className="sh-spin" title={place.build.label} aria-hidden="true" />}
      {n > 0 && <span className="ui-n">{n}</span>}
    </SectionLink>
  );
}

function OrgBlock({ place }: { place: OrgPlace }) {
  const t = useT("shell");
  const to = useT("org");
  const { openSwitcher } = useShell();
  return (
    <section className="sh-cur" aria-label={t("current.org")}>
      <div className="sh-cur-h">
        <OrgLink org={place.org} item={{ tab: "repos" }} current={false} className="sh-cur-a" aria-label={place.title}>
          <OrgMark place={place} />
        </OrgLink>
        <span className="sh-cur-t">
          <small>{t("group.organization")}</small>
          <OrgLink org={place.org} item={{ tab: "repos" }} current={false}><b>{place.title}</b></OrgLink>
        </span>
        {useViewer().user && <IconButton icon="swap" label={t("switch.go")} onClick={openSwitcher} />}
      </div>
      <nav aria-label={t("current.sections")}>
        {place.tabs.map((it) => (
          <OrgLink key={it.tab} org={place.org} item={it} current={place.tab === it.tab} className="sh-i">
            <Icon name={it.icon} />
            <span className="sh-t">{to(`tab.${it.tab}`)}</span>
          </OrgLink>
        ))}
        {place.settings && (
          <OrgLink org={place.org} item={{ tab: "settings" }} current={false} className="sh-i">
            <Icon name="gear" />
            <span className="sh-t">{t("repo.settings")}</span>
          </OrgLink>
        )}
      </nav>
    </section>
  );
}

export const OrgMark = ({ place }: { place: OrgPlace }) => (
  <AvatarImg src={place.avatarUrl} size={28} radius={8} className="sh-org">{place.title.slice(0, 1).toUpperCase()}</AvatarImg>
);

/* ---------- Lists of repositories ---------- */

function RepoLink({ repo: r, build, current }: { repo: RepoRef; build: ReturnType<ReturnType<typeof useBuilds>>; current?: boolean }) {
  return (
    <ShellLink to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="sh-i" title={r.fullName} current={current ? "true" : undefined}>
      <RepoMark repo={r} size={20} build={build} />
      <span className="sh-t">{r.name}</span>
      <span className="sr-only">{build.label}</span>
    </ShellLink>
  );
}

function MyRepos({ open, limit }: { open?: string; limit: number }) {
  const t = useT("shell");
  const { user, known } = useViewer();
  const pins = usePinned();
  const counts = useCounts();
  const mine = useMyRepos(known && !!user);
  const visited = useRecent(user?.id);
  // A browser that has not visited any yet: the ones that changed last.
  const latest = visited.length < limit ? [...(mine.data ?? [])].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)) : [];
  const skip = new Set([...pins.list.map((r) => r.fullName), open]);
  const recent: RepoRef[] = [];
  for (const r of [...visited, ...latest]) {
    if (recent.length === limit) break;
    if (skip.has(r.fullName)) continue;
    skip.add(r.fullName);
    recent.push(r);
  }
  const build = useBuilds([...pins.list, ...recent].map((r) => r.fullName));
  return (
    <>
      <nav aria-label={t("pins.title")}>
        <h3>{t("pins.title")}</h3>
        {pins.list.map((r) => <RepoLink key={r.fullName} repo={r} build={build(r.fullName)} current={r.fullName === open} />)}
        {pins.loading && <Waiting />}
        {pins.failed && (
          <p className="sh-hint" role="alert">
            {t("pins.failed")} <button type="button" onClick={pins.retry}>{t("retry")}</button>
          </p>
        )}
        {!pins.loading && !pins.failed && pins.list.length === 0 && <p className="sh-hint">{t("pins.empty")}</p>}
      </nav>
      {recent.length > 0 && (
        <nav aria-label={t("recent.title")}>
          <h3>{t("recent.title")}</h3>
          {recent.map((r) => <RepoLink key={r.fullName} repo={r} build={build(r.fullName)} />)}
        </nav>
      )}
      <div className="sh-all"><Item item={reposItem} count={counts.repos} /></div>
    </>
  );
}

const Waiting = () => (
  <div aria-hidden="true">
    <span className="sh-wait" />
    <span className="sh-wait" />
  </div>
);

/** For visitors without an account: the other public repositories of the owner. */
function OwnerRepos({ place }: { place: RepoPlace }) {
  const t = useT("shell");
  const repos = useOwnerRepos(place.owner, place.repo?.ownerKind ?? "user", !!place.repo);
  const list = [...(repos.data ?? [])].filter((r) => r.fullName !== place.fullName).sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)).slice(0, 6);
  const build = useBuilds(list.map((r) => r.fullName));
  if (list.length === 0) return null;
  return (
    <nav aria-label={t("owner.others", { owner: place.owner })}>
      <h3>{t("owner.others", { owner: place.owner })}</h3>
      {list.map((r) => <RepoLink key={r.fullName} repo={r} build={build(r.fullName)} />)}
    </nav>
  );
}

/* ---------- Foot ---------- */

function Foot() {
  const t = useT("shell");
  const { user, known } = useViewer();
  if (!user) return known ? <div className="sh-foot sh-foot-out"><SignInLinks /></div> : null;
  return (
    <nav className="sh-foot" aria-label={t("nav.site")}>
      {siteItems(user.role === "admin").map((it) => (
        <NavLink key={it.to} item={it} className="sh-i" title={t(it.labelKey)}>
          <Icon name={it.icon} />
          <span className="sh-t">{t(it.shortKey ?? it.labelKey)}</span>
        </NavLink>
      ))}
    </nav>
  );
}

/** Sign in, and Register where the instance takes new accounts. */
export function SignInLinks({ inHeader }: { inHeader?: boolean }) {
  const t = useT("shell");
  const next = useNextHere();
  const registration = useMeta().data?.registration;
  const signIn = <Link to="/login" search={next} className="ui-btn ui-btn-primary">{t("nav.signIn")}</Link>;
  const register = registration === "open" && <Link to="/register" search={next} className={`ui-btn ui-btn-${inHeader ? "ghost" : "secondary"}`}>{t("nav.register")}</Link>;
  return inHeader ? <>{register}{signIn}</> : <>{signIn}{register}</>;
}
