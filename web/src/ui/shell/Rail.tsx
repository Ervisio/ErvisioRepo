import { type ReactNode } from "react";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../Icon.tsx";
import { Menu, MenuItem } from "../Menu.tsx";
import { useShell } from "./context.ts";
import { useBuilds, useCounts, usePinned, useViewer, type RepoRef } from "./data.ts";
import { exploreItem, inboxItem, mainItems, NavLink, reposItem, siteItems, todoItem, usePathname, type NavItem, withCount } from "./nav.tsx";
import { BuildDot, RepoMark } from "./RepoMark.tsx";
import { MoreMenu, OrgLink, SectionLink, useOrgPlace, useRepoPlace, type OrgPlace, type RepoPlace } from "./sections.tsx";
import { ShellLink } from "./ShellLink.tsx";
import { Logo, OrgMark } from "./Sidebar.tsx";

/**
 * The sidebar reduced to icons. Every entry has its name on hover and on focus (RailTips), which says also the state
 * its marks show; the same words are the accessible name.
 */
export function Rail() {
  const t = useT("shell");
  const { user } = useViewer();
  const place = useRepoPlace();
  const org = useOrgPlace();
  return (
    <aside className="sh-bar sh-rail" aria-label={t("sidebar.rail")}>
      <div className="sh-top"><Logo /></div>
      <div className="sh-scroll">
        {user ? <MainNav /> : <nav aria-label={t("nav.main")}><Entry item={exploreItem} /></nav>}
        {place ? <RepoIcons place={place} /> : org ? <OrgIcons place={org} /> : user && <div className="sh-cur"><SwitchButton label={t("switch.go")}><Icon name="swap" /></SwitchButton></div>}
        {user && <Pins open={place?.fullName} />}
      </div>
      {user && <SiteMenu admin={user.role === "admin"} />}
    </aside>
  );
}

const tip = (label: string) => ({ "aria-label": label, "data-tip": label });
export const Badge = ({ n }: { n: number }) => (n > 0 ? <span className="sh-badge" aria-hidden="true">{n > 99 ? "99+" : n}</span> : null);

function Entry({ item, count = 0, label }: { item: NavItem; count?: number; label?: string }) {
  const t = useT("shell");
  return (
    <NavLink item={item} className="sh-ri" {...tip(label ?? t(item.labelKey))}>
      <Icon name={item.icon} />
      <Badge n={count} />
    </NavLink>
  );
}

function MainNav() {
  const t = useT("shell");
  const { unread = 0, todos = 0 } = useCounts();
  return (
    <nav aria-label={t("nav.main")}>
      {mainItems.map((it) =>
        it === inboxItem ? (
          <Entry key={it.to} item={it} count={unread} label={unread ? t(unread === 1 ? "bell.unreadOne" : "bell.unread", { count: unread }) : undefined} />
        ) : (
          <Entry key={it.to} item={it} label={it === todoItem && todos ? withCount(t, t(it.labelKey), todos) : undefined} />
        ),
      )}
      <Entry item={reposItem} />
    </nav>
  );
}

function SwitchButton({ label, children }: { label: string; children: ReactNode }) {
  return <button type="button" className="sh-ri" onClick={useShell().openSwitcher} {...tip(label)}>{children}</button>;
}

function RepoIcons({ place }: { place: RepoPlace }) {
  const t = useT("shell");
  const { repo, nav, sub, build, owner, name } = place;
  const other = [...nav.code, ...nav.hidden].find((i) => i.sub === sub);
  const more = nav.hidden.length ? t("more.withHidden") : t("more.code");
  return (
    <nav className="sh-cur" aria-label={t("current.sections")}>
      <SwitchButton label={t("switch.from", { repo: `${owner} / ${name}`, state: build.label })}>
        <RepoMark repo={repo ?? { owner, name, ownerKind: "user", avatarUrl: "", ownerAvatarUrl: "" }} size={28} build={build} />
      </SwitchButton>
      {nav.main.map((it) => (
        <SectionLink key={it.sub} place={place} item={it} className="sh-ri" {...tip(place.label(it))}>
          <Icon name={it.icon} />
          {it.sub === "actions" ? <BuildDot build={build} /> : it.sub === "todo" && <Badge n={place.count(it.sub)} />}
        </SectionLink>
      ))}
      <MoreMenu
        place={place}
        side="right"
        trigger={
          <button type="button" className="sh-ri" aria-current={other ? "page" : undefined} {...tip(other ? `${t(other.labelKey)}. ${t("more.open")}` : more)}>
            <Icon name={other?.icon ?? "dots"} />
          </button>
        }
      />
      {nav.settings && (
        <SectionLink place={place} item={nav.settings} className="sh-ri" {...tip(t("repo.settings"))}>
          <Icon name="gear" />
        </SectionLink>
      )}
    </nav>
  );
}

function OrgIcons({ place }: { place: OrgPlace }) {
  const t = useT("shell");
  const to = useT("org");
  const signedIn = !!useViewer().user;
  return (
    <nav className="sh-cur" aria-label={t("current.sections")}>
      {signedIn ? <SwitchButton label={`${place.title}. ${t("switch.go")}`}><OrgMark place={place} /></SwitchButton> : <span className="sh-ri"><OrgMark place={place} /></span>}
      {place.tabs.map((it) => (
        <OrgLink key={it.tab} org={place.org} item={it} current={place.tab === it.tab} className="sh-ri" {...tip(to(`tab.${it.tab}`))}>
          <Icon name={it.icon} />
        </OrgLink>
      ))}
      {place.settings && (
        <OrgLink org={place.org} item={{ tab: "settings" }} current={false} className="sh-ri" {...tip(t("repo.settings"))}>
          <Icon name="gear" />
        </OrgLink>
      )}
    </nav>
  );
}

function Pins({ open }: { open?: string }) {
  const t = useT("shell");
  const list = usePinned().list.filter((r) => r.fullName !== open);
  const build = useBuilds(list.map((r) => r.fullName));
  if (list.length === 0) return null;
  return (
    <nav className="sh-pins" aria-label={t("pins.title")}>
      {list.map((r: RepoRef) => {
        const b = build(r.fullName);
        return (
          <ShellLink key={r.fullName} to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="sh-ri" {...tip(`${r.owner} / ${r.name}: ${b.label}`)}>
            <RepoMark repo={r} size={24} build={b} />
          </ShellLink>
        );
      })}
    </nav>
  );
}

/** Explore, Organizations, ErvisioCode and Administration behind one icon. */
function SiteMenu({ admin }: { admin: boolean }) {
  const t = useT("shell");
  const pathname = usePathname();
  const items = siteItems(admin);
  const label = items.map((i) => t(i.labelKey)).join(", ");
  const here = items.some((i) => pathname === i.to || pathname.startsWith(`${i.to}/`)) && !pathname.startsWith("/orgs/");
  return (
    <div className="sh-foot">
      <Menu label={t("nav.site")} side="right" trigger={<button type="button" className="sh-ri" aria-current={here ? "page" : undefined} {...tip(label)}><Icon name="grid" /></button>}>
        {items.map((it) => (
          <MenuItem key={it.to} asChild>
            <NavLink item={it}><Icon name={it.icon} />{t(it.labelKey)}</NavLink>
          </MenuItem>
        ))}
      </Menu>
    </div>
  );
}
