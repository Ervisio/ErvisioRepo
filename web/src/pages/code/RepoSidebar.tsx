import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { canWrite, PAGE_SIZE, useContributors, useLanguages } from "../../api/code.ts";
import { useReleases } from "../../api/releases.ts";
import type { Repo } from "../../api/repos.ts";
import { currentLocale } from "../../i18n/locale.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, Person, type IconName } from "../../ui/index.ts";
import { useRepoSize, When } from "./common.tsx";
import { RepoImage } from "../../ui/AvatarImg.tsx";
import { ForkLine } from "../imports/RepoBits.tsx";

const SHOWN_CONTRIBUTORS = 6;
const visibilityIcon: Record<Repo["visibility"], IconName> = { private: "lock", internal: "users", public: "globe" };

/** Right column of the repository home: About, Releases, Contributors and Languages. */
export function RepoSidebar({ repo, refName }: { repo: Repo; refName: string }) {
  const t = useT("code");
  return (
    <aside className="rp-side" aria-label={t("side.label")}>
      <About repo={repo} />
      <Releases repo={repo} />
      <Contributors repo={repo} refName={refName} />
      <Languages repo={repo} refName={refName} />
    </aside>
  );
}

function Group({ title, count, to, children }: { title: string; count?: string; to?: ReactNode; children: ReactNode }) {
  return (
    <section className="rp-sg">
      <h2>
        {to ?? title}
        {count !== undefined && <span className="rp-cnt">{count}</span>}
      </h2>
      {children}
    </section>
  );
}

function About({ repo }: { repo: Repo }) {
  const t = useT("code");
  const tr = useT("repos");
  const size = useRepoSize(repo);
  return (
    <Group title={t("side.about")}>
      <ForkLine repo={repo} />
      {repo.avatarUrl && <RepoImage src={repo.avatarUrl} size={40} zoom />}
      {repo.description ? <p className="rp-sd">{repo.description}</p> : <p className="rp-sd rp-none">{t("side.noDescription")}</p>}
      <ul className="rp-sf">
        <li>
          <Icon name={visibilityIcon[repo.visibility]} />
          <span>{tr(`visibility.${repo.visibility}`)}</span>
        </li>
        <li>
          <Icon name="branch" />
          <span>
            {t("side.defaultBranch")} <code>{repo.defaultBranch}</code>
          </span>
        </li>
        <li title={size.hint}>
          <Icon name="db" />
          <span>{size.text}</span>
        </li>
        {size.cache && (
          <li title={size.cacheHint}>
            <Icon name="layers" />
            {size.manage ? (
              <Link to="/$owner/$name/actions/caches" params={{ owner: repo.owner, name: repo.name }}>
                {size.cache}
              </Link>
            ) : (
              <span>{size.cache}</span>
            )}
          </li>
        )}
      </ul>
    </Group>
  );
}

function Releases({ repo }: { repo: Repo }) {
  const t = useT("code");
  const tl = useT("releases");
  const { owner, name } = repo;
  const list = useReleases(owner, name, 0);
  if (list.isError) return null;
  const rows = list.data?.filter((r) => !r.draft);
  const latest = rows?.find((r) => r.latest) ?? rows?.[0];
  // The list is paged without a total: a full page means "at least this many".
  const capped = (list.data?.length ?? 0) === PAGE_SIZE;
  const total = rows ? `${rows.length}${capped ? "+" : ""}` : undefined;
  const all = (
    <Link to="/$owner/$name/releases" params={{ owner, name }}>
      {t("side.releases")}
      {rows && rows.length > 0 && <span className="rp-cnt">{total}</span>}
    </Link>
  );
  return (
    <Group title={t("side.releases")} to={all}>
      {rows &&
        (latest ? (
          <>
            <Link className="rp-rel" to="/$owner/$name/releases/tag/$tag" params={{ owner, name, tag: latest.tag }}>
              <Icon name="tag" />
              <b title={latest.latest ? tl("badge.latest") : undefined}>{latest.name || latest.tag}</b>
              <When iso={latest.publishedAt ?? latest.createdAt} />
            </Link>
          </>
        ) : (
          <>
            <p className="rp-sd rp-none">{t("side.noReleases")}</p>
            {canWrite(repo.permission) && (
              <Link className="rp-more" to="/$owner/$name/releases/new" params={{ owner, name }}>
                {t("side.createRelease")}
              </Link>
            )}
          </>
        ))}
    </Group>
  );
}

function Contributors({ repo, refName }: { repo: Repo; refName: string }) {
  const t = useT("code");
  const q = useContributors(repo.owner, repo.name, refName, SHOWN_CONTRIBUTORS);
  if (!q.data || q.data.items.length === 0) return null;
  const { total, items } = q.data;
  const nf = new Intl.NumberFormat(currentLocale());
  const rest = total - items.length;
  return (
    <Group title={t("side.contributors")} count={String(total)}>
      <ul className="rp-ppl">
        {items.map((c, i) => (
          <li key={i}>
            <Person size={20} name={c.name} user={c.username ? { username: c.username, avatarUrl: c.avatarUrl, source: c.source, profileUrl: c.profileUrl } : undefined} />
            <span>{t(c.commits === 1 ? "side.commits.one" : "side.commits.other", { count: nf.format(c.commits) })}</span>
          </li>
        ))}
      </ul>
      {rest > 0 && <p className="rp-sd rp-none">{t(rest === 1 ? "side.moreContributors.one" : "side.moreContributors.other", { count: rest })}</p>}
    </Group>
  );
}

function Languages({ repo, refName }: { repo: Repo; refName: string }) {
  const t = useT("code");
  const q = useLanguages(repo.owner, repo.name, refName);
  if (!q.data || q.data.items.length === 0) return null;
  const nf = new Intl.NumberFormat(currentLocale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  // The server folds the small languages into an entry named "Other".
  const items = q.data.items.map((l) => {
    const name = l.name === "Other" ? t("side.languagesOther") : l.name;
    return { ...l, name, label: `${name} ${nf.format(l.percent)}%` };
  });
  return (
    <Group title={t("side.languages")}>
      <div className="rp-lang-bar" role="img" aria-label={t("side.languagesList", { list: items.map((l) => l.label).join(", ") })}>
        {items.map((l) => (
          <span key={l.name} title={l.label} style={{ flexGrow: l.bytes, background: l.color }} />
        ))}
      </div>
      <ul className="rp-lang-key">
        {items.map((l) => (
          <li key={l.name}>
            <i style={{ background: l.color }} />
            <b>{l.name}</b>
            <span>{nf.format(l.percent)}%</span>
          </li>
        ))}
      </ul>
    </Group>
  );
}
