import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import type { components } from "../api/schema";
import { useT } from "../i18n/useT.ts";
import { hslToHex, textOn } from "../lib/color.ts";
import { AvatarImg } from "./AvatarImg.tsx";
import { Icon } from "./Icon.tsx";

export type AccountSource = components["schemas"]["AccountSource"];
type UserSummary = components["schemas"]["UserSummary"];

/** Someone the API names: a user of this instance or an account on another provider (GitHub, GitLab...). */
export type PersonAccount = {
  username: string;
  avatarUrl?: string;
  displayName?: string;
  source?: AccountSource;
  profileUrl?: string;
};

const isExternal = (u: PersonAccount) => !!u.source && u.source !== "ervisio";

/**
 * Who to show for content that has a display account and a local username behind it: the account when
 * the server sends one, the local user otherwise (older servers), nobody for a deleted account.
 */
export function shownUser(user: UserSummary | undefined, login: string): PersonAccount | undefined {
  if (user?.username) return user;
  return login ? { username: login } : undefined;
}

/** Identity of a person on screen (provider and login), to tell people apart. */
export function personKey(u: PersonAccount | undefined): string {
  if (!u) return "";
  return `${isExternal(u) ? u.source : "ervisio"}:${u.username}`;
}

/** Initials on a colour derived from the name. */
export function InitialsAvatar({ name, size = 28 }: { name: string; size?: number }) {
  let h = 0;
  for (const c of name) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  const bg = hslToHex(h % 360, 0.55, 0.42);
  const initials = name.replace(/[^a-z0-9]/gi, "").slice(0, 2).toUpperCase() || "?";
  return (
    <span className="wk-avatar" aria-hidden="true" style={{ background: bg, color: textOn(bg), width: size, height: size, fontSize: Math.round(size * 0.4) }}>
      {initials}
    </span>
  );
}

/** First letter of a commit author in a round tile. */
function InitialTile({ name, size }: { name: string; size: number }) {
  return (
    <span className="cx-av" style={{ width: size, height: size, fontSize: Math.round(size * 0.42) }} aria-hidden="true">
      {(name.trim()[0] ?? "?").toUpperCase()}
    </span>
  );
}

// Octicon mark-github.
const github = (
  <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
    <path
      fillRule="evenodd"
      clipRule="evenodd"
      d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0 0 16 8c0-4.42-3.58-8-8-8z"
    />
  </svg>
);

// The tanuki outline of lib/social.tsx, filled to weigh like the other marks.
const gitlab = (
  <svg viewBox="0 0 24 24" fill="currentColor" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" aria-hidden="true">
    <path d="M12 21 3 13.6 5.2 4.5 8 11h8l2.8-6.5L21 13.6z" />
  </svg>
);

// The favicon (public/favicon.svg) in one colour, with thicker strokes so it reads at 13 px.
const ervisio = (
  <svg viewBox="0 0 32 32" fill="none" stroke="currentColor" strokeLinecap="round" aria-hidden="true">
    <rect x="2" y="6.5" width="28" height="19" rx="9.5" strokeWidth="3" />
    <path d="M10 16h3.5c3 0 3-3.6 6-3.6h2M13.5 16c3 0 3 3.6 6 3.6h2" strokeWidth="2.4" />
    <g fill="currentColor" stroke="none">
      <circle cx="9.6" cy="16" r="2.4" />
      <circle cx="22" cy="12.4" r="2.4" />
      <circle cx="22" cy="19.6" r="2.4" />
    </g>
  </svg>
);

const marks: Partial<Record<AccountSource, ReactNode>> = { ervisio, github, gitlab };

function useSourceLabel() {
  const t = useT("ui");
  return (source: AccountSource = "ervisio") => t(`person.source.${source}`);
}

/** Small mark of where an account lives: Ervisio, GitHub, GitLab or another provider. */
export function SourceMark({ source = "ervisio" }: { source?: AccountSource }) {
  const label = useSourceLabel()(source);
  return (
    <span className="ui-src" role="img" aria-label={label} title={label}>
      {marks[source] ?? <Icon name="globe" strokeWidth="2" />}
    </span>
  );
}

const httpUrl = (url?: string) => (url && /^https?:\/\//i.test(url) ? url : undefined);

function PersonLink({ user, href, className, title, label, hidden, children }: {
  user: PersonAccount;
  href?: string;
  className: string;
  title?: string;
  label?: string;
  hidden?: boolean;
  children: ReactNode;
}) {
  const a11y = hidden ? { "aria-hidden": true, tabIndex: -1 } : { "aria-label": label };
  if (href) {
    return (
      <a className={className} href={href} target="_blank" rel="noopener noreferrer" title={title} {...a11y}>
        {children}
      </a>
    );
  }
  return (
    <Link className={className} to="/$owner" params={{ owner: user.username }} title={title} {...a11y}>
      {children}
    </Link>
  );
}

/**
 * A person: avatar, name and the mark of where the account lives. A local user links to the profile here,
 * an external account (author of imported content, commit author resolved on GitHub...) shows the
 * provider login and image and opens the provider profile in a new tab. Without `user` the person is just
 * `name`, with no link and no mark.
 */
export function Person({ user, name = "", show = "full", size = 20, tile = "initials", standalone = false, badge = true, link = true, title }: {
  user?: PersonAccount;
  /** Name written in a commit: the text without an account, the label of a local one, the tooltip of an external one. */
  name?: string;
  /** "avatar" goes in a gutter or row that shows the name elsewhere, unless `standalone`. */
  show?: "full" | "name" | "avatar";
  /** Avatar size in px. */
  size?: number;
  /** Placeholder without an image: initials on a colour, or the single initial of commit authors. */
  tile?: "initials" | "initial";
  /** The avatar is the only mention of the person: the link is labelled and the mark sits on its corner. */
  standalone?: boolean;
  badge?: boolean;
  /** False inside something that is already a link, such as a list row. */
  link?: boolean;
  /** Tooltip of the name when there is no account (the commit address). */
  title?: string;
}) {
  const sourceLabel = useSourceLabel();
  const external = !!user && isExternal(user);
  const href = external ? httpUrl(user.profileUrl) : undefined;
  const linked = !!user && link && (!external || !!href);
  const text = !user ? name : external || !name ? user.username : name;
  const full = user ? (external ? user.displayName || name : name) : "";
  const label = user && full && full !== user.username ? `${full} (@${user.username})` : text;
  const tip = !user ? title || undefined : text !== user.username ? user.username : full && full !== text ? full : undefined;
  const mark = user && badge ? <SourceMark source={user.source} /> : null;

  const face = (
    <AvatarImg src={user?.avatarUrl} size={size} radius="50%">
      {tile === "initial" ? <InitialTile name={name || user?.username || ""} size={size} /> : <InitialsAvatar name={user?.username ?? name} size={size} />}
    </AvatarImg>
  );

  if (show === "avatar") {
    const body = (
      <>
        {face}
        {standalone && mark}
      </>
    );
    // A standalone avatar names the person and the provider itself: the mark inside is only seen.
    const said = mark && user ? `${label}, ${sourceLabel(user.source)}` : label;
    if (!user || !linked) {
      return standalone ? (
        <span className="ui-person-av" role="img" aria-label={said} title={label}>
          {body}
        </span>
      ) : (
        <span className="ui-person-av">{body}</span>
      );
    }
    return (
      <PersonLink user={user} href={href} className="ui-person-av" hidden={!standalone} label={said} title={standalone ? label : undefined}>
        {body}
      </PersonLink>
    );
  }

  const inner = (
    <>
      {show === "full" && face}
      <b className="ui-person-n">{text}</b>
    </>
  );
  return (
    <span className={show === "full" ? "ui-person ui-person-f" : "ui-person"}>
      {user && linked ? (
        <PersonLink user={user} href={href} className="ui-person-a" title={tip}>
          {inner}
        </PersonLink>
      ) : (
        <span className="ui-person-a" title={tip}>
          {inner}
        </span>
      )}
      {mark}
    </span>
  );
}
