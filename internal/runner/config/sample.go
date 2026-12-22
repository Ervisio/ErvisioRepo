package config

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

// sampleTemplate is the commented configuration; Render fills the
// @@…@@ placeholders.
const sampleTemplate = `# ervisio-runner configuration.
# Durations use Go syntax: "30s", "10m", "6h".

[server]
# Public URL of ErvisioRepo. Empty uses the URL saved by "register".
url = "@@URL@@"
# Skip TLS certificate verification. Only for self-signed test instances.
insecure_tls = false

[runner]
# Credential written by "register" (mode 0600).
state_file = "@@DIR@@/.runner"
# Jobs run at the same time.
capacity = @@CAPACITY@@
# runs-on labels: "name=docker://image" runs the job in a container,
# "name=host" runs it directly on this machine (requires host.enabled).
labels = [
@@LABELS@@]
# Extra environment of every job. env_file holds KEY=VALUE lines; keys in
# [runner.env] win over the file.
env_file = ""
# Clones of remote actions, kept between jobs.
cache_dir = "@@DIR@@/cache"
# FetchTask long-poll timeout (the server answers within ~30s).
fetch_timeout = "40s"
# Pause after a poll that failed or came back at once (paused runner);
# doubles on errors up to fetch_interval_max.
fetch_interval = "2s"
fetch_interval_max = "30s"
heartbeat_interval = "30s"
# On SIGINT/SIGTERM running jobs get this long to finish, then they are
# cancelled.
shutdown_timeout = "10m"
# Upper bound of a job when the server sends no timeout.
job_timeout = "6h"
# On-demand machines: switch off after this long without jobs ("0s" =
# never). The server starts the machine again through the start URL set
# on the runner page. With an empty command the runner writes
# "poweroff-requested" next to state_file and the root unit installed by
# "install.sh --idle-shutdown 15m" powers the machine off; otherwise the
# command runs as the runner user.
idle_shutdown = "0s"
idle_shutdown_command = []
# Log upload: every log_report_interval, or sooner when log_report_batch_size
# rows are buffered or the oldest row waited log_report_max_latency.
log_report_interval = "5s"
log_report_max_latency = "2s"
log_report_batch_size = 100
state_report_interval = "5s"
# Budget of each final upload attempt when a job ends.
report_close_timeout = "10s"

# [runner.env]
# HTTP_PROXY = "http://proxy.internal:3128"

[log]
level = "info"   # debug | info | warn | error
format = "json"  # json | text

[container]
# Docker daemon; empty uses DOCKER_HOST or the default socket. "-" uses that
# too and keeps its socket out of the job containers.
docker_host = ""
# Network of job containers; empty creates one network per job. "host" is
# refused.
network = ""
# Privileged containers are not supported.
privileged = false
# cgroup limits of each job container ("" / 0 = unlimited). "auto" gives a
# job the whole machine, as on GitHub: no CPU limit and the machine's memory
# less 1 GiB (or an eighth) for the runner and Docker. Fixed values such as
# cpus = "2", memory = "4g" share the machine between parallel jobs, but
# Android (Gradle) and large Rust builds need 8g or more: a job over the
# limit is killed.
cpus = "auto"
memory = "auto"
pids_limit = 4096
# Adds --security-opt=no-new-privileges. Docker's default seccomp profile is
# always kept.
no_new_privileges = true
# Open files limit of each job container, as on GitHub-hosted runners (0 =
# Docker default, a soft limit of 1024).
nofile = 65536
# Pass /dev/kvm to job containers when this machine has it (Android
# emulators, VMs).
kvm = true
# Run the jobs of docker labels in their image plus the system libraries of
# GitHub's hosted Ubuntu images (OpenGL, X11, GTK, Xvfb, build tools). The
# image is built once on this machine; apt-based images only.
extend_image = true
# Take the jobs of GitHub's macOS runners (runs-on: macos-latest, macos-15,
# macos-13, ...) on this Linux machine: they run in a container that builds
# for macOS by default (cargo, maturin, the cc crate, go) and cannot run
# what it builds. Built once on this machine; Linux docker runners only.
macos = true
# Volumes and host paths jobs may mount (glob patterns). Empty allows only
# the job's own workspace volumes.
valid_volumes = []
# Workspace parent directory inside the container.
workdir_parent = "workspace"
force_pull = false
force_rebuild = false

[build_cache]
# Keep the caches of the tools (Cargo, npm, Go, pip, Gradle...) and build
# folders such as Rust's target between the jobs of a repository. Whether a
# repository uses it, for how long and how much is decided on the server.
enabled = true
# Room for the caches of all repositories on this machine, such as "50g".
# Empty uses the limit set on the server, by default a quarter of the disk.
max_size = ""

[host]
# Allow "name=host" labels. Jobs then run unisolated as the runner user.
enabled = @@HOST@@
workdir_parent = "@@DIR@@/host"
`

// DefaultDataDir holds the state file, the action cache and host workspaces.
const DefaultDataDir = "/var/lib/ervisio-runner"

// RenderOptions are the values Render writes into the configuration.
type RenderOptions struct {
	URL      string   // server.url, may be empty
	Labels   []string // runner.labels
	Capacity int      // runner.capacity
	Host     bool     // host.enabled
	DataDir  string   // parent of state_file, cache_dir and host.workdir_parent
	// IdleShutdown is runner.idle_shutdown ("10m"); empty keeps "0s".
	IdleShutdown string
}

// Sample is the commented configuration printed by "generate-config".
// Every value equals the built-in default.
func Sample() string {
	return Render(RenderOptions{Labels: DefaultLabels(), Capacity: DefaultCapacity(), DataDir: DefaultDataDir})
}

// Render returns the commented configuration with o applied; every other
// value is the built-in default.
func Render(o RenderOptions) string {
	var b strings.Builder
	for _, l := range o.Labels {
		fmt.Fprintf(&b, "  %s,\n", strconv.Quote(l))
	}
	idle := o.IdleShutdown
	if idle == "" {
		idle = "0s"
	}
	dir := strings.TrimRight(filepath.ToSlash(o.DataDir), "/")
	if dir == "" {
		dir = DefaultDataDir
	}
	return strings.NewReplacer(
		"@@URL@@", strings.ReplaceAll(o.URL, `"`, ""),
		"@@CAPACITY@@", strconv.Itoa(max(o.Capacity, 1)),
		"@@LABELS@@", b.String(),
		"@@HOST@@", strconv.FormatBool(o.Host),
		"@@DIR@@", strings.ReplaceAll(dir, `"`, ""),
		`idle_shutdown = "0s"`, "idle_shutdown = "+strconv.Quote(idle),
	).Replace(sampleTemplate)
}
