import * as RDialog from "@radix-ui/react-dialog";
import type { ReactNode } from "react";
import { useT } from "../i18n/useT.ts";
import { Icon } from "./Icon.tsx";
import { useReturnFocus } from "./useReturnFocus.ts";

export type DialogProps = {
  trigger?: ReactNode;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
  title: string;
  description?: string;
  className?: string;
  children?: ReactNode;
  footer?: ReactNode;
};

export function Dialog({ trigger, open, onOpenChange, ...content }: DialogProps) {
  return (
    <RDialog.Root open={open} onOpenChange={onOpenChange}>
      {trigger && <RDialog.Trigger asChild>{trigger}</RDialog.Trigger>}
      <RDialog.Portal>
        <RDialog.Overlay className="ui-overlay" />
        <Content {...content} />
      </RDialog.Portal>
    </RDialog.Root>
  );
}

function Content({ title, description, className, children, footer }: Omit<DialogProps, "trigger" | "open" | "onOpenChange">) {
  const t = useT("ui");
  const returnFocus = useReturnFocus();
  return (
    <RDialog.Content className={className ? `ui-dialog ${className}` : "ui-dialog"} onCloseAutoFocus={returnFocus} {...(description ? {} : { "aria-describedby": undefined })}>
      <div className="ui-dialog-head">
        <RDialog.Title>{title}</RDialog.Title>
        <RDialog.Close className="ui-iconbtn" aria-label={t("dialog.close")}>
          <Icon name="x" />
        </RDialog.Close>
      </div>
      {description && <RDialog.Description className="ui-dialog-desc">{description}</RDialog.Description>}
      {children && <div className="ui-dialog-body">{children}</div>}
      {footer && <div className="ui-dialog-foot">{footer}</div>}
    </RDialog.Content>
  );
}

/** Closes the surrounding Dialog; wrap a Button. */
export const DialogClose = RDialog.Close;
