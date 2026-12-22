import { useCallback, useEffect, useRef, useState } from "react";
import { ApiError } from "../../api/http.ts";
import { loginProof, type SolvedProof } from "../../api/identity.ts";
import { solveProof } from "../../lib/proof.ts";

type Work = { login: string; stop: AbortController; solved: Promise<SolvedProof | undefined>; until: number };

/** Keeps a proof out of use shortly before the server refuses it. */
const MARGIN_MS = 10_000;

export type SignInProof = {
  /** A proof is due: 0 to 1 while the browser computes it, 1 when it is ready; undefined when none is. */
  progress?: number;
  /** Asks whether the next attempt with this name needs a proof and starts on it, so that it is ready in time. */
  prepare: (login: string) => void;
  /** Makes an attempt with the proof it needs, if any. */
  attempt: <T>(login: string, send: (proof: SolvedProof | undefined) => Promise<T>) => Promise<T>;
};

/**
 * After a few wrong passwords the server wants a proof of work with the next one instead of making the
 * person wait. The browser computes it by itself while they type. Where it cannot, or when the server
 * takes no proof, an attempt fails with its 429 and the form shows the countdown.
 */
export function useSignInProof(): SignInProof {
  const work = useRef<Work>(undefined);
  const [progress, setProgress] = useState<number>();

  const start = useCallback((login: string): Work => {
    work.current?.stop.abort();
    const stop = new AbortController();
    const mine: Work = { login, stop, until: Infinity, solved: Promise.resolve(undefined) };
    work.current = mine;
    const report = (done: number | undefined) => {
      if (work.current === mine) setProgress(done);
    };
    mine.solved = (async () => {
      try {
        const need = await loginProof(login);
        if (stop.signal.aborted || need.needed !== "proof" || !need.challenge || !need.puzzles || !need.bits) {
          report(undefined);
          return undefined;
        }
        mine.until = Date.parse(need.expiresAt ?? "") - MARGIN_MS;
        report(0);
        const solutions = await solveProof({ challenge: need.challenge, puzzles: need.puzzles, bits: need.bits }, stop.signal, report);
        return { challenge: need.challenge, solutions };
      } catch {
        report(undefined); // the attempt itself says what is wrong
        return undefined;
      }
    })();
    return mine;
  }, []);

  useEffect(() => () => work.current?.stop.abort(), []);

  const prepare = useCallback((login: string) => {
    if (login && !(work.current?.login === login && Date.now() < work.current.until)) start(login);
  }, [start]);

  const attempt = useCallback(async <T,>(login: string, send: (proof: SolvedProof | undefined) => Promise<T>): Promise<T> => {
    const known = work.current?.login === login && Date.now() < work.current.until ? work.current : undefined;
    const done = () => {
      work.current?.stop.abort();
      work.current = undefined;
      setProgress(undefined);
    };
    try {
      const answer = await send(await known?.solved);
      done();
      return answer;
    } catch (e) {
      if (!(e instanceof ApiError)) throw e;
      if (e.status === 429) {
        // No proof, or one that was not enough: ask for the right one and try once more.
        const proof = await start(login).solved;
        if (!proof) throw e;
        try {
          const answer = await send(proof);
          done();
          return answer;
        } catch (again) {
          start(login);
          throw again;
        }
      }
      start(login);
      throw e;
    }
  }, [start]);

  return { progress, prepare, attempt };
}
