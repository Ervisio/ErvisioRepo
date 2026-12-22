import { useState, type ComponentType } from "react";
import { usePageSearch, useShellContext } from "./nav.tsx";
import { useShortcut } from "./shortcuts.tsx";

/** The "Go to file" dialog, given by the app: the kit only owns the shortcut. */
export type GoToFileDialog = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void; owner: string; name: string; refName?: string }>;

/**
 * "t" on any page of a repository, as on GitHub: the search field of the file tree when it is on screen, a dialog
 * with the same list everywhere else. The ref is the one of the page, or the default branch.
 */
export function GoToFileKey({ Dialog }: { Dialog: GoToFileDialog }) {
  const ctx = useShellContext();
  const { ref } = usePageSearch();
  const [open, setOpen] = useState(false);
  useShortcut(
    "t",
    () => {
      const field = document.querySelector<HTMLInputElement>("input[data-goto-file]");
      if (field?.checkVisibility()) field.focus();
      else setOpen(true);
    },
    ctx.kind === "repo",
  );
  if (ctx.kind !== "repo" || !open) return null;
  return <Dialog open onOpenChange={setOpen} owner={ctx.owner} name={ctx.name} refName={typeof ref === "string" ? ref : undefined} />;
}
