import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { useMyOrgs, useSSHKeys } from "../../api/identity.ts";
import { useExploreRepos } from "../../api/personal.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useT } from "../../i18n/useT.ts";
import { CodeBlock } from "../../ui/code/CodeBlock.tsx";
import "../../ui/code/code.css";
import { Button, Icon } from "../../ui/index.ts";
import { CreateOrgDialog } from "../account/CreateOrgDialog.tsx";
import { cloneUrls } from "../repos/RepoPage.tsx";
import { RepoGrid } from "./Repos.tsx";

type Step = { key: string; done?: boolean; body: string; actions?: ReactNode };

/** Home of someone with no repository and nothing waiting: first steps, push commands, popular repositories. */
export function Welcome({ username, onCreate }: { username: string; onCreate: () => void }) {
  const t = useT("home");
  const keys = useSSHKeys();
  const orgs = useMyOrgs();
  const meta = useMeta();
  const popular = useExploreRepos({ sort: "stars", perPage: 3 });
  const [creatingOrg, setCreatingOrg] = useState(false);
  const urls = cloneUrls(meta.data?.publicUrl ?? window.location.origin, username, "my-project");

  const steps: Step[] = [
    { key: "account", done: true, body: t("start.account.body", { name: username }) },
    {
      key: "repo",
      body: t("start.repo.body"),
      actions: (
        <>
          <Button variant="primary" onClick={onCreate}>{t("new")}</Button>
          <Link to="/new/import" className="ui-btn ui-btn-secondary">{t("import")}</Link>
        </>
      ),
    },
    {
      key: "ssh",
      done: !!keys.data?.length,
      body: t("start.ssh.body"),
      actions: <Link to="/settings" search={{ section: "keys" }} className="ui-btn ui-btn-secondary">{t("start.ssh.action")}</Link>,
    },
    {
      key: "org",
      done: !!orgs.data?.length,
      body: t("start.org.body"),
      actions: <Button onClick={() => setCreatingOrg(true)}>{t("start.org.action")}</Button>,
    },
    { key: "explore", body: t("start.explore.body"), actions: <Link to="/explore" className="ui-btn ui-btn-secondary">{t("start.explore.action")}</Link> },
  ];
  const done = steps.filter((s) => s.done).length;
  const current = steps.find((s) => !s.done)?.key;
  const found = popular.data?.items ?? [];

  return (
    <div className="hp-body">
      <CreateOrgDialog open={creatingOrg} onOpenChange={setCreatingOrg} />
      <div className="hp-start">
        <section className="ui-box" aria-labelledby="hp-start-h">
          <div className="ui-box-h">
            <Icon name="list" className="ui-st-info" />
            <h2 id="hp-start-h">{t("start.title")}</h2>
            <span className="hp-progress-t">{t("start.progress", { count: done, total: steps.length })}</span>
          </div>
          <div className="hp-progress" aria-hidden="true"><i style={{ width: `${(done / steps.length) * 100}%` }} /></div>
          <div className="ui-in">
            <ol className="hp-steps">
              {steps.map((s, i) => (
                <li key={s.key} className={s.done ? "hp-done" : s.key === current ? "hp-current" : undefined}>
                  <span className="hp-num">{s.done ? <Icon name="check" role="img" aria-hidden={false} aria-label={t("start.done")} /> : i + 1}</span>
                  <div>
                    <h3>{t(`start.${s.key}.title`)}</h3>
                    <p>{s.body}</p>
                  </div>
                  {s.actions && !s.done && <span className="hp-step-a">{s.actions}</span>}
                </li>
              ))}
            </ol>
          </div>
        </section>
        <section className="ui-box" aria-labelledby="hp-push-h">
          <div className="ui-box-h">
            <Icon name="code" />
            <h2 id="hp-push-h">{t("push.title")}</h2>
          </div>
          <div className="ui-in hp-push">
            <CodeBlock>
              <pre>{`git remote add origin ${urls.ssh || urls.http}\ngit push -u origin main`}</pre>
            </CodeBlock>
            <p className="hp-note">{t("push.hint", { name: "my-project" })}</p>
          </div>
        </section>
      </div>

      {popular.isError ? (
        <p className="hp-note" role="alert">{t("popular.error")}</p>
      ) : (
        found.length > 0 && (
          <section aria-labelledby="hp-pop-h">
            <div className="ui-sech">
              <h2 id="hp-pop-h">{t("popular.title")}</h2>
              <Link to="/explore" search={{ sort: "stars" }}>{t("popular.all")}</Link>
            </div>
            <RepoGrid repos={found} />
          </section>
        )
      )}
      <p className="hp-quiet">{t("start.later")}</p>
    </div>
  );
}
