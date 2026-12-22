package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"gitea.com/gitea/runner/act/container"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	dcontainer "github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/Ervisio/ErvisioRepo/internal/runner/buildcache"
)

// The build cache of the jobs in containers lives in a Docker volume: the
// files belong to root and the runner may not even see the folders of Docker.
// The runner works on it through a small container of its own that holds
// nothing but this very program, sees the volumes of Docker and has no
// network. It also keeps the volume in use, so that no prune deletes it.

const (
	helperRepo = "ervisio-runner/cache-helper"
	// helperLabel marks the containers, and mountLabel the volumes, of the
	// cache whose id is the value.
	helperLabel = "dev.ervisio.runner.cache-helper"
	mountLabel  = "dev.ervisio.runner.cache-mount"
	// jobPrefix starts the names of the containers and volumes of a job.
	jobPrefix  = "ERVISIO-ACTIONS-TASK-"
	helperExe  = "/ervisio-runner"
	helperRoot = "/volumes"
	// helperRetry is the pause after the cache turned out not to work here.
	helperRetry = 10 * time.Minute
)

// dockerCache is the build cache of the jobs in containers.
type dockerCache struct {
	runner    string // id of the cache of this runner, in the names of Docker
	stateFile string
	log       *slog.Logger

	mu        sync.Mutex
	container string // running helper
	mount     string // folder of the store volume on the Docker host
	options   string // further options of the mounts
	problem   error
	checked   time.Time
	facts     map[string]imageFacts
}

func newDockerCache(stateFile string, log *slog.Logger) *dockerCache {
	// Without an id, on a full disk for one, start tries again.
	id, _ := cacheID(stateFile)
	return &dockerCache{runner: id, stateFile: stateFile, log: log, facts: map[string]imageFacts{}}
}

// cacheIDFile holds the id of the cache, next to the state file: a runner
// registered again finds its volume. install.sh reads it to uninstall.
const cacheIDFile = "build-cache-id"

var cacheIDRe = regexp.MustCompile(`^[0-9a-f]{8,32}$`)

func cacheID(stateFile string) (string, error) {
	file := filepath.Join(filepath.Dir(stateFile), cacheIDFile)
	if data, err := os.ReadFile(file); err == nil {
		if id := strings.TrimSpace(string(data)); cacheIDRe.MatchString(id) {
			return id, nil
		}
	}
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("build cache id: %w", err)
	}
	id := hex.EncodeToString(b)
	if err := os.WriteFile(file, []byte(id+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("build cache id: %w", err)
	}
	return id, nil
}

func (d *dockerCache) volume() string { return "ervisio-runner-cache-" + d.runner }

// root is the store as the helper sees it.
func (d *dockerCache) root() string { return path.Join(helperRoot, d.volume(), "_data") }

// workspace is the workspace volume of a job as the helper sees it.
func (d *dockerCache) workspace(e string) string { return path.Join(helperRoot, e, "_data") }

// call runs an operation of the store in the helper.
func (d *dockerCache) call(ctx context.Context, op string, in, out any) error {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	for attempt := 0; ; attempt++ {
		id, err := d.ensure(ctx, cli)
		if err != nil {
			return err
		}
		err = d.exec(ctx, cli, id, op, in, out)
		if gone := errdefs.IsNotFound(err) || errdefs.IsConflict(err); !gone || attempt > 0 {
			return err
		}
		// Somebody removed the helper: another one takes its place.
		d.mu.Lock()
		if d.container == id {
			d.container = ""
		}
		d.mu.Unlock()
	}
}

func (d *dockerCache) exec(ctx context.Context, cli client.APIClient, id, op string, in, out any) error {
	input, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	ex, err := cli.ExecCreate(ctx, id, client.ExecCreateOptions{AttachStdin: true, AttachStdout: true, AttachStderr: true,
		Cmd: []string{helperExe, "cache-helper", d.root(), op}})
	if err != nil {
		return fmt.Errorf("build cache helper: %w", err)
	}
	conn, err := cli.ExecAttach(ctx, ex.ID, client.ExecAttachOptions{})
	if err != nil {
		return fmt.Errorf("build cache helper: %w", err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, conn.Close)
	defer stop()
	if _, err := conn.Conn.Write(input); err != nil {
		return fmt.Errorf("build cache helper: %w", err)
	}
	if err := conn.CloseWrite(); err != nil {
		return fmt.Errorf("build cache helper: %w", err)
	}
	var stdout, stderr bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stderr, conn.Reader); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("build cache helper: %w", err)
	}
	var rep buildcache.Reply
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		return fmt.Errorf("build cache helper: %s: no answer: %s", op, strings.TrimSpace(stderr.String()))
	}
	if err := rep.AsError(); err != nil {
		return fmt.Errorf("build cache: %w", err)
	}
	return buildcache.Decode(rep.Result, out)
}

// ensure returns the id of the running helper, started when needed.
func (d *dockerCache) ensure(ctx context.Context, cli client.APIClient) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.container != "" {
		return d.container, nil
	}
	if d.problem != nil && time.Since(d.checked) < helperRetry {
		return "", d.problem
	}
	id, err := d.start(ctx, cli)
	if diskFull(err) && d.giveUp(ctx, cli) {
		id, err = d.start(ctx, cli)
	}
	if err != nil && ctx.Err() != nil {
		return "", err
	}
	d.container, d.problem, d.checked = id, err, time.Now()
	return id, err
}

// giveUp deletes the whole cache, which takes no space, when the helper that
// would make room cannot start on a full disk. Not under a running job.
func (d *dockerCache) giveUp(ctx context.Context, cli client.APIClient) bool {
	if d.runner == "" {
		return false
	}
	if _, err := cli.VolumeInspect(ctx, d.volume(), client.VolumeInspectOptions{}); err != nil {
		return false
	}
	jobs, err := cli.VolumeList(ctx, client.VolumeListOptions{Filters: make(client.Filters).Add("label", mountLabel+"="+d.runner)})
	if err != nil || len(jobs.Items) > 0 || d.clear(ctx, cli) != nil {
		return false
	}
	_, err = cli.VolumeRemove(ctx, d.volume(), client.VolumeRemoveOptions{Force: true})
	d.log.Warn("the disk of docker is full: build cache deleted", "volume", d.volume(), "err", err)
	return err == nil
}

// diskFull reports whether err comes from a full disk, also through Docker or
// the helper.
func diskFull(err error) bool {
	return err != nil && (errors.Is(err, syscall.ENOSPC) || strings.Contains(err.Error(), "no space left on device"))
}

// unsupported is a reason why this machine cannot keep a build cache.
type unsupported struct{ error }

func (d *dockerCache) start(ctx context.Context, cli client.APIClient) (string, error) {
	if runtime.GOOS != "linux" {
		return "", unsupported{errors.New("jobs in containers have a build cache only where the runner itself runs on Linux")}
	}
	info, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return "", fmt.Errorf("docker: %w", err)
	}
	arch := map[string]string{"x86_64": "amd64", "aarch64": "arm64"}[info.Info.Architecture]
	if info.Info.OSType != "linux" || (arch != "" && arch != runtime.GOARCH) {
		return "", unsupported{fmt.Errorf("docker runs %s/%s containers, the runner is linux/%s", info.Info.OSType, info.Info.Architecture, runtime.GOARCH)}
	}
	if d.runner == "" {
		if d.runner, err = cacheID(d.stateFile); err != nil {
			return "", err
		}
	}
	if err := d.clear(ctx, cli); err != nil {
		return "", err
	}
	image, err := helperImage(ctx, cli)
	if err != nil {
		return "", err
	}
	if _, err := cli.VolumeCreate(ctx, client.VolumeCreateOptions{Name: d.volume(), Labels: map[string]string{keepLabel: "true"}}); err != nil {
		return "", fmt.Errorf("build cache volume: %w", err)
	}
	vol, err := cli.VolumeInspect(ctx, d.volume(), client.VolumeInspectOptions{})
	if err != nil {
		return "", fmt.Errorf("build cache volume: %w", err)
	}
	mount := vol.Volume.Mountpoint
	parent, ok := strings.CutSuffix(mount, "/"+d.volume()+"/_data")
	if !ok || vol.Volume.Driver != "local" || strings.ContainsAny(mount, ":,\\ ") {
		return "", unsupported{fmt.Errorf("the volumes of docker are not in a plain local folder (%s)", mount)}
	}
	c, err := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: d.volume(),
		Config: &dcontainer.Config{Image: image, Entrypoint: []string{helperExe}, Cmd: []string{"cache-helper", "wait"}, User: "0:0",
			Labels: map[string]string{helperLabel: d.runner}},
		HostConfig: &dcontainer.HostConfig{
			Binds: []string{parent + ":" + helperRoot, d.volume() + ":/store"},
			// SYS_ADMIN reads the attributes OverlayFS marks replaced folders
			// with.
			CapDrop:        []string{"ALL"},
			CapAdd:         []string{"SYS_ADMIN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "CHOWN", "FOWNER", "FSETID"},
			SecurityOpt:    []string{"no-new-privileges", "label=disable"},
			NetworkMode:    "none",
			ReadonlyRootfs: true,
			AutoRemove:     true,
		},
	})
	if err != nil {
		return "", fmt.Errorf("build cache helper: %w", err)
	}
	if _, err := cli.ContainerStart(ctx, c.ID, client.ContainerStartOptions{}); err != nil {
		_, _ = cli.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true})
		return "", fmt.Errorf("build cache helper: %w", err)
	}
	d.mount = mount
	if err := d.probe(ctx, cli, c.ID, image); err != nil {
		_, _ = cli.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true})
		return "", err
	}
	return c.ID, nil
}

// probe mounts a small cache in a container like the ones of the jobs.
func (d *dockerCache) probe(ctx context.Context, cli client.APIClient, helper, image string) error {
	task := buildcache.TaskIn{Task: "probe-" + rand.Text()}
	var p buildcache.Probed
	if err := d.exec(ctx, cli, helper, buildcache.OpProbe, task, &p); err != nil {
		return err
	}
	clean := context.WithoutCancel(ctx)
	defer func() { _ = d.exec(clean, cli, helper, buildcache.OpEnd, task, nil) }()
	d.options = p.Options
	name, err := d.mountCache(ctx, cli, task.Task, p.Mount)
	if err != nil {
		return err
	}
	defer func() { _, _ = cli.VolumeRemove(clean, name, client.VolumeRemoveOptions{Force: true}) }()
	c, err := cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Config: &dcontainer.Config{Image: image, Entrypoint: []string{helperExe}, Cmd: []string{"cache-helper", "try", "/probe"},
			Labels: map[string]string{helperLabel: d.runner}},
		HostConfig: &dcontainer.HostConfig{Binds: []string{name + ":/probe"}, NetworkMode: "none"},
	})
	if err != nil {
		return fmt.Errorf("try the build cache: %w", err)
	}
	defer func() { _, _ = cli.ContainerRemove(clean, c.ID, client.ContainerRemoveOptions{Force: true}) }()
	if _, err := cli.ContainerStart(ctx, c.ID, client.ContainerStartOptions{}); err != nil {
		// People see the reason on the page of a job, so without the paths of
		// this machine.
		d.log.Warn("docker cannot mount a build cache", "err", err)
		why := err.Error()
		return unsupported{fmt.Errorf("OverlayFS does not work in the volumes of Docker here (%s)", strings.TrimSpace(why[strings.LastIndex(why, ":")+1:]))}
	}
	wait := cli.ContainerWait(ctx, c.ID, client.ContainerWaitOptions{Condition: dcontainer.WaitConditionNotRunning})
	select {
	case res := <-wait.Result:
		if res.StatusCode != 0 {
			var room buildcache.Room
			if err := d.exec(ctx, cli, helper, buildcache.OpRoom, buildcache.TaskIn{}, &room); err == nil && room.Bytes < 0 {
				return fmt.Errorf("try the build cache: %w", syscall.ENOSPC)
			}
			return unsupported{errors.New("containers cannot write to a cache mounted here")}
		}
		return nil
	case err := <-wait.Error:
		return fmt.Errorf("try the build cache: %w", err)
	}
}

// clear removes the helper of an earlier process and the mounts of its jobs.
func (d *dockerCache) clear(ctx context.Context, cli client.APIClient) error {
	mine := make(client.Filters).Add("label", helperLabel+"="+d.runner)
	list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: mine})
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	for _, c := range list.Items {
		if _, err := cli.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) && !errdefs.IsConflict(err) {
			return fmt.Errorf("remove the old build cache helper: %w", err)
		}
	}
	for range 50 {
		// AutoRemove works in the background.
		if _, err := cli.ContainerInspect(ctx, d.volume(), client.ContainerInspectOptions{}); errdefs.IsNotFound(err) {
			return nil
		}
		if !sleep(ctx, 100*time.Millisecond) {
			return ctx.Err()
		}
	}
	return nil
}

// clearJobs removes the containers and volumes left by the jobs of an earlier
// process: the ones named, and those with a mount. The container of a job
// whose runner was killed goes on sleeping, or stays paused for ever when that
// happened while its caches were copied.
func (d *dockerCache) clearJobs(ctx context.Context, jobs []string) {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return
	}
	defer func() { _ = cli.Close() }()
	filters := []client.Filters{make(client.Filters).Add("label", mountLabel+"="+d.runner)}
	for _, id := range jobs {
		name := make(client.Filters).Add("name", jobPrefix+id)
		filters = append(filters, name)
		if list, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: name}); err == nil {
			d.removeJobs(ctx, cli, list.Items)
		}
	}
	for _, f := range filters {
		list, err := cli.VolumeList(ctx, client.VolumeListOptions{Filters: f})
		if err != nil {
			continue
		}
		for _, v := range list.Items {
			if used, err := cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("volume", v.Name)}); err == nil {
				d.removeJobs(ctx, cli, used.Items)
			}
			if _, err := cli.VolumeRemove(ctx, v.Name, client.VolumeRemoveOptions{Force: true}); err != nil {
				d.log.Warn("volume of an old job not removed", "volume", v.Name, "err", err)
			}
		}
	}
}

func (d *dockerCache) removeJobs(ctx context.Context, cli client.APIClient, list []dcontainer.Summary) {
	for _, c := range list {
		d.log.Info("removing the container of a job left by an earlier process", "container", c.ID)
		if _, err := cli.ContainerRemove(ctx, c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true}); err != nil {
			d.log.Warn("old job container not removed", "container", c.ID, "err", err)
		}
	}
}

// remove deletes the volume with everything in it.
func (d *dockerCache) remove(ctx context.Context) error {
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cli.Close() }()
	d.clearJobs(ctx, nil)
	if err := d.clear(ctx, cli); err != nil {
		return err
	}
	if _, err := cli.VolumeRemove(ctx, d.volume(), client.VolumeRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("remove the build cache volume: %w", err)
	}
	return nil
}

// close removes the helper when the runner stops.
func (d *dockerCache) close() {
	d.mu.Lock()
	id := d.container
	d.container = ""
	d.mu.Unlock()
	if id == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cli, err := container.GetDockerClient(ctx)
	if err != nil {
		return
	}
	defer func() { _ = cli.Close() }()
	if _, err := cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true}); err != nil {
		d.log.Warn("build cache helper not removed", "err", err)
	}
}

// helperImage makes sure the image with this program exists.
func helperImage(ctx context.Context, cli client.APIClient) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find the runner program: %w", err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		return "", fmt.Errorf("read the runner program: %w", err)
	}
	if f, err := elf.NewFile(bytes.NewReader(data)); err != nil || f.Section(".interp") != nil {
		return "", unsupported{errors.New("this runner was not built as a static program (CGO_ENABLED=0)")}
	}
	sum := sha256.Sum256(data)
	tag := helperRepo + ":" + hex.EncodeToString(sum[:6])
	if _, err := cli.ImageInspect(ctx, tag); err != nil {
		if !errdefs.IsNotFound(err) {
			return "", fmt.Errorf("build cache helper image: %w", err)
		}
		if err := importHelper(ctx, cli, tag, data); err != nil {
			return "", fmt.Errorf("build cache helper image: %w", err)
		}
	}
	// The ones of earlier versions.
	list, err := cli.ImageList(ctx, client.ImageListOptions{Filters: make(client.Filters).Add("reference", helperRepo)})
	if err == nil {
		for _, img := range list.Items {
			if !slices.Contains(img.RepoTags, tag) {
				_, _ = cli.ImageRemove(ctx, img.ID, client.ImageRemoveOptions{Force: true})
			}
		}
	}
	return tag, nil
}

func importHelper(ctx context.Context, cli client.APIClient, tag string, exe []byte) error {
	r, w := io.Pipe()
	go func() {
		tw := tar.NewWriter(w)
		err := tw.WriteHeader(&tar.Header{Name: strings.TrimPrefix(helperExe, "/"), Mode: 0o755, Size: int64(len(exe))})
		if err == nil {
			_, err = tw.Write(exe)
		}
		if err == nil {
			err = tw.Close()
		}
		_ = w.CloseWithError(err)
	}()
	defer func() { _ = r.Close() }()
	res, err := cli.ImageImport(ctx, client.ImageImportSource{Source: r, SourceName: "-"}, tag,
		client.ImageImportOptions{Changes: []string{"LABEL " + keepLabel + "=true"}, Message: "ervisio-runner build cache helper"})
	if err != nil {
		return err
	}
	defer func() { _ = res.Close() }()
	dec := json.NewDecoder(res)
	for {
		var line struct {
			Error string `json:"error"`
		}
		if err := dec.Decode(&line); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return err
		}
		if line.Error != "" {
			return errors.New(line.Error)
		}
	}
}

// mountCache creates the volume that shows the layers of a cache to a job.
func (d *dockerCache) mountCache(ctx context.Context, cli client.APIClient, task string, m buildcache.Mount) (string, error) {
	lower := make([]string, len(m.Lower))
	for i, l := range m.Lower {
		lower[i] = d.mount + "/" + l
	}
	name := jobPrefix + task + "-cache-" + m.Tool
	_, err := cli.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Driver: "local", Labels: map[string]string{mountLabel: d.runner},
		DriverOpts: map[string]string{"type": "overlay", "device": "overlay",
			"o": "lowerdir=" + strings.Join(lower, ":") + ",upperdir=" + d.mount + "/" + m.Upper + ",workdir=" + d.mount + "/" + m.Work + ",index=off" + d.options}})
	if err != nil {
		return "", fmt.Errorf("mount %s: %w", m.Tool, err)
	}
	return name, nil
}

// harvest copies a folder of the job container into the work folder of the
// job, at most limit bytes (0: any) and what room is left on the disk. ok is
// false when the container has no such folder.
func (d *dockerCache) harvest(ctx context.Context, cli client.APIClient, job, dir, task, tool string, limit int64) (ok bool, err error) {
	st, err := cli.ContainerStatPath(ctx, job, client.ContainerStatPathOptions{Path: dir})
	if err != nil || !st.Stat.Mode.IsDir() {
		return false, nil //nolint:nilerr // the job did not use this tool
	}
	src, err := cli.CopyFromContainer(ctx, job, client.CopyFromContainerOptions{SourcePath: dir})
	if err != nil {
		return false, fmt.Errorf("read %s: %w", dir, err)
	}
	defer func() { _ = src.Content.Close() }()
	id, err := d.ensure(ctx, cli)
	if err != nil {
		return false, err
	}
	var room buildcache.Room
	if err := d.call(ctx, buildcache.OpRoom, buildcache.TaskIn{}, &room); err != nil {
		return false, err
	}
	content := &limitReader{r: src.Content, left: room.Bytes, err: errNoRoom}
	if limit > 0 && limit < room.Bytes {
		content.left, content.err = limit, errTooLarge
	}
	_, err = cli.CopyToContainer(ctx, id, client.CopyToContainerOptions{DestinationPath: path.Join(d.root(), "w", task, "h", tool),
		Content: content, CopyUIDGID: true})
	if content.left < 0 {
		return false, content.err
	}
	if err != nil {
		return false, fmt.Errorf("copy %s: %w", dir, err)
	}
	return true, nil
}

// limitReader fails when there is more to read than allowed.
type limitReader struct {
	r    io.Reader
	left int64
	err  error
}

var (
	errTooLarge = errors.New("larger than the limit of the repository")
	errNoRoom   = errors.New("the disk of the runner is almost full")
)

func (l *limitReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if l.left -= int64(n); l.left < 0 {
		return 0, l.err
	}
	return n, err
}

// imageFacts is what the build cache needs to know of an image.
type imageFacts struct {
	env map[string]string
	// root: its programs run as root, whose home folder is home. Otherwise
	// they run as user, who may not be able to write what root left.
	root bool
	home string
	user string
	// system names the distribution and its version.
	system string
}

// imageOf describes the environment of a container made from image with the
// options of docker run.
func (d *dockerCache) imageOf(ctx context.Context, cli client.APIClient, image, options string) (imageFacts, error) {
	img, err := cli.ImageInspect(ctx, image)
	if err != nil {
		return imageFacts{}, fmt.Errorf("inspect image: %w", err)
	}
	d.mu.Lock()
	f, ok := d.facts[img.ID]
	d.mu.Unlock()
	if !ok {
		f = imageFacts{env: map[string]string{}, home: "/root", root: true}
		if img.Config != nil {
			for _, v := range img.Config.Env {
				if k, v, ok := strings.Cut(v, "="); ok {
					f.env[k] = v
				}
			}
			f.setUser(img.Config.User)
		}
		if h := f.env["HOME"]; path.IsAbs(h) {
			f.home = path.Clean(h)
		}
		if f.system, err = systemOf(ctx, cli, image); err != nil {
			return imageFacts{}, err
		}
		d.mu.Lock()
		if len(d.facts) > 100 {
			clear(d.facts)
		}
		d.facts[img.ID] = f
		d.mu.Unlock()
	}
	args := strings.Fields(strings.ReplaceAll(options, "=", " "))
	for i, a := range args {
		if (a == "--user" || a == "-u") && i+1 < len(args) {
			f.setUser(args[i+1])
		} else if user, ok := strings.CutPrefix(a, "-u"); ok && user != "" {
			f.setUser(user)
		}
	}
	return f, nil
}

func (f *imageFacts) setUser(user string) {
	user, _, _ = strings.Cut(strings.Trim(user, `"'`), ":")
	f.root = user == "" || user == "0" || user == "root"
	if f.user = ""; !f.root {
		f.user = user
	}
}

// systemOf reads the distribution of an image from its os-release.
func systemOf(ctx context.Context, cli client.APIClient, image string) (string, error) {
	c, err := cli.ContainerCreate(ctx, client.ContainerCreateOptions{Config: &dcontainer.Config{Image: image, Entrypoint: []string{"/bin/true"},
		Labels: map[string]string{helperLabel + "-probe": "true"}}, HostConfig: &dcontainer.HostConfig{NetworkMode: "none"}})
	if err != nil {
		return "", fmt.Errorf("look into the image: %w", err)
	}
	defer func() {
		_, _ = cli.ContainerRemove(context.WithoutCancel(ctx), c.ID, client.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	}()
	for _, file := range []string{"/usr/lib/os-release", "/etc/os-release"} {
		res, err := cli.CopyFromContainer(ctx, c.ID, client.CopyFromContainerOptions{SourcePath: file})
		if err != nil {
			continue
		}
		tr := tar.NewReader(res.Content)
		var text []byte
		if h, err := tr.Next(); err == nil && h.Typeflag == tar.TypeReg {
			text, _ = io.ReadAll(io.LimitReader(tr, 64<<10))
		}
		_ = res.Content.Close()
		if name := osRelease(string(text)); name != "" {
			return name, nil
		}
	}
	return "unknown", nil
}

// osRelease is "<ID> <VERSION_ID>" of an os-release file.
func osRelease(text string) string {
	var id, version string
	for _, line := range strings.Split(text, "\n") {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		v = strings.Trim(v, `"'`)
		switch k {
		case "ID":
			id = v
		case "VERSION_ID":
			version = v
		}
	}
	return strings.TrimSpace(id + " " + version)
}
