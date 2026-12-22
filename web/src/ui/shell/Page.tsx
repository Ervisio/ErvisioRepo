import type { ReactNode } from "react";
import type { Section } from "./nav.tsx";
import { useTrail, useTrailName } from "./trail.ts";

/**
 * A page declares its zones (title, actions, content, aside). The title of a top-level page is in the header of the
 * shell, and names it there when the address does not; a nested page has it here, `quiet` for assistive technology
 * only (its content shows it already). `section` sets --hue / --hue-s for the whole page.
 */
export function Page({ section = "code", title, subtitle, actions, aside, quiet, children }: {
  section?: Section;
  title: string;
  subtitle?: string;
  actions?: ReactNode;
  aside?: ReactNode;
  quiet?: boolean;
  children: ReactNode;
}) {
  const trail = useTrail();
  useTrailName(trail.unnamed ? title : undefined);
  const heading = trail.top ? null : <h1 className={quiet ? "sr-only" : undefined}>{title}</h1>;
  const row = !!actions || !!subtitle || (!!heading && !quiet);
  return (
    <div className={`page sec-${section}`}>
      {row ? (
        <header className="page-head">
          {heading}
          {subtitle && <span className="page-sub">{subtitle}</span>}
          {actions && <div className="page-actions">{actions}</div>}
        </header>
      ) : (
        heading
      )}
      <div className={aside ? "page-body page-body-aside" : "page-body"}>
        <div className="page-main">{children}</div>
        {aside && <aside className="page-aside">{aside}</aside>}
      </div>
    </div>
  );
}
