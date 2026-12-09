package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"gitea.com/gitea/runner/act/common"
	"gitea.com/gitea/runner/act/container"
	"github.com/sirupsen/logrus"

	"github.com/Ervisio/ErvisioRepo/internal/runner/report"
)

// extRecipe names the content of the extended image: change it whenever
// extPackages or extDockerfile change, so that runners rebuild.
const extRecipe = "1"

const (
	extRepo       = "ervisio-runner/ext"
	extBaseLabel  = "dev.ervisio.runner.ext-base"
	extBuildLimit = 30 * time.Minute
	// extRetryAfter spaces out new attempts after a failed build, which
	// would otherwise slow down every job of that image.
	extRetryAfter = time.Hour
)

// extPackages are packages of GitHub's hosted Ubuntu images that the act
// images lack: libraries that builds, tests and GUI toolkits load at run
// time (OpenGL, X11, GTK, a virtual display) and the common build tools.
// "a|b" installs the first one apt can install: Ubuntu 24.04 renamed many
// libraries with a t64 suffix. Names without an install candidate are
// skipped.
var extPackages = []string{
	// GitHub's apt list
	"acl", "aria2", "autoconf", "automake", "binutils", "bison", "brotli", "bzip2", "curl", "dbus",
	"dnsutils", "dpkg-dev", "fakeroot", "file", "flex", "g++", "gcc", "gnupg2", "iproute2",
	"iputils-ping", "jq", "libsqlite3-dev", "libssl-dev", "libtool", "libyaml-dev", "locales", "lz4",
	"m4", "make", "net-tools", "netcat-openbsd", "openssh-client", "p7zip-full", "parallel",
	"patchelf", "pigz", "pkg-config", "python-is-python3", "rpm", "rsync", "shellcheck", "sqlite3",
	"sudo", "swig", "time", "tree", "tzdata", "unzip", "upx-ucl", "wget", "xvfb", "xz-utils", "zip",
	"zsync", "zstd", "git-lfs",
	// compilers and build systems GitHub installs separately
	"cmake", "ninja-build", "clang", "lld",
	"python3-dev", "python3-pip", "python3-venv",
	"libcurl4-openssl-dev", "zlib1g-dev", "libffi-dev", "libbz2-dev", "liblzma-dev",
	"libreadline-dev", "libxml2-dev", "libgbm-dev", "libsecret-1-dev", "libxkbfile-dev",
	"libmagic-dev", "libunwind8",
	// OpenGL, EGL, Vulkan loader
	"libgl1", "libegl1", "libgles2", "libglu1-mesa", "libgl1-mesa-dri", "libglx-mesa0", "libosmesa6",
	"libvulkan1",
	// X11 and XCB (Qt's xcb platform plugin needs the xcb-* ones)
	"xauth", "x11-utils", "libx11-6", "libx11-xcb1", "libxext6", "libxrender1", "libxi6", "libxtst6",
	"libxrandr2", "libxcursor1", "libxinerama1", "libxcomposite1", "libxdamage1", "libxfixes3",
	"libxss1", "libxshmfence1", "libxkbcommon0", "libxkbcommon-x11-0", "libsm6", "libice6",
	"libxcb1", "libxcb-icccm4", "libxcb-image0", "libxcb-keysyms1", "libxcb-randr0",
	"libxcb-render-util0", "libxcb-xinerama0", "libxcb-xfixes0", "libxcb-shape0", "libxcb-cursor0",
	"libxcb-xkb1", "libdrm2",
	// GTK, browsers (Electron, Playwright, Chrome), sound, fonts
	"libgtk-3-0t64|libgtk-3-0", "libglib2.0-0t64|libglib2.0-0", "libnss3", "libnspr4",
	"libatk1.0-0t64|libatk1.0-0", "libatk-bridge2.0-0t64|libatk-bridge2.0-0",
	"libatspi2.0-0t64|libatspi2.0-0", "libcups2t64|libcups2", "libpango-1.0-0",
	"libpangocairo-1.0-0", "libcairo2", "libgdk-pixbuf-2.0-0|libgdk-pixbuf2.0-0", "libdbus-1-3",
	"libasound2t64|libasound2", "libpulse0", "libfontconfig1", "libfreetype6", "libsecret-1-0",
	"libnotify4", "fonts-liberation", "fonts-dejavu-core", "fonts-noto-color-emoji",
	// AppImage and Linux desktop packaging
	"libfuse2t64|libfuse2", "desktop-file-utils", "appstream", "squashfs-tools",
}

// extImages builds the extended images of this machine, one at a time per
// base image.
type extImages struct {
	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	failed map[string]time.Time
}

func newExtImages() *extImages {
	return &extImages{locks: map[string]*sync.Mutex{}, failed: map[string]time.Time{}}
}

// prepare returns the image a job of the label image base runs in: base
// with extPackages, built once on this machine and again when base
// changes. On failure the job log says why and the job runs in base.
func (x *extImages) prepare(ctx context.Context, base string, forcePull bool, rep *report.Reporter) string {
	lock := x.lock(base)
	lock.Lock()
	defer lock.Unlock()
	if x.recentFailure(base) {
		return base
	}
	tag, err := x.ensure(ctx, base, forcePull, rep)
	if err == nil {
		return tag
	}
	if ctx.Err() == nil {
		x.mu.Lock()
		x.failed[base] = time.Now()
		x.mu.Unlock()
	}
	rep.Logf("could not add the system libraries of GitHub's runner images to %s, the job runs in it as is: %v", base, err)
	return base
}

func (x *extImages) lock(base string) *sync.Mutex {
	x.mu.Lock()
	defer x.mu.Unlock()
	l, ok := x.locks[base]
	if !ok {
		l = &sync.Mutex{}
		x.locks[base] = l
	}
	return l
}

func (x *extImages) recentFailure(base string) bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	t, ok := x.failed[base]
	return ok && time.Since(t) < extRetryAfter
}

func (x *extImages) ensure(ctx context.Context, base string, forcePull bool, rep *report.Reporter) (string, error) {
	out := &tailWriter{max: 15}
	logger := logrus.New()
	logger.SetOutput(out)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableQuote: true})
	ctx = common.WithLogger(ctx, logger)

	if err := container.NewDockerPullExecutor(container.NewDockerPullExecutorInput{Image: base, ForcePull: forcePull})(ctx); err != nil {
		return "", fmt.Errorf("pull %s: %w", base, err)
	}
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return "", err
	}
	defer cli.Close()
	img, err := cli.ImageInspect(ctx, base)
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", base, err)
	}
	stamp := img.ID + "/" + extRecipe
	tag := extTag(base)
	if have, err := cli.ImageInspect(ctx, tag); err == nil && have.Config != nil && have.Config.Labels[extBaseLabel] == stamp {
		return tag, nil
	}

	user := ""
	if img.Config != nil {
		user = img.Config.User
	}
	buildContext, err := dockerContext(extDockerfile(base, stamp, user))
	if err != nil {
		return "", err
	}
	rep.Logf("Adding the system libraries of GitHub's runner images to %s as %s: once per runner machine, it takes a few minutes", base, tag)
	start := time.Now()
	bctx, cancel := context.WithTimeout(ctx, extBuildLimit)
	defer cancel()
	err = container.NewDockerBuildExecutor(container.NewDockerBuildExecutorInput{
		BuildContext: buildContext,
		Dockerfile:   "Dockerfile",
		ImageTag:     tag,
	})(bctx)
	if err != nil {
		if tail := out.String(); tail != "" {
			return "", fmt.Errorf("build: %w\n%s", err, tail)
		}
		return "", fmt.Errorf("build: %w", err)
	}
	rep.Logf("Image %s ready in %s", tag, time.Since(start).Round(time.Second))
	return tag, nil
}

// extTag is the local tag of the extended image of base.
func extTag(base string) string {
	sum := sha256.Sum256([]byte(base))
	return extRepo + ":" + hex.EncodeToString(sum[:8])
}

// extDockerfile installs extPackages on base as root, then restores the
// user of base. The keep label spares the image from the runner's daily
// docker prune.
func extDockerfile(base, stamp, user string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FROM %s\n", base)
	fmt.Fprintf(&b, "LABEL dev.ervisio.runner.keep=\"true\" %s=%q\n", extBaseLabel, stamp)
	b.WriteString("USER root\n")
	b.WriteString(`RUN set -e; command -v apt-get >/dev/null 2>&1 || exit 0; \
    export DEBIAN_FRONTEND=noninteractive; apt-get update; pkgs=; \
    for p in '` + strings.Join(extPackages, "' '") + `'; do \
      for alt in $(echo "$p" | tr '|' ' '); do \
        c=$(apt-cache policy "$alt" 2>/dev/null | sed -n 's/^ *Candidate: //p'); \
        if [ -n "$c" ] && [ "$c" != "(none)" ]; then pkgs="$pkgs $alt"; break; fi; \
      done; \
    done; \
    apt-get install -y --no-install-recommends $pkgs; \
    apt-get clean; rm -rf /var/lib/apt/lists/*
`)
	if user != "" {
		fmt.Fprintf(&b, "USER %s\n", user)
	}
	return b.String()
}

// dockerContext is a build context holding only the Dockerfile.
func dockerContext(dockerfile string) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	if err := tw.WriteHeader(&tar.Header{Name: "Dockerfile", Mode: 0o644, Size: int64(len(dockerfile))}); err != nil {
		return nil, fmt.Errorf("build context: %w", err)
	}
	if _, err := tw.Write([]byte(dockerfile)); err != nil {
		return nil, fmt.Errorf("build context: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("build context: %w", err)
	}
	return &buf, nil
}

// tailWriter keeps the last max lines written to it, for the error report
// of a failed build.
type tailWriter struct {
	mu    sync.Mutex
	max   int
	lines []string
}

func (w *tailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, l := range strings.Split(strings.TrimRight(string(p), "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		w.lines = append(w.lines, l)
	}
	if n := len(w.lines) - w.max; n > 0 {
		w.lines = w.lines[n:]
	}
	return len(p), nil
}

func (w *tailWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.lines, "\n")
}
