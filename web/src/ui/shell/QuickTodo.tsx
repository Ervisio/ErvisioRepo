import { createContext, useContext, useEffect, useMemo, useRef, useState, type ComponentType, type ReactNode } from "react";
import { useSession } from "../../api/identity.ts";

type DialogComponent = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void }>;
type QuickTodo = {
  /** Opens the quick add dialog. */
  open: () => void;
  /** A page with its own add field (the repository ToDo tab) takes N while it is mounted. */
  claim: (focus: (() => void) | undefined) => void;
};

const Context = createContext<QuickTodo | null>(null);

const typing = (el: EventTarget | null) =>
  el instanceof HTMLElement && (el.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(el.tagName));

/**
 * Quick add of a ToDo from anywhere (round 033 B): N outside text fields, or "New ToDo" in the New menu.
 * The dialog comes from the app (it knows the lists); the kit only owns the shortcut.
 */
export function QuickTodoProvider({ Dialog, children }: { Dialog?: DialogComponent; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const signedIn = !!useSession().data;
  const claimed = useRef<(() => void) | undefined>(undefined);
  useEffect(() => {
    if (!Dialog || !signedIn) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "n" || e.ctrlKey || e.metaKey || e.altKey || e.repeat || e.defaultPrevented) return;
      if (typing(e.target) || document.querySelector("[role=dialog], [role=menu], [role=listbox]")) return;
      e.preventDefault();
      if (claimed.current) claimed.current();
      else setOpen(true);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [Dialog, signedIn]);
  const value = useMemo<QuickTodo | null>(() => (Dialog && signedIn ? {
    open: () => setOpen(true),
    claim: (focus) => { claimed.current = focus; },
  } : null), [Dialog, signedIn]);
  return (
    <Context.Provider value={value}>
      {children}
      {Dialog && signedIn && open && <Dialog open onOpenChange={setOpen} />}
    </Context.Provider>
  );
}

/** Null when the shell has no quick add (signed out, or no dialog given). */
export const useQuickTodo = () => useContext(Context);

/** While mounted, N runs `focus` instead of opening the dialog. */
export function useClaimQuickTodo(focus: () => void) {
  const quick = useQuickTodo();
  const latest = useRef(focus);
  useEffect(() => {
    latest.current = focus;
  });
  useEffect(() => {
    if (!quick) return;
    quick.claim(() => latest.current());
    return () => quick.claim(undefined);
  }, [quick]);
}
