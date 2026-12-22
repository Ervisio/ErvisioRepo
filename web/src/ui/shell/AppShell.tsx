import type { ReactNode } from "react";
import { HoverCardProvider } from "../HoverCard.tsx";
import { LightboxProvider } from "../Lightbox.tsx";
import { ToastProvider } from "../Toast.tsx";
import { ConsoleShell, type ShellDialogs } from "./ConsoleShell.tsx";
import { QuickTodoProvider } from "./QuickTodo.tsx";
import { SearchPaletteProvider } from "./SearchPalette.tsx";
import { useAppearance } from "./useAppearance.ts";

/** The navigation shell with the providers every page relies on. */
export function AppShell({ children, dialogs }: { children: ReactNode; dialogs?: ShellDialogs }) {
  useAppearance();
  return (
    <ToastProvider>
      <SearchPaletteProvider>
        <LightboxProvider>
          <HoverCardProvider>
            <QuickTodoProvider Dialog={dialogs?.NewTodo}>
              <ConsoleShell dialogs={dialogs}>{children}</ConsoleShell>
            </QuickTodoProvider>
          </HoverCardProvider>
        </LightboxProvider>
      </SearchPaletteProvider>
    </ToastProvider>
  );
}
