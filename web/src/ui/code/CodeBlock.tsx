import { useEffect, useRef, useState, type ReactNode } from "react";
import { useT } from "../../i18n/useT.ts";
import { Icon } from "../Icon.tsx";
import { useToast } from "../Toast.tsx";

/** How long the button shows the check after a copy. */
const CONFIRM_MS = 1500;

/**
 * A Markdown code block with a GitHub-style copy button in its top-right corner. `children` is the
 * <pre>; the wrapper keeps the button in place while the <pre> scrolls sideways. The button copies
 * the text of the rendered <pre> (what the reader sees, never the button) without trailing newlines.
 */
export function CodeBlock({ children }: { children: ReactNode }) {
  const t = useT("ui");
  const toast = useToast();
  const box = useRef<HTMLDivElement>(null);
  // Bumped on every successful copy so a second click restarts the confirmation; 0 = idle.
  const [done, setDone] = useState(0);
  const copied = done > 0;

  useEffect(() => {
    if (done === 0) return;
    const h = window.setTimeout(() => setDone(0), CONFIRM_MS);
    return () => window.clearTimeout(h);
  }, [done]);

  const copy = async () => {
    const pre = box.current?.querySelector("pre");
    if (!pre) return;
    try {
      // Throws when the Clipboard API is missing (plain http) or the browser refuses.
      await navigator.clipboard.writeText((pre.textContent ?? "").replace(/\n+$/, ""));
      setDone((n) => n + 1);
    } catch {
      setDone(0);
      selectContents(pre);
      toast({ title: t("code.copyFailed"), description: t("code.copyFailedHint"), tone: "err" });
    }
  };

  const label = copied ? t("code.copied") : t("code.copy");
  return (
    <div className="md-code" ref={box}>
      {children}
      <div className="md-copy-w">
        <button type="button" className="md-copy" data-copied={copied || undefined} aria-label={label} title={label} onClick={() => void copy()}>
          <Icon name={copied ? "check" : "copy"} />
        </button>
        <span className="sr-only" role="status">
          {copied ? t("code.copied") : ""}
        </span>
      </div>
    </div>
  );
}

/** Fallback when copying fails: select the code so the keyboard shortcut works. */
function selectContents(node: Node) {
  const sel = window.getSelection();
  if (!sel) return;
  const range = document.createRange();
  range.selectNodeContents(node);
  sel.removeAllRanges();
  sel.addRange(range);
}
