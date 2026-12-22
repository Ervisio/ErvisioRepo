import { ApiError } from "../../api/http.ts";
import { useT } from "../../i18n/useT.ts";
import { formatSeconds } from "../../lib/duration.ts";

/**
 * Message shown for a failed request: the translation of its code when there is one, else the text
 * of the server. Rate limits say how long to wait.
 */
export function useProblemText() {
  const t = useT("auth");
  return (e: unknown): string => {
    if (e instanceof ApiError) {
      if (e.status === 429) return e.retryAfter ? t("error.rateLimited", { time: formatSeconds(e.retryAfter) }) : t("error.rateLimitedNoWait");
      const key = `error.${e.code}`;
      const text = e.code ? t(key) : key;
      return text === key ? (e.detail ?? e.title) : text;
    }
    return e instanceof Error ? e.message : String(e);
  };
}
