import { useState, type CSSProperties, type ReactNode } from "react";
import { useT } from "../i18n/useT.ts";

// Sides of the smaller copies the server makes of an uploaded avatar (internal/avatars, Variants).
const variants = [48, 96, 192];
const stored = /\/avatars\/[0-9a-f]{64}\.png$/;

/**
 * URLs of an avatar shown at px CSS pixels: the copy that covers the screen density instead of the 460 px original.
 * Only for images this server sends: a CDN may ignore the query, or keep one size for all.
 */
export function avatarSources(src: string, px: number): { src: string; srcSet?: string } {
  if (!stored.test(src) || !(src.startsWith("/") || src.startsWith(`${window.location.origin}/`))) return { src };
  const at = (n: number) => {
    const v = variants.find((x) => x >= n);
    return v ? `${src}?s=${v}` : src;
  };
  return { src: at(px), srcSet: `${at(px)} 1x, ${at(px * 2)} 2x, ${at(px * 3)} 3x` };
}

/**
 * An uploaded image (organization, repository or owner avatar) with the
 * placeholder it replaces as fallback: children are shown when src is empty
 * or the image does not load. className styles both, so the size and shape
 * stay those of the placeholder; size and radius set them when the
 * placeholder has none, fill makes the image cover its parent. Without size, px says how large it is shown.
 */
export function AvatarImg({ src, className, size, px = size ?? 48, radius, fill, zoom, children }: {
  src?: string;
  className?: string;
  size?: number;
  px?: number;
  radius?: number | string;
  fill?: boolean;
  /** Click or Enter opens the image in the lightbox (ui/Lightbox.tsx). */
  zoom?: boolean;
  children?: ReactNode;
}) {
  const t = useT("ui");
  const [broken, setBroken] = useState("");
  if (src && broken !== src) {
    const style: CSSProperties = { objectFit: "cover", padding: 0, flex: "none" };
    if (size) Object.assign(style, { width: size, height: size });
    if (radius !== undefined) style.borderRadius = radius;
    if (fill) Object.assign(style, { width: "100%", height: "100%", borderRadius: "inherit", display: "block" });
    const urls = avatarSources(src, px);
    if (zoom) {
      return <img className={className} {...urls} alt="" role="button" tabIndex={0} aria-label={t("lightbox.open")} data-zoom={src} loading="lazy" style={style} onError={() => setBroken(src)} />;
    }
    return <img className={className} {...urls} alt="" aria-hidden="true" loading="lazy" style={style} onError={() => setBroken(src)} />;
  }
  if (children === undefined) return null;
  return (
    <span className={className} aria-hidden="true">
      {children}
    </span>
  );
}

/** The image of a repository before its name; nothing when it has none. */
export function RepoImage({ src, size = 20, zoom }: { src?: string; size?: number; zoom?: boolean }) {
  if (!src) return null;
  return (
    <span style={{ display: "inline-flex", verticalAlign: "middle", marginInlineEnd: 6 }}>
      <AvatarImg src={src} size={size} radius={Math.round(size / 4)} zoom={zoom} />
    </span>
  );
}
