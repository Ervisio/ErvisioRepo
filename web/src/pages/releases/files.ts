// Release files (round 032 C): extension, platform, architecture and family of each asset, the
// preferred download per platform and the visitor's platform. Pure helpers, no React.
import type { ReleaseAsset } from "../../api/releases.ts";

export type Platform = "mac" | "win" | "linux" | "other";
export type Desktop = Exclude<Platform, "other">;
/** Colour family of the extension label (--h-* tokens in actions.css). */
export type Family = "mac" | "win" | "lin" | "arc" | "sig" | "src" | "none";
export type Arch = "universal" | "arm64" | "x64" | "x86" | "armv7";

export type ReleaseFile = {
  asset: ReleaseAsset;
  /** Lowercase extension without the dot ("tar.gz", "dmg"), empty when the name has none. */
  ext: string;
  platform: Platform;
  arch?: Arch;
  family: Family;
};

export const desktops: Desktop[] = ["mac", "win", "linux"];
export const platforms: Platform[] = [...desktops, "other"];

const multiExt = ["tar.gz", "tar.xz", "tar.bz2", "tar.zst"];
const macExt = ["dmg", "pkg"];
const winExt = ["exe", "msi", "msix", "appx"];
const linuxExt = ["deb", "rpm", "appimage", "snap", "flatpak"];
const archiveExt = ["zip", "tgz", "7z", "gz", "xz", "bz2", "zst", "rar", ...multiExt];
const macTokens = ["darwin", "macos", "macosx", "mac", "osx"];
const winTokens = ["windows", "win", "win32", "win64"];

/** Download preference per platform: the first extension present wins. */
const preference: Record<Desktop, string[]> = {
  mac: ["dmg", "pkg", "zip"],
  win: ["exe", "msi", "zip"],
  linux: ["appimage", "deb", "rpm", "tar.gz"],
};

/** Lowercase extension of a file name, multi-part for tarballs; empty for "SHA256SUMS" or "app-1.2". */
export function extOf(name: string): string {
  const n = name.toLowerCase();
  const multi = multiExt.find((m) => n.endsWith(`.${m}`) && n.length > m.length + 1);
  if (multi) return multi;
  const dot = n.lastIndexOf(".");
  if (dot <= 0) return "";
  const ext = n.slice(dot + 1);
  return /^(?=.*[a-z])[a-z0-9]{1,10}$/.test(ext) ? ext : "";
}

const tokens = (name: string) => new Set(name.toLowerCase().split(/[^a-z0-9]+/).filter(Boolean));

/** Checksum and signature files: they go to the Verification section, not the file table. */
export function isVerification(name: string): boolean {
  const n = name.toLowerCase();
  return /^sha(256|512)sums(\.txt)?$/.test(n) || /\.(sha256|sha512|sig|asc)$/.test(n) || /(^|[._-])checksums\.txt$/.test(n);
}

/** True for a SHA256SUMS file that `shasum -c` can read. */
export const isSha256Sums = (name: string) => /^sha256sums(\.txt)?$/i.test(name);

function platformOf(ext: string, tk: Set<string>): Platform {
  if (macExt.includes(ext)) return "mac";
  if (winExt.includes(ext)) return "win";
  if (linuxExt.includes(ext)) return "linux";
  if (macTokens.some((x) => tk.has(x))) return "mac";
  if (winTokens.some((x) => tk.has(x))) return "win";
  if (tk.has("linux")) return "linux";
  return "other";
}

function archOf(name: string, tk: Set<string>): Arch | undefined {
  if (tk.has("universal")) return "universal";
  if (tk.has("arm64") || tk.has("aarch64")) return "arm64";
  if (/(^|[^a-z0-9])x86[_-]64([^a-z0-9]|$)/i.test(name) || tk.has("x64") || tk.has("amd64")) return "x64";
  if (tk.has("x86") || tk.has("i386") || tk.has("i686") || tk.has("386")) return "x86";
  if (tk.has("armv7") || tk.has("armv7l") || tk.has("armhf")) return "armv7";
  return undefined;
}

function familyOf(ext: string): Family {
  if (macExt.includes(ext)) return "mac";
  if (winExt.includes(ext)) return "win";
  if (linuxExt.includes(ext)) return "lin";
  if (archiveExt.includes(ext)) return "arc";
  return "none";
}

export function classify(asset: ReleaseAsset): ReleaseFile {
  const ext = extOf(asset.name);
  const tk = tokens(asset.name);
  const verify = isVerification(asset.name);
  return {
    asset,
    ext,
    platform: verify ? "other" : platformOf(ext, tk),
    arch: verify ? undefined : archOf(asset.name, tk),
    family: verify ? "sig" : familyOf(ext),
  };
}

/** The binaries of a release (file table) and its checksum and signature files. */
export function splitAssets(assets: ReleaseAsset[]): { files: ReleaseFile[]; verify: ReleaseFile[] } {
  const all = assets.map(classify);
  return { files: all.filter((f) => f.family !== "sig"), verify: all.filter((f) => f.family === "sig") };
}

/**
 * A file name split for truncation in the middle: the head shrinks with an ellipsis, the tail keeps the
 * extension and the token before it ("…macos_" + "universal.dmg").
 */
export function splitName(name: string): [string, string] {
  const ext = extOf(name);
  const base = ext ? name.slice(0, name.length - ext.length - 1) : name;
  let cut = base.length;
  for (let i = base.length - 1; i > 0; i--) {
    if (!"-_. ".includes(base.charAt(i))) continue;
    const len = base.length - i - 1;
    if (len < 4) continue;
    if (len <= 16) cut = i + 1;
    break;
  }
  return [name.slice(0, cut), name.slice(cut)];
}

const machineArch = (): Arch =>
  typeof navigator !== "undefined" && /\b(arm|aarch64)/i.test(navigator.userAgent) ? "arm64" : "x64";

/** Preferred download of a platform: by extension, then universal, then the machine's architecture. */
export function preferred(files: ReleaseFile[], platform: Desktop): ReleaseFile | undefined {
  const order = preference[platform];
  const mine = machineArch();
  const extRank = (f: ReleaseFile) => (order.includes(f.ext) ? order.indexOf(f.ext) : order.length);
  const archRank = (f: ReleaseFile) => (f.arch === "universal" ? 0 : f.arch === mine ? 1 : f.arch === undefined ? 2 : 3);
  return files
    .filter((f) => f.platform === platform)
    .sort((a, b) => extRank(a) - extRank(b) || archRank(a) - archRank(b))[0];
}

/** The visitor's desktop platform, from the client hints or the user agent; undefined on phones and tablets. */
export function detectPlatform(): Desktop | undefined {
  if (typeof navigator === "undefined") return undefined;
  const nav = navigator as Navigator & { userAgentData?: { platform?: string } };
  const src = (nav.userAgentData?.platform || nav.userAgent || "").toLowerCase();
  if (/android|iphone|ipad|ipod|cros|chrome os|chromium os/.test(src)) return undefined;
  if (src.includes("win")) return "win";
  if (src.includes("mac")) return "mac";
  if (src.includes("linux")) return "linux";
  return undefined;
}

/** `sha256  name` lines in the format of `shasum -a 256`, for the files that have a digest. */
export const sha256Sums = (files: ReleaseFile[]) =>
  files
    .filter((f) => f.asset.sha256)
    .map((f) => `${f.asset.sha256}  ${f.asset.name}\n`)
    .join("");

/** A word for a copied shell command: quoted when it holds anything but safe characters (tag names may). */
export const shellQuote = (s: string) => (/^[\w@%+=:,./-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);

/** First four and last four hex digits of a digest. */
export const shortHash = (sha: string) => (sha.length > 8 ? `${sha.slice(0, 4)}…${sha.slice(-4)}` : sha);

/** File name of a source archive, as the server names it (internal/gitbrowse/archive.go). */
export const archiveName = (repo: string, tag: string, format: "zip" | "tar.gz") =>
  `${repo}-${tag.replace(/[^A-Za-z0-9._-]/g, "-")}.${format}`;

/**
 * Up to `max` distinct extensions for a release row: the preferred file of each platform first, then the
 * others in table order; `more` counts the files left out.
 */
export function rowExts(assets: ReleaseAsset[], max = 3): { shown: ReleaseFile[]; more: number } {
  const { files, verify } = splitAssets(assets);
  const ordered = [
    ...desktops.map((p) => preferred(files, p)).filter((f): f is ReleaseFile => f !== undefined),
    ...platforms.flatMap((p) => files.filter((f) => f.platform === p)),
    ...verify,
  ];
  const shown: ReleaseFile[] = [];
  for (const f of ordered) {
    if (shown.length === max) break;
    if (!shown.some((s) => s.ext === f.ext && s.family === f.family)) shown.push(f);
  }
  return { shown, more: assets.length - shown.length };
}
