import type { ComponentType } from "react";
import { usePageSearch, useShellContext } from "./nav.tsx";

/** The "Go to file" dialog, given by the app: the kit only owns the shortcut. */
export type GoToFileDialog = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void; owner: string; name: string; refName?: string }>;

/** True when the field of the file tree took the focus: no dialog is needed. */
export function focusFileField(): boolean {
  const field = document.querySelector<HTMLInputElement>("input[data-goto-file]");
  if (!field?.checkVisibility()) return false;
  field.focus();
  return true;
}

/** The files of the open repository, as on GitHub. The ref is the one of the page, or the default branch. */
export function GoToFileLayer({ Dialog, onClose }: { Dialog: GoToFileDialog; onClose: () => void }) {
  const ctx = useShellContext();
  const { ref } = usePageSearch();
  if (ctx.kind !== "repo") return null;
  return <Dialog open onOpenChange={(o) => !o && onClose()} owner={ctx.owner} name={ctx.name} refName={typeof ref === "string" ? ref : undefined} />;
}
