import * as RMenu from "@radix-ui/react-dropdown-menu";
import { useRef, type ReactNode } from "react";
import { Icon, type IconName } from "./Icon.tsx";

/** On phones the menu is a sheet at the bottom of the screen (shell.css). `side`: right for the menus of the rail. */
export function Menu({ trigger, children, align = "start", side, className, label }: { trigger: ReactNode; children: ReactNode; align?: "start" | "end"; side?: "right"; className?: string; label?: string }) {
  // A touch opens the menu when it begins, and the sheet may come up under the finger: the click that ends the touch
  // must not choose what is there, and neither must the release of a mouse button in a narrow window. Only a press
  // that began inside the menu, or the keyboard, chooses.
  const pressed = useRef(false);
  return (
    <RMenu.Root onOpenChange={() => { pressed.current = false; }}>
      <RMenu.Trigger asChild>{trigger}</RMenu.Trigger>
      <RMenu.Portal>
        <RMenu.Content className={className ? `ui-pop ui-menu ${className}` : "ui-pop ui-menu"} align={align} side={side} sideOffset={side ? 10 : 6} collisionPadding={8} aria-label={label}
          onPointerDownCapture={() => { pressed.current = true; }}
          onPointerUpCapture={(e) => { if (!pressed.current && window.matchMedia("(max-width: 760px)").matches) e.stopPropagation(); }}
          onClickCapture={(e) => {
            if (e.detail === 0 || pressed.current) return;
            e.preventDefault();
            e.stopPropagation();
          }}
        >
          {children}
        </RMenu.Content>
      </RMenu.Portal>
    </RMenu.Root>
  );
}

export function MenuItem({ icon, danger, children, onSelect, asChild, className }: {
  icon?: IconName;
  danger?: boolean;
  children: ReactNode;
  onSelect?: (event: Event) => void;
  asChild?: boolean;
  className?: string;
}) {
  const cls = ["ui-item", danger ? "ui-item-danger" : "", className].filter(Boolean).join(" ");
  return (
    <RMenu.Item className={cls} onSelect={onSelect} asChild={asChild}>
      {asChild ? (
        children
      ) : (
        <>
          {icon && <Icon name={icon} />}
          {children}
        </>
      )}
    </RMenu.Item>
  );
}

export function MenuLabel({ children }: { children: ReactNode }) {
  return <RMenu.Label className="ui-menu-label">{children}</RMenu.Label>;
}

export function MenuSeparator() {
  return <RMenu.Separator className="ui-menu-sep" />;
}

/** Single choice inside a menu; selecting an option keeps the menu open. */
export function MenuRadioGroup({ value, onValueChange, label, className, children }: { value: string; onValueChange: (v: string) => void; label?: string; className?: string; children: ReactNode }) {
  return (
    <RMenu.RadioGroup value={value} onValueChange={onValueChange} aria-label={label} className={className}>
      {children}
    </RMenu.RadioGroup>
  );
}

export function MenuRadioItem({ value, children, className }: { value: string; children: ReactNode; className?: string }) {
  return (
    <RMenu.RadioItem value={value} className={className} onSelect={(e) => e.preventDefault()}>
      {children}
    </RMenu.RadioItem>
  );
}
