import { useQuery } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useState, type FormEvent, type ReactNode } from "react";
import { ApiError } from "../../api/http.ts";
import {
  mfaChallenge,
  mfaEnrollTotp,
  mfaEnrollTotpConfirm,
  mfaRecovery,
  mfaTotp,
  mfaWebauthnBegin,
  mfaWebauthnFinish,
  type User,
} from "../../api/identity.ts";
import { useT } from "../../i18n/useT.ts";
import { formatSeconds } from "../../lib/duration.ts";
import { getCredential, webauthnSupported, type RequestOptionsJSON } from "../../lib/webauthn.ts";
import { Button, Input } from "../../ui/index.ts";
import { Secret } from "../account/common.tsx";
import { QrCode } from "../account/QrCode.tsx";
import { AttemptError, useAttempt } from "./attempt.tsx";
import { Check, OtpInput, Or } from "./parts.tsx";
import { useProblemText } from "./useProblemText.ts";

type Mode = "totp" | "recovery";

const isExpired = (e: unknown) => e instanceof ApiError && e.code === "challenge_expired";

/**
 * Second step after the password. The pending challenge (GET /auth/mfa) says which factors the account
 * has; when a policy requires 2FA and the account has none, the user enrols an authenticator app here
 * before the session is created. `frame` draws the page or dialog around each step.
 */
export function SecondFactor({ frame, onUser, onExpired, enrollElsewhere }: {
  frame: (title: string, subtitle: string | undefined, content: ReactNode) => ReactNode;
  onUser: (user: User) => void;
  /** The pending sign-in is gone (too old, or too many wrong codes): the password is due again. */
  onExpired: () => void;
  /** Shown instead of the enrolment, where there is no room for it. */
  enrollElsewhere?: ReactNode;
}) {
  const t = useT("auth");
  const problem = useProblemText();
  const challenge = useQuery({ queryKey: ["auth", "mfa"], retry: false, gcTime: 0, staleTime: Infinity, queryFn: mfaChallenge });
  const [mode, setMode] = useState<Mode>("totp");
  const [code, setCode] = useState("");
  const [trust, setTrust] = useState(false);
  const [setup, setSetup] = useState<{ secret: string; uri: string }>();
  const [codes, setCodes] = useState<{ user: User; codes: string[] }>();
  const attempt = useAttempt();
  const blocked = attempt.busy || attempt.wait > 0;

  const gone = isExpired(challenge.error);
  const expired = useEffectEvent(onExpired);
  useEffect(() => {
    if (gone) expired();
  }, [gone]);

  const run = (fn: () => Promise<void>) =>
    void attempt.run(fn, (e) => {
      if (isExpired(e)) {
        onExpired();
        return true;
      }
      setCode(""); // a wrong code is never right the second time
      return false;
    });

  if (challenge.isPending || gone) return frame(t("twofactor.title"), undefined, <p role="status" className="ui-note">{t("twofactor.loading")}</p>);
  if (challenge.isError) return frame(t("twofactor.title"), undefined, <p className="auth-error" role="alert">{problem(challenge.error)}</p>);

  if (codes) {
    return frame(t("enroll.doneTitle"), t("enroll.doneHint"), (
      <>
        <Secret label={t("enroll.codes")} value={codes.codes.join("\n")} multiline />
        <Button variant="primary" onClick={() => onUser(codes.user)}>{t("enroll.continue")}</Button>
      </>
    ));
  }

  if (challenge.data.enrollmentRequired) {
    if (enrollElsewhere) return frame(t("enroll.title"), t("enroll.subtitle"), enrollElsewhere);
    const confirm = (value: string) =>
      run(async () => {
        const r = await mfaEnrollTotpConfirm(value);
        setCodes({ user: r.user, codes: r.recoveryCodes });
      });
    return frame(t("enroll.title"), t("enroll.subtitle"), !setup ? (
      <div className="auth-form">
        <AttemptError attempt={attempt} />
        <Button variant="primary" disabled={blocked} onClick={() => run(async () => setSetup(await mfaEnrollTotp()))}>
          {t("enroll.start")}
        </Button>
      </div>
    ) : (
      <form
        className="auth-form"
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          if (!blocked) confirm(code);
        }}
      >
        <QrCode value={setup.uri} label={t("enroll.qr")} />
        <Secret label={t("enroll.secret")} value={setup.secret} />
        <OtpInput label={t("field.code")} value={code} onChange={setCode} onComplete={(v) => { if (!blocked) confirm(v); }} />
        <AttemptError attempt={attempt} />
        <Button variant="primary" type="submit" disabled={blocked}>{t("twofactor.submit")}</Button>
      </form>
    ));
  }

  const methods = challenge.data.methods;
  const trustFor = challenge.data.trustedDeviceSeconds;
  const recovery = mode === "recovery" || !methods.includes("totp");
  const canKey = methods.includes("webauthn") && webauthnSupported();
  const canSwitch = methods.includes("totp") && methods.includes("recovery");
  const verify = (value: string) => run(async () => onUser(await (recovery ? mfaRecovery(value.trim(), trust) : mfaTotp(value, trust))));
  return frame(t("twofactor.title"), recovery ? t("twofactor.recoveryHint") : t("twofactor.totpHint"), (
    <form
      className="auth-form"
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        if (!blocked) verify(code);
      }}
    >
      {/* Before the code, which is sent with its last digit. */}
      {trustFor ? (
        <Check checked={trust} onChange={setTrust} hint={t("twofactor.trust.hint")}>{t("twofactor.trust", { time: formatSeconds(trustFor, "long") })}</Check>
      ) : null}
      {recovery ? (
        <Input
          label={t("field.recoveryCode")}
          name="code"
          mono
          autoFocus
          required
          autoComplete="one-time-code"
          spellCheck={false}
          autoCapitalize="none"
          value={code}
          onChange={(e) => setCode(e.target.value)}
        />
      ) : (
        <OtpInput label={t("field.code")} value={code} onChange={setCode} onComplete={(v) => { if (!blocked) verify(v); }} />
      )}
      <AttemptError attempt={attempt} />
      <Button variant="primary" type="submit" disabled={blocked}>{t("twofactor.submit")}</Button>
      {(canKey || canSwitch) && (
        <>
          <Or>{t("twofactor.other")}</Or>
          <div className="auth-alt">
            {canKey && (
              <Button
                icon="lock"
                disabled={blocked}
                onClick={() =>
                  run(async () => {
                    const { options } = await mfaWebauthnBegin();
                    const credential = await getCredential((options as { publicKey: RequestOptionsJSON }).publicKey);
                    onUser(await mfaWebauthnFinish(credential, trust));
                  })
                }
              >
                {t("twofactor.useKey")}
              </Button>
            )}
            {canSwitch && (
              <Button
                onClick={() => {
                  setMode(recovery ? "totp" : "recovery");
                  setCode("");
                  attempt.setError(undefined);
                }}
              >
                {recovery ? t("twofactor.useApp") : t("twofactor.useRecovery")}
              </Button>
            )}
          </div>
        </>
      )}
    </form>
  ));
}
