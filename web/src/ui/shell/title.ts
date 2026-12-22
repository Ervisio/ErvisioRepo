import { useEffect } from "react";

// Title of the browser tab: the route gives a base ("Issue · owner/repo") as soon as the address changes, the
// page replaces it with what it shows ("Login is slow · Issue #12 · owner/repo") once its data is there.

const APP = "ErvisioRepo";
let base = "";
let page: string | undefined;

function apply() {
  const text = page ?? base;
  document.title = text ? `${text} · ${APP}` : APP;
}

export function setBaseTitle(title: string) {
  base = title;
  apply();
}

/** Title of the page while the component is mounted; undefined (data still loading) keeps the one of the route. */
export function usePageTitle(title: string | undefined) {
  useEffect(() => {
    if (title === undefined) return;
    page = title;
    apply();
    return () => {
      page = undefined;
      apply();
    };
  }, [title]);
}
