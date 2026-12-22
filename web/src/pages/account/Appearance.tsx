import { useId } from "react";
import { useUserPreferences } from "../../api/preferences.ts";
import { useT } from "../../i18n/useT.ts";
import { OptionCards, SettingRow, SettingsCard, SettingsSection, Toggle, type IconName } from "../../ui/index.ts";
import { accents, densities, sidebarNavs, sidebarReadings, themes, usePrefs, widths, type Prefs } from "../../ui/shell/prefs.ts";
import { useSetPrefs } from "../../ui/shell/useAppearance.ts";
import { useNotify } from "./common.tsx";

const themeIcons: Record<Prefs["theme"], IconName> = { system: "monitor", light: "sun", dark: "moon", black: "contrast" };

/** Theme, accent, density, width, sidebar and shortcuts of the interface. Every choice is applied and saved at once. */
export function Appearance() {
  const t = useT("account");
  const tc = useT("common");
  const notify = useNotify();
  const saved = useUserPreferences();
  const prefs = usePrefs();
  const save = useSetPrefs();
  const change = (patch: Partial<Prefs>) => save(patch, { onSuccess: () => notify.ok(t("appearance.saved")), onError: notify.fail });

  if (saved.isPending || (saved.isError && !saved.data)) {
    return (
      <SettingsSection title={t("appearance.title")} description={t("appearance.hint")}>
        {saved.isPending ? <p role="status" className="ui-note acc-pad">{tc("state.loading")}</p> : <p role="alert" className="ui-note acc-pad">{saved.error.message}</p>}
      </SettingsSection>
    );
  }
  return (
    <>
      <SettingsSection title={t("appearance.title")} description={t("appearance.hint")}>
        <SettingsCard>
          <SettingRow label={t("appearance.theme")} description={t("appearance.themeHint")}>
            <OptionCards
              label={t("appearance.theme")}
              value={prefs.theme}
              onChange={(theme) => change({ theme })}
              options={themes.map((x) => ({ value: x, label: t(`theme.${x}`), icon: themeIcons[x] }))}
            />
          </SettingRow>
          <SettingRow label={t("appearance.accent")} description={t("appearance.accentHint")}>
            <Accents value={prefs.accent} onChange={(accent) => change({ accent })} />
          </SettingRow>
          <SettingRow label={t("appearance.density")}>
            <OptionCards
              label={t("appearance.density")}
              value={prefs.density}
              onChange={(density) => change({ density })}
              options={densities.map((x) => ({ value: x, label: t(`density.${x}`), description: t(`density.${x}.hint`) }))}
            />
          </SettingRow>
          <SettingRow label={t("appearance.width")}>
            <OptionCards
              label={t("appearance.width")}
              value={prefs.width}
              onChange={(width) => change({ width })}
              options={widths.map((x) => ({ value: x, label: t(`width.${x}`), description: t(`width.${x}.hint`) }))}
            />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("appearance.sidebar")} description={t("appearance.sidebarHint")}>
        <SettingsCard>
          <SettingRow label={t("appearance.sidebarNav")}>
            <OptionCards
              label={t("appearance.sidebarNav")}
              value={prefs.sidebarNav}
              onChange={(sidebarNav) => change({ sidebarNav })}
              options={sidebarNavs.map((x) => ({ value: x, label: t(`sidebar.${x}`) }))}
            />
          </SettingRow>
          <SettingRow label={t("appearance.sidebarReading")} description={t("appearance.sidebarReadingHint")}>
            <OptionCards
              label={t("appearance.sidebarReading")}
              value={prefs.sidebarReading}
              onChange={(sidebarReading) => change({ sidebarReading })}
              options={sidebarReadings.map((x) => ({ value: x, label: t(`sidebar.${x}`) }))}
            />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("appearance.lists")}>
        <SettingsCard>
          <SettingRow label={t("appearance.splitView")} description={t("appearance.splitViewHint")}>
            <Toggle label={t("appearance.splitView")} checked={prefs.splitView} onChange={(splitView) => change({ splitView })} />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("appearance.keyboard")}>
        <SettingsCard>
          <SettingRow label={t("appearance.singleKeys")} description={t("appearance.singleKeysHint")}>
            <Toggle label={t("appearance.singleKeys")} checked={prefs.singleKeys} onChange={(singleKeys) => change({ singleKeys })} />
          </SettingRow>
        </SettingsCard>
      </SettingsSection>
    </>
  );
}

function Accents({ value, onChange }: { value: Prefs["accent"]; onChange: (value: Prefs["accent"]) => void }) {
  const t = useT("account");
  const name = useId();
  return (
    <div className="st-accents" role="radiogroup" aria-label={t("appearance.accent")}>
      {accents.map((x) => (
        <label key={x} className="st-accent" data-accent={x}>
          <input type="radio" name={name} value={x} checked={x === value} onChange={() => onChange(x)} />
          <i aria-hidden="true" />
          {t(`accent.${x}`)}
        </label>
      ))}
    </div>
  );
}
