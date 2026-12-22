import type { ReactNode } from "react";
import { useNextHere } from "../../auth/next.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../Icon.tsx";
import { useShell } from "./context.ts";
import { useCounts, useViewer } from "./data.ts";
import { exploreItem, homeItem, inboxItem, NavLink, reposItem, todoItem, type NavItem, withCount } from "./nav.tsx";
import { Badge } from "./Rail.tsx";
import { BuildDot } from "./RepoMark.tsx";
import { MoreMenu, OrgLink, SectionLink, useOrgPlace, useRepoPlace, type OrgPlace, type RepoPlace } from "./sections.tsx";
import { ShellLink } from "./ShellLink.tsx";

/** Phones: the one navigation strip. The sections of the repository or of the organization, elsewhere the main pages. */
export function BottomStrip() {
  const t = useT("shell");
  const place = useRepoPlace();
  const org = useOrgPlace();
  const { user, known } = useViewer();
  if (!user && !known) return <nav className="sh-strip" aria-label={t("nav.main")} />;
  return (
    <nav className="sh-strip" aria-label={place || org ? t("current.sections") : t("nav.main")}>
      {place ? <RepoStrip place={place} /> : org && user ? <OrgStrip place={org} /> : user ? <MainStrip /> : <PublicStrip />}
    </nav>
  );
}

function RepoStrip({ place }: { place: RepoPlace }) {
  const t = useT("shell");
  const other = [...place.nav.code, ...place.nav.hidden, place.nav.settings].some((i) => i?.sub === place.sub);
  return (
    <>
      {place.nav.main.map((it) => (
        <SectionLink key={it.sub} place={place} item={it} aria-label={place.label(it)}>
          <Icon name={it.icon} />
          <span>{t(it.shortKey ?? it.labelKey)}</span>
          {it.sub === "actions" ? <BuildDot build={place.build} /> : it.sub !== "issues" && <Badge n={place.count(it.sub)} />}
        </SectionLink>
      ))}
      <MoreMenu
        place={place}
        settings
        trigger={
          <button type="button" aria-current={other ? "page" : undefined}>
            <Icon name="dots" />
            <span>{t("nav.more")}</span>
          </button>
        }
      />
    </>
  );
}

function OrgStrip({ place }: { place: OrgPlace }) {
  const t = useT("shell");
  const to = useT("org");
  const { settings } = useShell();
  return (
    <>
      {place.tabs.map((it) => (
        <OrgLink key={it.tab} org={place.org} item={it} current={!settings && place.tab === it.tab}>
          <Icon name={it.icon} />
          <span>{to(`tab.${it.tab}`)}</span>
        </OrgLink>
      ))}
      {place.settings && (
        <OrgLink org={place.org} item={{ tab: "settings" }} current={settings === "org"}>
          <Icon name="gear" />
          <span>{t("repo.settings")}</span>
        </OrgLink>
      )}
    </>
  );
}

function Tab({ item, label, children }: { item: NavItem; label?: string; children?: ReactNode }) {
  const t = useT("shell");
  return (
    <NavLink item={item} aria-label={label}>
      <Icon name={item.icon} />
      <span>{t(item === todoItem ? "repo.todo" : item === reposItem ? "nav.repos" : item.labelKey)}</span>
      {children}
    </NavLink>
  );
}

function MainStrip() {
  const t = useT("shell");
  const { unread = 0, todos = 0 } = useCounts();
  const { toggleSidebar } = useShell();
  return (
    <>
      <Tab item={homeItem} />
      <Tab item={inboxItem} label={unread ? t(unread === 1 ? "bell.unreadOne" : "bell.unread", { count: unread }) : undefined}><Badge n={unread} /></Tab>
      <Tab item={todoItem} label={todos ? withCount(t, t("nav.todo"), todos) : t("nav.todo")}><Badge n={todos} /></Tab>
      <Tab item={reposItem} />
      <button type="button" onClick={toggleSidebar}>
        <Icon name="menu" />
        <span>{t("nav.more")}</span>
      </button>
    </>
  );
}

function PublicStrip() {
  const t = useT("shell");
  const next = useNextHere();
  return (
    <>
      <Tab item={exploreItem} />
      <ShellLink to="/login" search={next}>
        <Icon name="user" />
        <span>{t("nav.signIn")}</span>
      </ShellLink>
    </>
  );
}
