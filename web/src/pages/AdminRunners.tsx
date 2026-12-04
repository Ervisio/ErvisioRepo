import { CodeBuild } from "./actions/CodeBuild.tsx";
import { Runners } from "./actions/Runners.tsx";

/** Admin: runners available to every repository of the instance, and the AWS CodeBuild reserve. */
export function AdminRunners() {
  return (
    <>
      <Runners scope={{ kind: "instance" }} />
      <CodeBuild />
    </>
  );
}
