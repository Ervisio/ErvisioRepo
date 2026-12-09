# Runner images

`ervisio-runner` runs every job in a Docker container whose image is chosen by
the job's `runs-on` label. The mapping lives in `runner.labels` of
`/etc/ervisio-runner/config.toml`; `labels.example.toml` is a starting point.

## Defaults

| Label           | Image                                      |
|-----------------|--------------------------------------------|
| `ubuntu-latest` | `ghcr.io/catthehacker/ubuntu:act-24.04`    |
| `ubuntu-24.04`  | `ghcr.io/catthehacker/ubuntu:act-24.04`    |
| `ubuntu-22.04`  | `ghcr.io/catthehacker/ubuntu:act-22.04`    |
| `self-hosted`, `linux`, `x64`/`arm64` | `ghcr.io/catthehacker/ubuntu:act-24.04` |

The `act-*` images carry Node.js, git and the common CLI tools that JavaScript
actions expect, but not many libraries GitHub's hosted images have. With
`container.extend_image = true` (the default) the runner adds them: before the
first job of a label image it builds, once per machine, a local image
`ervisio-runner/ext:<hash>` from it with about 200 packages of GitHub's images
(OpenGL/EGL, X11 and XCB, GTK, Xvfb, fonts, libfuse2 for AppImage, cmake,
ninja, clang, the common `-dev` libraries). It takes 2-3 minutes and about 1 GB
of disk, is rebuilt when the base image changes and survives the daily prune.
If the build fails the job runs in the base image and its log says why; the
runner retries an hour later. Only apt-based images are extended. The `full-*`
variants are close to GitHub's hosted runners but weigh about 20 GB; pre-pull
them (`docker pull`) on the runner host.

Each job slot (`runner.capacity`) has its own tool cache (`act-toolcache`,
`act-toolcache-1`, ... and `tool_cache`, `tool_cache-1`, ... for host jobs), as
each GitHub runner has: `actions/setup-*` delete and rewrite a tool while
caching it, which broke parallel jobs using the same version.

## Custom images

Any image works if it has `bash`/`sh`, `git` and, for JavaScript actions,
`node` on `PATH`. Build it `FROM ghcr.io/catthehacker/ubuntu:act-24.04` to keep
the toolchain, push it to a registry the runner can reach, then map a label:

```toml
[runner]
labels = ["ubuntu-latest=docker://registry.example.com/ci/ubuntu:24.04"]
```

Set `container.force_pull = true` to refresh mutable tags before every job.

## Isolation

Job containers are never privileged, keep Docker's default seccomp profile and
run with `--security-opt=no-new-privileges` and the cgroup limits of
`[container]` (`cpus`, `memory`, `pids_limit`). `cpus = "auto"` and
`memory = "auto"` (the defaults) give a job the whole machine, as on GitHub: no
CPU limit and the memory less 1 GiB (or an eighth) for the runner and Docker.
Fixed values (for example `"2"` and `"4g"`, the defaults before 1.34) split
the machine between parallel jobs; Android and large Rust builds need 8g or
more. They get an open files limit of 65536
(`nofile`, as on GitHub-hosted runners) and `/dev/kvm` when the machine has it
(`kvm`, for Android emulators). Only the volumes listed in
`container.valid_volumes` can be mounted. `name=host` labels run jobs directly
on the runner machine and are refused unless `[host] enabled = true`.

---

# Immagini dei runner

`ervisio-runner` esegue ogni job in un container Docker la cui immagine dipende
dall'etichetta `runs-on` del job. La mappa è in `runner.labels` di
`/etc/ervisio-runner/config.toml`; `labels.example.toml` è un punto di partenza.
Le immagini predefinite sono quelle della tabella sopra (`catthehacker/ubuntu`,
varianti `act-*`). Un'immagine personalizzata deve avere `sh`, `git` e `node`
nel `PATH`. I container non sono mai privilegiati, mantengono il profilo seccomp
predefinito di Docker, usano `no-new-privileges` e i limiti cgroup di
`[container]`: con `cpus = "auto"` e `memory = "auto"` (i valori predefiniti)
un job ha tutta la macchina, come su GitHub, meno 1 GiB (o un ottavo) di
memoria per il runner e Docker; con valori fissi (per Android e build Rust
grandi serve `memory` da 8g in su) la macchina si divide fra i job in parallelo.
Con `container.extend_image = true` (predefinito) il runner costruisce una
volta per macchina un'immagine locale `ervisio-runner/ext:<hash>` con circa
200 pacchetti delle immagini di GitHub (OpenGL, X11, GTK, Xvfb, font, libfuse2,
cmake, clang...): 2-3 minuti e circa 1 GB; se la build fallisce il job usa
l'immagine di base. Ogni slot di `runner.capacity` ha la sua tool cache.
Hanno un limite di 65536 file aperti (`nofile`, come sui runner ospitati da
GitHub) e `/dev/kvm` quando la macchina lo ha (`kvm`, per gli emulatori
Android). Le etichette `name=host` richiedono `[host] enabled = true`.
