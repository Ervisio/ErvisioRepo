import { Link } from "@tanstack/react-router";
import { useConnectorClients, useDeleteConnectorClient } from "../../api/connectors.ts";
import { useT } from "../../i18n/useT.ts";
import { Badge, Button, Card, ConfirmDialog, EmptyState, Table, TableBody, TableHead, Td, Th, Tr } from "../../ui/index.ts";
import { formatDate, useNotify } from "../account/common.tsx";
import { AdminPane } from "./AdminFrame.tsx";

/** Admin: the AI connector clients (MCP) registered on this instance; deleting one revokes every grant made through it. */
export function AdminConnectors() {
  const t = useT("connectors");
  const tc = useT("common");
  const notify = useNotify();
  const list = useConnectorClients();
  const remove = useDeleteConnectorClient();
  return (
    <AdminPane title={t("admin.title")} subtitle={t("admin.subtitle")}>
      <Card>
        <p className="ui-note acc-pad">
          {t("admin.config")} <Link to="/admin/settings/$section" params={{ section: "ai" }}>{t("admin.settings")}</Link>
        </p>
      </Card>
      <Card>
        {list.isPending && <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p>}
        {list.isError && (
          <div role="alert">
            <EmptyState icon="alert" title={t("admin.error")} description={list.error.message} action={<Button onClick={() => void list.refetch()}>{tc("action.retry")}</Button>} />
          </div>
        )}
        {list.data && list.data.length === 0 && <p className="ui-note acc-pad">{t("admin.empty")}</p>}
        {list.data && list.data.length > 0 && (
          <Table>
            <TableHead>
              <Tr>
                <Th>{t("admin.col.client")}</Th>
                <Th>{t("admin.col.hosts")}</Th>
                <Th>{t("admin.col.created")}</Th>
                <Th>{t("admin.col.lastUsed")}</Th>
                <Th>{t("admin.col.users")}</Th>
                <Th>{t("admin.col.connections")}</Th>
                <Th><span className="sr-only">{t("admin.delete")}</span></Th>
              </Tr>
            </TableHead>
            <TableBody>
              {list.data.map((c) => (
                <Tr key={c.clientId}>
                  <Td>
                    {c.name} {c.unverified && <Badge tone="warn">{t("consent.unverified")}</Badge>}
                  </Td>
                  <Td><span className="auth-mono">{c.redirectHosts.join(", ")}</span></Td>
                  <Td>{formatDate(c.createdAt)}</Td>
                  <Td>{c.lastUsedAt ? formatDate(c.lastUsedAt) : t("admin.never")}</Td>
                  <Td>{c.users ?? 0}</Td>
                  <Td>{c.connections ?? 0}</Td>
                  <Td>
                    <ConfirmDialog
                      trigger={<Button size="sm" variant="danger">{t("admin.delete")}</Button>}
                      title={t("admin.deleteTitle", { app: c.name })}
                      description={t("admin.deleteHint", { count: c.users ?? 0 })}
                      confirmLabel={t("admin.delete")}
                      pending={remove.isPending}
                      onConfirm={() => remove.mutate(c.clientId, { onSuccess: () => notify.ok(t("admin.deleted")), onError: notify.fail })}
                    />
                  </Td>
                </Tr>
              ))}
            </TableBody>
          </Table>
        )}
      </Card>
    </AdminPane>
  );
}
