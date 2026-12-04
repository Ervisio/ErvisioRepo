import { useQueryClient } from "@tanstack/react-query";
import { useId, useState, type FormEvent } from "react";
import { ApiError } from "../../api/http.ts";
import { useMyOrgs } from "../../api/identity.ts";
import { useMyRepos, type Repo } from "../../api/repos.ts";
import { scopeFromKey, todoAccessDenied, useTodoPeople, useTodoWrite } from "../../api/todos.ts";
import { useT } from "../../i18n/useT.ts";
import { Button, Dialog, DialogClose, Input, Select, useToast } from "../../ui/index.ts";
import { useShellContext } from "../../ui/shell/nav.tsx";
import { QuickHints } from "./bits.tsx";
import { parseQuick } from "./parse.ts";
import "./todo.css";

const lastKey = "erepo.todo.lastBoard";

function readLast() {
  try {
    return localStorage.getItem(lastKey) ?? undefined;
  } catch {
    return undefined;
  }
}

function writeLast(key: string) {
  try {
    localStorage.setItem(lastKey, key);
  } catch {
    // Storage off (private window): the next dialog starts from the first list.
  }
}

/**
 * Quick add from anywhere (N, or New ▸ New ToDo): a title and the list. The list is the repository or
 * organization on screen, else the last one used. Enter saves.
 */
export function QuickAddTodo({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const t = useT("todo");
  const toast = useToast();
  const formId = useId();
  const hintId = useId();
  const ctx = useShellContext();
  const repos = useMyRepos();
  const orgs = useMyOrgs();
  const client = useQueryClient();
  // The repository on screen, unless it is known that its list is closed to me (no count from GET /repos).
  const shown = ctx.kind === "repo" ? client.getQueryData<Repo>(["repos", "one", ctx.owner, ctx.name]) : undefined;
  const here = ctx.kind === "repo" ? (shown && shown.openTodoCount === undefined ? undefined : `${ctx.owner}/${ctx.name}`)
    : ctx.kind === "org" ? `org:${ctx.org}` : undefined;
  const [picked, setPicked] = useState(() => here ?? readLast());
  const [text, setText] = useState("");
  const keys = [...new Set([
    ...(here ? [here] : []),
    ...(picked ? [picked] : []),
    ...(repos.data ?? []).map((r) => r.fullName),
    ...(orgs.data ?? []).map((o) => `org:${o.name}`),
  ])];
  const target = picked ?? keys[0];
  const scope = target ? scopeFromKey(target) : undefined;
  const people = useTodoPeople(scope, text.includes("@"));
  const parsed = parseQuick(text, people.data);
  const { create } = useTodoWrite();
  const label = (key: string) => (key.startsWith("org:") ? t("quick.orgList", { org: key.slice(4) }) : key);
  const error = create.error;
  const message = !error ? undefined
    : todoAccessDenied(error) ? t("quick.denied")
    : error instanceof ApiError && error.status === 400 ? t("invalid")
    : t("failed");

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!scope || !target || !parsed.title || create.isPending) return;
    try {
      await create.mutateAsync({
        scope,
        item: {
          title: parsed.title,
          status: "todo",
          ...(parsed.assignee && { assigneeId: parsed.assignee.id }),
          ...(parsed.due && { due: parsed.due }),
          ...(parsed.priority && { priority: parsed.priority }),
        },
      });
    } catch {
      return;
    }
    writeLast(target);
    toast({ title: t("quick.added", { list: label(target) }), tone: "ok" });
    onOpenChange(false);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={t("quick.title")}
      className="td-dialog td-quick"
      footer={<>
        <DialogClose asChild><Button>{t("cancel")}</Button></DialogClose>
        <Button type="submit" form={formId} variant="primary" disabled={!scope || !parsed.title || create.isPending}>{t("add")}</Button>
      </>}
    >
      <form id={formId} className="td-form" onSubmit={submit}>
        <Input
          label={t("itemTitle")}
          placeholder={t("quick.placeholder")}
          value={text}
          maxLength={300}
          autoFocus
          aria-describedby={hintId}
          onChange={(event) => { create.reset(); setText(event.target.value); }}
        />
        <div className="td-quick-h">
          <QuickHints id={hintId} parsed={parsed} />
          <span className="td-dim">{t("quick.tokens")}</span>
        </div>
        {keys.length > 0 ? (
          <Select
            label={t("quick.list")}
            value={target ?? ""}
            onValueChange={(value) => { create.reset(); setPicked(value); }}
            options={keys.map((key) => ({ value: key, label: label(key) }))}
          />
        ) : (
          <p className="td-note">{repos.isPending || orgs.isPending ? t("loading") : t("quick.noLists")}</p>
        )}
        {message && <p className="td-err" role="alert">{message}</p>}
      </form>
    </Dialog>
  );
}
