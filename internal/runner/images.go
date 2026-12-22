package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"gitea.com/gitea/runner/act/common"
	"gitea.com/gitea/runner/act/container"
	"github.com/moby/moby/client"
	"github.com/sirupsen/logrus"
)

// The images of the jobs are kept ready outside of them: pulled and, with
// the system libraries added, built when the daemon starts and refreshed
// once a day while no job runs. A job uses the image that is there, also
// when a newer one is on its way, and builds one only on a new machine.

const (
	localBuildLimit = 30 * time.Minute
	// localRetryAfter spaces out new attempts after a failed build, which
	// would otherwise slow down every job of that image.
	localRetryAfter = time.Hour
	// refreshEvery is how often a job image is compared with its registry.
	refreshEvery = 24 * time.Hour
	// refreshRetry is the pause before a refresh that found the machine busy,
	// or failed, is tried again.
	refreshRetry = 15 * time.Minute
)

// logf writes a progress line, to the log of a job or of the runner.
type logf func(format string, a ...any)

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

// prepare returns the tag of image built on base for a job. An image this
// machine already has is used at once, whatever its age: refresh replaces
// it in the background. Without one the job waits for the build. After a
// failure it does not try again for localRetryAfter: a build would slow
// down every job of base.
func (x *localImages) prepare(ctx context.Context, image localImage, base string, forcePull bool, say logf) (string, error) {
	tag := localTag(image.repo, base)
	if x.have(ctx, image, tag) {
		return tag, nil
	}
	key := image.repo + " " + base
	lock := x.lock(key)
	if !lock.TryLock() {
		say("Image %s is being prepared on this machine: waiting for it", tag)
		lock.Lock()
	}
	defer lock.Unlock()
	if x.have(ctx, image, tag) {
		return tag, nil
	}
	if f, ok := x.recentFailure(key); ok {
		return "", fmt.Errorf("%w (build failed at %s, next attempt after %s)",
			f.err, f.at.Format(time.TimeOnly), f.at.Add(localRetryAfter).Format(time.TimeOnly))
	}
	tag, err := x.ensure(ctx, image, base, forcePull, say)
	x.note(ctx, key, err)
	return tag, err
}

// refresh brings image up to date with base, pulled again first when pull
// is set. Jobs go on with the image they have.
func (x *localImages) refresh(ctx context.Context, image localImage, base string, pull bool, say logf) error {
	key := image.repo + " " + base
	lock := x.lock(key)
	lock.Lock()
	defer lock.Unlock()
	_, err := x.ensure(ctx, image, base, pull, say)
	x.note(ctx, key, err)
	return err
}

// note records the outcome of a build for prepare.
func (x *localImages) note(ctx context.Context, key string, err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	switch {
	case err == nil:
		delete(x.failed, key)
	case ctx.Err() == nil:
		x.failed[key] = buildFailure{at: time.Now(), err: err}
	}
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

// have reports whether this machine has a build of image, of any version.
func (x *localImages) have(ctx context.Context, image localImage, tag string) bool {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return false
	}
	defer func() { _ = cli.Close() }()
	img, err := cli.ImageInspect(ctx, tag)
	return err == nil && img.Config != nil && img.Config.Labels[image.label] != ""
}

// ensure builds image on base unless the tag already holds that very build.
func (x *localImages) ensure(ctx context.Context, image localImage, base string, pull bool, say logf) (string, error) {
	out := &tailWriter{max: 15}
	logger := logrus.New()
	logger.SetOutput(out)
	logger.SetFormatter(&logrus.TextFormatter{DisableTimestamp: true, DisableQuote: true})
	ctx = common.WithLogger(ctx, logger)

	if here, err := container.ImageExistsLocally(ctx, base, ""); err == nil && !here {
		say("Pulling image %s", base)
	}
	if err := pullImage(ctx, base, pull); err != nil {
		return "", err
	}
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = cli.Close() }()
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
	say("Adding %s to %s as %s: once per runner machine, it takes a few minutes", image.adds, base, tag)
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
	say("Image %s ready in %s", tag, time.Since(start).Round(time.Second))
	return tag, nil
}

// pullImage makes sure this machine has image, asking its registry for a
// newer one when force is set. A registry that cannot be reached is no
// error while an older copy is here.
func pullImage(ctx context.Context, image string, force bool) error {
	err := container.NewDockerPullExecutor(container.NewDockerPullExecutorInput{Image: image, ForcePull: force})(ctx)
	here, ierr := container.ImageExistsLocally(ctx, image, "")
	switch {
	case ierr != nil:
		return fmt.Errorf("docker: %w", ierr)
	case here:
		return nil
	case err != nil:
		return fmt.Errorf("pull %s: %w", image, err)
	}
	return fmt.Errorf("pull %s: the download did not complete", image)
}

// removeReplaced deletes the builds a refresh replaced: they lost their tag
// but still carry the label that spares them from the prune. Images the owner
// labelled to be kept are not touched. Docker refuses to delete the ones a
// container uses; the next refresh tries again.
func removeReplaced(ctx context.Context) (int, error) {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = cli.Close() }()
	n := 0
	for _, label := range []string{extImage.label, macImage("x86_64").label} {
		list, err := cli.ImageList(ctx, client.ImageListOptions{
			Filters: make(client.Filters).Add("dangling", "true").Add("label", label)})
		if err != nil {
			return n, fmt.Errorf("list images: %w", err)
		}
		for _, img := range list.Items {
			if _, err := cli.ImageRemove(ctx, img.ID, client.ImageRemoveOptions{PruneChildren: true}); err == nil {
				n++
			}
		}
	}
	return n, nil
}

// imageKeeper prepares and refreshes the images of the declared labels.
type imageKeeper struct {
	images *localImages
	used   *usedImages
	// bases are the images of the docker labels.
	bases  []string
	extend bool
	macos  bool
	idle   func() bool
	busy   *atomic.Bool
	log    *slog.Logger
}

// run works until ctx ends: at once what is missing, then a daily refresh
// while no job runs.
func (k *imageKeeper) run(ctx context.Context) {
	if len(k.bases) == 0 {
		return
	}
	for {
		wait := refreshRetry
		if k.idle() || !k.used.ready(k.bases) {
			k.busy.Store(true)
			err := k.pass(ctx)
			k.busy.Store(false)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				k.log.Warn("job images not up to date, trying again later", "err", err)
			} else {
				wait = k.used.nextRefresh()
			}
		}
		if !sleep(ctx, wait) {
			return
		}
	}
}

// pass prepares every image; the registries are asked only when a refresh
// is due.
func (k *imageKeeper) pass(ctx context.Context) error {
	due := k.used.refreshDue()
	say := func(format string, a ...any) { k.log.Info("job images: " + fmt.Sprintf(format, a...)) }
	var errs []error
	for _, base := range k.bases {
		k.used.touch(base)
		if !k.extend {
			if err := pullImage(quiet(ctx), base, due); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err := k.images.refresh(ctx, extImage, base, due, say); err != nil {
			errs = append(errs, err)
			continue
		}
		if !k.macos {
			continue
		}
		ext := localTag(extRepo, base)
		for _, arch := range []string{"aarch64", "x86_64"} {
			// Large and rarely needed: the first macOS job builds it.
			if img := macImage(arch); k.images.have(ctx, img, localTag(img.repo, ext)) {
				if err := k.images.refresh(ctx, img, ext, false, say); err != nil {
					errs = append(errs, err)
				}
			}
		}
	}
	if n, err := removeReplaced(ctx); err != nil {
		errs = append(errs, err)
	} else if n > 0 {
		k.log.Info("replaced job images deleted", "count", n)
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if due {
		k.used.refreshed()
	}
	return nil
}

// quiet keeps act's pull progress out of the runner log.
func quiet(ctx context.Context) context.Context {
	l := logrus.New()
	l.SetOutput(&tailWriter{max: 1})
	return common.WithLogger(ctx, l)
}

// dockerAvailable reports why the Docker daemon cannot be used, if so.
func dockerAvailable(ctx context.Context) error {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return fmt.Errorf("docker: %w", err)
	}
	defer func() { _ = cli.Close() }()
	if _, err := cli.Ping(ctx, client.PingOptions{}); err != nil {
		return fmt.Errorf("docker does not answer: %w", err)
	}
	return nil
}

// imageRef is the name docker lists an image under: without the default
// registry and with a tag.
func imageRef(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "docker://")
	s = strings.TrimPrefix(s, "docker.io/")
	s = strings.TrimPrefix(s, "library/")
	if strings.Contains(s, "@") {
		return s
	}
	if i := strings.LastIndexByte(s, ':'); i <= strings.LastIndexByte(s, '/') {
		s += ":latest"
	}
	return s
}
