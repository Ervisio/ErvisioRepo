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
	extRepo         = "ervisio-runner/ext"
	extBaseLabel    = "dev.ervisio.runner.ext-base"
	localBuildLimit = 30 * time.Minute
	// localRetryAfter spaces out new attempts after a failed build, which
	// would otherwise slow down every job of that image.
	localRetryAfter = time.Hour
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

// extImage adds extPackages to a job image.
var extImage = localImage{
	repo:    extRepo,
	label:   extBaseLabel,
	version: extRecipe,
	adds:    "the system libraries of GitHub's runner images",
	context: func(base, stamp, user string) []contextFile {
		return []contextFile{{name: "Dockerfile", data: extDockerfile(base, stamp, user)}}
	},
}

// localImage is an image built on this machine on top of a job image.
type localImage struct {
	repo  string // local repository of the tags
	label string // image label holding the stamp: base image ID and version
	// version names the content: change it whenever context changes, so
	// that runners rebuild.
	version string
	adds    string // what the image adds to its base, for the job log
	// context returns the build context, Dockerfile included.
	context func(base, stamp, user string) []contextFile
}

// localImages builds the local images of this machine, one at a time per
// recipe and base image.
type localImages struct {
	mu     sync.Mutex
	locks  map[string]*sync.Mutex
	failed map[string]buildFailure
}

type buildFailure struct {
	at  time.Time
	err error
}

func newLocalImages() *localImages {
	return &localImages{locks: map[string]*sync.Mutex{}, failed: map[string]buildFailure{}}
}

// prepare returns the tag of image built on base, building it once on this
// machine and again when base changes. After a failure it does not try
// again for localRetryAfter: a build would slow down every job of base.
func (x *localImages) prepare(ctx context.Context, image localImage, base string, forcePull bool, rep *report.Reporter) (string, error) {
	key := image.repo + " " + base
	lock := x.lock(key)
	lock.Lock()
	defer lock.Unlock()
	if f, ok := x.recentFailure(key); ok {
		return "", fmt.Errorf("%w (build failed at %s, next attempt after %s)",
			f.err, f.at.Format(time.TimeOnly), f.at.Add(localRetryAfter).Format(time.TimeOnly))
	}
	tag, err := x.ensure(ctx, image, base, forcePull, rep)
	if err != nil && ctx.Err() == nil {
		x.mu.Lock()
		x.failed[key] = buildFailure{at: time.Now(), err: err}
		x.mu.Unlock()
	}
	return tag, err
}

func (x *localImages) lock(key string) *sync.Mutex {
	x.mu.Lock()
	defer x.mu.Unlock()
	l, ok := x.locks[key]
	if !ok {
		l = &sync.Mutex{}
		x.locks[key] = l
	}
	return l
}

func (x *localImages) recentFailure(key string) (buildFailure, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	f, ok := x.failed[key]
	return f, ok && time.Since(f.at) < localRetryAfter
}

func (x *localImages) ensure(ctx context.Context, image localImage, base string, forcePull bool, rep *report.Reporter) (string, error) {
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
	stamp := img.ID + "/" + image.version
	tag := localTag(image.repo, base)
	if have, err := cli.ImageInspect(ctx, tag); err == nil && have.Config != nil && have.Config.Labels[image.label] == stamp {
		return tag, nil
	}

	user := ""
	if img.Config != nil {
		user = img.Config.User
	}
	buildContext, err := dockerContext(image.context(base, stamp, user))
	if err != nil {
		return "", err
	}
	rep.Logf("Adding %s to %s as %s: once per runner machine, it takes a few minutes", image.adds, base, tag)
	start := time.Now()
	bctx, cancel := context.WithTimeout(ctx, localBuildLimit)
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

// localTag is the tag of the image of repo built on base.
func localTag(repo, base string) string {
	sum := sha256.Sum256([]byte(base))
	return repo + ":" + hex.EncodeToString(sum[:8])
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

// contextFile is a file of a build context.
type contextFile struct {
	name string
	mode int64 // 0 means 0644
	data string
}

// dockerContext is the tar stream of a build context.
func dockerContext(files []contextFile) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, f := range files {
		mode := f.mode
		if mode == 0 {
			mode = 0o644
		}
		if err := tw.WriteHeader(&tar.Header{Name: f.name, Mode: mode, Size: int64(len(f.data))}); err != nil {
			return nil, fmt.Errorf("build context: %w", err)
		}
		if _, err := tw.Write([]byte(f.data)); err != nil {
			return nil, fmt.Errorf("build context: %w", err)
		}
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
