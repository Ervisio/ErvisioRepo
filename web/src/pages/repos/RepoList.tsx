import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type FormEvent, type ReactNode } from "react";
import { useMyOrgs, useSession } from "../../api/identity.ts";
import { useWeeklyActivity } from "../../api/profile.ts";
import { repoSize, useCreateRepo, useForkRepo, useStar, type Repo, type Visibility } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, EmptyState, FilterTag, Icon, Input, Menu, MenuItem, MenuLabel, MenuSeparator, SearchField, Select } from "../../ui/index.ts";
import { useBuilds, type Build } from "../../ui/shell/data.ts";
import { RepoMark } from "../../ui/shell/RepoMark.tsx";
import { RepoImage } from "../../ui/AvatarImg.tsx";
import { formatBytes, useRepoSize, When } from "../code/common.tsx";
import { PinButton } from "./PinButton.tsx";
import { Async, useNotify } from "../account/common.tsx";
import type { UseQueryResult } from "@tanstack/react-query";

export const visibilities: Visibility[] = ["private", "internal", "public"];

type TypeFilter = "all" | Visibility;
type SortKey = "updated" | "name" | "stars";

/** Main language of a repository, by full name; only some pages know it (the organization page). */
export type RepoLanguages = Map<string, { language: string; color: string }>;

/** Language dot and name. */
export function LangTag({ language, color }: { language: string; color: string }) {
  return (
    <span className="rl-lang">
      <i style={{ background: color }} aria-hidden="true" />
      {language}
    </span>
  );
}

/** Star of a repository row; nothing while signed out. */
function StarButton({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const signedIn = !!useSession().data;
  const star = useStar(repo.owner, repo.name);
  if (!signedIn) return null;
  const label = `${t(repo.starred ? "star.starred" : "star.star")}: ${repo.fullName}`;
  return (
    <button type="button" className="sh-ib sh-star rl-ib" aria-pressed={repo.starred} aria-label={label} title={t(repo.starred ? "star.starred" : "star.star")} disabled={star.isPending} onClick={() => star.mutate(!repo.starred)}>
      <Icon name="star" />
    </button>
  );
}

/** Activity of the last weeks as a line; flat when nothing happened. With `area` the space under it is tinted. */
export function Sparkline({ weeks, area }: { weeks: number[]; area?: boolean }) {
  const t = useT("repos");
  if (weeks.length < 2) return null;
  const max = Math.max(1, ...weeks);
  const step = 150 / (weeks.length - 1);
  const d = weeks.map((v, i) => `${i === 0 ? "M" : "L"}${(i * step).toFixed(1)} ${(25 - (v / max) * 22).toFixed(1)}`).join(" ");
  const total = weeks.reduce((a, b) => a + b, 0);
  return (
    <svg className="rl-spark" data-quiet={total === 0 || undefined} viewBox="0 0 150 28" preserveAspectRatio="none" role="img" aria-label={t("list.activity", { count: total, weeks: weeks.length })}>
      {area && <path d={`${d} V28 H0 Z`} fill="currentColor" opacity=".1" />}
      <path d={d} fill="none" stroke="currentColor" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
    </svg>
  );
}

/** One repository on a line: image with the state of its latest run, name, description, facts, last change; pin and star. */
export function RepoRow({ repo: r, showOwner, pin = true, lang, weeks, build }: { repo: Repo; showOwner?: boolean; pin?: boolean; lang?: { language: string; color: string }; weeks?: number[]; build?: Build }) {
  const t = useT("repos");
  const size = useRepoSize(r);
  return (
    <li className="ui-rw rl-row">
      <RepoMark repo={r} size={28} build={build} />
      <span className="ui-rw-t">
        <Link to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="ui-rw-n">
          {showOwner && <span className="rl-o">{r.owner} / </span>}
          {r.name}
          {build && build.mark !== "none" && <span className="sr-only">, {build.label}</span>}
        </Link>
        <span className="ui-rw-s">
          <span className="rl-desc">{r.description || t("list.noDescription")}</span>
          {lang && <LangTag {...lang} />}
          {r.starsCount > 0 && (
            <span className="rl-stat" title={t("list.stars", { count: r.starsCount })}>
              <Icon name="star" />
              {r.starsCount}
            </span>
          )}
          <span className="ui-late"><When iso={r.updatedAt} /></span>
        </span>
      </span>
      {weeks && <Sparkline weeks={weeks} />}
      <span className="ui-rw-e ui-wide rl-size" title={[size.hint, size.cache].filter(Boolean).join(". ")}>{formatBytes(repoSize(r.sizes))}</span>
      <span className="ui-rw-e rl-vis">
        <span className="ui-wide">{t(`visibility.${r.visibility}`)}</span>
        {r.visibility !== "public" && <Icon name={r.visibility === "private" ? "lock" : "users"} className="ui-icon ui-late" />}
      </span>
      <span className="ui-rw-e ui-wide rl-when"><When iso={r.updatedAt} /></span>
      <span className="rl-act ui-rw-x">
        {pin && <PinButton owner={r.owner} name={r.name} />}
        <StarButton repo={r} />
      </span>
    </li>
  );
}

/** Marks of the runs are asked for the rows somebody can see without scrolling much. */
const MARKS = 40;

/** A list of repositories with the state of their latest runs and the activity of the last weeks. */
export function RepoListRows({ repos, showOwner, pin, languages }: { repos: Repo[]; showOwner?: boolean; pin?: boolean; languages?: RepoLanguages }) {
  const activity = useWeeklyActivity(repos.slice(0, 100).map((r) => r.id));
  const build = useBuilds(repos.slice(0, MARKS).map((r) => r.fullName));
  return (
    <ul className="ui-rows" data-list=".ui-rw-n">
      {repos.map((r) => <RepoRow key={r.id} repo={r} showOwner={showOwner} pin={pin} lang={languages?.get(r.fullName)} weeks={activity.data?.get(r.id)} build={build(r.fullName)} />)}
    </ul>
  );
}

/** Repository cards in two columns: pinned or popular repositories of a profile or organization. */
export function RepoCards({ repos, showOwner, languages }: { repos: Repo[]; showOwner?: boolean; languages?: RepoLanguages }) {
  const t = useT("repos");
  return (
    <ul className="rl-pins">
      {repos.map((r) => {
        const lang = languages?.get(r.fullName);
        return (
          <li key={r.id} className="rl-pin">
            <p className="rl-pin-n">
              {r.avatarUrl ? <RepoImage src={r.avatarUrl} size={16} /> : <Icon name="book" />}
              <Link to="/$owner/$name" params={{ owner: r.owner, name: r.name }} className="rl-name">
                {showOwner ? r.fullName : r.name}
              </Link>
              <span className="rl-vis">{t(`visibility.${r.visibility}`)}</span>
            </p>
            <p className="rl-pin-d">{r.description}</p>
            <p className="rl-meta">
              {lang && <LangTag {...lang} />}
              {r.starsCount > 0 && <span className="rl-stat"><Icon name="star" />{r.starsCount}</span>}
            </p>
          </li>
        );
      })}
    </ul>
  );
}

/** The most starred repositories, then the latest updated: what a profile shows when nothing is pinned. */
export const popular = (repos: Repo[], n: number) =>
  [...repos].filter((r) => r.visibility === "public").sort((a, b) => b.starsCount - a.starsCount || b.updatedAt.localeCompare(a.updatedAt)).slice(0, n);

/**
 * Repository list with its toolbar: find by name, type, language and order, all on the loaded repositories. `lead`
 * comes after the search (the views of a page), `action` at the end.
 */
export function RepoRows({ query, showOwner, lead, action, languages, pin = true }: { query: UseQueryResult<Repo[]>; showOwner?: boolean; lead?: ReactNode; action?: ReactNode; languages?: RepoLanguages; pin?: boolean }) {
  const t = useT("repos");
  const [q, setQ] = useState("");
  const [type, setType] = useState<TypeFilter>("all");
  const [lang, setLang] = useState("");
  const [sort, setSort] = useState<SortKey>("updated");
  const needle = q.trim().toLowerCase();
  const langNames = languages ? [...new Set([...languages.values()].map((l) => l.language))].sort() : [];
  const shown = (query.data ?? [])
    .filter((r) => (type === "all" || r.visibility === type) && (!lang || languages?.get(r.fullName)?.language === lang) && (!needle || `${r.fullName} ${r.description}`.toLowerCase().includes(needle)))
    .sort((x, y) => (sort === "name" ? x.name.localeCompare(y.name) : sort === "stars" ? y.starsCount - x.starsCount || y.updatedAt.localeCompare(x.updatedAt) : y.updatedAt.localeCompare(x.updatedAt)));
  const check = (on: boolean) => (on ? "check" as const : undefined);
  return (
    <div>
      <div className="ui-tools" role="search">
        <SearchField value={q} label={t("list.find")} delay={0} onChange={setQ} />
        {lead}
        <Menu label={t("list.filters")} trigger={<Button variant="ghost" icon="filter">{t("list.filters")}</Button>}>
          <MenuLabel>{t("list.type")}</MenuLabel>
          {(["all", ...visibilities] as const).map((v) => <MenuItem key={v} icon={check(type === v)} onSelect={() => setType(v)}>{t(v === "all" ? "list.type.all" : `visibility.${v}`)}</MenuItem>)}
          {langNames.length > 0 && (
            <>
              <MenuSeparator />
              <MenuLabel>{t("list.language")}</MenuLabel>
              {["", ...langNames].map((l) => <MenuItem key={l} icon={check(lang === l)} onSelect={() => setLang(l)}>{l || t("list.language.all")}</MenuItem>)}
            </>
          )}
          <MenuSeparator />
          <MenuLabel>{t("explore.sort")}</MenuLabel>
          {(["updated", "name", "stars"] as const).map((v) => <MenuItem key={v} icon={check(sort === v)} onSelect={() => setSort(v)}>{t(`explore.sort.${v}`)}</MenuItem>)}
        </Menu>
        {type !== "all" && <FilterTag label={t(`visibility.${type}`)} remove={t("list.removeFilter", { name: t(`visibility.${type}`) })} onRemove={() => setType("all")} />}
        {lang && <FilterTag label={lang} remove={t("list.removeFilter", { name: lang })} onRemove={() => setLang("")} />}
        <span className="ui-grow" />
        {action}
      </div>
      <Async query={query} empty={<EmptyState icon="book" title={t("list.empty")} description={t("list.emptyHint")} />}>
        {() => (shown.length === 0 ? <p className="ui-note rl-none">{t("explore.noMatch")}</p> : <RepoListRows repos={shown} showOwner={showOwner} pin={pin} languages={languages} />)}
      </Async>
    </div>
  );
}

/** Dialog with the create form; with `org` the repository is created under that organization. */
/** New-repository dialog. Pass `open`/`onOpenChange` to control it from outside (the shell's New menu): then no trigger is rendered. */
export function CreateRepoDialog({ org, open: openProp, onOpenChange }: { org?: string; open?: boolean; onOpenChange?: (open: boolean) => void }) {
  const t = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const create = useCreateRepo(org);
  const [openState, setOpenState] = useState(false);
  const controlled = openProp !== undefined;
  const open = controlled ? openProp : openState;
  const setOpen = (o: boolean) => (controlled ? onOpenChange?.(o) : setOpenState(o));
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visibility, setVisibility] = useState<Visibility>("private");
  const [readme, setReadme] = useState(false);

  function submit(e: FormEvent) {
    e.preventDefault();
    create.mutate(
      { name: name.trim(), description: description.trim(), visibility, autoInit: readme },
      {
        onSuccess: (r) => {
          setOpen(false);
          setName("");
          setDescription("");
          setReadme(false);
          notify.ok(t("create.done"));
          void navigate({ to: "/$owner/$name", params: { owner: r.owner, name: r.name } });
        },
        onError: notify.fail,
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={setOpen} title={t("create.title")} description={t("create.description")} trigger={controlled ? undefined : <Button variant="primary" icon="plus">{t("create.button")}</Button>}>
      <form className="acc-form" onSubmit={submit}>
        <Input label={t("create.name")} required maxLength={100} autoComplete="off" mono value={name} onChange={(e) => setName(e.target.value)} />
        <Input label={t("create.descriptionLabel")} maxLength={350} value={description} onChange={(e) => setDescription(e.target.value)} />
        <Select label={t("create.visibility")} value={visibility} onValueChange={(v) => setVisibility(v as Visibility)} options={visibilities.map((v) => ({ value: v, label: t(`visibility.${v}`) }))} />
        <p className="ui-note">{t(`visibility.${visibility}.hint`)}</p>
        <label className="acc-check">
          <input type="checkbox" checked={readme} onChange={(e) => setReadme(e.target.checked)} />
          <span>{t("create.readme")}</span>
        </label>
        <div className="acc-actions">
          <Button variant="primary" type="submit" disabled={create.isPending}>{t("create.submit")}</Button>
          <span className="acc-grow" />
          <Link to="/new/import" search={org ? { owner: org } : {}} className="ui-btn ui-btn-ghost" onClick={() => setOpen(false)}>
            <Icon name="download" />
            {t("create.import")}
          </Link>
        </div>
      </form>
    </Dialog>
  );
}

/** Fork dialog: the copy goes to the signed-in user or to an organization they manage. */
export function ForkDialog({ repo, open: openProp, onOpenChange }: { repo: Repo; open?: boolean; onOpenChange?: (open: boolean) => void }) {
  const t = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const fork = useForkRepo(repo.owner, repo.name);
  const user = useSession().data;
  const orgs = useMyOrgs().data ?? [];
  const [openState, setOpenState] = useState(false);
  // Controlled when the caller opens it from a menu; it then renders no trigger.
  const controlled = openProp !== undefined;
  const open = controlled ? openProp : openState;
  const setOpen = (v: boolean) => (controlled ? onOpenChange?.(v) : setOpenState(v));
  const [owner, setOwner] = useState(user?.username ?? "");
  const [name, setName] = useState(repo.name);
  // The server checks the permission; this only narrows the choice.
  const owners = [user?.username ?? "", ...orgs.filter((o) => o.role === "owner" || o.role === "admin").map((o) => o.name)].filter(Boolean);

  function submit(e: FormEvent) {
    e.preventDefault();
    fork.mutate(
      { owner, name: name.trim() },
      {
        onSuccess: (r) => {
          setOpen(false);
          notify.ok(t("fork.done"));
          void navigate({ to: "/$owner/$name", params: { owner: r.owner, name: r.name } });
        },
        onError: notify.fail,
      },
    );
  }

  return (
    <Dialog open={open} onOpenChange={setOpen} title={t("fork.title", { name: repo.fullName })} description={t("fork.description")} trigger={controlled ? undefined : <Button icon="branch">{t("fork.button")}</Button>}>
      <form className="acc-form" onSubmit={submit}>
        <Select label={t("fork.owner")} value={owner} onValueChange={setOwner} options={owners.map((o) => ({ value: o, label: o }))} />
        <Input label={t("create.name")} required maxLength={100} autoComplete="off" mono value={name} onChange={(e) => setName(e.target.value)} />
        <div className="acc-actions">
          <Button variant="primary" type="submit" disabled={fork.isPending || owner === "" || name.trim() === ""}>{t("fork.submit")}</Button>
        </div>
      </form>
    </Dialog>
  );
}
