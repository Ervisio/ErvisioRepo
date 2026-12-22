import { AvatarImg } from "../AvatarImg.tsx";
import { InitialsAvatar } from "../Person.tsx";
import type { Build, RepoRef } from "./data.ts";

/** Image of a repository (its own, or the one of its owner) with the state of its latest run in a corner. */
export function RepoMark({ repo: r, size, build }: { repo: Pick<RepoRef, "owner" | "name" | "ownerKind" | "avatarUrl" | "ownerAvatarUrl">; size: number; build?: Build }) {
  const square = !!r.avatarUrl || r.ownerKind === "org";
  return (
    <span className={square ? "sh-mark sq" : "sh-mark"} data-build={build && build.mark !== "none" ? build.mark : undefined} style={{ width: size, height: size }} aria-hidden="true">
      <AvatarImg src={r.avatarUrl || r.ownerAvatarUrl} size={size} radius={square ? Math.round(size * 0.28) : "50%"}>
        <InitialsAvatar name={r.owner} size={size} />
      </AvatarImg>
    </span>
  );
}

/** The state of the build beside an icon. The words are in the label of the link. */
export const BuildDot = ({ build }: { build: Build }) => (build.mark === "none" ? null : <i className="sh-dot" data-build={build.mark} aria-hidden="true" />);
