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
`container.extend_image = true` (the default) the runner adds them: when it
starts it builds in the background, once per machine and label image, a local image
`ervisio-runner/ext:<hash>` from it with about 200 packages of GitHub's images
(OpenGL/EGL, X11 and XCB, GTK, Xvfb, fonts, libfuse2 for AppImage, cmake,
ninja, clang, the common `-dev` libraries). It takes 2-3 minutes and about 1 GB
of disk and survives the daily prune. Once a day, while no job runs, the runner
looks for a newer base image and rebuilds; jobs use the previous build until the
new one is ready, and only the first job of a new machine may have to wait.
If the build fails the job runs in the base image and its log says why; the
runner retries an hour later. Only apt-based images are extended. The `full-*`
variants are close to GitHub's hosted runners but weigh about 20 GB; pre-pull
them (`docker pull`) on the runner host.

Each job slot (`runner.capacity`) has its own tool cache (`act-toolcache`,
`act-toolcache-1`, ... and `tool_cache`, `tool_cache-1`, ... for host jobs), as
each GitHub runner has: `actions/setup-*` delete and rewrite a tool while
caching it, which broke parallel jobs using the same version.

The caches of Cargo, npm, Go, pip, Gradle and others are mounted from the build
cache of the repository at the folders the image and the job use (`$CARGO_HOME`,
`~/.npm`...), only for jobs that run as root and only once there is something to
mount: what an image brings in these folders is copied with the first job. See
"Build cache on the runners" in `docs/install.md`.

## macOS jobs

With `container.macos = true` (the default) every Linux runner with Docker also
declares GitHub's macOS runner names: `macos-latest`, `macos-26`, `macos-15`,
`macos-14`, `macos-13`, `macos-15-intel`, `macos-latest-xlarge` and
`macos-latest-large`. Their jobs run in a Linux container whose default target
is macOS: a local image `ervisio-runner/macos-<arch>:<hash>`, built once per
machine on top of the job image (a few minutes, about 1.5 GB). `arch` is
`x86_64` for the Intel names (`macos-13`, `*-large`, `*-intel`) and `aarch64`
for the others.

| Tool | In a macOS job |
|------|----------------|
| cargo, maturin | `CARGO_BUILD_TARGET=<arch>-apple-darwin`, linked by zig through cargo-zigbuild; artifacts land in `target/<arch>-apple-darwin/release`. A toolchain the workflow installs gets the macOS standard library on its first build. |
| cc crate | `CC_<target>` and `CXX_<target>` point at zig. |
| go | `GOOS=darwin`, `GOARCH=arm64` or `amd64` (no cgo). |
| C and C++ | `aarch64-apple-darwin-cc`, `x86_64-apple-darwin-c++`, `zig cc -target aarch64-macos`. |
| Mach-O files | `lipo`, `install_name_tool`, `otool`, `nm` (LLVM), `rcodesign` to sign and notarize. |

`runner.os` stays `Linux`, since actions such as `setup-python` must install
Linux tools, and `ERVISIO_MACOS_TARGET` holds the target: a step can skip itself
with `if: env.ERVISIO_MACOS_TARGET == ''`. What does not work: running what the
job built (`cargo test`, `go test`, `go run`, executing the program, installing
the macOS wheel; cargo and go stop with an error that says why), Homebrew,
Xcode (`xcodebuild`, `xcrun`, `hdiutil`) and Apple frameworks (CoreFoundation,
Security, AppKit...): zig links without Apple's SDK, so crates such as
`native-tls` or `security-framework` fail to link. These jobs need a real Mac
(`macos-latest=host` on a Mac runner); set `container.macos = false` on the
Linux runners to leave macOS jobs to it. If the image cannot be built the job
fails, rather than building Linux programs.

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
cmake, clang...): 2-3 minuti e circa 1 GB, in background all'avvio e poi una
volta al giorno a macchina libera, mentre i job usano quella che c'è; se la
build fallisce il job usa l'immagine di base. Ogni slot di `runner.capacity` ha la sua tool cache.
Hanno un limite di 65536 file aperti (`nofile`, come sui runner ospitati da
GitHub) e `/dev/kvm` quando la macchina lo ha (`kvm`, per gli emulatori
Android). Le etichette `name=host` richiedono `[host] enabled = true`.

Con `container.macos = true` (predefinito) i runner Linux con Docker prendono
anche i job dei runner macOS di GitHub (`macos-latest`, `macos-26`, `macos-15`,
`macos-14`, `macos-13`, `macos-15-intel`, `macos-latest-xlarge`,
`macos-latest-large`). Girano in un container Linux che compila per macOS:
cargo e maturin con `CARGO_BUILD_TARGET=aarch64-apple-darwin` (`x86_64` per
`macos-13`, `*-large`, `*-intel`) e zig come linker, gli artifact in
`target/<target>/release`; Go con `GOOS=darwin`; `lipo`, `otool`,
`install_name_tool` e `rcodesign` per firmare e notarizzare. `runner.os` resta
`Linux` e `ERVISIO_MACOS_TARGET` contiene il target. Non funzionano: eseguire
quello che il job compila (`cargo test`, `go test`, installare la wheel macOS:
cargo e go si fermano con un errore che spiega il motivo), Homebrew, Xcode e i
framework Apple (CoreFoundation, Security, AppKit...), perché zig collega
senza l'SDK di Apple. Per questi job serve un Mac vero; con
`container.macos = false` i runner Linux li lasciano a lui.
