import { Link } from "@tanstack/react-router";
import type { UseQueryResult } from "@tanstack/react-query";
import { useOrgLanguages, useWeeklyActivity } from "../../api/profile.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { AvatarImg } from "../../ui/AvatarImg.tsx";
import { Icon, InitialsAvatar } from "../../ui/index.ts";
import { When } from "../code/common.tsx";
import { LangTag, Sparkline } from "../repos/RepoList.tsx";
import { ShortWhen } from "./ShortWhen.tsx";

const fallbackCards = 6;
const recentChips = 4;

export function RepoAvatar({ repo: r, size }: { repo: Repo; size: number }) {
  const src = r.avatarUrl || r.ownerAvatarUrl;
  const square = !!r.avatarUrl || r.ownerKind === "org";
  return (
    <span className={square ? "hp-av hp-av-sq" : "hp-av"}>
      <AvatarImg src={src} size={size} radius={square ? Math.round(size / 4) : "50%"}>
        <InitialsAvatar name={r.owner} size={size} />
      </AvatarImg>
    </span>
  );
}

/** Pinned repositories (else the latest updated ones) as cards, then the other recent ones as chips. */
export function Launchpad({ repos, pins }: { repos: UseQueryResult<Repo[]>; pins: UseQueryResult<Repo[]> }) {
  const t = useT("home");
  const all = [...(repos.data ?? [])].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  const pinned = pins.data ?? [];
  const cards = pinned.length > 0 ? pinned : all.slice(0, fallbackCards);
  const shown = new Set(cards.map((r) => r.fullName));
  const recent = all.filter((r) => !shown.has(r.fullName)).slice(0, recentChips);
  const loading = pins.isPending || (pinned.length === 0 && repos.isPending);

  // Nothing to launch (only pending work): leave the section out.
  if (!loading && !repos.isError && cards.length === 0) return null;
  return (
    <section aria-labelledby="hp-repos-h">
      <div className="ui-sech">
        <h2 id="hp-repos-h">{pinned.length > 0 || loading ? t("repos.pinned") : t("repos.latest")}</h2>
        {!loading && cards.length > 0 && <span className="ui-n">{cards.length}</span>}
        <Link to="/repos">{pinned.length > 0 ? t("repos.editPins") : t("repos.pin")}</Link>
      </div>
      {loading ? (
        <p className="hp-note" role="status">{t("loading")}</p>
      ) : cards.length > 0 ? (
        <RepoGrid repos={cards} />
      ) : null}
      {repos.isError ? (
        <p className="hp-note" role="alert">{t("repos.error")}</p>
      ) : (
        !loading && (
          <ul className="hp-recent" aria-label={t("repos.recent")}>
            {recent.length > 0 && <li className="hp-lbl" aria-hidden="true">{t("repos.recent")}</li>}
            {recent.map((r) => (
              <li key={r.id}>
                <Link to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="hp-chip">
                  <RepoAvatar repo={r} size={20} />
                  <span><span className="hp-chip-o">{r.owner}/</span><b>{r.name}</b></span>
                  <small><ShortWhen iso={r.updatedAt} /></small>
                </Link>
              </li>
            ))}
            {repos.data && (
              <li>
                <Link to="/repos" className="hp-chip hp-chip-all">
                  <b>{t("repos.all")}</b>
                  <span className="ui-n">{repos.data.length >= 100 ? "100+" : repos.data.length}</span>
                </Link>
              </li>
            )}
          </ul>
        )
      )}
    </section>
  );
}

export function RepoGrid({ repos }: { repos: Repo[] }) {
  const activity = useWeeklyActivity(repos.map((r) => r.id));
  return (
    <ul className="hp-cards">
      {repos.map((r) => <li key={r.id}><RepoCard repo={r} weeks={activity.data?.get(r.id)} /></li>)}
    </ul>
  );
}

function RepoCard({ repo: r, weeks }: { repo: Repo; weeks?: number[] }) {
  const t = useT("home");
  const tr = useT("repos");
  // The organization endpoint never restores a cold repository; there is no such source for user repositories.
  const languages = useOrgLanguages(r.owner, r.ownerKind === "org");
  const lang = languages.data?.repos.find((l) => l.name === r.name);
  return (
    <Link to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="hp-card">
      <span className="hp-top">
        <RepoAvatar repo={r} size={32} />
        <span className="hp-name">
          <span>{r.owner}</span>
          <b>{r.name}</b>
        </span>
        <span className="rl-vis hp-vis">
          {r.visibility === "private" && <Icon name="lock" />}
          {tr(`visibility.${r.visibility}`)}
        </span>
      </span>
      <span className="hp-desc">{r.description || t("repos.noDescription")}</span>
      <span className="hp-spark">{weeks && <Sparkline weeks={weeks} area />}</span>
      <span className="hp-meta">
        {lang && <LangTag language={lang.language} color={lang.color} />}
        <span className="rl-stat">
          <Icon name="star" />
          {r.starsCount}
          <span className="sr-only">{t("repos.stars")}</span>
        </span>
        <span className="hp-upd"><When iso={r.updatedAt} /></span>
      </span>
    </Link>
  );
}
