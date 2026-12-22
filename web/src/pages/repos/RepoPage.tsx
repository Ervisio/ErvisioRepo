import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { canWrite } from "../../api/code.ts";
import { useMeta } from "../../api/useMeta.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { EmptyState, Icon } from "../../ui/index.ts";
import { CopyButton } from "../code/common.tsx";

/** Clone URLs derived from the public URL; the SSH form is provisional until the server reports its SSH endpoint. */
export function cloneUrls(publicUrl: string, owner: string, name: string) {
  let host: string;
  try {
    host = new URL(publicUrl).hostname;
  } catch {
    host = "";
  }
  return {
    http: `${publicUrl.replace(/\/+$/, "")}/${owner}/${name}.git`,
    ssh: host ? `git@${host}:${owner}/${name}.git` : "",
  };
}

function useCloneUrls(r: Repo) {
  const meta = useMeta();
  return cloneUrls(meta.data?.publicUrl ?? window.location.origin, r.owner, r.name);
}

type Protocol = "http" | "ssh";

/** The page of a repository without commits: start it here, or push to it. */
export function EmptyRepo({ repo: r }: { repo: Repo }) {
  const t = useT("repos");
  const tc = useT("code");
  const urls = useCloneUrls(r);
  const [protocol, setProtocol] = useState<Protocol>("http");
  const url = protocol === "ssh" && urls.ssh ? urls.ssh : urls.http;
  const remote = [`git remote add origin ${url}`, `git push -u origin ${r.defaultBranch}`];
  if (!canWrite(r.permission)) return <EmptyState icon="code" title={t("empty.title")} description={t("empty.reader")} />;
  return (
    <div className="er">
      <h2>{t("empty.title")}</h2>
      <p className="er-p">{t("empty.intro")}</p>
      <div className="er-a">
        <Link to="/$owner/$name/new" params={{ owner: r.owner, name: r.name }} search={{ ref: r.defaultBranch }} className="ui-btn ui-btn-primary">
          <Icon name="edit" />
          {t("empty.newFile")}
        </Link>
        <Link to="/new/import" className="ui-btn ui-btn-secondary">
          <Icon name="download" />
          {t("empty.import")}
        </Link>
      </div>
      <div className="er-u">
        {urls.ssh && (
          <div className="ui-seg" role="group" aria-label={tc("clone.protocol")}>
            {(["http", "ssh"] as const).map((p) => <button key={p} type="button" className="ui-segi" aria-pressed={protocol === p} onClick={() => setProtocol(p)}>{p === "http" ? "HTTPS" : "SSH"}</button>)}
          </div>
        )}
        <code>{url}</code>
        <CopyButton value={url} label={t("empty.copyUrl")} />
      </div>
      <Commands title={t("empty.fromNew")} lines={["git init -b " + r.defaultBranch, `echo "# ${r.name}" >> README.md`, "git add README.md", 'git commit -m "Initial commit"', ...remote]} />
      <Commands title={t("empty.fromLocal")} lines={remote} />
      {protocol === "http" && <p className="ui-note">{t("empty.auth")}</p>}
    </div>
  );
}

function Commands({ title, lines }: { title: string; lines: string[] }) {
  const t = useT("repos");
  const text = lines.join("\n");
  return (
    <section className="er-c" aria-label={title}>
      <h3>{title}</h3>
      <CopyButton value={text} label={t("empty.copy", { name: title })} />
      <pre tabIndex={0}>{text}</pre>
    </section>
  );
}
