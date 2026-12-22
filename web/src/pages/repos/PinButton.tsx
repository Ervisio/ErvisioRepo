import { Button } from "../../ui/index.ts";
import { usePinToggle } from "../../ui/shell/usePin.ts";

/** Pin/unpin button. */
export function PinButton({ owner, name, compact }: { owner: string; name: string; compact?: boolean }) {
  const pin = usePinToggle(owner, name);
  if (!pin) return null;
  const { pinned, label, toggle } = pin;
  return (
    <Button size={compact ? "sm" : "md"} icon="pin" aria-pressed={pinned} aria-label={compact ? label : undefined} title={label} disabled={pin.pending} onClick={toggle}>
      {compact ? null : label}
    </Button>
  );
}
