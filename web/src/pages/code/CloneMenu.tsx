import { useState } from "react";
import { archiveUrl } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Icon, Menu, MenuItem, MenuRadioGroup, MenuRadioItem, MenuSeparator } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { cloneUrls } from "../repos/RepoPage.tsx";

type CloneKind = "https" | "ssh" | "cli";

/** GitHub-style "Code" button: clone URLs (HTTPS, SSH, CLI) and source archives in one drop-down card. */
export function CloneMenu({ repo, refName }: { repo: Repo; refName: string }) {
  const t = useT("code");
  const ta = useT("account");
  const notify = useNotify();
  const meta = useMeta();
  const urls = cloneUrls(meta.data?.publicUrl ?? window.location.origin, repo.owner, repo.name);
  const [kind, setKind] = useState<CloneKind>("https");
  const kinds: CloneKind[] = urls.ssh ? ["https", "ssh", "cli"] : ["https", "cli"];
  const value = kind === "ssh" ? urls.ssh : kind === "cli" ? `eg repo clone ${repo.owner}/${repo.name}` : urls.http;
  const copy = () => navigator.clipboard.writeText(value).then(() => notify.ok(ta("copied")), (e: unknown) => notify.fail(e));
  return (
    <Menu
      align="end"
      className="rh-clone"
      label={t("clone.title")}
      trigger={
        <Button variant="primary" icon="download">
          {t("clone.button")}
          <Icon name="down" />
        </Button>
      }
    >
      <div className="rh-cb">
        <p className="rh-ct">
          <Icon name="terminal" />
          {t("clone.title")}
        </p>
        <MenuRadioGroup value={kind} onValueChange={(v) => setKind(v as CloneKind)} label={t("clone.protocol")} className="rh-seg">
          {kinds.map((k) => (
            <MenuRadioItem key={k} value={k} className="rh-segi">
              {t(`clone.${k}`)}
            </MenuRadioItem>
          ))}
        </MenuRadioGroup>
        <div className="rh-url">
          <code>{value}</code>
          <MenuItem
            className="rh-copy"
            onSelect={(e) => {
              e.preventDefault();
              void copy();
            }}
          >
            <Icon name="copy" />
            <span className="sr-only">{ta("copy")}</span>
          </MenuItem>
        </div>
        <p className="rh-hint">{t(`clone.hint.${kind}`)}</p>
      </div>
      <MenuSeparator />
      {(["zip", "tar.gz"] as const).map((f) => (
        <MenuItem key={f} asChild>
          <a href={archiveUrl(repo.owner, repo.name, refName, f)} download>
            <Icon name="download" />
            {t(`clone.${f === "zip" ? "zip" : "tgz"}`)}
          </a>
        </MenuItem>
      ))}
    </Menu>
  );
}
