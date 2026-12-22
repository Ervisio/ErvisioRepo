import { createContext, useContext, type ComponentType } from "react";
import type { Org } from "../../api/identity.ts";
import type { Repo } from "../../api/repos.ts";
import type { GoToFileDialog } from "./GoToFileKey.tsx";
import type { SettingsKind } from "./nav.tsx";

type DialogComponent = ComponentType<{ open: boolean; onOpenChange: (open: boolean) => void }>;
/** Dialogs injected by the app, so that the kit does not import pages. */
export type ShellDialogs = {
  NewRepo: DialogComponent;
  NewOrg: DialogComponent;
  NewTodo: DialogComponent;
  Palette: DialogComponent;
  GoToFile: GoToFileDialog;
  Fork: ComponentType<{ repo: Repo; open: boolean; onOpenChange: (open: boolean) => void }>;
};

/** open: the full column; rail: icons; drawer: closed until asked, on phones. */
export type SidebarMode = "open" | "rail" | "drawer";

export type ShellApi = {
  mode: SidebarMode;
  phone: boolean;
  /** The settings whose menu takes the place of the navigation. */
  settings?: SettingsKind;
  /** The open repository, once loaded; undefined also when it does not exist or cannot be seen. */
  repo?: Repo;
  missingRepo: boolean;
  /** The open organization, once loaded. */
  org?: Org;
  missingOrg: boolean;
  /** B: changes the preference on wide windows, opens or closes the sidebar over the page on the others. */
  toggleSidebar: () => void;
  openSwitcher: () => void;
  openPalette: () => void;
  openKeys: () => void;
  /** T: the search field of the file tree when it is on screen, a dialog with the same files everywhere else. */
  goToFile: () => void;
  create: (what: "repo" | "org" | "todo") => void;
  fork: (repo: Repo) => void;
};

export const ShellApiContext = createContext<ShellApi | null>(null);

export function useShell(): ShellApi {
  const api = useContext(ShellApiContext);
  if (!api) throw new Error("useShell outside the shell");
  return api;
}

/** Where a settings page puts its menu: the sidebar, when there is one. */
export type SettingsSlot = { inSidebar: boolean; element: HTMLElement | null };
export const SettingsSlotContext = createContext<SettingsSlot>({ inSidebar: false, element: null });
