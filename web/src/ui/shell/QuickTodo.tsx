import { createContext, useContext, useMemo, useState, type ComponentType, type ReactNode } from "react";
import { useSession } from "../../api/identity.ts";
import { useShortcut } from "./shortcuts.tsx";

type DialogComponent = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void }>;
type QuickTodo = {
  /** Opens the quick add dialog. */
  open: () => void;
};

const Context = createContext<QuickTodo | null>(null);

/**
 * Quick add of a ToDo from anywhere (round 033 B): N outside text fields, or "New ToDo" in the New menu.
 * The dialog comes from the app (it knows the lists); the kit only owns the shortcut.
 */
export function QuickTodoProvider({ Dialog, children }: { Dialog: DialogComponent; children: ReactNode }) {
  const [open, setOpen] = useState(false);
  const signedIn = !!useSession().data;
  useShortcut("n", () => setOpen(true), signedIn);
  const value = useMemo<QuickTodo | null>(() => (signedIn ? { open: () => setOpen(true) } : null), [signedIn]);
  return (
    <Context.Provider value={value}>
      {children}
      {signedIn && open && <Dialog open onOpenChange={setOpen} />}
    </Context.Provider>
  );
}

/** Null when there is no quick add (signed out). */
export const useQuickTodo = () => useContext(Context);

/** While mounted, N runs `focus` instead of opening the dialog: a page with its own add field. */
export const useClaimQuickTodo = (focus: () => void) => useShortcut("n", focus, !!useQuickTodo(), true);
