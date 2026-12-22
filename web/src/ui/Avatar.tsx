import { useState } from "react";
import type { User } from "../api/identity.ts";
import { avatarSources } from "./AvatarImg.tsx";

const initials = (s: string) => s.slice(0, 2).toUpperCase();

/** Round avatar of an account, or its initials. */
export function Avatar({ user, size }: { user: Pick<User, "username" | "avatarUrl">; size?: "md" | "lg" | "xl" }) {
  const cls = size ? `tb-av ${size}` : "tb-av";
  // A URL that does not load (gone, not an image, blocked) falls back to the initials.
  const [broken, setBroken] = useState("");
  if (user.avatarUrl && broken !== user.avatarUrl) return <img className={cls} {...avatarSources(user.avatarUrl, 40)} alt="" onError={() => setBroken(user.avatarUrl ?? "")} />;
  return <span className={cls} aria-hidden="true">{initials(user.username)}</span>;
}
