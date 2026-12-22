import { useState, type ReactNode } from "react";
import { useT } from "../../i18n/useT.ts";
import { formatSeconds, parseDuration } from "../../lib/duration.ts";
import { Icon, OptionCards, SettingsCard, SettingsSection } from "../../ui/index.ts";
import type { DraftValue } from "./AdminSettings.tsx";
import { SignInLocks } from "./SignInLocks.tsx";

type Values = Record<string, DraftValue>;
type Preset = "relaxed" | "balanced" | "strict";
type Choice = Preset | "custom" | "off";

const ON = "auth.login_protection";
const ACCOUNT = "auth.login_free_failures_account";
const EVERYWHERE = "auth.login_free_failures_account_all";
const ADDRESS = "auth.login_free_failures_ip";
const FIRST = "auth.login_backoff_base";
const LONGEST = "auth.login_backoff_max";
const CHALLENGE = "auth.login_challenge";
const NUMBERS = [ACCOUNT, EVERYWHERE, ADDRESS, FIRST, LONGEST];

/** Balanced is what a new instance starts with (internal/config, Default). */
const presets: Record<Preset, Record<string, string>> = {
  relaxed: { [ACCOUNT]: "10", [EVERYWHERE]: "200", [ADDRESS]: "50", [FIRST]: "1s", [LONGEST]: "30s" },
  balanced: { [ACCOUNT]: "5", [EVERYWHERE]: "100", [ADDRESS]: "20", [FIRST]: "1s", [LONGEST]: "2m" },
  strict: { [ACCOUNT]: "3", [EVERYWHERE]: "50", [ADDRESS]: "10", [FIRST]: "5s", [LONGEST]: "15m" },
};

/** Attempts on one account that a proof lets through before the waits start (proofLimit in internal/auth/proof.go). */
const proofs = (free: number) => 5 * free;

/** Second factor codes keep at least these limits (mfaFreeFailures and mfaBackoffMax in internal/auth/limiter.go). */
const CODES = { free: 5, longest: 15 * 60 };

const comparable = (key: string, v: DraftValue | undefined) => (key === FIRST || key === LONGEST ? parseDuration(String(v)) : Number(v));

function choiceOf(values: Values): Choice {
  if (values[ON] === false) return "off";
  const found = (Object.keys(presets) as Preset[]).find((p) => NUMBERS.every((k) => comparable(k, values[k]) === comparable(k, presets[p][k])));
  return found ?? "custom";
}

/** The waits of one counter: the first ones, then the longest. */
function steps(first: number, longest: number): string {
  const out: string[] = [];
  let wait = first;
  while (wait < longest && out.length < 4) {
    out.push(formatSeconds(wait));
    wait *= 2;
  }
  return [...out, ...(wait < longest ? ["…"] : []), formatSeconds(longest)].join(", ");
}

/**
 * Authentication page: sign-in protection with presets and a readable preview, the delays in force, then
 * sessions, passwords, two-factor and links. Everything here applies as soon as it is saved.
 */
export function AuthSettings({ values, dirty, locked, field, onChange, saveBar }: {
  values: Values;
  /** Keeps the save row in sight: the presets are far above it. */
  dirty: boolean;
  locked: (key: string) => boolean;
  field: (key: string) => ReactNode;
  onChange: (key: string, v: DraftValue) => void;
  saveBar: ReactNode;
}) {
  const t = useT("admin");
  // "Custom" with the numbers of a preset is still a choice: it opens them for editing.
  const [custom, setCustom] = useState(false);
  const found = choiceOf(values);
  const choice = custom && found !== "off" ? "custom" : found;

  function choose(next: Choice) {
    setCustom(next === "custom");
    if (!locked(ON)) onChange(ON, next !== "off");
    if (next === "off" || next === "custom") return;
    for (const k of NUMBERS) if (!locked(k)) onChange(k, presets[next][k] ?? "");
  }

  const first = parseDuration(String(values[FIRST]));
  const longest = parseDuration(String(values[LONGEST]));
  const free = Number(values[ACCOUNT]);
  const readable = first !== undefined && longest !== undefined && longest >= first && first > 0 && Number.isInteger(free);
  const options = (["relaxed", "balanced", "strict", "custom", "off"] as const).map((value) => ({
    value,
    label: t(`protect.${value}`),
    description: t(`protect.${value}.d`),
  }));

  return (
    <>
      <SettingsSection title={t("section.auth")} description={t("section.auth.hint")}>
        <OptionCards<Choice> label={t("protect.title")} value={choice} options={options} onChange={choose} disabled={locked(ON) && NUMBERS.every(locked)} />
        {choice === "off" ? (
          <div className="adm-notice" role="status">
            <Icon name="alert" />
            <div><b>{t("protect.off.warn")}</b><p className="ui-note">{t("protect.off.keeps")}</p></div>
          </div>
        ) : (
          readable && (
            <ul className="adm-preview" aria-label={t("protect.preview")} aria-live="polite">
              {values[CHALLENGE] === "proof" ? (
                <>
                  <li>{t("protect.preview.proof", { free })}</li>
                  <li>{t("protect.preview.after", { count: proofs(free), steps: steps(first, longest) })}</li>
                </>
              ) : (
                <li>{t("protect.preview.account", { free, steps: steps(first, longest) })}</li>
              )}
              <li>{t("protect.preview.address", { free: Number(values[ADDRESS]) })}</li>
              <li>{t("protect.preview.everywhere", { free: Number(values[EVERYWHERE]) })}</li>
              <li>{t("protect.preview.fade", { time: formatSeconds(longest * 4, "long") })}</li>
              <li>{t("protect.preview.codes", { free: Math.min(free, CODES.free), time: formatSeconds(Math.max(longest, CODES.longest), "long") })}</li>
              <li>{t("protect.preview.never")}</li>
            </ul>
          )
        )}
        {choice !== "off" && <SettingsCard>{field(CHALLENGE)}</SettingsCard>}
        {choice !== "off" && (
          <details className="adm-more" open={choice === "custom" || undefined}>
            <summary>{t("protect.numbers")}</summary>
            <SettingsCard>{NUMBERS.map(field)}</SettingsCard>
          </details>
        )}
        <SettingsCard>{field("auth.actions_per_ip_per_hour")}</SettingsCard>
      </SettingsSection>
      <SignInLocks />
      <SettingsSection title={t("auth.sessions")}>
        <SettingsCard>{["auth.session_idle_timeout", "auth.session_max_age", "auth.session_temporary_timeout", "auth.confirm_ttl"].map(field)}</SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("auth.passwords")}>
        <SettingsCard>{field("auth.password_min_length")}</SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("auth.twoFactor")}>
        <SettingsCard>{["auth.require_2fa", "auth.trusted_device_ttl"].map(field)}</SettingsCard>
      </SettingsSection>
      <SettingsSection title={t("auth.links")}>
        <SettingsCard>
          {["auth.require_verified_email", "auth.verify_token_ttl", "auth.reset_token_ttl", "auth.invite_ttl", "auth.token_max_ttl"].map(field)}
        </SettingsCard>
      </SettingsSection>
      <div className={dirty ? "adm-save" : undefined}>{saveBar}</div>
    </>
  );
}
