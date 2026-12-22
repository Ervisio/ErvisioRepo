import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import {
  useDeleteRepo,
  useDeleteRepoAvatar,
  usePresence,
  useRepo,
  useSetDefaultBranch,
  useSetHiddenSections,
  useSetPresenceEnabled,
  useTransferRepo,
  useUpdateRepo,
  useUploadRepoAvatar,
  repoSize,
  type Repo,
  type Visibility,
} from "../../api/repos.ts";
import { AvatarImg } from "../../ui/AvatarImg.tsx";
import { ImagePicker } from "../settings/ImagePicker.tsx";
import { useT } from "../../i18n/useT.ts";
import {
  Button,
  ConfirmDialog,
  DangerRow,
  DangerZone,
  EmptyState,
  Input,
  OptionCards,
  Page,
  SaveBar,
  SettingRow,
  SettingsCard,
  SettingsGrid,
  SettingsLayout,
  SettingsSection,
  Select,
  Table,
  TableBody,
  TableHead,
  Td,
  Th,
  Toggle,
  Tr,
  useDraft,
  type SettingsNavGroup,
  type SettingsNavItem,
} from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { formatBytes } from "../code/common.tsx";
import { useBranches } from "../../api/code.ts";
import { repoHooks } from "../../api/settings.ts";
import { Entries, Environments, GitHubActionsImport } from "../actions/Settings.tsx";
import { BuildCacheSection } from "../actions/BuildCache.tsx";
import { CachesSection } from "../actions/Caches.tsx";
import { Runners } from "../actions/Runners.tsx";
import { Webhooks } from "../settings/Webhooks.tsx";
import { Collaborators, Labels, Milestones } from "./RepoAccess.tsx";
import { GitHubSettings } from "./GitHubSettings.tsx";
import { RemoteLinkSettings } from "../imports/RemoteLinkSettings.tsx";
import { UpstreamSettings } from "../imports/UpstreamSettings.tsx";
import { visibilities } from "./RepoList.tsx";
import { BranchProtections, TagRules } from "./RulesSettings.tsx";
import { optionsOf } from "../settingsIndex.ts";

export const repoSettingsSections = ["collaborators", "labels", "milestones", "protection", "tags", "hooks", "github", "remote", "upstream", "secrets", "variables", "environments", "runners", "build-cache", "caches"] as const;
export type RepoSettingsSection = (typeof repoSettingsSections)[number];

const visibilityIcon: Record<Visibility, SettingsNavItem["icon"]> = { public: "globe", internal: "users", private: "lock" };

function General({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const update = useUpdateRepo(repo.owner, repo.name);
  const upload = useUploadRepoAvatar(repo.owner, repo.name);
  const removeImage = useDeleteRepoAvatar(repo.owner, repo.name);
  const draft = useDraft({ name: repo.name, description: repo.description, visibility: repo.visibility as Visibility });
  const v = draft.value;

  function save() {
    update.mutate(
      { name: v.name.trim(), description: v.description.trim(), visibility: v.visibility },
      {
        onSuccess: (r) => {
          draft.rebase({ name: r.name, description: r.description, visibility: r.visibility });
          notify.ok(t("settings.saved"));
          if (r.name !== repo.name) void navigate({ to: "/$owner/$name/settings", params: { owner: r.owner, name: r.name }, replace: true });
        },
        onError: notify.fail,
      },
    );
  }

  return (
    <SettingsSection title={t("settings.general")}>
      <SettingsCard>
        <SettingRow label={t("settings.image")} description={t("settings.image.hint")}>
          <ImagePicker
            preview={<AvatarImg src={repo.avatarUrl} className="st-ph-org">{repo.name.slice(0, 1).toUpperCase()}</AvatarImg>}
            hasImage={!!repo.avatarUrl}
            uploading={upload.isPending}
            busy={upload.isPending || removeImage.isPending}
            onPick={(f) => upload.mutate(f, { onSuccess: () => notify.ok(t("settings.image.uploaded")), onError: notify.fail })}
            onRemove={() => removeImage.mutate(undefined, { onSuccess: () => notify.ok(t("settings.image.removed")), onError: notify.fail })}
            labels={{ upload: t("settings.image.upload"), uploading: t("settings.image.uploading"), remove: t("settings.image.remove") }}
          />
        </SettingRow>
        <SettingsGrid>
          <SettingRow label={t("create.name")} description={t("settings.renameHint")} dirty={draft.isDirty("name")} was={draft.initial.name}>
            <Input label={t("create.name")} hideLabel required maxLength={100} mono autoComplete="off" value={v.name} onChange={(e) => draft.set("name", e.target.value)} />
          </SettingRow>
        </SettingsGrid>
        <SettingRow label={t("create.descriptionLabel")} dirty={draft.isDirty("description")} was={draft.initial.description}>
          <Input label={t("create.descriptionLabel")} hideLabel maxLength={350} value={v.description} onChange={(e) => draft.set("description", e.target.value)} />
        </SettingRow>
        <SettingRow label={t("create.visibility")} dirty={draft.isDirty("visibility")} was={t(`visibility.${draft.initial.visibility}`)}>
          <OptionCards
            label={t("create.visibility")}
            value={v.visibility}
            onChange={(x) => draft.set("visibility", x)}
            options={visibilities.map((x) => ({ value: x, label: t(`visibility.${x}`), description: t(`visibility.${x}.hint`), icon: visibilityIcon[x] }))}
          />
        </SettingRow>
      </SettingsCard>
      <SaveBar draft={draft} labels={{ name: t("create.name"), description: t("create.descriptionLabel"), visibility: t("create.visibility") }} onSave={save} saving={update.isPending} />
    </SettingsSection>
  );
}

/** Branches offered in the default branch picker; the branch list reaches the others. */
const BRANCH_PICK_LIMIT = 100;

/** Default branch: where clones, pull requests and the code view start. Applied with its own button. */
function DefaultBranch({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const notify = useNotify();
  const branches = useBranches(repo.owner, repo.name, 0, BRANCH_PICK_LIMIT);
  const setDefault = useSetDefaultBranch(repo.owner, repo.name);
  const [pick, setPick] = useState(repo.defaultBranch);
  const names = branches.data?.items.map((b) => b.name) ?? [];
  if (!names.includes(repo.defaultBranch)) names.unshift(repo.defaultBranch);
  const empty = branches.data?.items.length === 0;

  function save() {
    setDefault.mutate(pick, { onSuccess: () => notify.ok(t("defaultBranch.done", { branch: pick })), onError: notify.fail });
  }

  return (
    <SettingsSection title={t("defaultBranch.title")} description={t("defaultBranch.hint")}>
      <SettingsCard>
        {empty ? (
          <p className="ui-note">{t("defaultBranch.empty", { branch: repo.defaultBranch })}</p>
        ) : (
          <div className="st-add">
            <Select
              label={t("defaultBranch.label")}
              value={pick}
              onValueChange={setPick}
              disabled={!branches.data || setDefault.isPending}
              options={names.map((n) => ({ value: n, label: n }))}
            />
            <Button variant="primary" disabled={pick === repo.defaultBranch || setDefault.isPending} onClick={save}>
              {t("defaultBranch.update")}
            </Button>
          </div>
        )}
        {branches.isError && (
          <p role="alert" className="ui-note">
            {t("defaultBranch.loadError")}
          </p>
        )}
        {branches.data?.hasMore && (
          <p className="ui-note">
            {t("defaultBranch.more", { count: BRANCH_PICK_LIMIT })}{" "}
            <Link to="/$owner/$name/branches" params={{ owner: repo.owner, name: repo.name }}>
              {t("defaultBranch.allBranches")}
            </Link>
          </p>
        )}
      </SettingsCard>
    </SettingsSection>
  );
}

/** Sections in the navigation: a switch each, applied at once. A section that is off keeps working at its address. */
const sectionKeys = ["actions", "releases", "todo", "pulls", "issues"] as const;
function VisibleSections({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const ts = useT("shell");
  const notify = useNotify();
  const set = useSetHiddenSections(repo.owner, repo.name);
  const hidden = repo.hiddenSections;
  return (
    <SettingsSection title={t("sections.title")} description={t("sections.hint")}>
      <SettingsCard>
        {sectionKeys.map((key) => (
          <SettingRow key={key} label={ts(`repo.${key}`)}>
            <Toggle
              label={ts(`repo.${key}`)}
              checked={!hidden.includes(key)}
              disabled={set.isPending}
              onChange={(on) => set.mutate(on ? hidden.filter((x) => x !== key) : [...hidden, key], { onSuccess: () => notify.ok(t("sections.saved")), onError: notify.fail })}
            />
          </SettingRow>
        ))}
        <p className="ui-note">{t("sections.code")}</p>
      </SettingsCard>
    </SettingsSection>
  );
}

/** Presence and file locks: one switch, applied at once. */
function PresenceSetting({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const notify = useNotify();
  const state = usePresence(repo.owner, repo.name);
  const set = useSetPresenceEnabled(repo.owner, repo.name);
  if (!state.data) return null;
  const enabled = state.data.enabled;
  return (
    <SettingsSection title={t("presence.title")}>
      <SettingsCard>
        <SettingRow label={t("presence.enabled")} description={t("presence.enabled.hint")}>
          <Toggle
            label={t("presence.enabled")}
            checked={enabled}
            disabled={set.isPending}
            onChange={(on) => set.mutate(on, { onSuccess: () => notify.ok(t(on ? "presence.on" : "presence.off")), onError: notify.fail })}
          />
        </SettingRow>
      </SettingsCard>
    </SettingsSection>
  );
}

/** What the repository stores by kind: Git + LFS make its size, the other data is kept with it and counts in the total. */
function StorageUsage({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const s = repo.sizes;
  const row = (label: ReactNode, bytes: number, strong = false, title?: string) => (
    <Tr>
      <Td title={title}>{strong ? <b>{label}</b> : label}</Td>
      <Td className="ui-num">{strong ? <b>{formatBytes(bytes)}</b> : formatBytes(bytes)}</Td>
    </Tr>
  );
  return (
    <SettingsSection title={t("size.breakdown.title")} description={t("size.breakdown.hint")}>
      <Table>
        <TableHead>
          <Tr>
            <Th>{t("size.breakdown.kind")}</Th>
            <Th className="ui-num">{t("size.breakdown.bytes")}</Th>
          </Tr>
        </TableHead>
        <TableBody>
          {row(t("size.kind.git"), s.git)}
          {row(t("size.kind.lfs"), s.lfs)}
          {row(t("size.kind.repo"), repoSize(s), true)}
          {row(t("size.kind.releases"), s.releases)}
          {row(t("size.kind.attachments"), s.attachments)}
          {row(t("size.kind.actionsArtifacts"), s.actionsArtifacts)}
          {row(t("size.kind.actionsLogs"), s.actionsLogs)}
          {row(
            <>
              {t("size.kind.actionsCache")} ·{" "}
              <Link to="/$owner/$name/settings" params={{ owner: repo.owner, name: repo.name }} search={{ section: "caches" }}>
                {t("size.cache.manage")}
              </Link>
            </>,
            s.actionsCache,
            false,
            t("size.cache.hint"),
          )}
          {row(t("size.total"), repo.totalSizeBytes, true, t("size.total.hint"))}
        </TableBody>
      </Table>
    </SettingsSection>
  );
}

/** Transfer and delete, kept apart at the bottom of the General page. */
function Danger({ repo }: { repo: Repo }) {
  const t = useT("repos");
  const notify = useNotify();
  const navigate = useNavigate();
  const transfer = useTransferRepo(repo.owner, repo.name);
  const remove = useDeleteRepo(repo.owner, repo.name);
  const [newOwner, setNewOwner] = useState("");

  return (
    <DangerZone title={t("danger.title")}>
      <DangerRow
        title={t("transfer.title")}
        description={t("transfer.hint")}
        action={
          <ConfirmDialog
            trigger={<Button>{t("transfer.button")}</Button>}
            title={t("transfer.dialogTitle", { name: repo.fullName })}
            description={t("transfer.dialogHint")}
            confirmLabel={t("transfer.confirm")}
            typeToConfirm={repo.fullName}
            pending={transfer.isPending || newOwner.trim() === ""}
            onConfirm={() =>
              transfer.mutate(
                { newOwner: newOwner.trim() },
                {
                  onSuccess: (r) => {
                    notify.ok(t("transfer.done"));
                    void navigate({ to: "/$owner/$name", params: { owner: r.owner, name: r.name } });
                  },
                  onError: notify.fail,
                },
              )
            }
          >
            <Input label={t("transfer.newOwner")} mono autoComplete="off" value={newOwner} onChange={(e) => setNewOwner(e.target.value)} />
          </ConfirmDialog>
        }
      />
      <DangerRow
        title={t("delete.title")}
        description={t("delete.hint")}
        action={
          <ConfirmDialog
            trigger={<Button variant="danger">{t("delete.button")}</Button>}
            title={t("delete.dialogTitle", { name: repo.fullName })}
            description={t("delete.dialogHint")}
            confirmLabel={t("delete.confirm")}
            typeToConfirm={repo.fullName}
            pending={remove.isPending}
            onConfirm={() =>
              remove.mutate(undefined, {
                onSuccess: () => {
                  notify.ok(t("delete.done"));
                  void navigate({ to: "/repos" });
                },
                onError: notify.fail,
              })
            }
          />
        }
      />
    </DangerZone>
  );
}

function useGroups(): SettingsNavGroup[] {
  const t = useT("repos");
  const item = (id: RepoSettingsSection | "general", icon: SettingsNavItem["icon"]): SettingsNavItem => ({ id, icon, label: t(`settings.section.${id}`) });
  return [
    { title: t("settings.group.repo"), items: [item("general", "gear"), item("collaborators", "users")] },
    { title: t("settings.group.issues"), items: [item("labels", "layers"), item("milestones", "clock")] },
    { title: t("settings.group.code"), items: [item("protection", "shield"), item("tags", "tag"), item("hooks", "bell"), item("github", "branch"), item("remote", "link"), item("upstream", "fork")] },
    { title: t("settings.group.actions"), items: [item("secrets", "lock"), item("variables", "code"), item("environments", "grid"), item("runners", "cpu"), item("build-cache", "layers"), item("caches", "db")] },
  ];
}

export function RepoSettings({ owner, name, section: wanted }: { owner: string; name: string; section?: RepoSettingsSection }) {
  const t = useT("repos");
  const tc = useT("common");
  const repo = useRepo(owner, name);
  const groups = useGroups();
  // An unknown section, from an old or a GitHub address, opens the general one.
  const section = repoSettingsSections.find((x) => x === wanted);
  const title = `${owner}/${name}`;

  if (repo.isPending) {
    return (
      <Page title={title} quiet>
        <p role="status">{tc("state.loading")}</p>
      </Page>
    );
  }
  if (repo.isError) {
    return (
      <Page title={title} quiet>
        <div role="alert">
          <EmptyState icon="alert" title={t("error")} description={repo.error.message} action={<Button onClick={() => void repo.refetch()}>{tc("action.retry")}</Button>} />
        </div>
      </Page>
    );
  }
  const r = repo.data;
  const scope = { kind: "repo" as const, owner: r.owner, name: r.name };
  return (
    <Page section="code" title={t("settings.title")} quiet>
      {r.permission === "admin" ? (
        <SettingsLayout
          key={r.id}
          options={optionsOf("repo")}
          label={t("settings.sections")}
          groups={groups}
          active={section ?? "general"}
          renderLink={(it, props) => (
            <Link to="/$owner/$name/settings" params={{ owner: r.owner, name: r.name }} search={{ section: it.id === "general" ? undefined : (it.id as RepoSettingsSection) }} {...props} />
          )}
        >
          {section === undefined && (
            <>
              <General key={`${r.fullName} ${r.description} ${r.visibility}`} repo={r} />
              <DefaultBranch key={r.defaultBranch} repo={r} />
              <VisibleSections repo={r} />
              <PresenceSetting repo={r} />
              <StorageUsage repo={r} />
              <Danger repo={r} />
            </>
          )}
          {section === "collaborators" && <Collaborators owner={r.owner} name={r.name} />}
          {section === "labels" && <Labels owner={r.owner} name={r.name} />}
          {section === "milestones" && <Milestones owner={r.owner} name={r.name} />}
          {section === "protection" && <BranchProtections owner={r.owner} name={r.name} />}
          {section === "tags" && <TagRules owner={r.owner} name={r.name} />}
          {section === "hooks" && <Webhooks base={repoHooks(r.owner, r.name)} scope="repo" />}
          {section === "github" && <GitHubSettings owner={r.owner} name={r.name} />}
          {section === "remote" && <RemoteLinkSettings owner={r.owner} name={r.name} />}
          {section === "upstream" && <UpstreamSettings repo={r} />}
          {(section === "secrets" || section === "variables") && <GitHubActionsImport owner={r.owner} name={r.name} />}
          {section === "secrets" && <Entries scope={scope} kind="secrets" />}
          {section === "variables" && <Entries scope={scope} kind="variables" />}
          {section === "environments" && <Environments owner={r.owner} name={r.name} />}
          {section === "runners" && <Runners scope={scope} />}
          {section === "build-cache" && <BuildCacheSection owner={r.owner} name={r.name} />}
          {section === "caches" && <CachesSection owner={r.owner} name={r.name} />}
        </SettingsLayout>
      ) : (
        <EmptyState icon="lock" title={t("settings.forbidden")} />
      )}
    </Page>
  );
}
