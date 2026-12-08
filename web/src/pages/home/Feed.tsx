import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { useUserActivity, type ActivityItem } from "../../api/personal.ts";
import { addDays, localDay } from "../../api/todos.ts";
import { currentLocale } from "../../i18n/locale.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, BotMark, Icon, InitialsAvatar, type IconName } from "../../ui/index.ts";
import { When } from "../code/common.tsx";

const pageSize = 20;
const maxItems = 100;
// A day this short stays in one column, so its title is never left alone at the bottom of the other.
const shortDay = 5;

const kindIcon: Record<ActivityItem["kind"], IconName> = { push: "commit", issue: "issue", pull_request: "pr", release: "tag", comment: "comment" };

function activityLink(a: ActivityItem) {
  const params = { owner: a.owner, name: a.repo };
  if (a.number > 0) {
    return a.kind === "pull_request"
      ? { to: "/$owner/$name/pulls/$number" as const, params: { ...params, number: String(a.number) } }
      : { to: "/$owner/$name/issues/$number" as const, params: { ...params, number: String(a.number) } };
  }
  return a.kind === "release" ? { to: "/$owner/$name/releases" as const, params } : { to: "/$owner/$name/commits" as const, params };
}

/** Events grouped by local day, in the order they come (newest first). */
function byDay(items: ActivityItem[]) {
  const days = new Map<string, ActivityItem[]>();
  for (const a of items) {
    const day = localDay(new Date(a.createdAt));
    days.set(day, [...(days.get(day) ?? []), a]);
  }
  return [...days];
}

function useDayLabel() {
  const t = useT("home");
  const today = localDay();
  return (day: string, at: string) => {
    if (day === today) return t("activity.today");
    if (day === addDays(today, -1)) return t("activity.yesterday");
    const recent = day > addDays(today, -7);
    return new Date(at).toLocaleDateString(currentLocale(), recent ? { weekday: "long" } : { day: "numeric", month: "long", year: day.slice(0, 4) === today.slice(0, 4) ? undefined : "numeric" });
  };
}

export function Feed() {
  const t = useT("home");
  const label = useDayLabel();
  const [limit, setLimit] = useState(pageSize);
  const feed = useUserActivity({ offset: 0, limit });
  const items = feed.data ?? [];
  return (
    <section aria-labelledby="hp-act-h">
      <div className="ui-sech">
        <h2 id="hp-act-h">{t("activity.title")}</h2>
      </div>
      {feed.isPending ? (
        <p className="hp-note" role="status">{t("loading")}</p>
      ) : feed.isError ? (
        <p className="hp-note" role="alert">{t("activity.error")}</p>
      ) : items.length === 0 ? (
        <p className="hp-note">{t("activity.empty")}</p>
      ) : (
        <>
          <div className="hp-act">
            {byDay(items).map(([day, list]) => (
              <div key={day} className={list.length <= shortDay ? "hp-day hp-day-s" : "hp-day"}>
                <h3>{label(day, list[0]?.createdAt ?? day)}</h3>
                <ol>
                  {list.map((a) => <Event key={a.id} a={a} />)}
                </ol>
              </div>
            ))}
          </div>
          {items.length >= limit && limit < maxItems && (
            <button type="button" className="hp-more" disabled={feed.isFetching} onClick={() => setLimit((n) => Math.min(maxItems, n + pageSize))}>
              {feed.isFetching ? t("loading") : t("activity.more")}
            </button>
          )}
        </>
      )}
    </section>
  );
}

function Event({ a }: { a: ActivityItem }) {
  const t = useT("home");
  const key = `act.${a.kind}.${a.action}`;
  const text = t(key);
  return (
    <li className="hp-ev">
      {/* No actor means the server itself did it: the GitHub sync or an import. */}
      <InitialsAvatar name={a.actor || "ErvisioSync"} size={24} />
      <div className="hp-evb">
        {a.actor ? <><b>{a.actor}</b> <BotMark login={a.actor} /></> : <><b>ErvisioSync</b> <Badge>{t("act.bot")}</Badge></>}{" "}
        {text === key ? a.action : text}{" "}
        <Link to="/$owner/$name" params={{ owner: a.owner, name: a.repo }}><b>{a.fullName}</b></Link>
        {a.title && (
          <Link {...activityLink(a)} className="hp-what">
            <Icon name={kindIcon[a.kind]} className={a.action === "merged" ? "ui-st-merged" : a.action === "opened" ? "ui-st-open" : "hp-muted"} />
            {a.number > 0 && <code>#{a.number}</code>}
            <span>{a.title}</span>
          </Link>
        )}
      </div>
      <span className="ui-tm"><When iso={a.createdAt} /></span>
    </li>
  );
}
