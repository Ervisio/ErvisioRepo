import { useCallback, useEffect } from "react";
import { useSession } from "../../api/identity.ts";
import { useSavePreferences, useUserPreferences } from "../../api/preferences.ts";
import { applyPrefs, type Prefs } from "./prefs.ts";

/** Keeps this page in step with the preferences of the account. */
export function useAppearance() {
  const prefs = useUserPreferences(!!useSession().data).data;
  useEffect(() => {
    if (prefs) applyPrefs(prefs);
  }, [prefs]);
}

/** Changes preferences: at once on this page, then on the account of a signed-in user. A change the server refuses is undone. */
export function useSetPrefs() {
  const signedIn = !!useSession().data;
  const { mutate } = useSavePreferences();
  return useCallback(
    (patch: Partial<Prefs>, on?: { onSuccess?: () => void; onError?: (e: Error) => void }) => {
      applyPrefs(patch);
      if (signedIn) mutate(patch, on);
      else on?.onSuccess?.();
    },
    [signedIn, mutate],
  );
}
