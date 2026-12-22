import { Link, useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { CACHES_PER_PAGE, useCaches, useDeleteCache, useDeleteCaches, type ActionsCache, type CacheSort } from "../../api/actions.ts";
import { canMaintain } from "../../api/code.ts";
import type { Repo } from "../../api/repos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, ConfirmDialog, EmptyState, Icon, Input, Select, SettingsSection, Table, TableBody, TableHead, Td, Th, Tr } from "../../ui/index.ts";
import { useNotify } from "../account/common.tsx";
import { formatBytes, Gate, Pager, RepoFrame, When } from "../code/common.tsx";
import { RunnerCaches } from "./BuildCache.tsx";
import { branchOf } from "./common.tsx";
import { WorkflowNav, type RunsSearch } from "./RunsPage.tsx";

const sorts: CacheSort[] = ["lastUsed", "created", "size"];

/** Actions > Caches (GitHub style): the workflow sidebar and the cache list of the repository. */
export function CachesPage({ owner, name }: { owner: string; name: string }) {
  return (
    <RepoFrame owner={owner} name={name} tab="actions" section="act">
      {(repo) => <CachesView repo={repo} />}
    </RepoFrame>
  );
}

function CachesView({ repo }: { repo: Repo }) {
  const t = useT("actions");
  const navigate = useNavigate();
  const go = (patch: Partial<RunsSearch>) => void navigate({ to: "/$owner/$name/actions", params: { owner: repo.owner, name: repo.name }, search: patch });
  return (
    <div className="ax-layout">
      <WorkflowNav repo={repo} search={{}} go={go} page="caches" />
      <div className="ax-main">
        <div className="ax-lh">
          <h2 className="ax-h2">{t("caches.title")}</h2>
          {repo.permission === "admin" && (
            <Link className="ui-btn ui-btn-secondary ui-btn-sm" to="/$owner/$name/settings" params={{ owner: repo.owner, name: repo.name }} search={{ section: "build-cache" }}>
              <Icon name="gear" />
              {t("bc.settingsLink")}
            </Link>
          )}
        </div>
        {canMaintain(repo.permission) ? (
          <>
            <h3 className="ax-jt">{t("bc.list.title")}</h3>
            <p className="ui-note">{t("bc.list.hint")}</p>
            <RunnerCaches owner={repo.owner} name={repo.name} />
            <h3 className="ax-jt ax-second">{t("caches.stored")}</h3>
            <p className="ui-note">{t("caches.hint")}</p>
            <Caches owner={repo.owner} name={repo.name} />
          </>
        ) : (
          <EmptyState icon="lock" title={t("caches.forbidden")} />
        )}
      </div>
    </div>
  );
}

/** Settings > Actions > Caches. */
export function CachesSection({ owner, name }: { owner: string; name: string }) {
  const t = useT("actions");
  return (
    <SettingsSection title={t("caches.stored")} description={t("caches.hint")}>
      <Caches owner={owner} name={name} />
    </SettingsSection>
  );
}

/** Build cache entries of a repository: filter by key and branch, delete one entry or all of them. */
function Caches({ owner, name }: { owner: string; name: string }) {
  const t = useT("actions");
  const notify = useNotify();
  const [key, setKey] = useState("");
  const [ref, setRef] = useState<string>();
  const [sort, setSort] = useState<CacheSort>("lastUsed");
  const [page, setPage] = useState(1);
  const [pick, setPick] = useState<ActionsCache | null>(null);
  const [confirmAll, setConfirmAll] = useState(false);
  const list = useCaches(owner, name, { key: key || undefined, ref, sort, page });
  const del = useDeleteCache(owner, name);
  const delAll = useDeleteCaches(owner, name);
  const usage = list.data?.usage;
  const filtered = key !== "" || ref !== undefined;
  const refine = (f: () => void) => {
    f();
    setPage(1);
  };

  function deleteOne(c: ActionsCache) {
    del.mutate(c.id, {
      onSuccess: () => {
        notify.ok(t("caches.deleted"));
        setPick(null);
      },
      onError: notify.fail,
    });
  }

  function deleteAll() {
    delAll.mutate(
      { all: true },
      {
        onSuccess: (r) => {
          notify.ok(t("caches.deletedAll", { count: r.deleted, size: formatBytes(r.freedBytes) }));
          setConfirmAll(false);
          setKey("");
          setRef(undefined);
          setPage(1);
        },
        onError: notify.fail,
      },
    );
  }

  return (
    <>
      <form
        className="ax-find"
        onSubmit={(e) => {
          e.preventDefault();
          const v = new FormData(e.currentTarget).get("key");
          refine(() => setKey(typeof v === "string" ? v.trim() : ""));
        }}
      >
        <Input label={t("caches.filterKey")} hideLabel name="key" mono placeholder={t("caches.filterKeyPlaceholder")} defaultValue={key} key={key} />
        <Button type="submit" icon="search">{t("filter.apply")}</Button>
      </form>
      <section className="ui-box" aria-label={t("caches.title")}>
        <div className="ax-bxh">
          <b>
            {usage
              ? `${t(usage.count === 1 ? "caches.count.one" : "caches.count.other", { count: usage.count })} · ${
                  usage.limitBytes > 0
                    ? t("caches.used", { size: formatBytes(usage.bytes), limit: formatBytes(usage.limitBytes) })
                    : t("caches.usedNoLimit", { size: formatBytes(usage.bytes) })
                }`
              : t("caches.title")}
          </b>
          <Select
            label={t("caches.col.branch")}
            hideLabel
            className="ax-flt"
            value={ref ?? "_"}
            onValueChange={(v) => refine(() => setRef(v === "_" ? undefined : v))}
            options={[{ value: "_", label: t("caches.allBranches") }, ...(list.data?.refs ?? []).map((r) => ({ value: r, label: branchOf(r) }))]}
          />
          <Select
            label={t("caches.sort")}
            hideLabel
            className="ax-flt"
            value={sort}
            onValueChange={(v) => refine(() => setSort(v as CacheSort))}
            options={sorts.map((s) => ({ value: s, label: t(`caches.sort.${s}`) }))}
          />
          {usage && usage.count > 0 && (
            <Button size="sm" variant="danger" icon="trash" onClick={() => setConfirmAll(true)}>
              {t("caches.deleteAll")}
            </Button>
          )}
        </div>
        <Gate query={list}>
          {(data) =>
            data.items.length === 0 ? (
              <div className="ui-in">
                {filtered ? (
                  <EmptyState icon="search" title={t("caches.noMatch")} />
                ) : (
                  <EmptyState icon="db" title={t("caches.empty")} description={t("caches.emptyHint")} />
                )}
              </div>
            ) : (
              <div className="ui-in">
                <Table>
                  <TableHead>
                    <Tr>
                      <Th>{t("caches.col.key")}</Th>
                      <Th>{t("caches.col.branch")}</Th>
                      <Th className="ui-num">{t("caches.col.size")}</Th>
                      <Th>{t("caches.col.lastUsed")}</Th>
                      <Th className="ax-rel"><span className="sr-only">{t("cfg.actions")}</span></Th>
                    </Tr>
                  </TableHead>
                  <TableBody>
                    {data.items.map((c) => (
                      <Tr key={c.id}>
                        <Td>
                          <span className="ui-mono ax-ell" title={t("caches.version", { version: c.version })}>{c.key}</span>
                        </Td>
                        <Td><code className="ax-ref" title={c.ref}>{branchOf(c.ref)}</code></Td>
                        <Td className="ui-num">{formatBytes(c.sizeBytes)}</Td>
                        <Td><When iso={c.lastUsedAt} /></Td>
                        <Td>
                          <Button size="sm" variant="ghost" icon="trash" aria-label={t("caches.deleteOf", { key: c.key })} onClick={() => setPick(c)} />
                        </Td>
                      </Tr>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )
          }
        </Gate>
      </section>
      {list.data && list.data.items.length > 0 && (
        <Pager page={page} hasMore={page * CACHES_PER_PAGE < list.data.total} onPage={setPage} />
      )}
      <ConfirmDialog
        open={pick !== null}
        onOpenChange={(o) => !o && setPick(null)}
        title={t("caches.deleteTitle")}
        description={pick ? t("caches.deleteHint", { key: pick.key, branch: branchOf(pick.ref), size: formatBytes(pick.sizeBytes) }) : undefined}
        confirmLabel={t("caches.delete")}
        pending={del.isPending}
        onConfirm={() => pick && deleteOne(pick)}
      />
      <ConfirmDialog
        open={confirmAll}
        onOpenChange={setConfirmAll}
        title={t("caches.deleteAllTitle")}
        description={usage ? t("caches.deleteAllHint", { count: usage.count, size: formatBytes(usage.bytes) }) : undefined}
        confirmLabel={t("caches.deleteAll")}
        pending={delAll.isPending}
        onConfirm={deleteAll}
      />
    </>
  );
}
