# Installing Ervisio Repo

Two supported ways: a native Linux package, or Docker Compose. Italian version: [install.it.md](install.it.md).

The first account you register becomes the instance administrator. Both installs default to invite-only registration, which does not block that first account.

## Native (Debian, Ubuntu, RHEL family)

Requirements: systemd, `git`, and PostgreSQL 14 or later (local or remote).

```sh
curl -fsSL https://raw.githubusercontent.com/Ervisio/ErvisioRepo/main/deploy/install.sh | sudo sh
# a specific release:  ... | sudo sh -s -- --version 1.2.3
```

The script detects the distribution and architecture (amd64 only for now), downloads the `.deb` or `.rpm`, checks `SHA256SUMS` and its ed25519 signature (needs openssl 3), and installs it. You can also install a package from the releases page by hand.

What the package sets up:

- Binaries in `/usr/lib/ervisio-repo/versions/<version>`, a `current` symlink, and links in `/usr/bin` (`ervisio-repo`, `ervisio-runner`, `erepo`).
- System user `ervisio-repo`, data in `/var/lib/ervisio-repo`, config in `/etc/ervisio-repo/config.toml` (kept on upgrades) and a generated `master.key` next to it. Back the key up: without it stored secrets cannot be recovered.
- Hardened units `ervisio-repo.service` and `ervisio-runner.service` with their own cgroup slices. The runner only starts once `/etc/ervisio-repo/runner.toml` exists.
- With a local PostgreSQL running, a role and a database named `ervisio_repo` are created for the `ervisio-repo` user (peer authentication).

Then:

```sh
sudo nano /etc/ervisio-repo/config.toml        # set server.public_url
sudo runuser -u ervisio-repo -- ervisio-repo migrate up --config /etc/ervisio-repo/config.toml
sudo systemctl enable --now ervisio-repo
```

Open the public URL and register. Removing the package keeps data, config and the master key.

## Docker Compose

Requirements: Docker Engine 24+ (or Docker Desktop) with the Compose plugin.

```sh
cd deploy/docker
./setup.sh                      # Windows: setup.bat
./setup.sh --non-interactive --url https://git.example.com --admin-email me@example.com --ervisio no
```

`setup.sh` writes `.env`, `config/config.toml` and `config/master.key`, builds the image and starts the stack `ervisiorepo` (`postgres` and `app`). Re-running it keeps existing secrets and config. `--ervisio yes` enables the admin socket used by the optional Ervisio Console plugin, shared at `${ERVISIO_SOCKET_DIR}` (mounted at `/run/ervisio-repo`).

The app listens on `127.0.0.1:3400` (web and API) and `127.0.0.1:2222` (SSH); change `BIND_ADDRESS`, `APP_PORT` and `SSH_PORT` in `.env`. Two networks exist: `private` (Postgres, internal) and `ervisiorepo_edge`, which only the `app` joins (alias `ervisiorepo-app`) so a Caddy container can reach it.

`setup.sh` also asks whether to start the built-in Actions runner (`--runner yes|no`, default yes); see [Runners](#runners). Optional profile:

```sh
docker compose --profile backup up -d    # Postgres WAL archiving sidecar (see docs/backup.md)
```

### Updates

**Admin > Updates** shows the running version and the releases published on GitHub since (checked every 6 hours; `updates.check = false` turns the check off). On Docker the update runs from there:

- `setup.sh` also starts the `updater` service (`--updater yes|no`, default yes, profile `updater` in `COMPOSE_PROFILES`). It is a `docker:cli` container and the only one besides the runner with the Docker socket, which is root on the host: it publishes no port and is not on the database network. The server never gets the socket: it writes the requested version to `run/updater/request.json`, checked against the GitHub releases.
- The updater runs `update.sh`: backup of `.env`, `compose.yaml`, `config/config.toml` and a database dump to `backups/<time>/` (the five newest are kept), `compose.yaml` and the scripts of the new release, `ERVISIO_VERSION` in `.env` (every other key is kept), `docker compose pull` and `up --wait`. If a step fails, `.env` and `compose.yaml` are restored and the previous containers start again. `config/master.key` is never touched.
- **Automatic updates** (switch on the same page) install a new release an hour after it is published; a version that fails is not retried for 24 hours.

Without the updater, or from a terminal, the same update is one command on the host:

```sh
curl -fsSL https://raw.githubusercontent.com/Ervisio/ErvisioRepo/main/deploy/docker/update.sh | sudo sh
# options: --dir /opt/ervisio-repo/deploy/docker  --version 1.2.3  --yes  --no-db-backup
```

In a git checkout `update.sh` leaves `compose.yaml` and the scripts alone (run `git pull`) and only changes the image version. Native packages update with `install.sh` as above, then `sudo systemctl restart ervisio-repo`; the page shows that command too. Migrations run when the new version starts and are not undone by a rollback: the database dump is the way back.

## Runners

Runners execute Actions jobs. They are provided by the instance operator, like GitHub-hosted runners: runners registered in **Admin > Runners** form a shared pool that takes the jobs of every repository, so users only write `runs-on: ubuntu-latest` and need no setup. Organization and repository runners (their own Settings > Actions pages) are an optional extra for people who want dedicated machines.

Every new runner gets these labels: `ubuntu-latest`, `ubuntu-24.04`, `ubuntu-22.04`, `self-hosted`, `linux` and `x64` or `arm64`, all running jobs in Docker containers from the images in `deploy/runner-images` (`ghcr.io/catthehacker/ubuntu:act-*`). Extra labels (`--labels gpu,big`) join the defaults with the same image; `name=docker://image` maps a label to another image.

**Load sharing.** Runners only dial out and long-poll the server. A job goes to the first runner that asks for it and has every `runs-on` label; a runner asks only while it has a free slot, so a busy runner never holds jobs back from idle ones. `capacity` (jobs at the same time) defaults to half the CPUs, at least 1; set it with `--capacity N` at install or `runner.capacity` in the config. Several machines with the same labels share the queue: add a runner on the server and others on separate hosts to spread the load.

### Built-in runner on the server

- **Docker Compose**: `./setup.sh` (or `./setup.sh --runner yes`) writes `COMPOSE_PROFILES=runner` to `.env`, starts `app`, mints an instance registration token with `ervisio-repo actions runner-token` inside the `app` container and stores it in `data/runner/registration-token` (mode 0600). The `runner` container (`ervisio-runner daemon`) registers itself as `builtin` on first start, deletes the token file and keeps its credential and generated `config.toml` in `data/runner`. Tokens expire after `actions.registration_token_ttl` (1h), so no long-lived shared secret exists. `RUNNER_LABELS` and `RUNNER_CAPACITY` in `.env` set extra labels and capacity before the first start.
- **Native packages**: `sudo ervisio-repo actions runner-setup` registers the runner `builtin` against the local listener, writes `/etc/ervisio-repo/runner.toml` and enables `ervisio-runner.service` (needs Docker and the `docker` group). Options: `--labels`, `--capacity`, `--url`, `--no-start`.

Admin > Runners shows the built-in runner status at the top. To print a token for any scope from the server shell: `ervisio-repo actions runner-token --scope instance|org/<owner>|repo/<owner>/<name>`.

Job containers clone the repository from the server's `public_url`: it must be reachable from the runner hosts (not `localhost`).

### Add a runner on another Linux server

On the new server (Debian, Ubuntu, Fedora, RHEL, Rocky or Alma, amd64 or arm64), run one command:

```sh
curl -fsSL https://git.example.com/runner/install.sh | sudo sh
```

1. The script detects the distribution and, if Docker is missing, installs Docker Engine from the official repository (`download.docker.com`, apt or dnf) and enables it. `--no-docker` skips Docker and runs jobs on the host (see Host mode).
2. It downloads `ervisio-runner` of the server's version from the GitHub release and checks its SHA-256.
3. It prints a code and a link: open `https://git.example.com/runner/approve` (signed in) and enter the code, or follow the direct link `…/runner/approve?code=ABCD-EFGH`. The page shows the machine (host name, OS, architecture, CPUs, memory, Docker, runner version, request IP) and lets you change the name, labels and capacity and pick the scope: **Instance** (admins), an organization (its owners) or a repository (its admins). Approve or Deny. Nothing has to be typed on the server: the script waits without a terminal too, and the code expires after 15 minutes.
4. On approval the script receives a single-use registration token (never a user token), registers the runner, writes `/etc/ervisio-runner/config.toml` (capacity defaults to half the CPUs, at least 1; labels `ubuntu-latest`, `ubuntu-24.04`, `ubuntu-22.04`, `self-hosted`, `linux`, the architecture), creates the system user `ervisio-runner` in the `docker` group and enables `ervisio-runner.service`.
5. It installs `ervisio-runner-prune.timer` (daily, randomized by up to 1h, catches up after downtime): it removes Docker containers, networks and build cache unused for 7 days, unused anonymous volumes, images pulled or built more than 7 days ago, and runner caches and workspaces untouched for 14 days. When the Docker data root has less than 15% free it also removes the newer images. Three kinds of images are always spared: those of existing containers, those the runner builds on the machine, and those listed in `/var/lib/ervisio-runner/keep-images`, where the runner writes the images of its labels and the ones a job used in the last 7 days. Logs: `journalctl -u ervisio-runner-prune`. Not installed with `--no-docker`.
6. It prints a summary: name, labels, capacity, `systemctl status ervisio-runner` and the uninstall command.

Options go after `sh -s --`: `--name`, `--labels gpu,big`, `--capacity N`, `--no-docker`, `--version X.Y.Z`, `--token errt_…` (skips the approval, for automation), `--url` (defaults to the server that served the script), `--yes`. Re-running the script on an installed machine asks whether to register again; without a terminal (or with `--upgrade`) it only replaces the binary; `--reconfigure` registers again.

Device codes are rate-limited per IP (20 per hour) and wrong codes on the approval page back off; approvals and denials are in the audit log.

### Other platforms and non-interactive installs

**New runner** in Admin > Runners (or the org/repository Actions settings) shows the one-liner above. Under **Advanced / non-interactive** it creates a registration token (valid 1h) and shows token commands:

- **Linux** (systemd): `curl -fsSL https://git.example.com/runner/install.sh | sudo sh -s -- --token errt_…`. Without `sudo` it installs into `~/.local/bin` with a systemd user unit (`loginctl enable-linger` keeps it running after logout) and does not install Docker.
- **macOS** (launchd): `curl -fsSL https://git.example.com/runner/install.sh | sh` (device approval) or with `-s -- --token errt_…`; it installs `~/.local/bin/ervisio-runner` and the LaunchAgent `dev.ervisio.runner` (logs in `~/Library/Application Support/ervisio-runner/logs`). Jobs need Docker Desktop running.
- **Windows**: in an elevated PowerShell, `irm https://git.example.com/runner/install.ps1 | iex` (device approval) or `& ([scriptblock]::Create((irm https://git.example.com/runner/install.ps1))) -Token errt_…` installs `%ProgramFiles%\ErvisioRunner\ervisio-runner.exe`, keeps config and state in `%ProgramData%\ervisio-runner` (SYSTEM and Administrators only) and registers the scheduled task `ErvisioRunner` (at boot, as SYSTEM, restarted on failure). Docker Desktop with Linux containers is not installed automatically.
- **Docker**: a `docker run … --entrypoint ervisio-runner ghcr.io/ervisio/ervisio-repo:<version> daemon …` command; the runner registers from `ERVISIO_RUNNER_URL`/`ERVISIO_RUNNER_TOKEN` (also `_NAME`, `_LABELS`, `_CAPACITY`) and keeps its state in the `ervisio-runner` volume.

The scripts are served at `/runner/install.sh` and `/runner/install.ps1` with the server URL and version embedded, and download `ervisio-runner_<ver>_<os>_<arch>.tar.gz` (`.zip` on Windows) checked against `ervisio-runner_<ver>_checksums.txt`.

**Updates.** Instance runners follow the version of the server on their own (`actions.runner_auto_update`, on by default, in Admin > Settings > Actions): the server asks one idle runner at a time, and the next one only after the previous is back on the new version, so a release that does not start stops at the first machine. A runner that never comes back shows **Did not come back after the update** and holds the others. Left out are pinned runners (⋯ > **Keep this version**), a version that already failed on that runner, and Windows runners, which you update from the ⋯ menu. Runners older than 1.16 cannot update themselves: they show **Needs manual update**, with the command to run once on the machine in the expanded row (`install.sh --upgrade`, or `install.ps1` again on Windows). An upgrade keeps the configuration: with `cpus = "2"` and `memory = "4g"`, the defaults before 1.34, the installer reminds you that `"auto"` gives a job the whole machine. Runners in containers follow their image.

**Status, pause and load.** The runner lists show status (online, idle, busy, paused, offline), running jobs / capacity (reported by the runner), labels, version and last contact. **Pause** lets a runner finish its running jobs without taking new ones (for maintenance); **Resume** brings it back. Capacity is set at install (`--capacity`) or in `runner.capacity` of the config (restart the service).

**Labels set by the admin and automatic labels.** Besides the labels a runner declares, a job is matched against two more sets. **Custom labels**: Admin > Runners > ⋯ > **Edit labels** (or `PUT /admin/actions/runners/{id}/labels`) sets names such as `emulator` or `opengl` on an instance runner; they are kept across restarts and need nothing on the machine. **Automatic labels**, from the latest resource report of the runner: `size-small` (2 CPUs, 3 GiB), `size-medium` (4, 7 GiB), `size-large` (8, 15 GiB), `size-xlarge` (16, 30 GiB), each one the machine reaches (a large machine has small, medium and large, so `size-medium` means "at least medium"); `gpu` when it has a GPU; `kvm` when job containers get `/dev/kvm`. A job with `runs-on: [emulator]` or `runs-on: [linux, size-large]` waits for a runner that has all of them. A job matched only through these labels runs on the runner's first Docker label, or on the host when the runner has only host labels.

**Job containers.** They get an open files limit of 65536 (`container.nofile`, as on GitHub-hosted runners) and `/dev/kvm` when the machine has it and Docker runs locally (`container.kvm`). Cloud VPS usually have no KVM (no `vmx`/`svm` in `/proc/cpuinfo`): Android emulators need a dedicated server, a metal instance or a Windows machine with the Windows Hypervisor Platform. `container.memory` (default `4g`) is a hard limit: raise it for Android (Gradle) and large Rust builds.

**Host mode.** `--no-docker` (or `--host`; `-HostMode` on Windows) runs jobs directly on the machine as the runner user, with labels `self-hosted`, the OS and the architecture: no isolation, so use it only for trusted repositories.

**Security.** The `ervisio-runner` user is in the `docker` group, which is equivalent to root on that host: use dedicated machines. Fork pull requests from outside contributors wait for approval and never get secrets.

**Uninstall.** `curl -fsSL https://git.example.com/runner/install.sh | sudo sh -s -- --uninstall` stops and removes the service, the cleanup timer, the user, the binary, config, state and build cache, and removes the runner from the server (`ervisio-runner deregister`); if the server cannot be reached, delete it in Admin > Runners. `-Uninstall` on Windows; `docker rm -f ervisio-runner` for Docker (then delete it in the UI).

### Build cache on the runners

Each runner keeps, on its own disk, what the jobs of a repository download and compile, so that the next job only redoes what changed. It is on for every repository and workflows need no change. It needs a runner from 1.38.

- **What is kept.** The caches of Cargo (registry and Git), npm, Yarn, Bun, Go (modules and compiled packages), pip, uv, Gradle, ccache, sccache and cargo-xwin, where these tools put them: their usual home folders, or where a variable of the image, workflow or job says. In the workspace, Rust's `target`, wherever it is, plus the folders listed in the settings. Not Maven's repository, since `mvn install` puts the project itself there. pnpm gains only when a variable such as `npm_config_store_dir` gives its store a folder outside the workspace: by itself it puts the store next to the project, where the next checkout removes it.
- **Host mode.** Without a container the tools keep using the home folder of the runner's user, as before; the runner adds the build folders, which were lost with the workspace.
- **Same result as a clean build.** Of `target` only third-party crates are kept: the code of the repository is always compiled again, whatever the dates of its files, and binaries and installers of an earlier build never reappear. Go tests run again in every job. Folders you list yourself come back exactly as they were: list only those whose tool checks what is out of date. `actions/checkout` does not empty them, also when it runs twice.
- **Who shares what.** A cache belongs to one repository. Every branch has its own and starts from the default branch's. A pull request starts from its base branch and saves only for itself. Pull requests from forks only read, and get nothing while the repository is not public. Runs started by comments, issues or `pull_request_target` only read. Tags share one cache; tags with a tag rule have a separate one.
- **When it is saved.** Only when a job ends by itself and succeeds (or fails after starting without a cache). A cancelled or killed job saves nothing. Jobs of the same repository at the same time never see each other's files; of two that build the same folder, the last to finish wins.
- **Settings.** Repository settings > Actions > **Build cache**: on or off, 1 to 7 days after the last use (7 by default), more folders. Only the staff of the instance, today its administrators, can keep it longer or without a time limit.
- **See and clear.** Actions > **Caches** lists what each runner keeps, with size and last use; maintainers delete an entry or everything, and runners that are offline do it when they come back. The top of each job says which run it started from, or why it started without.
- **Space.** At most `actions.build_cache_repo_size` (20 GiB) per repository on each runner and `actions.build_cache_runner_size` for all of them (0: a quarter of the disk), the least recently used first. When less than a tenth of the disk (10 GiB at most) is free the runner removes more. What a running job uses is never touched. Admin > Runners shows the space used. `actions.build_cache = false` turns it off everywhere and deletes it.
- **On the machine.** `[build_cache]` in the runner configuration has `enabled` and `max_size` (such as `"50g"`). Jobs in containers use the Docker volume `ervisio-runner-cache-<id>` and a small helper container of the same name, without network. It needs Docker on the same Linux machine with its data on a local disk (ext4, XFS, Btrfs), and containers whose programs run as root; the runner tries it once when it starts, and where it does not work the job goes on without and says why. The cache folders of the tools are mounts, which a step cannot delete or move. A job whose steps do that, or create such a folder or look whether it is there (`rm -rf ~/.npm`, `mkdir ~/.cargo`), runs without the cache of that tool, and says so at the top. Where a script of the repository does it the runner cannot know: that step fails once with "Device or resource busy", and from then on the job gets no mounts there, until you clear the build cache. `rm -rf ~/.npm/*` always works. After an update of the job image the cache starts again from zero.

`actions/cache` works as before and keeps its own limits (`actions.cache_max_repo_size`, `actions.cache_ttl`): it is shared by all runners, so it still helps the first job on a new machine. A free runner that has the cache of a repository gets its jobs first; the others wait for it 3 seconds at most.

### Runs, logs and retries

- **Why a job waits.** The run page says it: no runner with its labels (and which one is missing), every runner busy with the place in the queue, runners offline, a concurrency group or `max-parallel` with a link to the job that holds it, or an approval. Finished jobs show how long they waited.
- **Invalid workflow file.** A push with a workflow file that cannot be read (a mistake in it, not UTF-8 text, over 512 KiB) creates a failed run with the message and, when it is known, a link to the line. The other workflows of the push start as usual.
- **Re-run.** **Re-run failed jobs** and **Re-run job** repeat only those jobs and the ones that need them; the others are carried over with their outputs, artifacts and log. Every attempt stays readable from the attempt menu. An environment has to be approved again.
- **Lost machine.** A job whose runner disappears, or cannot start it (Docker down, image not downloadable), is queued again once, on another runner when there is one. Jobs with an environment, or with `contents: write` or `packages: write`, are never repeated on their own: they fail, and you decide. After a restart of the server the runners get time to come back (twice `actions.runner_offline_after`).
- **Job summaries.** What the steps write to `GITHUB_STEP_SUMMARY` (at most 1 MiB per step and 8 MiB per job) is shown on the run page, next to the artifacts. It needs a runner from 1.37.
- **How long results are kept.** Artifacts of runs not tied to a release: `actions.unreleased_retention` (24 h). Job logs and summaries of those runs: `actions.log_retention` (90 days, 0 keeps them). Runs tied to a release (started by it, on a tag, or on its commit) keep their logs, and their artifacts for `actions.artifact_retention`. All of them are in Admin > Settings > Actions; changes apply after a restart.

### On-demand runners (machines switched off while idle)

An expensive machine (for example an EC2 instance) can stay off and start only when a job needs it.

1. Make something that starts the machine on an HTTPS call protected by a token, e.g. an AWS Lambda with a function URL that calls `ec2:StartInstances` and checks a header such as `x-token`.
2. Install the runner on the machine with `--idle-shutdown 15m`: after 15 minutes without jobs it stops taking work, lets running jobs finish and powers the machine off (a root unit, `ervisio-runner-poweroff.path`, does the power-off; the runner user stays unprivileged). `--idle-shutdown 0` turns it off again.
3. In Admin > Runners open the ⋯ menu of the runner, **On-demand start…**: start URL, token header (`x-token`; empty sends `Authorization: Bearer`), token (stored encrypted with the master key) and cooldown (default 180 s).

While the runner is offline (no contact for 75 s) and a queued job matches its labels, the server POSTs to the start URL, at most once per cooldown; if an online runner could take the job, it waits 90 s first. A refused call (4xx such as 401/403, e.g. blocked hours) is retried after 10 minutes, other failures (409 while the machine is still stopping, network, 5xx) after a minute. **Start now** in the same menu calls the URL at once. The runner row shows an **On demand** chip and the outcome of the last call. Only instance runners can be on demand.

**Cross-compiling for Windows and macOS.** Docker on Linux runs only Linux containers. `deploy/runner-images/cross/Dockerfile` adds mingw-w64, zig, clang, NSIS, osslsigncode and wine to the job image: build it on the runner machine (`docker build -t ervisio/runner-cross:24.04 deploy/runner-images/cross`) and add a label such as `"highpriority-cross=docker://ervisio/runner-cross:24.04"` to `runner.labels`. It produces Windows and macOS binaries, but cannot sign or notarize for Apple or test on the real systems.

### AWS CodeBuild as a reserve of runners

AWS CodeBuild can take jobs when the self-hosted runners are busy or offline, or when a job needs a large machine. For each such job the server starts one CodeBuild build; the build downloads `ervisio-runner` of the server version from the GitHub release, registers an ephemeral runner that can take only that job, runs it and ends. You pay CodeBuild per minute of build.

**In AWS** (same region as your other AWS resources, e.g. `eu-west-3`):

1. CodeBuild › **Create project**: name `ervisio-runner`; project type **Default project** (not "Runner project", which is for GitHub/GitLab); source provider **No source**; environment: on-demand, managed image, EC2, **Ubuntu**, Standard runtime, image `aws/codebuild/standard:7.0` (or 8.0), architecture x86_64, any size (the server picks one per job); tick **Privileged** (Docker); new service role; buildspec **Insert build commands** with a placeholder such as `echo ervisio` (the server sends its own at every start); no artifacts; CloudWatch logs on.
2. IAM › **Create user** `ervisio-codebuild` without console access, with this inline policy (your account id):
   ```json
   {"Version": "2012-10-17", "Statement": [{"Effect": "Allow",
     "Action": ["codebuild:StartBuild", "codebuild:StopBuild", "codebuild:BatchGetBuilds", "codebuild:BatchGetProjects"],
     "Resource": "arn:aws:codebuild:eu-west-3:<ACCOUNT_ID>:project/ervisio-runner"}]}
   ```
   Then **Security credentials › Create access key** (application running outside AWS) and copy both keys.

**In Ervisio**, Admin > Runners > **AWS CodeBuild › Configure…**: region, project, access key id, secret access key (stored encrypted with the master key, so `security.master_key_file` is needed), allowed sizes and default size, overflow (on by default: a queued job that waited 120 s and whose `runs-on` labels are all among `ubuntu-latest, ubuntu-24.04, ubuntu-22.04, self-hosted, linux, x64`), maximum parallel builds (default 4). **Test connection** reads the project with the saved key; then turn it on.

**Choosing CodeBuild in a workflow.** `runs-on: codebuild` uses the default size; `runs-on: codebuild-large` (or `small`, `medium`, `xlarge`, `2xlarge`, if allowed) asks for that size and starts at once, without the overflow wait. The sizes are the CodeBuild compute types `BUILD_GENERAL1_*`: small 2 vCPU / 3 GB, medium 4 / 7 GB, large 8 / 15 GB, xlarge 36 / 72 GB, 2xlarge 72 / 144 GB (availability depends on the region).

How it runs:

- Jobs run in the same Docker images as the other runners (`ubuntu-latest` → `catthehacker/ubuntu:act-24.04`), pulled at every build. **Host mode** runs them directly in the CodeBuild container instead: faster start, but the tools are those of the CodeBuild image.
- If a self-hosted runner takes the job first, or the job is cancelled, the server stops the build. A build that fails before taking its job is retried once; after two failures the job stays queued for the self-hosted runners. After an AWS error no new build starts for 5 minutes (1 minute when AWS throttles).
- The build timeout is the job timeout plus 20 minutes; a build may wait up to 30 minutes in the CodeBuild queue (new AWS accounts allow few parallel builds: raise the quota if builds stay queued).
- The registration token travels as a plain-text build environment variable: whoever can read the build in AWS sees it, but it works once and expires within an hour. The runner credential and the job token never leave the build.
- The builds need runner assets in the GitHub release of the server version (`ervisio-runner_<version>_linux_amd64.tar.gz`); a development server must set **Runner version** to a released one.
- The latest builds are listed under the section, with a link to the AWS console. Only instance admins can configure it.

## Publishing behind Caddy

```sh
sudo ervisio-repo caddy setup --host git.example.com
ervisio-repo caddy status
ervisio-repo caddy remove
```

`caddy` looks for a Caddy installed as a system service or running in a Docker container, writes a managed block (`ervisio-repo.caddy` next to the Caddyfile, imported from it) with large uploads, no timeouts on Git streams and compression that skips Git content types, validates it, and reloads Caddy. If validation or reload fails, the previous configuration is restored. Useful flags:

- `--dry-run`: print the change without writing.
- `--instance system|<container>`: choose one when several Caddy instances run.
- `--config` (default `/etc/ervisio-repo/config.toml`): the server configuration, where the command adds Caddy to `server.trusted_proxies` (see below). When the file is not there it prints the line to add.
- `--upstream` (default `127.0.0.1:3400`), `--container-upstream` (default `ervisiorepo-app:3400`), `--network` (default `ervisiorepo_edge`): how Caddy reaches the server. A Caddy container is joined to the edge network automatically.

When no usable Caddy is found, the command prints the snippet to paste yourself. Afterwards set `server.public_url` to the new `https://` address and restart the service.

### Trusted proxies

Behind a reverse proxy the server sees the address of the proxy, not the one of the visitor, unless it trusts it: `server.trusted_proxies` lists the networks whose `X-Forwarded-For` header counts. Without it every visitor shares one address, and with it the sign-in limits, so the mistakes of one person slow down everybody.

- `setup.sh` writes it for the Docker stack while `BIND_ADDRESS` is a loopback address (the default). An existing `config.toml` without the setting gets it when you run `./setup.sh` again.
- New deb and rpm installs trust a proxy on the same machine; `ervisio-repo caddy setup` adds Caddy on the others.
- With `BIND_ADDRESS` set to another address, list only the address of your proxy: any client in a trusted network can claim to be someone else.

If a proxy on a private address forwards visitors and is not trusted, every administration page shows a warning with a button that adds it. Restart the server afterwards.

## Sign-in protection

After a few wrong passwords the website asks the browser for a proof: a short computation it does by itself while the person types, about a second on a computer at first, up to 3-4 seconds after many mistakes (some 25 seconds on a slow phone). Nobody has to solve anything or wait. A passkey needs no proof.

The proof makes guessing cost something; what stops it is a limit on how many attempts go through with one: 25 for an account from one address with the default settings, then they fade slowly (half in 12 hours). Past that, and for whoever cannot give a proof (Git over HTTPS and SSH, programs that use the REST API, browsers without Web Workers), the next attempts wait, longer and longer up to a maximum.

**Admin > Authentication** has ready-made choices (Relaxed, Balanced, Strict, Custom, Off), says in words what they do, and applies them, like every setting of that page, as soon as you save. The default, Balanced, allows 5 wrong attempts; its waits start at 1 second and double up to 2 minutes. **After too many mistakes, on the website** chooses between the proof and the waits for everybody.

Guesses per day that go through, measured on the real counters with an attacker who solves every proof at once. "Before" is with the waits alone, as in 1.37:

| | One account, one address | Many accounts, one address | One account, thousands of addresses |
|---|---|---|---|
| Relaxed | 7,006 before, 7,011 now | 25,989 before, 25,997 now | 100,026 before, 100,026 now |
| Balanced | 1,394 before, 1,397 now | 3,136 before, 3,140 now | 12,865 before, 12,868 now |
| Strict | 168 before, 170 now | 270 before, 273 now | 911 before, 913 now |

On the first day the attempts with a proof add a few dozen more, at most 12% (Strict, many accounts from one address: 319 instead of 286).

- Mistakes are counted per account and address, so a stranger who keeps trying your name does not keep you out from your address; per account from everywhere, with a much higher limit; and per address. IPv6 addresses count by /64 network.
- The website, Git over HTTPS (Git LFS included) and Git over SSH have separate counts. A valid token, job token, SSH key or passkey never waits, whatever happened from the same address. The same dead token retried by a program counts once per window.
- Mistakes fade with time, and signing in correctly lowers the count of the address.
- Second factor codes have their own limit, whatever you choose, also with the protection off: at most 5 wrong codes, then waits up to 15 minutes.

**Waiting now**, on the same page, lists the accounts and addresses past their free attempts with what failed last (the start of a token, the fingerprint of an SSH key, the program), and an **Unlock** button. Locks and unlocks are in the audit log. A restart lifts every lock.

In `config.toml`, under `[auth]`: `login_protection`, `login_challenge` (`"proof"` or `"wait"`), `login_free_failures_account`, `login_free_failures_account_all`, `login_free_failures_ip`, `login_backoff_base`, `login_backoff_max`.

## Sessions, trusted devices and confirmations

All of these are in **Admin > Authentication** and, in `config.toml`, under `[auth]`.

- **Keep me signed in** is a choice on the sign-in page, also for passkeys and external providers. On, the session lasts as long as it is used at least once every 30 days (`session_idle_timeout`), up to 90 days (`session_max_age`): a browser used every day asks for the password four times a year, and one forgotten somewhere closes by itself in a month. Off, it ends when the browser closes, after 2 hours without use (`session_temporary_timeout`) and in any case after 24 hours, because some browsers bring back their old tabs. Sessions opened before 1.38 count as "on". An instance that set its own values keeps them.
- **Trusted devices.** At the second factor step people can choose not to be asked for the code on that device for 30 days (`trusted_device_ttl`, `"0"` switches it off at once for everybody). The password is always asked. The device is remembered by a cookie of its own; changing or resetting the password, or any change to the second factors, forgets them all. **Settings > Sessions** lists them with the open sessions, and an administrator can forget the ones of a user in **Admin > Users**.
- **Sensitive changes** ask again who is there with the password, a passkey or a code: access tokens, SSH and GPG keys, email addresses, password, second factors and linked accounts; deleting or transferring a repository, deleting an organization, naming or inviting an owner; making a repository internal or public; creating, changing and installing apps, and authorizing programs that can write; AI connections with destructive actions or Git access; a build cache kept longer than 7 days; administration settings, users, storage and updates; runner registration. One answer, or the sign-in itself, is good for 15 minutes (`confirm_ttl`, from `"1m"` to `"24h"`). It concerns only the browser: access tokens, the command line, AI connections and apps work as before.
- **Access tokens about to expire.** The owner is warned 7 days and 1 day before, in the notifications of the site and by email when the instance sends it (and the person receives notifications by email). **Renew**, there and in **Settings > Tokens**, gives the same token its earlier lifetime again: nothing has to change where it is used. An expired token cannot be renewed.

Scripts that sign in with the session cookie instead of an access token get `403` with the code `confirmation_required` on those operations more than 15 minutes after the sign-in: `POST /api/v1/user/confirmation` with the password confirms the session.

## Recovering an account

Without email nobody receives reset links. An administrator can open the user in **Admin > Users** and create a **password reset link** to hand over by any channel (it works once, for the time set in `auth.reset_token_ttl`), or mark the email address as verified.

When no administrator can sign in, use the command line on the server, as a user that can read the configuration:

```sh
ervisio-repo user reset-password <login>                    # prints a one-time link
ervisio-repo user reset-password <login> --password-stdin   # sets the password read from standard input
ervisio-repo user unlock <login>                            # or --address <ip>, or --all
ervisio-repo user reset-2fa <login>                         # removes authenticator app, passkeys and recovery codes
ervisio-repo user make-admin <login>
ervisio-repo user verify-email <login> [--email <address>]
```

Native install: `sudo runuser -u ervisio-repo -- ervisio-repo user ...`. Docker: `docker compose exec app ervisio-repo user ...`. A running server applies the change at once; each one is in the audit log.

## External storage from the web admin

Besides `[[storage.target]]` in `config.toml`, an instance admin can add S3-compatible and SFTP targets in **Admin > Storage** and change where each data type (`git`, `lfs`, `actions`, ...) is stored.

- **Credentials.** The S3 access and secret keys, the SFTP private key (with its optional passphrase) or password, and the known hosts lines are typed in the form and sealed in the database with the master key (`security.master_key_file`). They are never shown again: the page only says whether each one is stored, and a blank field keeps the stored value. Without a master key credentials cannot be saved. Do not lose the key: stored credentials cannot be read without it. An SFTP target signs in with a private key or a password (**Sign-in method**); saving one replaces the other.
- **Test connection** works on the form before saving, with the same write, read, list and delete round trip as `ervisio-repo storage test`.
- **Policies.** Replicas and cache can be changed at any time. The primary can be changed freely only while the policy holds no objects; once it holds objects, promote one of its replicas instead (see [Moving the primary to a remote target](#moving-the-primary-to-a-remote-target)). A cache must be a local target.
- **Restart.** Changes apply the next time the server starts; the page says so until then.
- **Limits.** Targets from `config.toml` are read-only here and their names cannot be reused. Name, type and encryption of a target cannot change after creation. A target cannot be deleted while a policy uses it or while objects are stored on it. While objects are stored on a target, its location (endpoint, region, bucket, prefix, host, port, user, root) is locked; only the credentials can be replaced. When the endpoint or host changes, the credentials (and known hosts) must be typed again. `local` and WebDAV targets cannot be created here. Connections made from the server to the targets refuse link-local, cloud metadata (`169.254.0.0/16`, `fd00:ec2::/32`), unspecified and multicast addresses; private addresses are allowed. `ervisio-repo storage test` only knows the targets of the file.
- **Replicas added later.** A new replica receives new objects. Objects stored before are copied only when the periodic verification finds them missing there, so a full copy of old data is slow. A target removed from a policy is simply ignored; its objects stay where they are.
- **If the stored configuration cannot be applied at start** (for example the master key changed), the server logs a warning and starts with `config.toml` alone, unless it moves a primary: then it refuses to start, because objects would become unfindable.
- **Status.** When the stored configuration was not applied, Admin > Storage shows why. A target deleted while running stays listed as "Removed after restart".

### Hot cache

Storage is instance infrastructure, managed only by admins. When a data type keeps its data on a remote target (S3, SFTP or WebDAV), the server keeps what is in use on the local disk automatically, without a cache to configure per data type:

- **What stays local.** Everything read or written recently. Git repositories are cloned to the local disk on first access (fetch, clone, push, browsing in the web UI) and stay there while used. LFS objects, release assets, registry blobs and Actions artifacts and caches are copied to the local disk when written or first read. Writes are acknowledged only once they are safe on the remote primary (and, for git with `durability = "sync"`, in its remote journal): the local copy is never the only one.
- **When it moves to remote.** After a period without reads or writes, the local copy is removed and the data is served from the remote storage again, then copied back at the next access. Defaults: 14 days for repositories (bringing a cold repository back costs a full download of it), 7 days for LFS objects, release assets and registry blobs, 3 days for Actions data (artifacts are downloaded right after the run, caches are read again by every run that uses them). The last use is recorded at most once a minute per repository or object, so reads cost no extra writes.
- **Disk budget.** With a `budget` on the local target, about 35% of it is reserved to cached files (LFS 15%, registry 10%, releases 5%, Actions 5%, only for the data types that use the hot cache) and the rest to repositories. Above `high_watermark` (default 90%) the least used data moves to remote until `low_watermark` (default 75%). Pinned repositories never move.
- **Setting.** **Admin > Storage > Hot cache** turns it on or off (default on) and sets one "move to remote after N days of inactivity" for every data type (empty: the defaults above). A data type can use its own value, or turn its cache off, in its policy dialog (**Cache**: Automatic, No cache or a local target). The same in `config.toml`: `[storage.hot_cache] enabled = true`, `ttl = "10d"`; per data type `cache = "none"` or `cache_ttl = "30d"` in `[storage.policy.<type>]`. Changes apply after a restart.
- **Visibility.** The Hot cache card shows the total recorded Git size across all repositories, the Git size of the hot subset, and cached file usage separately. Git size counts current journal packs (or reachable Git objects if there is no journal), excluding replicas, Git LFS files and other attachments. It is not physical disk occupancy. The card also shows location, last use and eviction time when you search for a repository or paste its URL. **Size limit** sets the local cache budget (default 20 GB, `max_size`). Repositories larger than **Do not cache repositories larger than** (default 2 GB, `large_repo`), or all repositories when the cache is off, are fetched for each use and removed right after. Non-admin users do not see storage placement.
- **Local-only setups.** When a data type's primary is a local target nothing changes: there is no remote copy to fall back on, so nothing is removed. Avatars are not cached (they are small and served with long-lived HTTP caching).

**Total repository size** in the repository overview, lists and storage lookup is the logical payload attributed to that repository: Git, each linked LFS object once, release assets, issue attachments, completed Actions caches, unexpired finalized artifacts, and retained job logs (stored gzip archives or text bytes before archival). It excludes uploads in flight, deleted payloads, database metadata, replicas, storage caches and shared avatars, which have no repository-specific size recorded. This total is neither the hot-cache measurement nor a quota.

### Moving the primary to a remote target

A data type that already holds objects can move its primary to one of its replicas, for example from the local disk to Object Storage. The server stays online; one restart is needed.

What happens to the current primary depends on its kind. A **local disk** is emptied and freed, and afterwards works as the hot cache. A **remote target** (S3, SFTP, WebDAV), for example a Storage Box that was the primary of LFS, **stays a replica**: it becomes a replica right away, so objects written during and after the move are copied there too, and its copies are never deleted.

1. **Make the replica complete.** In **Admin > Storage**, use **Sync now** on each data type to move and wait until nothing is pending. A promotion is refused while objects written more than 15 minutes ago are still missing on a replica.
2. **Promote.** In the target list open the **⋯** menu of the target and choose **Make primary**, then the data types to move; or, in the dialog of a data type, choose **Make a replica primary** and pick the replica. The dialog says for each data type what happens to its current primary. From the shell: `ervisio-repo storage promote --policy <name|all> --to <target> [--config PATH]`. Git needs an S3 or local target (its manifests are written with conditional writes). The target leaves the replicas; the old primary becomes "draining" and, when it is remote, also a replica. Until the restart, the change can be undone by setting the old primary back in the policy dialog (and ticking the promoted target as a replica again).
3. **Turn on the automatic hot cache** (**Admin > Storage > Hot cache**) when Git moves off the local disk, and set its size. With the hot cache off every repository leaves the local disk 2 minutes after its last use and is rebuilt from the remote storage at the next access, which makes clones, fetches and repository pages slow.
4. **Restart.** At start, before accepting connections, the server copies the Git manifests from the old primary to the new one (only missing or older ones). If that fails the server does not start: check that both targets are reachable and restart.
5. **Wait.** New writes go to the new primary and every object stays readable from either target. Every 5 minutes a background pass moves the objects: it checks that each one is on the new primary (copying it and checking its sha256 when unsure) and records it there. On a remote old primary the copy stays as the replica copy. A local old primary is freed: Git objects are deleted; other files stay as hot-cache entries when the old primary is the local cache target and they fit, otherwise they are deleted. Release downloads go through the server until their object has moved. Progress is in **Admin > Storage** (Moving to a new primary) and in `ervisio-repo storage relocation [--config PATH]`; failed objects are retried by the next pass.
6. **Done.** When nothing is left, the old primary stops being "draining" (audit event `storage.relocation_finished`). A remote old primary simply stays a replica. From a local old primary the pass first deletes the leftovers of that data type; the disk keeps working as the hot cache and for the Git working copies; set its size in **Admin > Storage > Hot cache** (**Size limit**, **Do not cache repositories larger than**, days of inactivity).

Promotions saved by 1.24.0 keep the old behaviour (the old primary is emptied, even a remote one). To keep a remote old primary of such a promotion, tick it again as a replica in the policy dialog, restart, then use **Sync now** on that data type to copy back what was already removed from it.

Cold repositories are brought back by downloading their packs together with their indexes, 8 at a time (`[storage] hydrate_parallel`, up to 64), with the sha256 of each file checked; `git index-pack` runs only when an index is missing or does not match.

### Avatars

Users upload an avatar in **Settings > Profile** (PNG, JPEG or GIF up to 2 MiB; the server crops it to a square, scales it to 460x460 and stores a PNG without metadata). Images are content-addressed (`avatars/<sha256>.png`), so their URLs never change.

- **Where.** In **Admin > Storage > Avatars** choose the local storage (the first `local` target, the default) or any running target (S3 or SFTP). The change applies at once to new uploads; old avatars are not moved, and the server keeps serving them from whichever running target holds them.
- **Serving.** `GET /avatars/<sha256>.png` on this server, public, with `Cache-Control: public, max-age=31536000, immutable`. `?s=48`, `?s=96` and `?s=192` answer a smaller copy, made on the first request and stored beside the original as `avatars/<sha256>-<size>.png`; the web UI asks for the one that fits the screen.
- **CDN.** Set **Public base URL** to have new avatar URLs point at `<base>/avatars/<sha256>.png`. The CDN can use this server as origin (path `/avatars/`) or the bucket of the S3 target directly (objects under `avatars/`, after the target prefix; this does not work with an encrypted target). Images on a CDN are always loaded in full size. Avatar URLs are absolute on `server.public_url` otherwise.

### Recovery

- `ervisio-repo storage overlay show [--config PATH]` lists the stored configuration (no credentials) and the objects each policy holds. Draining targets of a promotion are listed with their policy. `ervisio-repo storage overlay clear [--config PATH] [--force]` resets it, so the next start uses `config.toml` only. `clear` refuses when it would move the primary of a policy that holds objects; `--force` overrides that, only if those objects are also found under the primary of the file.
- **Corrupt stored configuration.** The server refuses to start and names the settings key `storage.overlay`. Do not delete the row by hand: it holds the primary of your policies. Use `storage overlay clear --force` after checking the primaries in `config.toml`.
- **Lost or rotated master key.** The stored credentials cannot be unsealed. The server starts with `config.toml` alone (it refuses only when that would move a primary). Restore the old key, or run `storage overlay clear` and enter the credentials again.
- **Stray objects.** At start the server counts objects per policy and target. If a policy has objects under a target that the stored configuration no longer makes its primary, the stored configuration is not applied.
