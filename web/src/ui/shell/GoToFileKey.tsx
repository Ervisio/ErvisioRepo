import { useSearch } from "@tanstack/react-router";
import { useEffect, useState, type ComponentType } from "react";
import { useShellContext } from "./nav.tsx";

/** The "Go to file" dialog, given by the app: the kit only owns the shortcut. */
export type GoToFileDialog = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void; owner: string; name: string; refName?: string }>;

const typing = (el: EventTarget | null) => el instanceof HTMLElement && (el.isContentEditable || !!el.closest("input, textarea, select, [contenteditable]"));

/**
 * "t" on any page of a repository, as on GitHub: the search field of the file tree when it is on screen, a dialog
 * with the same list everywhere else. The ref is the one of the page, or the default branch.
 */
export function GoToFileKey({ Dialog }: { Dialog: GoToFileDialog }) {
  const ctx = useShellContext();
  const ref = (useSearch({ strict: false }) as { ref?: string }).ref;
  const [open, setOpen] = useState(false);
  const inRepo = ctx.kind === "repo";
  useEffect(() => {
    if (!inRepo) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "t" || e.metaKey || e.ctrlKey || e.altKey || e.repeat || e.defaultPrevented) return;
      if (typing(e.target) || document.querySelector("[role=dialog], [role=menu], [role=listbox]")) return;
      e.preventDefault();
      const field = document.querySelector<HTMLInputElement>("input[data-goto-file]");
      if (field?.checkVisibility()) field.focus();
      else setOpen(true);
    };
    document.addEventListener("keydown", onKey);
    return () => document.removeEventListener("keydown", onKey);
  }, [inRepo]);
  if (ctx.kind !== "repo" || !open) return null;
  return <Dialog open onOpenChange={setOpen} owner={ctx.owner} name={ctx.name} refName={typeof ref === "string" ? ref : undefined} />;
}
