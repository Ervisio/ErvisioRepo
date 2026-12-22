import { useCallback, useEffect, useEffectEvent, useRef } from "react";
import { passkeyLoginBegin, passkeyLoginFinish, type User } from "../../api/identity.ts";
import { getCredential, passkeyAutofillSupported, type RequestOptionsJSON } from "../../lib/webauthn.ts";

/** The server forgets a challenge after 5 minutes: ask for a new one before that. */
const CHALLENGE_MS = 4 * 60_000;

const visible = (signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    if (document.visibilityState === "visible") return resolve();
    document.addEventListener("visibilitychange", () => resolve(), { once: true, signal });
  });

/**
 * Suggests the passkeys of this device inside the user name field (autocomplete "username webauthn")
 * where the browser can. Returns a function that stops it: a browser runs one passkey request at a
 * time, so call it before opening the passkey dialog.
 */
export function usePasskeyAutofill(remember: boolean, onUser: (user: User) => void, onError: (e: unknown) => void): () => void {
  const stop = useRef<AbortController>(null);
  const finish = useEffectEvent((challenge: string, credential: Record<string, unknown>) => passkeyLoginFinish({ challenge, credential, remember }));
  const done = useEffectEvent(onUser);
  const failed = useEffectEvent(onError);

  useEffect(() => {
    const all = new AbortController();
    stop.current = all;
    void (async () => {
      if (!(await passkeyAutofillSupported())) return;
      while (!all.signal.aborted) {
        await visible(all.signal);
        const round = new AbortController();
        const end = () => round.abort();
        all.signal.addEventListener("abort", end, { once: true });
        const timer = setTimeout(end, CHALLENGE_MS);
        let credential: Record<string, unknown>;
        let challenge: string;
        try {
          const begin = await passkeyLoginBegin();
          challenge = begin.challenge;
          credential = await getCredential((begin.options as { publicKey: RequestOptionsJSON }).publicKey, { autofill: true, signal: round.signal });
        } catch {
          // Renewed on time; anything else (no passkeys on the server, refused by the browser) turns the suggestions off.
          if (round.signal.aborted && !all.signal.aborted) continue;
          return;
        } finally {
          clearTimeout(timer);
          all.signal.removeEventListener("abort", end);
        }
        if (all.signal.aborted) return;
        try {
          done(await finish(challenge, credential));
          return;
        } catch (e) {
          failed(e);
        }
      }
    })();
    return () => all.abort();
  }, []);

  return useCallback(() => stop.current?.abort(), []);
}
