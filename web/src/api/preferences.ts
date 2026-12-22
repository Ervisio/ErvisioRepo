import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request } from "./http.ts";
import type { components } from "./schema";

export type UserPreferences = components["schemas"]["UserPreferences"];
export type UserPreferencesUpdate = components["schemas"]["UserPreferencesUpdate"];

const key = ["user", "preferences"];

/** UI preferences of the signed-in user; pass enabled=false for anonymous visitors. */
export const useUserPreferences = (enabled = true) =>
  useQuery({ queryKey: key, queryFn: () => request<UserPreferences>("GET", "/user/preferences"), enabled, retry: false });

/** Changes show before the server answers. Quick changes are sent in order, and only the last answer counts. */
export function useSavePreferences() {
  const qc = useQueryClient();
  return useMutation({
    mutationKey: key,
    scope: { id: "preferences" },
    // The data of the pages does not depend on them.
    meta: { keepsPages: true },
    mutationFn: (b: UserPreferencesUpdate) => request<UserPreferences>("PATCH", "/user/preferences", b),
    onMutate: async (b) => {
      await qc.cancelQueries({ queryKey: key });
      qc.setQueryData<UserPreferences>(key, (p) => p && ({ ...p, ...b } as UserPreferences));
    },
    onSuccess: (p) => {
      if (qc.isMutating({ mutationKey: key }) <= 1) qc.setQueryData(key, p);
    },
    onError: () => qc.invalidateQueries({ queryKey: key }),
  });
}
