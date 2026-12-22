import { message, messageKeys } from "../i18n/useT.ts";
import type { IconName, SettingsOption } from "../ui/index.ts";
import type { SettingsKind } from "../ui/shell/nav.tsx";
import type { TrailLink } from "../ui/shell/trail.ts";
import { generalSections, sectionOf } from "./admin/settingsCatalog.ts";

// What the search of the settings finds besides the names of the sections, for the menus of the settings and for the
// palette: the single options, by the message keys the pages show. An option left out here is still found through its
// section; a section left out here is still in its menu, only not in the palette.

type Key = readonly [namespace: string, key: string];
export type SettingsEntry = {
  /** The id of the section, as in the menu and in the address. */
  id: string;
  icon: IconName;
  label: string;
  options: SettingsOption[];
};

const entry = (icon: IconName, id: string, ns: string, label: string, options: (string | Key | SettingsOption)[] = []): SettingsEntry => ({
  id, icon, label: message(ns, label),
  options: options.map((o) => (typeof o === "string" ? { label: message(ns, o) } : "label" in o ? o : { label: message(o[0], o[1]) })),
});

const account = (icon: IconName, id: string, options?: (string | Key)[]) => entry(icon, id, "account", `tab.${id}`, options);
const repo = (icon: IconName, id: string, options?: (string | Key)[]) => entry(icon, id, "repos", `settings.section.${id}`, options);
const org = (icon: IconName, id: string, options?: (string | Key)[]) => entry(icon, id, "org", id === "settings" ? "settings.general" : `tab.${id}`, options);

/** The instance settings come from their catalogue: every "set.<key>" message is an option of its section. */
const instance = (sections: readonly string[]): SettingsOption[] =>
  messageKeys("admin", "set.").flatMap((k) => {
    const section = k.endsWith(".d") ? undefined : sectionOf(k.slice(4));
    return section && sections.includes(section) ? [{ label: message("admin", k), link: { to: "/admin/settings/$section", params: { section } } }] : [];
  });

/** Where a section is. `at` is the repository or the organization. */
export function settingsLink(kind: SettingsKind, id: string, at: { owner?: string; name?: string; org?: string }): TrailLink {
  switch (kind) {
    case "account":
      return { to: "/settings", search: { section: id === "profile" ? undefined : id } };
    case "repo":
      return { to: "/$owner/$name/settings", params: { owner: at.owner, name: at.name }, search: { section: id === "general" ? undefined : id } };
    case "org":
      return { to: "/orgs/$org", params: { org: at.org }, search: { tab: id } };
    case "admin":
      if (id === "overview") return { to: "/admin" };
      if (["settings", "auth", "email"].includes(id)) return { to: "/admin/settings/$section", params: { section: id === "settings" ? generalSections[0] : id } };
      return { to: `/admin/${id}` };
  }
}

/** The options of a section, for the search of a settings menu. */
export function optionsOf(kind: SettingsKind): (id: string) => SettingsOption[] {
  const all = new Map(settingsIndex(kind).map((e) => [e.id, e.options]));
  return (id) => all.get(id) ?? [];
}

export function settingsIndex(kind: SettingsKind): SettingsEntry[] {
  switch (kind) {
    case "account":
      return [
        account("user", "profile", ["profile.username", "profile.displayName", "profile.avatar", "profile.locale", "details.bio", "details.website", "details.social", "details.timezone", "details.email", "details.orgOrder"]),
        account("info", "emails", ["emails.new"]),
        account("bell", "notifications", ["notif.email"]),
        account("layers", "appearance", ["appearance.theme", "appearance.accent", "appearance.density", "appearance.width", "appearance.sidebar", "appearance.sidebarReading", "appearance.splitView", "appearance.singleKeys"]),
        account("shield", "security", ["password.title", "totp.title", "passkeys.title", "recovery.codes"]),
        account("clock", "sessions", ["trusted.title"]),
        account("terminal", "ervisiocode-devices"),
        account("code", "keys", ["ssh.title", "gpg.title"]),
        account("link", "credentials", [["imports", "cred.title"]]),
        account("users", "linked"),
        account("check", "applications"),
        account("globe", "ai-connections", [["connectors", "git.title"], ["connectors", "destructive.title"]]),
        account("pkg", "installations"),
        account("grid", "apps"),
        account("cpu", "oauth-apps"),
        account("lock", "tokens"),
      ];
    case "repo":
      return [
        repo("gear", "general", ["create.name", "create.descriptionLabel", "create.visibility", "settings.image", "sections.title", "defaultBranch.title", "presence.enabled", "size.breakdown.title", "transfer.title", "delete.title"]),
        repo("users", "collaborators"),
        repo("layers", "labels"),
        repo("clock", "milestones"),
        repo("shield", "protection", [["protection", "branch.f.requiredApprovals"], ["protection", "branch.f.requiredStatusChecks"], ["protection", "branch.f.adminsBypass"]]),
        repo("tag", "tags"),
        repo("bell", "hooks"),
        repo("branch", "github", [["github", "conn.title"], ["github", "import.title"], ["github", "sync.title"]]),
        repo("link", "remote", [["imports", "rlink.modeLabel"]]),
        repo("fork", "upstream", [["imports", "upstream.autoSync"], ["imports", "upstream.unlink"]]),
        repo("lock", "secrets"),
        repo("code", "variables"),
        repo("grid", "environments", [["actions", "environments.reviewersLabel"]]),
        repo("cpu", "runners"),
        repo("layers", "build-cache", [["actions", "bc.enabled"], ["actions", "bc.keep"], ["actions", "bc.folders"], ["actions", "bc.list.title"]]),
        repo("db", "caches"),
      ];
    case "org":
      return [
        org("gear", "settings", ["settings.image", "settings.displayName", "settings.description", "settings.basePermission", "danger.title"]),
        org("bell", "hooks"),
        org("link", "credentials", [["imports", "cred.title"]]),
        org("pkg", "installations"),
        org("grid", "apps"),
        org("cpu", "oauth-apps"),
        org("lock", "secrets"),
        org("code", "variables"),
        org("cpu", "runners"),
      ];
    case "admin":
      return [
        entry("info", "overview", "admin", "overview.title", ["ov.requests", "ov.jobs"]),
        entry("users", "users", "admin", "nav.users"),
        entry("mail", "invites", "admin", "nav.invites"),
        entry("db", "storage", "admin", "storage.title", ["storage.caches"]),
        entry("cpu", "runners", "admin", "nav.runners"),
        entry("link", "connectors", "admin", "nav.connectors"),
        entry("download", "updates", "admin", "nav.updates", ["updates.auto"]),
        entry("gear", "settings", "admin", "nav.settings", instance(generalSections)),
        entry("lock", "auth", "admin", "section.auth", instance(["auth"])),
        entry("mail", "email", "admin", "section.email", instance(["email"])),
        entry("book", "audit", "admin", "audit.title"),
      ];
  }
}
