import { useState } from "react";

/** What has the focus. The entries of a menu go away with it: the button that opened it stands for them. */
function focused(): Element | null {
  const el = document.activeElement;
  const menu = el?.closest("[role=menu]");
  return menu ? document.getElementById(menu.getAttribute("aria-labelledby") ?? "") : el;
}

/**
 * For onCloseAutoFocus of a dialog opened without a trigger of its own (a shortcut, a button elsewhere): gives the
 * focus back to what had it. Call it in a component that is mounted when the dialog opens.
 */
export function useReturnFocus(): (e: Event) => void {
  const [opener] = useState(focused);
  return (e) => {
    if (!(opener instanceof HTMLElement) || !opener.isConnected || opener === document.body) return;
    e.preventDefault();
    opener.focus();
  };
}
