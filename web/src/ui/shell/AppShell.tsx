import type { ReactNode } from "react";
import { HoverCardProvider } from "../HoverCard.tsx";
import { LightboxProvider } from "../Lightbox.tsx";
import { ToastProvider } from "../Toast.tsx";
import type { ShellDialogs } from "./context.ts";
import { QuickTodoProvider } from "./QuickTodo.tsx";
import { Shell } from "./Shell.tsx";
import { useAppearance } from "./useAppearance.ts";

/** The navigation shell with the providers every page relies on. */
export function AppShell({ children, dialogs }: { children: ReactNode; dialogs: ShellDialogs }) {
  useAppearance();
  return (
    <ToastProvider>
      <LightboxProvider>
        <HoverCardProvider>
          <QuickTodoProvider Dialog={dialogs.NewTodo}>
            <Shell dialogs={dialogs}>{children}</Shell>
          </QuickTodoProvider>
        </HoverCardProvider>
      </LightboxProvider>
    </ToastProvider>
  );
}
