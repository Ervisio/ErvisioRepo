import type { ProofTask, ProofUpdate } from "./proof.worker.ts";

/** Solves a proof in a worker; rejects when the browser cannot run one or `signal` stops it. */
export function solveProof(task: ProofTask, signal: AbortSignal, onProgress: (done: number) => void): Promise<number[]> {
  return new Promise((resolve, reject) => {
    const worker = new Worker(new URL("./proof.worker.ts", import.meta.url), { type: "module" });
    const stop = () => {
      worker.terminate();
      reject(new DOMException("stopped", "AbortError"));
    };
    signal.addEventListener("abort", stop, { once: true });
    worker.onmessage = ({ data }: MessageEvent<ProofUpdate>) => {
      if ("solved" in data) return onProgress(data.solved / task.puzzles);
      signal.removeEventListener("abort", stop);
      worker.terminate();
      resolve(data.solutions);
    };
    worker.onerror = (e) => {
      signal.removeEventListener("abort", stop);
      worker.terminate();
      reject(new Error(e.message || "the worker failed"));
    };
    worker.postMessage(task);
  });
}
