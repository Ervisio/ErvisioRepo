import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { useRepoSubscription, useSetRepoSubscription, type RepoSubscription } from "../../api/notifications.ts";
import { useStar, type Repo } from "../../api/repos.ts";
import { useNextHere } from "../../auth/next.ts";
import { currentLocale } from "../../i18n/locale.ts";
import { useT } from "../../i18n/useT.ts";
import { Icon, type IconName } from "../Icon.tsx";
import { Menu, MenuItem, MenuLabel } from "../Menu.tsx";
import { useToast } from "../Toast.tsx";
import { useShell } from "./context.ts";
import { useViewer } from "./data.ts";
import { usePinToggle } from "./usePin.ts";

const count = (n: number) => new Intl.NumberFormat(currentLocale(), { notation: "compact" }).format(n);

/** Pin, Watch, Fork and Star of the open repository. Signed out, they lead to the sign-in and back. */
export function RepoActions({ repo }: { repo: Repo }) {
  const signedIn = !!useViewer().user;
  const t = useT("code");
  const tr = useT("repos");
  const shell = useShell();
  if (!signedIn) {
    return (
      <div className="sh-act" role="group" aria-label={t("head.actions")}>
        <SignInFirst icon="eye" label={t("head.watch")} />
        <SignInFirst icon="fork" label={tr("fork.button")} />
        <SignInFirst icon="star" label={t("head.star")}>{count(repo.starsCount)}</SignInFirst>
      </div>
    );
  }
  return (
    <div className="sh-act" role="group" aria-label={t("head.actions")}>
      <Pin repo={repo} />
      <Watch repo={repo} />
      <button type="button" className="sh-ib" aria-label={tr("fork.button")} title={tr("fork.button")} onClick={() => shell.fork(repo)}>
        <Icon name="fork" />
      </button>
      <Star repo={repo} />
    </div>
  );
}

function SignInFirst({ icon, label, children }: { icon: IconName; label: string; children?: ReactNode }) {
  const next = useNextHere();
  return (
    <Link to="/login" search={next} className={children ? "sh-ib sh-star" : "sh-ib"} aria-label={label} title={label}>
      <Icon name={icon} />
      {children}
    </Link>
  );
}

function Pin({ repo }: { repo: Repo }) {
  const pin = usePinToggle(repo.owner, repo.name);
  if (!pin) return null;
  return (
    <button type="button" className="sh-ib" aria-pressed={pin.pinned} aria-label={pin.label} title={pin.label} disabled={pin.pending} onClick={pin.toggle}>
      <Icon name="pin" />
    </button>
  );
}

const LEVELS: RepoSubscription["level"][] = ["watching", "participating", "ignoring"];

/** Watch = repository notification level; the API has no watcher count, so none is shown. */
function Watch({ repo }: { repo: Repo }) {
  const t = useT("code");
  const tw = useT("work");
  const toast = useToast();
  const sub = useRepoSubscription(repo.owner, repo.name);
  const set = useSetRepoSubscription(repo.owner, repo.name);
  const level = sub.data?.level ?? "participating";
  const label = level === "watching" ? t("head.unwatch") : level === "ignoring" ? t("head.ignoring") : t("head.watch");
  return (
    <Menu
      align="end"
      label={tw("side.watchLabel")}
      trigger={
        <button type="button" className={level === "watching" ? "sh-ib on" : "sh-ib"} aria-label={label} title={label} disabled={!sub.data}>
          <Icon name="eye" />
        </button>
      }
    >
      <MenuLabel>{tw("side.watchLabel")}</MenuLabel>
      {LEVELS.map((l) => (
        <MenuItem key={l} icon={l === level ? "check" : undefined} onSelect={() => set.mutate(l, { onError: (e) => toast({ title: e.message, tone: "err" }) })}>
          {tw(`watch.${l}`)}
        </MenuItem>
      ))}
    </Menu>
  );
}

function Star({ repo }: { repo: Repo }) {
  const t = useT("code");
  const toast = useToast();
  const star = useStar(repo.owner, repo.name);
  const label = `${repo.starred ? t("head.starred") : t("head.star")}, ${t("head.starsLabel", { count: repo.starsCount })}`;
  return (
    <button
      type="button"
      className="sh-ib sh-star"
      aria-pressed={repo.starred}
      aria-label={label}
      title={label}
      disabled={star.isPending}
      onClick={() => star.mutate(!repo.starred, { onError: (e) => toast({ title: e.message, tone: "err" }) })}
    >
      <Icon name="star" />
      {count(repo.starsCount)}
    </button>
  );
}
