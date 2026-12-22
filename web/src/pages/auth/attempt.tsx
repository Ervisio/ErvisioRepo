import { useEffect, useState } from "react";
import { ApiError } from "../../api/http.ts";
import { useMeta } from "../../api/useMeta.ts";
import { useT } from "../../i18n/useT.ts";
import { formatSeconds } from "../../lib/duration.ts";
import { useProblemText } from "./useProblemText.ts";
import type { SignInProof } from "./useSignInProof.ts";

/** Seconds left before the next attempt; the count runs by itself and ends at 0. */
function useWait(): [number, (seconds: number) => void] {
  const [until, setUntil] = useState(0);
  const [now, setNow] = useState(0);
  useEffect(() => {
    if (until === 0) return;
    const id = setInterval(() => {
      const at = Date.now();
      setNow(at);
      if (at >= until) clearInterval(id);
    }, 250);
    return () => clearInterval(id);
  }, [until]);
  const start = (seconds: number) => {
    const at = Date.now();
    setNow(at);
    setUntil(at + seconds * 1000);
  };
  return [Math.max(0, Math.ceil((until - now) / 1000)), start];
}

export type Attempt = {
  busy: boolean;
  /** Seconds before the server takes another attempt; 0 when it does. */
  wait: number;
  error?: string;
  setError: (text: string | undefined) => void;
  /** Runs one attempt. `onError` may handle an error itself by returning true. */
  run: (fn: () => Promise<void>, onError?: (e: unknown) => boolean) => Promise<void>;
};

/** State of a sign-in form: one request at a time, its error, and the countdown after too many failures. */
export function useAttempt(initialError?: string): Attempt {
  const t = useT("auth");
  const problem = useProblemText();
  const [wait, startWait] = useWait();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState(initialError);
  return {
    busy,
    wait,
    error,
    setError,
    run: async (fn, onError) => {
      setBusy(true);
      setError(undefined);
      try {
        await fn();
      } catch (e) {
        if (onError?.(e)) return;
        if (e instanceof ApiError && e.status === 429 && e.retryAfter) startWait(e.retryAfter);
        else setError(e instanceof DOMException ? t("passkey.cancelled") : problem(e));
      } finally {
        setBusy(false);
      }
    },
  };
}

/** The error of an attempt, or the running countdown while the server refuses new ones. */
export function AttemptError({ attempt }: { attempt: Attempt }) {
  const t = useT("auth");
  if (attempt.wait > 0) {
    // Read once: a live region that changes every second would never stop talking.
    return (
      <p className="auth-error">
        <span className="sr-only" role="alert">{t("error.rateLimitedNoWait")}</span>
        <span role="timer">{t("error.rateLimited", { time: formatSeconds(attempt.wait) })}</span>
      </p>
    );
  }
  return attempt.error ? <p className="auth-error" role="alert">{attempt.error}</p> : null;
}

/** Says that the browser is proving, by itself, that the next attempt is not one of a program's many. */
export function ProofNote({ proof, waiting }: { proof: SignInProof; waiting: boolean }) {
  const t = useT("auth");
  if (proof.progress === undefined) return null;
  return (
    <div className="auth-proof">
      <p className="ui-note" role="status">{t(waiting && proof.progress < 1 ? "proof.waiting" : "proof.note")}</p>
      {proof.progress < 1 && <progress aria-label={t("proof.progress")} value={proof.progress} />}
    </div>
  );
}

/** The rule for new passwords of this instance, as a field hint; `check` returns what is wrong with one. */
export function usePasswordRule(): { hint?: string; check: (password: string) => string | undefined } {
  const t = useT("auth");
  const min = useMeta().data?.passwordMinLength;
  const hint = min ? t("field.password.rule", { min }) : undefined;
  return { hint, check: (password) => (min && [...password].length < min ? hint : undefined) };
}
