import { createLink } from "@tanstack/react-router";
import type { ComponentProps } from "react";

/** `current` says whether this link is the open page ("page"), or the thing the page belongs to ("true"). */
function Anchor({ current, ...props }: ComponentProps<"a"> & { current?: "page" | "true" }) {
  const rest = { ...props, "data-status": undefined };
  return <a {...rest} aria-current={current} />;
}

/**
 * A link of the navigation. The router marks a link by itself when its address begins like the one of the page,
 * which would light several entries at once: here only `current` counts.
 */
export const ShellLink = createLink(Anchor);
