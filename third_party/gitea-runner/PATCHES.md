# gitea.com/gitea/runner v1.0.8, patched for ErvisioRepo

Copy of the `gitea.com/gitea/runner` module at v1.0.8 (MIT, see `LICENSE`
and `act/LICENSE`), used through `replace gitea.com/gitea/runner =>
./third_party/gitea-runner` in the root `go.mod`.

Only the `act/` tree is kept, since ErvisioRepo imports nothing else. Removed:
the runner daemon (`main.go`, `internal/`), examples, scripts, tooling and CI
files, `*_test.go` and `testdata/`. `go.mod` and `go.sum` are unchanged.

## Changes

All code changes are marked `Ervisio patch`; new code is in
`act/runner/ervisio.go`.

1. `act/runner/run_context.go` (`GetGithubContext`, `withGithubEnv`): the
   "Adapt to Gitea" block now sets `GITHUB_API_URL` to `<instance>/api/v3`
   and `GITHUB_GRAPHQL_URL` to `<instance>/api/graphql`, ErvisioRepo's
   GitHub-compatible APIs. Upstream points at Gitea's `/api/v1` and blanks
   GraphQL, so octokit, `gh` and similar clients hit the wrong API.
   `withGithubEnv` also honours these three variables from the runner config
   env, as `GetGithubContext` already did.
2. `act/runner/action.go` (`setupActionEnv`): `withGithubEnv` runs again
   after the step's `env:` is merged, so a step could not override
   `GITHUB_SERVER_URL`, `GITHUB_API_URL` or `GITHUB_GRAPHQL_URL`. The values
   the step sets explicitly are now restored afterwards.
3. Same place: for `actions/upload-artifact` and `actions/download-artifact`
   (any ref or host) `GITHUB_SERVER_URL` is set to `https://github.com`
   unless the step sets it. `@actions/artifact` v2 (v4+ of those actions)
   throws `GHESNotSupportedError` when `isGhes()` sees another host; the
   transfer itself uses `ACTIONS_RESULTS_URL` and `ACTIONS_RUNTIME_TOKEN`,
   which point at ErvisioRepo.

4. `act/runner/runner.go` (`Config`), `act/runner/run_context.go`: new
   `ToolCacheVolume` (docker volume at `/opt/hostedtoolcache`, default
   `act-toolcache`) and `HostToolCache` (tool cache of host jobs, default
   `<ActionCacheDir>/tool_cache`). ervisio-runner gives each job slot its
   own: setup-* actions delete and rewrite a tool's directory while caching
   it, which broke a parallel job already using that tool.
5. `act/runner/step_run.go` (`setupShell`, `pwshFallback` in `ervisio.go`):
   on a Windows host without PowerShell 7, `shell: pwsh` runs with Windows
   PowerShell, as the default shell already did.
6. `act/container/host_environment.go` (`DefaultPathVariable`, helpers in
   `host_environment_ervisio.go`): on Windows, when `bash` is missing from
   PATH or is the WSL launcher, the bin directory of Git for Windows (next
   to the `git` on PATH, then the usual install folders) goes first in the
   job's PATH, so `shell: bash` finds Git Bash as on GitHub's images.

7. `act/runner/step.go` (`runStepExecutor`), `collectStepSummary` in
   `ervisio.go`: after each step the content of `GITHUB_STEP_SUMMARY` goes to
   the logger hooks in the `stepSummary` field. Upstream creates the file and
   never reads it.
8. `act/common/git/git.go` (`NewGitCloneExecutor`): no fetch when the action
   is pinned to a full commit id the clone already has, and the existing copy
   is used, with a warning, when the fetch fails. Upstream fetches every
   action in every job, so a GitHub outage failed them all.

9. `Hooks` in `act/runner/ervisio.go`, called from `run_context.go`
   (`startHostEnvironment`, `startJobContainer`, the clean-up), `step.go`
   (`runStepExecutor`) and `job_executor.go`: ervisio-runner acts before the
   job environment is created (it may add volumes to the job container),
   around every step, when the steps are done, and once the programs of the
   job are gone but its workspace still exists. The build cache needs them.
   The clean-up gets a new minute after the last one, which may take longer.
10. `act/container/host_environment.go`, `process_group_ervisio_unix.go`,
   `process_tracked_ervisio_linux.go`: cancelling a job on a Linux or macOS
   host stops the process group of the running step (SIGTERM, SIGKILL after
   five seconds) instead of its shell only, and on Linux also what earlier
   steps left in the background, found by `RUNNER_TRACKING_ID` as on GitHub.
11. `act/runner/expression.go` (`getEvaluatorInputs`): the `inputs` context of
   a called workflow comes from `event.inputs` whatever the event, since it
   sees the event of its caller, and boolean inputs may be booleans, not only
   the text "true".

## Updating

Copy the new release over this directory, apply the same trimming, re-apply
the changes above and update the version here.
