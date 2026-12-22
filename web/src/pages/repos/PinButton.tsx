import { Icon } from "../../ui/Icon.tsx";
import { usePinToggle } from "../../ui/shell/usePin.ts";

/** Pins a repository to the sidebar, or takes it away; in the rows of a list. */
export function PinButton({ owner, name }: { owner: string; name: string }) {
  const pin = usePinToggle(owner, name);
  if (!pin) return null;
  return (
    <button type="button" className="sh-ib rl-ib" aria-pressed={pin.pinned} aria-label={`${pin.label}: ${owner}/${name}`} title={pin.label} disabled={pin.pending} onClick={pin.toggle}>
      <Icon name="pin" />
    </button>
  );
}
