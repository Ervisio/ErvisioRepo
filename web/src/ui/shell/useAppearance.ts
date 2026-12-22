import { useEffect } from "react";
import { useSession } from "../../api/identity.ts";
import { useUserPreferences } from "../../api/preferences.ts";
import { applyTheme } from "./theme.ts";

/** Keeps the theme of <html> in step with the user's preference on the server. */
export function useAppearance() {
  const session = useSession();
  const signedIn = !!session.data;
  const prefs = useUserPreferences(signedIn);
  const waiting = session.isPending || (signedIn && prefs.isPending);
  const theme = prefs.data?.theme;
  useEffect(() => {
    if (!waiting) applyTheme(theme);
  }, [waiting, theme]);
}
