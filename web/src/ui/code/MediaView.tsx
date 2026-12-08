import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useT } from "../../i18n/useT.ts";
import { Button } from "../Button.tsx";
import type { MediaKind } from "./media.ts";

/**
 * An SVG is drawn inside <img> from a data URL: scripts and external references never run there,
 * so the server keeps serving SVG files as plain text.
 */
function useSVG(src: string, enabled: boolean) {
  return useQuery({
    queryKey: ["svg", src],
    enabled,
    queryFn: async () => {
      const res = await fetch(src);
      if (!res.ok) throw new Error(`svg: ${res.status}`);
      return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(await res.text())}`;
    },
  });
}

/** Native preview of one image, SVG, audio, video or PDF file at `src`. */
export function MediaView({ kind, path, src, download }: { kind: MediaKind; path: string; src: string; download: string }) {
  const t = useT("code");
  const [failed, setFailed] = useState(false);
  const [showGIF, setShowGIF] = useState(false);
  const svg = useSVG(src, kind === "svg");
  const gif = path.toLowerCase().endsWith(".gif");
  const filename = path.split("/").pop();
  const onError = () => setFailed(true);
  const fallback = (
    <p className="ui-note" role="status">
      {t("blob.mediaUnavailable")} <a href={download} download={filename}>{t("blob.download")}</a>
    </p>
  );
  if (failed || svg.isError) return fallback;
  if (kind === "video") return <video src={src} controls playsInline preload="metadata" aria-label={filename} onError={onError}>{fallback}</video>;
  if (kind === "audio") return <audio src={src} controls preload="metadata" aria-label={filename} onError={onError}>{fallback}</audio>;
  if (kind === "pdf") {
    // Mobile browsers have no inline PDF viewer: offer the file instead of an empty frame.
    if (navigator.pdfViewerEnabled === false) {
      return (
        <a className="ui-btn ui-btn-secondary" href={src} target="_blank" rel="noopener">
          {t("blob.openPDF")}
        </a>
      );
    }
    return <iframe src={src} title={filename} loading="lazy" />;
  }
  if (kind === "svg") return svg.data ? <img src={svg.data} alt={path} onError={onError} /> : null;
  return (
    <>
      {gif && <Button onClick={() => setShowGIF(!showGIF)}>{t(showGIF ? "blob.hideGIF" : "blob.showGIF")}</Button>}
      {(!gif || showGIF) && <img src={src} alt={path} loading="lazy" onError={onError} />}
    </>
  );
}
