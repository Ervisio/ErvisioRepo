import { useT } from "../../i18n/useT.ts";
import { Dialog } from "../Dialog.tsx";
import { Toggle } from "../SettingsLayout.tsx";
import { paletteKey } from "./Header.tsx";
import { usePrefs } from "./prefs.ts";
import { shortcutList } from "./shortcuts.tsx";
import { useSetPrefs } from "./useAppearance.ts";

/** The list of the shortcuts, with the switch of the ones made of a single key. */
export function KeysDialog({ onClose }: { onClose: () => void }) {
  const t = useT("shell");
  const { singleKeys } = usePrefs();
  const save = useSetPrefs();
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t("keys.title")} className="sh-help">
      <dl className="sh-keys">
        {shortcutList.map((s) => {
          const keys = singleKeys ? s.keys : s.keys.filter((k) => k !== "/");
          return (
            <div key={s.labelKey} className={s.single && !singleKeys ? "off" : undefined}>
              <dt>{t(s.labelKey)}</dt>
              <dd>{keys.map((k) => <kbd key={k}>{k === "Ctrl K" ? paletteKey : k}</kbd>)}</dd>
            </div>
          );
        })}
      </dl>
      <div className="sh-keys-t">
        <span>{t("keys.single")}</span>
        <Toggle label={t("keys.single")} checked={singleKeys} onChange={(on) => save({ singleKeys: on })} />
      </div>
    </Dialog>
  );
}
