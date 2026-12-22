import { useSession } from "../../api/identity.ts";
import { ApiError } from "../../api/http.ts";
import { PIN_LIMIT, useSetPin, useUserPins } from "../../api/personal.ts";
import { useT } from "../../i18n/useT.ts";
import { useToast } from "../Toast.tsx";

/** Pin state and toggle for the signed-in user; null while signed out or loading. A 409 means the pin limit is reached. */
export function usePinToggle(owner: string, name: string) {
  const t = useT("repos");
  const toast = useToast();
  const signedIn = !!useSession().data;
  const pins = useUserPins(signedIn);
  const setPin = useSetPin();
  if (!signedIn || !pins.data) return null;
  const pinned = pins.data.some((r) => r.owner === owner && r.name === name);
  const label = pinned ? t("pin.remove") : t("pin.add");
  const toggle = () =>
    setPin.mutate(
      { owner, name, pinned: !pinned },
      {
        onError: (e) =>
          toast(e instanceof ApiError && e.status === 409
            ? { title: t("pin.limit", { count: PIN_LIMIT }), tone: "warn" }
            : { title: t("pin.error"), description: e.message, tone: "err" }),
      },
    );
  return { pinned, label, toggle, pending: setPin.isPending };
}
