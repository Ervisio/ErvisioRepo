import { use, type ComponentType } from "react";

/** The script of a page could not be loaded: the network failed, or a newer release replaced it. */
export class ChunkError extends Error {
  constructor(cause: unknown) {
    super(cause instanceof Error ? cause.message : String(cause), { cause });
    this.name = "ChunkError";
  }
}

export type LazyPage = { preload: () => Promise<void> };

/**
 * A page that lives in its own script. `preload` starts the download and settles when the page can
 * render at once; the router waits for it before it shows the route, so no Suspense fallback appears
 * (React keeps a fallback on screen for about 300 ms). After a failure the next preload tries again.
 */
export function lazyPage<M, K extends keyof M>(load: () => Promise<M>, name: K): M[K] & LazyPage {
  let Page: ComponentType | undefined;
  let error: ChunkError | undefined;
  let pending: Promise<void> | undefined;
  const preload = (): Promise<void> => {
    if (Page) return Promise.resolve();
    if (!pending) {
      error = undefined;
      pending = load()
        .then(
          (m) => {
            Page = m[name] as ComponentType;
          },
          (e: unknown) => {
            error = new ChunkError(e);
          },
        )
        .finally(() => {
          pending = undefined;
        });
    }
    return pending;
  };
  function Lazy(props: object) {
    if (error) throw error;
    if (!Page) use(preload());
    if (error) throw error;
    return Page ? <Page {...props} /> : null;
  }
  return Object.assign(Lazy, { preload }) as unknown as M[K] & LazyPage;
}

const entry = () => document.querySelector<HTMLScriptElement>("script[type=module][src]")?.getAttribute("src");

/**
 * True when the server runs another release than this tab: the page it serves now names another entry
 * script. False while it runs the same one, or cannot be reached: a reload would not help then.
 */
export async function releaseChanged(): Promise<boolean> {
  const src = entry();
  if (!src || !import.meta.env.PROD) return false;
  try {
    const res = await fetch("/", { cache: "no-store", headers: { Accept: "text/html" } });
    return res.ok && !(await res.text()).includes(src);
  } catch {
    return false;
  }
}
