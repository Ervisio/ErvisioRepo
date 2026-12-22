// Package config loads the ervisio-runner configuration from a TOML file.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

// DefaultPath is where the packaged runner looks for its configuration.
const DefaultPath = "/etc/ervisio-runner/config.toml"

// DefaultStateFile holds the runner credential written by "register".
const DefaultStateFile = "/var/lib/ervisio-runner/.runner"

// Config is the full runner configuration.
type Config struct {
	Server    Server    `toml:"server"`
	Runner    Runner    `toml:"runner"`
	Log       Log       `toml:"log"`
	Container Container `toml:"container"`
	Host      Host      `toml:"host"`
	// BuildCache keeps caches and build folders between jobs.
	BuildCache BuildCache `toml:"build_cache"`

	// LabelsSet is true when the file sets runner.labels; otherwise the
	// daemon declares the labels saved by "register".
	LabelsSet bool `toml:"-"`
}

// Server describes how the runner reaches ErvisioRepo.
type Server struct {
	// URL is the public URL of the server; empty means the URL stored by
	// "register" in the state file.
	URL string `toml:"url"`
	// InsecureTLS skips TLS certificate verification (self-signed test
	// instances only).
	InsecureTLS bool `toml:"insecure_tls"`
}

// Runner holds the scheduling and reporting knobs.
type Runner struct {
	StateFile string `toml:"state_file"`
	// Capacity is the number of jobs run concurrently.
	Capacity int `toml:"capacity"`
	// Labels map runs-on names to an execution backend:
	// "name=docker://image" or "name=host".
	Labels  []string          `toml:"labels"`
	Env     map[string]string `toml:"env"`
	EnvFile string            `toml:"env_file"`

	FetchTimeout      Duration `toml:"fetch_timeout"`
	FetchInterval     Duration `toml:"fetch_interval"`
	FetchIntervalMax  Duration `toml:"fetch_interval_max"`
	HeartbeatInterval Duration `toml:"heartbeat_interval"`
	ShutdownTimeout   Duration `toml:"shutdown_timeout"`
	// JobTimeout caps a job when the task carries no timeout.
	JobTimeout Duration `toml:"job_timeout"`
	// IdleShutdown switches the machine off after this long without jobs
	// (0 = never). For on-demand runners the server starts again when a
	// job needs them. IdleShutdownCommand does it; when empty the daemon
	// writes PoweroffRequestFile next to the state file for the root unit
	// installed by install.sh --idle-shutdown.
	IdleShutdown        Duration `toml:"idle_shutdown"`
	IdleShutdownCommand []string `toml:"idle_shutdown_command"`
	// CacheDir keeps the clones of remote actions between jobs.
	CacheDir string `toml:"cache_dir"`

	LogReportInterval   Duration `toml:"log_report_interval"`
	LogReportMaxLatency Duration `toml:"log_report_max_latency"`
	LogReportBatchSize  int      `toml:"log_report_batch_size"`
	StateReportInterval Duration `toml:"state_report_interval"`
	ReportCloseTimeout  Duration `toml:"report_close_timeout"`
}

// Log configures the daemon log on stderr.
type Log struct {
	Level  string `toml:"level"`  // debug | info | warn | error
	Format string `toml:"format"` // json | text
}

// Container configures the docker backend.
type Container struct {
	// DockerHost overrides DOCKER_HOST, e.g. "unix:///var/run/docker.sock".
	// "-" keeps the socket of Docker out of the job containers.
	DockerHost string `toml:"docker_host"`
	// Network is the docker network of job containers; empty creates a
	// dedicated network per job.
	Network    string `toml:"network"`
	Privileged bool   `toml:"privileged"`
	// CPUs, Memory and PidsLimit are the cgroup limits of the job
	// container ("" or 0 = unlimited). "auto" (the default) gives a job the
	// whole machine as GitHub does: no CPU limit, and the memory of the
	// machine less a reserve for the runner and Docker (see autoMemory).
	CPUs            string `toml:"cpus"`
	Memory          string `toml:"memory"`
	PidsLimit       int64  `toml:"pids_limit"`
	NoNewPrivileges bool   `toml:"no_new_privileges"`
	// NoFile is the open files limit (soft and hard) of the job container,
	// 65536 as on GitHub-hosted runners; 0 keeps the Docker default (a soft
	// limit of 1024 since Docker 25, too low for linkers such as zig).
	NoFile int64 `toml:"nofile"`
	// KVM passes /dev/kvm to job containers when this machine has it and
	// Docker runs here (Android emulators and VMs need it).
	KVM bool `toml:"kvm"`
	// ExtendImage runs jobs of docker labels in their image plus the
	// system libraries of GitHub's hosted Ubuntu images (OpenGL, X11, GTK,
	// a virtual display, build tools), built once on this machine.
	ExtendImage bool `toml:"extend_image"`
	// MacOS declares GitHub's macOS runner names on a Linux docker runner
	// and runs their jobs in a container that builds for macOS (see
	// internal/runner/macos.go).
	MacOS bool `toml:"macos"`
	// ValidVolumes are the volumes and bind mounts jobs may mount
	// (glob patterns).
	ValidVolumes  []string `toml:"valid_volumes"`
	WorkdirParent string   `toml:"workdir_parent"`
	ForcePull     bool     `toml:"force_pull"`
	ForceRebuild  bool     `toml:"force_rebuild"`
}

// Host configures the host (self-hosted) backend.
type Host struct {
	// Enabled allows "name=host" labels: jobs then run directly on this
	// machine without isolation.
	Enabled       bool   `toml:"enabled"`
	WorkdirParent string `toml:"workdir_parent"`
}

// BuildCache configures what the runner keeps of one job for the next of the
// same repository. The rules (who may use it, for how long, how much) come
// from the server.
type BuildCache struct {
	Enabled bool `toml:"enabled"`
	// MaxSize bounds the caches of all repositories on this machine, as a
	// docker size ("50g"); empty uses the limit set on the server.
	MaxSize string `toml:"max_size"`
}

// MaxBytes is MaxSize in bytes, 0 when the server decides.
func (b BuildCache) MaxBytes() int64 {
	size := strings.ToLower(strings.TrimSpace(b.MaxSize))
	if size == "" {
		return 0
	}
	shift := 0
	switch size[len(size)-1] {
	case 'k':
		shift = 10
	case 'm':
		shift = 20
	case 'g':
		shift = 30
	}
	n, err := strconv.ParseInt(strings.TrimRight(size, "bkmg"), 10, 64)
	if err != nil || n > math.MaxInt64>>shift {
		return 0
	}
	return n << shift
}

// PoweroffRequestFile is written next to the state file when the idle
// runner asks a privileged unit to switch the machine off.
const PoweroffRequestFile = "poweroff-requested"

// Default returns the configuration used for missing keys.
func Default() Config {
	return Config{
		Runner: Runner{
			StateFile:           DefaultStateFile,
			Capacity:            DefaultCapacity(),
			Labels:              DefaultLabels(),
			FetchTimeout:        Duration(40 * time.Second),
			FetchInterval:       Duration(2 * time.Second),
			FetchIntervalMax:    Duration(30 * time.Second),
			HeartbeatInterval:   Duration(30 * time.Second),
			ShutdownTimeout:     Duration(10 * time.Minute),
			JobTimeout:          Duration(6 * time.Hour),
			CacheDir:            "/var/lib/ervisio-runner/cache",
			LogReportInterval:   Duration(5 * time.Second),
			LogReportMaxLatency: Duration(2 * time.Second),
			LogReportBatchSize:  100,
			StateReportInterval: Duration(5 * time.Second),
			ReportCloseTimeout:  Duration(10 * time.Second),
		},
		Log: Log{Level: "info", Format: "json"},
		Container: Container{
			CPUs:            Auto,
			Memory:          Auto,
			PidsLimit:       4096,
			NoNewPrivileges: true,
			NoFile:          DefaultNoFile,
			KVM:             true,
			ExtendImage:     true,
			MacOS:           true,
			WorkdirParent:   "workspace",
		},
		Host:       Host{WorkdirParent: "/var/lib/ervisio-runner/host"},
		BuildCache: BuildCache{Enabled: true},
	}
}

// Load reads and validates the file at path. A missing file at the
// default path yields the defaults, so "daemon" works right after
// "register".
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && path == DefaultPath {
			data = nil
		} else {
			return nil, fmt.Errorf("read config: %w", err)
		}
	}
	cfg, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

// Parse decodes TOML strictly (unknown keys are errors), reads env_file
// and validates. All problems found are reported together.
func Parse(data []byte) (*Config, error) {
	cfg := Default()
	md, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&cfg)
	if err != nil {
		return nil, fmt.Errorf("parse toml: %w", err)
	}
	cfg.LabelsSet = md.IsDefined("runner", "labels")
	var errs []error
	for _, key := range md.Undecoded() {
		errs = append(errs, fmt.Errorf("%s: unknown key", key.String()))
	}
	if cfg.Runner.EnvFile != "" {
		env, err := readEnvFile(cfg.Runner.EnvFile)
		if err != nil {
			errs = append(errs, fmt.Errorf("runner.env_file: %w", err))
		}
		if cfg.Runner.Env == nil {
			cfg.Runner.Env = map[string]string{}
		}
		for k, v := range env {
			if _, ok := cfg.Runner.Env[k]; !ok {
				cfg.Runner.Env[k] = v
			}
		}
	}
	errs = append(errs, cfg.validate()...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &cfg, nil
}

var (
	cpusRe   = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	memoryRe = regexp.MustCompile(`^[0-9]+[bkmgBKMG]?$`)
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// networkRe accepts docker network names; "host" is refused below.
	networkRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
)

func (c *Config) validate() []error {
	var errs []error
	add := func(path, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", path, fmt.Sprintf(format, args...)))
	}
	if c.Server.URL != "" {
		if err := CheckURL(c.Server.URL); err != nil {
			add("server.url", "%v", err)
		}
	}
	if c.Runner.StateFile == "" {
		add("runner.state_file", "must not be empty")
	}
	if c.Runner.Capacity < 1 || c.Runner.Capacity > 64 {
		add("runner.capacity", "must be between 1 and 64")
	}
	if len(c.Runner.Labels) == 0 {
		add("runner.labels", "at least one label is required")
	}
	if _, err := c.CheckLabels(c.Runner.Labels); err != nil {
		add("runner.labels", "%v", err)
	}
	for k := range c.Runner.Env {
		if !envKeyRe.MatchString(k) {
			add("runner.env", "invalid variable name %q", k)
		}
	}
	for path, d := range map[string]Duration{
		"runner.fetch_timeout":          c.Runner.FetchTimeout,
		"runner.fetch_interval":         c.Runner.FetchInterval,
		"runner.fetch_interval_max":     c.Runner.FetchIntervalMax,
		"runner.heartbeat_interval":     c.Runner.HeartbeatInterval,
		"runner.shutdown_timeout":       c.Runner.ShutdownTimeout,
		"runner.job_timeout":            c.Runner.JobTimeout,
		"runner.log_report_interval":    c.Runner.LogReportInterval,
		"runner.log_report_max_latency": c.Runner.LogReportMaxLatency,
		"runner.state_report_interval":  c.Runner.StateReportInterval,
		"runner.report_close_timeout":   c.Runner.ReportCloseTimeout,
	} {
		if d <= 0 {
			add(path, "must be a positive duration")
		}
	}
	if c.Runner.IdleShutdown < 0 || (c.Runner.IdleShutdown > 0 && c.Runner.IdleShutdown.D() < time.Minute) {
		add("runner.idle_shutdown", "must be 0 (never) or at least 1m")
	}
	if c.Runner.FetchIntervalMax < c.Runner.FetchInterval {
		add("runner.fetch_interval_max", "must not be lower than fetch_interval")
	}
	if c.Runner.LogReportBatchSize < 1 {
		add("runner.log_report_batch_size", "must be at least 1")
	}
	if c.Runner.CacheDir == "" {
		add("runner.cache_dir", "must not be empty")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		add("log.level", "must be one of debug, info, warn, error")
	}
	if c.Log.Format != "json" && c.Log.Format != "text" {
		add("log.format", "must be json or text")
	}
	if c.Container.CPUs != "" && c.Container.CPUs != Auto && !cpusRe.MatchString(c.Container.CPUs) {
		add("container.cpus", "must be \"auto\" or a decimal number such as \"2\" or \"1.5\"")
	}
	if c.Container.Memory != "" && c.Container.Memory != Auto && !memoryRe.MatchString(c.Container.Memory) {
		add("container.memory", "must be \"auto\" or a docker size such as \"4g\" or \"512m\"")
	}
	if c.Container.PidsLimit < 0 {
		add("container.pids_limit", "must be 0 (unlimited) or positive")
	}
	if c.Container.NoFile < 0 || c.Container.NoFile > maxNoFile {
		add("container.nofile", "must be between 0 (Docker default) and %d", maxNoFile)
	}
	if n := c.Container.Network; n != "" {
		if !networkRe.MatchString(n) {
			add("container.network", "invalid network name %q", n)
		} else if n == "host" {
			add("container.network", "the host network is not allowed")
		}
	}
	if c.Container.Privileged {
		add("container.privileged", "privileged job containers are not supported")
	}
	wp := strings.Trim(c.Container.WorkdirParent, "/")
	if wp == "" || strings.Contains(wp, "..") {
		add("container.workdir_parent", "must be a non-empty path without \"..\"")
	}
	if m := c.BuildCache.MaxSize; m != "" && !memoryRe.MatchString(m) {
		add("build_cache.max_size", "must be empty or a size such as \"50g\"")
	}
	if c.Host.Enabled && c.Host.WorkdirParent == "" {
		add("host.workdir_parent", "must not be empty when the host backend is enabled")
	}
	return errs
}

// CheckLabels parses list and refuses host labels unless the host
// backend is enabled.
func (c *Config) CheckLabels(list []string) (Labels, error) {
	ls, err := ParseLabels(list)
	if err != nil {
		return nil, err
	}
	if !c.Host.Enabled {
		for _, l := range ls {
			if l.Scheme == SchemeHost {
				return nil, fmt.Errorf("label %q uses the host backend, set host.enabled = true to allow it", l.Name)
			}
		}
	}
	return ls, nil
}

// CheckURL validates a server URL.
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("must be an absolute http(s) URL")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must not contain a query or a fragment")
	}
	return nil
}

// DockerOptions renders the cgroup limits and security options as the
// "docker run" flags act merges into the job container. hostMemory is the
// memory of this machine in bytes (0 when unknown), for memory = "auto".
func (c Container) DockerOptions(hostMemory int64) string {
	var parts []string
	if c.CPUs != "" && c.CPUs != "0" && c.CPUs != Auto {
		parts = append(parts, "--cpus="+c.CPUs)
	}
	memory := c.Memory
	if memory == Auto {
		memory = ""
		if c.localDocker() {
			memory = autoMemory(hostMemory)
		}
	}
	if memory != "" && memory != "0" {
		parts = append(parts, "--memory="+memory)
	}
	if c.PidsLimit > 0 {
		parts = append(parts, "--pids-limit="+strconv.FormatInt(c.PidsLimit, 10))
	}
	if c.NoNewPrivileges {
		parts = append(parts, "--security-opt=no-new-privileges")
	}
	if c.NoFile > 0 {
		n := strconv.FormatInt(c.NoFile, 10)
		parts = append(parts, "--ulimit=nofile="+n+":"+n)
	}
	if c.PassesKVM() {
		parts = append(parts, "--device="+kvmDevice)
	}
	return strings.Join(parts, " ")
}

// Auto is the cpus and memory value that sizes a job to the machine.
const Auto = "auto"

// autoMemory is the memory limit of a job on a machine with total bytes:
// all of it less 1 GiB or an eighth, whichever is more, so that a job over
// it is killed before the runner or Docker. Empty (no limit) when unknown.
func autoMemory(total int64) string {
	limit := total - max(1<<30, total/8)
	if limit < 512<<20 {
		return ""
	}
	return strconv.FormatInt(limit, 10)
}

const (
	// DefaultNoFile is the open files limit of job containers.
	DefaultNoFile = 65536
	maxNoFile     = 1 << 20
	kvmDevice     = "/dev/kvm"
)

// PassesKVM reports whether job containers get /dev/kvm: kvm is on, Docker
// runs on this machine and the machine has the device.
func (c Container) PassesKVM() bool { return c.KVM && c.localDocker() && hasKVM() }

// Host is the Docker daemon to use, "" for DOCKER_HOST or the default socket.
func (c Container) Host() string {
	switch {
	case strings.HasPrefix(c.DockerHost, "/"):
		return "unix://" + c.DockerHost
	case strings.Contains(c.DockerHost, "://"):
		return c.DockerHost
	}
	return ""
}

// Socket is the socket of Docker mounted in the job containers: "-" for none,
// "" for the default one.
func (c Container) Socket() string {
	if c.DockerHost != "" {
		return c.DockerHost
	}
	if h := os.Getenv("DOCKER_HOST"); strings.HasPrefix(h, "unix://") {
		return h
	}
	return ""
}

// localDocker reports whether the Docker daemon runs on this machine, so
// its devices are this machine's.
func (c Container) localDocker() bool {
	h := c.Host()
	if h == "" {
		h = os.Getenv("DOCKER_HOST")
	}
	return h == "" || strings.HasPrefix(h, "unix://")
}

// hasKVM reports whether this machine has the KVM device.
var hasKVM = func() bool {
	fi, err := os.Stat(kvmDevice)
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// readEnvFile reads KEY=VALUE lines; blank lines and "#" comments are
// skipped, an optional "export " prefix and surrounding quotes are removed.
func readEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open: %w", err)
	}
	defer func() { _ = f.Close() }()
	env := map[string]string{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		k = strings.TrimSpace(k)
		if !ok || !envKeyRe.MatchString(k) {
			return nil, fmt.Errorf("line %d: expected KEY=VALUE", n)
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		env[k] = v
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	return env, nil
}

// Duration is a time.Duration written as "30s", "10m" or "6h".
type Duration time.Duration

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(strings.TrimSpace(string(b)))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", b, err)
	}
	*d = Duration(v)
	return nil
}

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) {
	return []byte(time.Duration(d).String()), nil
}

// D returns the value as a time.Duration.
func (d Duration) D() time.Duration { return time.Duration(d) }
