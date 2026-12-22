import { useEffect, useState } from "react";

type Tip = { text: string; top: number; left: number };

/**
 * Names of the icons of the rail: at once, on hover and on keyboard focus, to the right of the icon. Drawn over the
 * page, because the rail scrolls and would cut them. The same words are the accessible names, so this is hidden from
 * assistive technology.
 */
export function RailTips() {
  const [tip, setTip] = useState<Tip | null>(null);
  useEffect(() => {
    const show = (e: Event) => {
      const el = e.target instanceof Element ? e.target.closest<HTMLElement>("[data-tip]") : null;
      if (!el || (e.type === "focusin" && !el.matches(":focus-visible"))) {
        setTip(null);
        return;
      }
      const r = el.getBoundingClientRect();
      setTip({ text: el.dataset.tip ?? "", top: r.top + r.height / 2, left: r.right + 10 });
    };
    const hide = () => setTip(null);
    document.addEventListener("pointerover", show);
    document.addEventListener("focusin", show);
    for (const type of ["pointerdown", "keydown", "scroll"]) document.addEventListener(type, hide, true);
    return () => {
      document.removeEventListener("pointerover", show);
      document.removeEventListener("focusin", show);
      for (const type of ["pointerdown", "keydown", "scroll"]) document.removeEventListener(type, hide, true);
    };
  }, []);
  return tip && <div className="sh-tip" style={{ top: tip.top, left: tip.left }} aria-hidden="true">{tip.text}</div>;
}
