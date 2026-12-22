// What the UI knows about each editable instance setting: the section it lives in, the fixed set
// of values where there is one, and the format hint for text values. The server owns validation;
// the value type (switch, number, text, list) comes from the value the API returns.

export const settingSections = ["auth", "registration", "email", "git", "actions", "webhooks", "ai", "server"] as const;
export type SettingSection = (typeof settingSections)[number];
/** Sections reached through the "Settings" entry; auth and email have their own. */
export const generalSections = ["server", "registration", "git", "actions", "webhooks", "ai"] as const satisfies readonly SettingSection[];
export const isSettingSection = (s: string): s is SettingSection => (settingSections as readonly string[]).includes(s);

export type SettingFormat = "duration" | "size";

const enums: Record<string, readonly string[]> = {
  "security.registration": ["open", "invite", "closed"],
  "security.user_directory": ["shared", "instance"],
  "security.app_registration": ["everyone", "org_owners", "admins"],
  "auth.require_2fa": ["off", "admins", "all"],
  "auth.login_challenge": ["proof", "wait"],
  "log.level": ["debug", "info", "warn", "error"],
  "log.format": ["json", "text"],
  "mail.tls": ["starttls", "tls", "none"],
};

const sizes = new Set(["git.max_push_size", "actions.cache_max_repo_size", "actions.build_cache_repo_size", "actions.build_cache_runner_size"]);
const durationKey = /(_ttl|_timeout|_max_age|_backoff_base|_backoff_max|_grace_time|_offline_after|_retention|^git\.max_duration|^mail\.timeout|^webhooks\.timeout)$/;

/** Section of a setting; undefined for the ones the server keeps only for old files (ui.default_layout). */
export function sectionOf(key: string): SettingSection | undefined {
  if (key === "server.ssh_listen") return "git";
  switch (key.split(".")[0]) {
    case "auth": return "auth";
    case "security": return "registration";
    case "mail": return "email";
    case "git":
    case "ssh": return "git";
    case "actions": return "actions";
    case "webhooks": return "webhooks";
    case "mcp": return "ai";
    case "ui": return undefined;
    default: return "server";
  }
}

/** i18n key of an option: the same word can mean different things in two settings. */
export const enumLabel = (key: string, option: string): string => (key === "auth.require_2fa" ? `enum.2fa.${option}` : `enum.${option}`);

export const enumValues = (key: string): readonly string[] | undefined => enums[key];

export function formatOf(key: string): SettingFormat | undefined {
  if (sizes.has(key)) return "size";
  return durationKey.test(key) ? "duration" : undefined;
}
