import { Link, useNavigate } from "@tanstack/react-router";
import { useId, useState, type KeyboardEvent, type ReactNode } from "react";
import { useContributions } from "../../api/profile.ts";
import type { Repo } from "../../api/repos.ts";
import { currentLocale } from "../../i18n/locale.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Icon } from "../../ui/index.ts";
import { RepoAvatar } from "./Repos.tsx";
import type { Brief } from "./useBrief.ts";

const stripWeeks = 20;
const maxResults = 8;

function greeting(hour: number) {
  if (hour >= 5 && hour < 12) return "greet.morning";
  return hour >= 12 && hour < 18 ? "greet.afternoon" : "greet.evening";
}

export function Header({ username, brief, repos, pins, fresh, onCreate }: { username: string; brief: Brief; repos?: Repo[]; pins?: Repo[]; fresh: boolean; onCreate: () => void }) {
  const t = useT("home");
  const now = new Date();
  return (
    <header className="hp-head">
      <div className="hp-hi">
        <p className="hp-date">{now.toLocaleDateString(currentLocale(), { weekday: "long", day: "numeric", month: "long" })}</p>
        <p className="hp-greet">{fresh ? t("greet.welcome", { name: username }) : t(greeting(now.getHours()), { name: username })}</p>
        {fresh ? <p className="hp-sum">{t("sum.fresh")}</p> : <Summary brief={brief} />}
        {!fresh && username && <Strip username={username} />}
      </div>
      <div className="hp-jump" role="search">
        {fresh ? <PublicSearch /> : <Finder repos={repos} pins={pins} />}
        {!fresh && (
          <div className="hp-btns">
            <Button variant="primary" icon="plus" onClick={onCreate}>{t("new")}</Button>
            <Link to="/new/import" className="ui-btn ui-btn-secondary">
              <Icon name="download" />
              {t("import")}
            </Link>
          </div>
        )}
      </div>
    </header>
  );
}

/** One line where every figure is a link; zero parts are left out. */
function Summary({ brief }: { brief: Brief }) {
  const t = useT("home");
  const label = (key: string, count: number) => t(`sum.${key}.${count === 1 ? "one" : "other"}`);
  const part = (count: number, key: string, more = false) => (
    <>
      <b>{count}{more ? "+" : ""}</b> <span>{label(key, count)}</span>
    </>
  );
  const parts: ReactNode[] = [];
  const reviews = brief.review.data?.totalCount ?? 0;
  if (reviews > 0) {
    parts.push(<Link key="review" to="/notifications" search={{ filter: "review" }} className="hp-s-rev">{part(reviews, "review")}</Link>);
  }
  const failed = brief.failed.length;
  if (failed > 0) {
    const only = failed === 1 ? brief.failed[0] : undefined;
    parts.push(<a key="run" href={only?.url ?? "#hp-eye"} className="hp-s-err">{part(failed, "run", brief.failedMore)}</a>);
  }
  if (brief.due.length > 0) {
    parts.push(<Link key="todo" to="/todo" className="hp-s-warn">{part(brief.due.length, brief.late ? "late" : "todo")}</Link>);
  }
  if (parts.length === 0) {
    const text = brief.pending ? t("loading") : brief.failing ? t("sum.unknown") : t("sum.calm");
    return <p className="hp-sum" role="status">{text}</p>;
  }
  return (
    <ul className="hp-sum hp-sum-l" aria-label={t("sum.label")}>
      {parts.map((p, i) => <li key={i}>{p}</li>)}
    </ul>
  );
}

/** One cell per week for the last weeks; hidden when the calendar cannot be read. */
function Strip({ username }: { username: string }) {
  const t = useT("home");
  const cal = useContributions(username).data;
  if (!cal) return null;
  const to = Date.parse(`${cal.to}T00:00:00Z`);
  const weeks = new Array<number>(stripWeeks).fill(0);
  for (const d of cal.days) {
    const ago = Math.floor((to - Date.parse(`${d.date}T00:00:00Z`)) / (7 * 86_400_000));
    if (ago >= 0 && ago < stripWeeks) weeks[stripWeeks - 1 - ago] = (weeks[stripWeeks - 1 - ago] ?? 0) + d.count;
  }
  const max = Math.max(1, ...weeks);
  const total = weeks.reduce((a, b) => a + b, 0);
  const summary = t("contrib.summary", { count: total, weeks: stripWeeks });
  return (
    <div className="hp-contrib">
      <div className="hp-heat" role="img" aria-label={summary}>
        {weeks.map((n, i) => <i key={i} data-l={n === 0 ? 0 : Math.ceil((n / max) * 4)} />)}
      </div>
      <span aria-hidden="true">{summary}</span>
      <Link to="/$owner" params={{ owner: username }}>{t("contrib.profile")}</Link>
    </div>
  );
}

/** Jump to one of my repositories: type to filter, arrows to move, Enter or a click to open. */
function Finder({ repos, pins }: { repos?: Repo[]; pins?: Repo[] }) {
  const t = useT("home");
  const navigate = useNavigate();
  const id = useId();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [at, setAt] = useState(0);

  const pinned = pins ?? [];
  const names = new Set(pinned.map((r) => r.fullName));
  const all = [...pinned, ...(repos ?? []).filter((r) => !names.has(r.fullName)).sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))];
  const needle = query.trim().toLowerCase();
  const results = needle ? all.filter((r) => r.fullName.toLowerCase().includes(needle)).slice(0, maxResults) : [];
  const shown = open && needle !== "";
  const active = Math.min(at, Math.max(0, results.length - 1));

  const go = (r: Repo) => void navigate({ to: "/$owner/$name", params: { owner: r.owner, name: r.name } });
  const onKey = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      setQuery("");
    } else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      setOpen(true);
      if (results.length) setAt((active + (e.key === "ArrowDown" ? 1 : results.length - 1)) % results.length);
    } else if (e.key === "Enter") {
      const hit = results[active];
      if (hit) go(hit);
    }
  };
  const count = repos?.length;
  return (
    <div className="hp-combo">
      <label className="hp-find">
        <Icon name="search" />
        <span className="sr-only">{t("find.label")}</span>
        <input
          type="search"
          role="combobox"
          aria-autocomplete="list"
          aria-expanded={shown && results.length > 0}
          aria-controls={id}
          aria-activedescendant={shown && results.length > 0 ? `${id}-${active}` : undefined}
          autoComplete="off"
          placeholder={t("find.placeholder")}
          value={query}
          onChange={(e) => { setQuery(e.target.value); setOpen(true); setAt(0); }}
          onFocus={() => setOpen(true)}
          onBlur={() => setOpen(false)}
          onKeyDown={onKey}
        />
        {count !== undefined && <small>{t(count === 1 ? "find.count.one" : "find.count.other", { count: count >= 100 ? "100+" : count })}</small>}
      </label>
      <ul id={id} role="listbox" aria-label={t("find.results")} className="hp-results" hidden={!shown || results.length === 0}>
        {results.map((r, i) => (
          <li key={r.id} id={`${id}-${i}`} role="option" aria-selected={i === active} onMouseDown={(e) => e.preventDefault()} onMouseEnter={() => setAt(i)} onClick={() => go(r)}>
            <RepoAvatar repo={r} size={20} />
            <span>{r.fullName}</span>
            {r.visibility !== "public" && <Icon name="lock" />}
          </li>
        ))}
      </ul>
      <p className={shown && results.length === 0 && repos ? "hp-results hp-nomatch" : "sr-only"} role="status">
        {shown && results.length === 0 && repos ? t("find.none") : ""}
      </p>
    </div>
  );
}

function PublicSearch() {
  const t = useT("home");
  const navigate = useNavigate();
  const [query, setQuery] = useState("");
  return (
    <form onSubmit={(e) => { e.preventDefault(); void navigate({ to: "/explore", search: { q: query.trim() || undefined } }); }}>
      <label className="hp-find">
        <Icon name="search" />
        <span className="sr-only">{t("find.public")}</span>
        <input type="search" autoComplete="off" placeholder={t("find.public")} value={query} onChange={(e) => setQuery(e.target.value)} />
      </label>
    </form>
  );
}
