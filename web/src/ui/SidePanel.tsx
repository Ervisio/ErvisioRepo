import { useEffect, useRef, type ReactNode } from "react";
import { useT } from "../i18n/useT.ts";
import { Icon } from "./Icon.tsx";
import { layerOpen } from "./shell/shortcuts.tsx";

/**
 * The open item of a list, beside it: `<div className="ui-sd" data-open>` holds the list and this. Without the room
 * for both it takes the place of the list, and the focus. Esc and the button close it; the focus goes back to what
 * opened it.
 */
export function SidePanel({ label, head, onClose, children }: { label: string; head?: ReactNode; onClose: () => void; children: ReactNode }) {
  const t = useT("ui");
  const box = useRef<HTMLElement>(null);
  const close = useRef(onClose);
  useEffect(() => {
    close.current = onClose;
  });
  useEffect(() => {
    const opener = document.activeElement;
    const el = box.current;
    if (el && !el.previousElementSibling?.checkVisibility()) el.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || layerOpen()) return;
      // A field that saves when it loses the focus would not do it by going away.
      const active = document.activeElement;
      if (active instanceof HTMLElement && el?.contains(active)) active.blur();
      close.current();
    };
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("keydown", onKey);
      const inside = !document.activeElement || document.activeElement === document.body || el?.contains(document.activeElement);
      if (inside && opener instanceof HTMLElement) window.setTimeout(() => opener.isConnected && opener.focus({ preventScroll: true }));
    };
  }, []);
  return (
    <aside className="ui-pn" ref={box} tabIndex={-1} aria-label={label}>
      <div className="ui-pn-h">
        <span>{head}</span>
        <button type="button" className="ui-iconbtn" aria-label={t("panel.close")} title={t("panel.close")} onClick={onClose}>
          <Icon name="x" />
        </button>
      </div>
      {children}
    </aside>
  );
}
