export type MediaKind = "image" | "audio" | "video" | "pdf" | "svg";

// Mirrors the media allowlist of the server (internal/gitbrowse/blob.go); a diff only knows paths.
const extensions: Record<Exclude<MediaKind, "pdf" | "svg">, string[]> = {
  image: ["png", "jpg", "jpeg", "jpe", "jfif", "gif", "webp", "bmp", "ico", "cur", "avif", "apng", "tif", "tiff", "jxl", "heic", "heif"],
  audio: ["mp3", "mp2", "m4a", "m4b", "aac", "wav", "wave", "ogg", "oga", "opus", "flac", "weba", "aif", "aiff"],
  video: ["mp4", "m4v", "webm", "ogv", "mov", "mpeg", "mpg", "avi", "mkv", "3gp", "3g2"],
};

const extension = (path: string) => path.slice(path.lastIndexOf(".") + 1).toLowerCase();

export const isSVG = (path: string) => extension(path) === "svg";

export function mediaKindOfPath(path: string): MediaKind | undefined {
  const ext = extension(path);
  if (ext === "pdf") return "pdf";
  if (ext === "svg") return "svg";
  return (["image", "audio", "video"] as const).find((kind) => extensions[kind].includes(ext));
}
