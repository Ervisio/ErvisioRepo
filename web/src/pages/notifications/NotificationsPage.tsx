import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { useIssue } from "../../api/issues.ts";
import { useInbox, useMarkAllRead, useMarkDone, useMarkRead, useThreadIgnore, useUnreadCount, type NotificationThread } from "../../api/notifications.ts";
import { usePull } from "../../api/pulls.ts";
import { useRepo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, EmptyState, FilterTag, Icon, Page, Person, SearchField, shownUser, SidePanel, type IconName } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { Pager, When } from "../code/common.tsx";
import { Body } from "../work/common.tsx";
import { isNarrow } from "../../ui/shell/width.ts";
import { AccountNotices } from "./AccountNotices.tsx";

/**
 * Inbox views: unread (default), review requests, assignments, everything. Review and Assigned read every
 * thread and keep those with that reason, on the loaded page. repo (owner/name) is filtered by the server.
 */
export type InboxView = "review" | "assigned" | "all";
export type InboxSearch = { filter?: InboxView; page?: number; repo?: string };

const subjectIcon: Record<NotificationThread["subjectType"], IconName> = { issue: "issue", pull_request: "pr", release: "tag", commit: "commit" };

/** Room for the page under which the panel would take the place of the list (ui.css has the same number). */
const PANEL = 840;

const views = ["unread", "review", "assigned", "all"] as const;
const viewReason: Partial<Record<(typeof views)[number], NotificationThread["reason"]>> = { review: "review_requested", assigned: "assigned" };

/** Notifications (1.38): a flat list, and the picked thread in a panel beside it. Without room for both a row opens its subject. */
export function NotificationsPage({ search }: { search: InboxSearch }) {
  const t = useT("notifications");
  const notify = useNotify();
  const navigate = useNavigate();
  const view = search.filter ?? "unread";
  const page = search.page ?? 1;
  const repo = search.repo;
  const inbox = useInbox({ filter: view === "unread" ? "unread" : "all", page, repo });
  const unread = useUnreadCount().data?.threads;
  const markAll = useMarkAllRead();
  const markRead = useMarkRead();
  const done = useMarkDone();
  const [query, setQuery] = useState("");
  const [picked, setPicked] = useState<string>();

  const go = (patch: Partial<InboxSearch>) => void navigate({ to: "/notifications", search: { ...search, page: undefined, ...patch } });
  const openThread = (n: NotificationThread) => {
    if (n.unread) markRead.mutate(n.id);
    switch (n.subjectType) {
      case "issue":
        void navigate({ to: "/$owner/$name/issues/$number", params: { owner: n.owner, name: n.repo, number: String(n.number) } });
        break;
      case "pull_request":
        void navigate({ to: "/$owner/$name/pulls/$number", params: { owner: n.owner, name: n.repo, number: String(n.number) } });
        break;
      case "release":
        void navigate({ to: "/$owner/$name/releases", params: { owner: n.owner, name: n.repo } });
        break;
      default:
        void navigate({ to: "/$owner/$name/commits", params: { owner: n.owner, name: n.repo } });
    }
  };

  const reason = viewReason[view];
  const q = query.toLowerCase();
  const items = (inbox.data?.items ?? []).filter(
    (n) => (!reason || n.reason === reason) && (!q || `${n.owner}/${n.repo} ${n.title}`.toLowerCase().includes(q)),
  );
  const current = items.find((n) => n.id === picked);

  return (
    <Page title={t("title")} quiet>
      <div className="ui-tools">
        <div className="ui-seg" role="group" aria-label={t("filter.label")}>
          {views.map((v) => (
            <button key={v} type="button" className="ui-segi" aria-pressed={view === v} onClick={() => go({ filter: v === "unread" ? undefined : v })}>
              {t(`view.${v}`)}
              {v === "unread" && unread ? <span className="ui-n">{unread}</span> : null}
            </button>
          ))}
        </div>
        <SearchField value={query} label={t("find")} delay={0} onChange={setQuery} />
        {repo && <FilterTag label={repo} remove={t("clearRepo")} onRemove={() => go({ repo: undefined })} />}
        <span className="ui-grow" />
        <Button variant="ghost" icon="check" disabled={markAll.isPending || !unread} onClick={() => markAll.mutate(new Date().toISOString(), { onSuccess: () => notify.ok(t("allRead")), onError: notify.fail })}>
          {t("markAll")}
        </Button>
        <Link to="/settings" search={{ section: "notifications" }} className="ui-iconbtn" aria-label={t("settings")} title={t("settings")}>
          <Icon name="gear" />
        </Link>
      </div>
      {(view === "unread" || view === "all") && !repo && <AccountNotices />}
      <div className="ui-sd" data-open={current ? "" : undefined}>
        <div>
          {inbox.isPending ? (
            <p className="ui-note rp-pad" role="status">{t("loading")}</p>
          ) : inbox.isError ? (
            <EmptyState icon="alert" title={t("loadError")} action={<Button onClick={() => void inbox.refetch()}>{t("retry")}</Button>} />
          ) : items.length === 0 ? (
            <EmptyState icon="bell" title={t(q ? "noMatch" : `empty.${view}`)} description={q ? undefined : t("emptyHint")} />
          ) : (
            <ul className="ui-rows" aria-label={t("list")} data-list=".ui-rw-n">
              {items.map((n) => (
                <li key={n.id} className="ui-rw nt-r" data-read={n.unread ? undefined : ""} aria-current={current?.id === n.id ? "true" : undefined}>
                  <span className="ui-udot" />
                  <Icon name={subjectIcon[n.subjectType]} />
                  <span className="ui-rw-t">
                    <button type="button" className="ui-rw-n ui-rw-n2" aria-expanded={current?.id === n.id} onClick={() => (isNarrow(PANEL) ? openThread(n) : setPicked(current?.id === n.id ? undefined : n.id))}>
                      {n.title}
                      {n.unread && <span className="sr-only">, {t("unread")}</span>}
                    </button>
                    <span className="ui-rw-s">
                      <span>{n.owner}/{n.repo}{n.number > 0 && ` #${n.number}`}</span>
                      <span>{t(`reason.${n.reason}`)}</span>
                      <span className="ui-late"><When iso={n.updatedAt} /></span>
                    </span>
                  </span>
                  <span className="ui-rw-e ui-wide"><When iso={n.updatedAt} /></span>
                  <span className="nt-act ui-rw-x">
                    {n.unread && <Button icon="check" variant="ghost" className="rp-ib ui-wide" aria-label={`${t("action.read")}: ${n.title}`} title={t("action.read")} onClick={() => markRead.mutate(n.id, { onError: notify.fail })} />}
                    <Button icon="x" variant="ghost" className="rp-ib" aria-label={`${t("action.done")}: ${n.title}`} title={t("action.done")} onClick={() => done.mutate(n.id, { onError: notify.fail })} />
                  </span>
                </li>
              ))}
            </ul>
          )}
          {inbox.data && <Pager page={page} hasMore={inbox.data.hasMore} onPage={(p) => go({ page: p > 1 ? p : undefined })} />}
        </div>
        {current && (
          <SidePanel key={current.id} label={t("preview")} head={`${current.owner}/${current.repo}`} onClose={() => setPicked(undefined)}>
            <Preview n={current} onOpen={() => openThread(current)} />
          </SidePanel>
        )}
      </div>
    </Page>
  );
}

function Preview({ n, onOpen }: { n: NotificationThread; onOpen: () => void }) {
  const t = useT("notifications");
  const notify = useNotify();
  const markRead = useMarkRead();
  const done = useMarkDone();
  const ignore = useThreadIgnore();
  return (
    <>
      <h2>
        {n.title} {n.number > 0 && <span>#{n.number}</span>}
      </h2>
      <div className="nt-bar">
        <Button variant="primary" onClick={onOpen}>{t("action.open")}</Button>
        <Button icon="check" disabled={done.isPending} onClick={() => done.mutate(n.id, { onError: notify.fail })}>
          {t("action.done")}
        </Button>
        {n.unread && (
          <Button variant="ghost" icon="eye" className="rp-ib" aria-label={t("action.read")} title={t("action.read")} disabled={markRead.isPending} onClick={() => markRead.mutate(n.id, { onError: notify.fail })} />
        )}
        <Button
          variant="ghost"
          icon="bell"
          className="rp-ib"
          aria-label={t("action.ignore")}
          title={t("action.ignore")}
          disabled={ignore.isPending}
          onClick={() => ignore.mutate({ id: n.id, ignored: true }, { onSuccess: () => notify.ok(t("ignored")), onError: notify.fail })}
        />
      </div>
      {n.subjectType === "issue" ? <IssueDetail n={n} /> : n.subjectType === "pull_request" ? <PullDetail n={n} /> : <Summary n={n} />}
    </>
  );
}

/** What happened (or why the user is told) and when, then `children`. */
function Summary({ n, children }: { n: NotificationThread; children?: ReactNode }) {
  const t = useT("notifications");
  return (
    <>
      <p className="nt-sum">{n.summary || t(`reason.${n.reason}`)}, <When iso={n.updatedAt} /></p>
      {children && <div className="nt-in">{children}</div>}
    </>
  );
}

function IssueDetail({ n }: { n: NotificationThread }) {
  const t = useT("notifications");
  const issue = useIssue(n.owner, n.repo, n.number).data;
  const branch = useRepo(n.owner, n.repo).data?.defaultBranch ?? "HEAD";
  if (!issue) return <Summary n={n} />;
  const open = issue.state === "open";
  return (
    <>
      <div className="nt-meta">
        <span className={open ? "ui-state" : "ui-state ui-state-merged"}>
          <Icon name={open ? "issue" : "check"} />
          {t(`state.${issue.state}`)}
        </span>
        <span>
          {issue.author ? <Person show="name" user={shownUser(issue.authorUser, issue.author)} /> : <b>{t("ghost")}</b>} {t("opened")} <When iso={issue.createdAt} />
        </span>
      </div>
      <Summary n={n}>
        <Body owner={n.owner} name={n.repo} refName={branch} source={issue.body} />
      </Summary>
    </>
  );
}

function PullDetail({ n }: { n: NotificationThread }) {
  const t = useT("notifications");
  const pull = usePull(n.owner, n.repo, n.number).data;
  const branch = useRepo(n.owner, n.repo).data?.defaultBranch ?? "HEAD";
  if (!pull) return <Summary n={n} />;
  const cls = pull.draft && pull.state === "open" ? "ui-state ui-state-draft" : pull.state === "open" ? "ui-state" : pull.state === "merged" ? "ui-state ui-state-merged" : "ui-state ui-state-closed";
  return (
    <>
      <div className="nt-meta">
        <span className={cls}>
          <Icon name="pr" />
          {t(pull.draft && pull.state === "open" ? "state.draft" : `state.${pull.state}`)}
        </span>
        <span>
          {pull.issue.author ? <Person show="name" user={shownUser(pull.issue.authorUser, pull.issue.author)} /> : <b>{t("ghost")}</b>} {t("wantsMerge")} <code className="ui-mono">{pull.base.ref}</code> {t("from")} <code className="ui-mono">{pull.head.ref}</code>
        </span>
      </div>
      <Summary n={n}>
        <Body owner={n.owner} name={n.repo} refName={branch} source={pull.issue.body} />
      </Summary>
    </>
  );
}
