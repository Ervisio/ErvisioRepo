import { useLayoutEffect, type RefObject } from "react";

/**
 * A row of tabs that narrow screens scroll sideways: after each change of `key` the current tab (aria-current) is
 * brought into view, centred so that its neighbours can be reached too, and data-before / data-after tell the CSS
 * which edge hides more tabs. Returns the scroll handler of the row.
 */
export function useTabRow(row: RefObject<HTMLElement | null>, key: unknown): () => void {
  const edges = () => {
    const el = row.current;
    if (!el) return;
    el.toggleAttribute("data-before", el.scrollLeft > 4);
    el.toggleAttribute("data-after", el.scrollLeft + el.clientWidth < el.scrollWidth - 4);
  };
  useLayoutEffect(() => {
    const el = row.current;
    const current = el?.querySelector<HTMLElement>(':scope > [aria-current="page"]');
    if (el && current && el.scrollWidth > el.clientWidth) {
      const box = el.getBoundingClientRect();
      const at = current.getBoundingClientRect();
      if (at.left < box.left + 24 || at.right > box.right - 24) el.scrollBy({ left: at.left + at.width / 2 - (box.left + box.width / 2), behavior: "instant" });
    }
    edges();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- key says when the tabs changed
  }, [key]);
  return edges;
}
