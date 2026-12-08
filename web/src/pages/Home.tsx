import { useState } from "react";
import { useSession } from "../api/identity.ts";
import { useUserPins } from "../api/personal.ts";
import { useMyRepos } from "../api/repos.ts";
import { useT } from "../i18n/useT.ts";
import { Feed } from "./home/Feed.tsx";
import { Header } from "./home/Header.tsx";
import { Columns } from "./home/Queues.tsx";
import { Launchpad } from "./home/Repos.tsx";
import { useBrief } from "./home/useBrief.ts";
import { Welcome } from "./home/Welcome.tsx";
import { CreateRepoDialog } from "./repos/RepoList.tsx";

// Home (round 003 B): greeting with the day in one line and the repository finder, pinned repositories,
// three queues, then the activity by day. Built from existing endpoints only; each block fails on its own.

export function Home() {
  const t = useT("home");
  const user = useSession().data;
  const repos = useMyRepos();
  const pins = useUserPins();
  const brief = useBrief();
  const [creating, setCreating] = useState(false);

  const noRepos = repos.data?.length === 0 && !pins.data?.length;
  // Someone without repositories may still have reviews or tasks: wait before calling them new.
  const deciding = noRepos && brief.pending;
  const fresh = noRepos && !brief.pending && brief.waiting === 0;

  return (
    <div className="page hp">
      <h1 className="sr-only">{t("title")}</h1>
      <Header username={user?.username ?? ""} brief={brief} repos={repos.data} pins={pins.data} fresh={fresh} onCreate={() => setCreating(true)} />
      <CreateRepoDialog open={creating} onOpenChange={setCreating} />
      {deciding ? (
        <p className="hp-note" role="status">{t("loading")}</p>
      ) : fresh ? (
        <Welcome username={user?.username ?? ""} onCreate={() => setCreating(true)} />
      ) : (
        <div className="hp-body">
          <Launchpad repos={repos} pins={pins} />
          <Columns brief={brief} admin={user?.role === "admin"} />
          <Feed />
        </div>
      )}
    </div>
  );
}
