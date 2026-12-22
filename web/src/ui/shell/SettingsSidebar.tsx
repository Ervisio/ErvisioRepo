import { useRouter } from "@tanstack/react-router";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../Icon.tsx";
import { useShell } from "./context.ts";
import { useCounts } from "./data.ts";
import { homeItem, inboxItem, NavLink, reposItem, todoItem, type SettingsKind } from "./nav.tsx";
import { Badge } from "./Rail.tsx";
import { BuildDot } from "./RepoMark.tsx";
import { MoreMenu, OrgLink, SectionLink, useOrgPlace, useRepoPlace, type OrgPlace, type RepoPlace } from "./sections.tsx";
import { ShellLink } from "./ShellLink.tsx";
import { IconButton, Logo } from "./Sidebar.tsx";

/**
 * The sidebar in the settings of a repository, an organization, the account or the instance: the way back, one row
 * of icons for the other sections, and the menu of the settings, which SettingsLayout draws into `slot`. There is
 * never a second column of navigation.
 */
export function SettingsSidebar({ kind, back, slot }: { kind: SettingsKind; back: string; slot: (el: HTMLElement | null) => void }) {
  const t = useT("shell");
  const { openSwitcher } = useShell();
  const place = useRepoPlace();
  const org = useOrgPlace();
  return (
    <aside className="sh-bar sh-set" aria-label={t("repo.settings")}>
      <div className="sh-top">
        <Logo />
        {place ? (
          <ShellLink to="/$owner/$name" params={{ owner: place.owner, name: place.name }} className="sh-backto" aria-label={t("back.to", { name: place.name })}><Icon name="back" /><span>{place.name}</span></ShellLink>
        ) : org ? (
          <OrgLink org={org.org} item={{ tab: "repos" }} current={false} className="sh-backto" aria-label={t("back.to", { name: org.title })}><Icon name="back" /><span>{org.title}</span></OrgLink>
        ) : (
          <Back href={back} />
        )}
        {place && <IconButton icon="swap" label={t("switch.key")} onClick={openSwitcher} />}
      </div>
      {place ? <RepoIcons place={place} /> : org ? <OrgIcons place={org} /> : <MainIcons />}
      <div className="sh-scroll">
        <h2>{t(`settings.${kind}`)}</h2>
        <div ref={slot} />
      </div>
    </aside>
  );
}

/** To the last page outside the settings. */
function Back({ href }: { href: string }) {
  const t = useT("shell");
  const router = useRouter();
  return (
    <a
      href={href}
      className="sh-backto"
      onClick={(e) => {
        if (e.ctrlKey || e.metaKey || e.shiftKey || e.button !== 0) return;
        e.preventDefault();
        void router.navigate({ href });
      }}
    >
      <Icon name="back" />
      <span>{t("back.out")}</span>
    </a>
  );
}

const named = (label: string) => ({ "aria-label": label, title: label });

function RepoIcons({ place }: { place: RepoPlace }) {
  const t = useT("shell");
  return (
    <nav className="sh-row" aria-label={t("current.sections")}>
      {place.nav.main.map((it) => (
        <SectionLink key={it.sub} place={place} item={it} className="sh-ib" {...named(place.label(it))}>
          <Icon name={it.icon} />
          {it.sub === "actions" && <BuildDot build={place.build} />}
        </SectionLink>
      ))}
      <MoreMenu place={place} trigger={<button type="button" className="sh-ib" {...named(t(place.nav.hidden.length ? "more.withHidden" : "more.code"))}><Icon name="dots" /></button>} />
    </nav>
  );
}

function OrgIcons({ place }: { place: OrgPlace }) {
  const t = useT("shell");
  const to = useT("org");
  return (
    <nav className="sh-row" aria-label={t("current.sections")}>
      {place.tabs.map((it) => (
        <OrgLink key={it.tab} org={place.org} item={it} current={false} className="sh-ib" {...named(to(`tab.${it.tab}`))}>
          <Icon name={it.icon} />
        </OrgLink>
      ))}
    </nav>
  );
}

function MainIcons() {
  const t = useT("shell");
  const { unread = 0 } = useCounts();
  return (
    <nav className="sh-row" aria-label={t("nav.main")}>
      {[homeItem, inboxItem, todoItem, reposItem].map((it) => (
        <NavLink key={it.to} item={it} className="sh-ib" {...named(it === inboxItem && unread ? t(unread === 1 ? "bell.unreadOne" : "bell.unread", { count: unread }) : t(it.labelKey))}>
          <Icon name={it.icon} />
          {it === inboxItem && <Badge n={unread} />}
        </NavLink>
      ))}
    </nav>
  );
}
