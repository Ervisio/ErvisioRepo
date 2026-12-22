import { useState } from "react";

const KEY = "auth.remember";

/** The last "keep me signed in" choice made in this browser; yes when there is none. */
export function useRemember(): [boolean, (on: boolean) => void] {
  const [on, setOn] = useState(() => {
    try {
      return localStorage.getItem(KEY) !== "no";
    } catch {
      return true;
    }
  });
  return [on, (next) => {
    setOn(next);
    try {
      localStorage.setItem(KEY, next ? "yes" : "no");
    } catch {
      // Private mode without storage: the choice holds for this sign-in.
    }
  }];
}
