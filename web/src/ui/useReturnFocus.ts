import { useState } from "react";

/**
 * For onCloseAutoFocus of a dialog opened without a trigger of its own (a shortcut, a button elsewhere): gives the
 * focus back to what had it. Call it in a component that is mounted when the dialog opens.
 */
export function useReturnFocus(): (e: Event) => void {
  const [opener] = useState(() => document.activeElement);
  return (e) => {
    if (!(opener instanceof HTMLElement) || !opener.isConnected || opener === document.body) return;
    e.preventDefault();
    opener.focus();
  };
}
