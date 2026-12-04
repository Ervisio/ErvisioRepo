import { Link } from "@tanstack/react-router";
import type { CSSProperties } from "react";
import type { UserSummary } from "../../api/identity.ts";
import { dueState, localDay, parseDay, statusOf, type TodoItem, type TodoLink, type TodoScope } from "../../api/todos.ts";
import { currentLocale } from "../../i18n/locale.ts";
import type { QuickParse } from "./parse.ts";
import { useT } from "../../i18n/useT.ts";
import { AvatarImg } from "../../ui/AvatarImg.tsx";
import { Icon, InitialsAvatar, type IconName } from "../../ui/index.ts";

/* Small pieces shared by the list rows, the Kanban cards, the detail and My ToDo (round 033 B). */

const hues = ["--h-file", "--h-log", "--h-usr", "--h-plg", "--h-term", "--h-svc"];

/** Category colour by position: a dot, never text. */
export const categoryStyle = (index: number) => ({ "--c": `var(${hues[index % hues.length]})` }) as CSSProperties;

export function CategoryName({ name, index }: { name: string; index?: number }) {
  return (
    <span className={index === undefined ? "td-cat td-cat-none" : "td-cat"} style={index === undefined ? undefined : categoryStyle(index)}>
      {name}
    </span>
  );
}

/** Three-state box: empty = to do, half = in progress, filled = done. Click checks or unchecks. */
export function TodoCheck({ item, disabled, onToggle }: { item: TodoItem; disabled?: boolean; onToggle: () => void }) {
  const t = useT("todo");
  const status = statusOf(item);
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={status === "done" ? true : status === "doing" ? "mixed" : false}
      aria-label={t("check", { title: item.title })}
      title={t(`status.${status}`)}
      className={`td-cb td-cb-${status}`}
      disabled={disabled}
      onClick={onToggle}
    />
  );
}

/** Due day as plain text: today / tomorrow / yesterday, the weekday within a week, else the date. */
export function useDueLabel() {
  const t = useT("todo");
  const locale = currentLocale();
  return (due: string, today = localDay()) => {
    const day = parseDay(due);
    const diff = Math.round((day.getTime() - parseDay(today).getTime()) / 86_400_000);
    if (diff === 0) return t("due.today");
    if (diff === 1) return t("due.tomorrow");
    if (diff === -1) return t("due.yesterday");
    const sameYear = day.getFullYear() === parseDay(today).getFullYear();
    return day.toLocaleDateString(locale, diff > 1 && diff < 7
      ? { weekday: "short", day: "numeric", month: "short" }
      : { day: "numeric", month: "short", year: sameYear ? undefined : "numeric" });
  };
}

export function DueText({ item }: { item: TodoItem }) {
  const t = useT("todo");
  const label = useDueLabel();
  if (!item.due) return <span className="td-due" />;
  const state = dueState(item);
  return (
    <time className={state ? `td-due td-due-${state}` : "td-due"} dateTime={item.due} title={t("due.title", { date: parseDay(item.due).toLocaleDateString(currentLocale(), { dateStyle: "full" }) })}>
      {label(item.due)}
      {state === "late" && <span className="sr-only">{` (${t("due.late")})`}</span>}
    </time>
  );
}

/** 20 px avatar of the assignee, or a dashed person when nobody is assigned. */
export function Assignee({ user, size = 20 }: { user?: UserSummary; size?: number }) {
  const t = useT("todo");
  if (!user) {
    return (
      <span className="td-nob" role="img" aria-label={t("unassigned")} title={t("unassigned")} style={{ width: size, height: size }}>
        <Icon name="user" />
      </span>
    );
  }
  const name = user.displayName || user.username;
  return (
    <span className="td-av" role="img" aria-label={t("assignedTo", { name })} title={name}>
      <AvatarImg src={user.avatarUrl} size={size} radius="50%">
        <InitialsAvatar name={user.username} size={size} />
      </AvatarImg>
    </span>
  );
}

/** Flag and link marks of a row: the flag only for high priority, the link mark only when there are links. */
export function RowMarks({ item }: { item: TodoItem }) {
  const t = useT("todo");
  const links = item.links?.length ?? 0;
  return (
    <>
      {item.priority === "high" && (
        <span className="td-flag" role="img" aria-label={t("priority.high")} title={t("priority.high")}>
          <Icon name="flag" />
        </span>
      )}
      {links > 0 && (
        <span className="td-lnk" role="img" aria-label={t(links === 1 ? "links.one" : "links.other", { count: links })} title={t(links === 1 ? "links.one" : "links.other", { count: links })}>
          <Icon name="link" />
        </span>
      )}
    </>
  );
}

const linkIcons: Record<TodoLink["kind"], IconName> = { issue: "issue", pull: "pr", branch: "branch", commit: "commit" };

/** Repository a link points to: its own repo, else the list's repository. */
function linkRepo(link: TodoLink, scope: TodoScope) {
  if (link.repo) {
    const [owner, name] = link.repo.split("/");
    return owner && name ? { owner, name } : undefined;
  }
  return "org" in scope ? undefined : scope;
}

export function linkLabel(link: TodoLink) {
  const prefix = link.repo ? `${link.repo}` : "";
  if (link.kind === "issue" || link.kind === "pull") return `${prefix}#${link.ref}`;
  if (link.kind === "commit") return `${prefix ? `${prefix}@` : ""}${link.ref.slice(0, 7)}`;
  return prefix ? `${prefix}:${link.ref}` : link.ref;
}

/** A link of an item: typed icon (state colour for issues and pull requests), mono reference and title. */
export function LinkChip({ link, scope }: { link: TodoLink; scope: TodoScope }) {
  const t = useT("todo");
  const repo = linkRepo(link, scope);
  const tone = link.state ? ` td-lk-${link.state}` : "";
  const body = (
    <>
      <Icon name={linkIcons[link.kind]} />
      <span className="td-lk-ref">{linkLabel(link)}</span>
      {link.title && <span className="td-lk-t">{link.title}</span>}
      {link.state && <span className="sr-only">{` (${t(`linkState.${link.state}`)})`}</span>}
    </>
  );
  const cls = `td-lk td-lk-${link.kind}${tone}`;
  if (!repo) return <span className={cls}>{body}</span>;
  const params = { owner: repo.owner, name: repo.name };
  switch (link.kind) {
    case "issue":
      return <Link className={cls} to="/$owner/$name/issues/$number" params={{ ...params, number: link.ref }}>{body}</Link>;
    case "pull":
      return <Link className={cls} to="/$owner/$name/pulls/$number" params={{ ...params, number: link.ref }}>{body}</Link>;
    case "commit":
      return <Link className={cls} to="/$owner/$name/commit/$sha" params={{ ...params, sha: link.ref }}>{body}</Link>;
    default:
      return <Link className={cls} to="/$owner/$name" params={params} search={{ ref: link.ref }}>{body}</Link>;
  }
}

/** What a quick add line understood (assignee, due day, priority), shown beside the field. */
export function QuickHints({ id, parsed }: { id: string; parsed: QuickParse }) {
  const t = useT("todo");
  const label = useDueLabel();
  const parts = [
    parsed.assignee && t("hints.assignee", { name: parsed.assignee.username }),
    parsed.due && t("hints.due", { date: label(parsed.due) }),
    parsed.priority && t("hints.priority", { priority: t(`priority.${parsed.priority}`) }),
  ].filter(Boolean);
  return (
    <span id={id} className="td-hints">
      {parts.length > 0 && <span className="sr-only">{parts.join(", ")}</span>}
      {parsed.assignee && <span className="td-hint" aria-hidden="true"><Assignee user={parsed.assignee} size={16} />{parsed.assignee.username}</span>}
      {parsed.due && <span className="td-hint" aria-hidden="true"><Icon name="calendar" />{label(parsed.due)}</span>}
      {parsed.priority && <span className={`td-hint td-prio td-prio-${parsed.priority}`} aria-hidden="true"><Icon name="flag" />{t(`priority.${parsed.priority}`)}</span>}
    </span>
  );
}
