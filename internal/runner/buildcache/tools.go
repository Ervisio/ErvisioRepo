package buildcache

import (
	"path"
	"strings"
)

// Tool is a download or compile cache a tool keeps in a known folder. Only
// folders that hold no credentials are listed: ~/.cargo/registry but not
// ~/.cargo, ~/.gradle/caches but not ~/.gradle. The repository of Maven is
// left out: "mvn install" puts the modules of the project itself there, and a
// later job would find old ones.
type Tool struct {
	// Name identifies the cache on disk and in the reports: never change it.
	Name string
	// Home is the folder below the home folder of the job, or absolute.
	Home string
	// Env are the variables that move it; with Sub the folder is Sub below
	// their value.
	Env []Var
	// Drop are files and folders inside it (glob patterns) that are not kept:
	// logs, files that may hold credentials, things that go stale.
	Drop []string
	// Merge: what two jobs added at the same time can be joined, since the
	// files are named after their content or version. Otherwise the first job
	// that saves wins.
	Merge bool
}

// Var is a variable that moves a cache.
type Var struct{ Name, Sub string }

// Tools are the caches kept for the jobs in containers.
var Tools = []Tool{
	{Name: "cargo-registry", Home: ".cargo/registry", Env: []Var{{"CARGO_HOME", "registry"}}, Merge: true},
	{Name: "cargo-git", Home: ".cargo/git", Env: []Var{{"CARGO_HOME", "git"}}},
	{Name: "npm", Home: ".npm", Env: []Var{{"npm_config_cache", ""}, {"NPM_CONFIG_CACHE", ""}},
		Drop: []string{"_logs", "_npx", "_update-notifier-last-checked"}, Merge: true},
	{Name: "pnpm", Home: ".local/share/pnpm/store", Env: []Var{{"npm_config_store_dir", ""}, {"NPM_CONFIG_STORE_DIR", ""},
		{"PNPM_HOME", "store"}, {"XDG_DATA_HOME", "pnpm/store"}}, Merge: true},
	// Yarn 1 does not use the home folder of root, and only root has mounts.
	{Name: "yarn", Home: "/usr/local/share/.cache/yarn", Env: []Var{{"YARN_CACHE_FOLDER", ""}, {"XDG_CACHE_HOME", "yarn"}}, Merge: true},
	{Name: "yarn-berry", Home: ".yarn/berry/cache", Env: []Var{{"YARN_GLOBAL_FOLDER", "cache"}}, Merge: true},
	{Name: "bun", Home: ".bun/install/cache", Env: []Var{{"BUN_INSTALL_CACHE_DIR", ""}, {"BUN_INSTALL", "install/cache"}}, Merge: true},
	// The parent of the module cache: "go clean -modcache" deletes the
	// folder itself, which a mount does not allow.
	{Name: "go-mod", Home: "go/pkg", Env: []Var{{"GOMODCACHE", ""}, {"GOPATH", "pkg"}}, Merge: true},
	{Name: "go-build", Home: ".cache/go-build", Env: []Var{{"GOCACHE", ""}}, Merge: true},
	{Name: "pip", Home: ".cache/pip", Env: []Var{{"PIP_CACHE_DIR", ""}}, Merge: true},
	// What uv built from folders of the workspace: it only looks at the time
	// of pyproject.toml to tell whether they changed.
	{Name: "uv", Home: ".cache/uv", Env: []Var{{"UV_CACHE_DIR", ""}}, Drop: []string{"sdists-v*/path", "sdists-v*/editable"}, Merge: true},
	{Name: "gradle", Home: ".gradle/caches", Env: []Var{{"GRADLE_USER_HOME", "caches"}}},
	{Name: "gradle-wrapper", Home: ".gradle/wrapper", Env: []Var{{"GRADLE_USER_HOME", "wrapper"}}, Merge: true},
	{Name: "ccache", Home: ".cache/ccache", Env: []Var{{"CCACHE_DIR", ""}}, Drop: []string{"ccache.conf"}, Merge: true},
	{Name: "sccache", Home: ".cache/sccache", Env: []Var{{"SCCACHE_DIR", ""}}, Merge: true},
	{Name: "cargo-xwin", Home: ".cache/cargo-xwin", Env: []Var{{"XWIN_CACHE_DIR", ""}}, Merge: true},
}

// ToolByName returns a tool of the table.
func ToolByName(name string) (Tool, bool) {
	for _, t := range Tools {
		if t.Name == name {
			return t, true
		}
	}
	return Tool{}, false
}

// Path is the absolute folder of the cache in a container with the
// variables env and the home folder home, "" when it cannot be told or must
// be left alone: a value with an expression, a relative path, a folder
// inside the workspace.
func (t Tool) Path(env map[string]string, home, workspace string) string {
	p := t.Home
	if !path.IsAbs(p) {
		p = path.Join(home, p)
	}
	if rest, ok := strings.CutPrefix(t.Home, ".cache/"); ok && env["XDG_CACHE_HOME"] != "" {
		p = path.Join(env["XDG_CACHE_HOME"], rest)
		if strings.Contains(env["XDG_CACHE_HOME"], "${{") {
			return ""
		}
	}
	for _, v := range t.Env {
		val := env[v.Name]
		if val == "" {
			continue
		}
		if strings.Contains(val, "${{") || !path.IsAbs(val) {
			return ""
		}
		p = path.Join(val, v.Sub)
		break
	}
	if !path.IsAbs(p) || p == "/" || strings.ContainsAny(p, ":,") || inside(workspace, p) || inside(p, workspace) || inside(p, home) {
		return ""
	}
	return p
}

// inside reports whether p is dir or below it.
func inside(dir, p string) bool {
	return dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/"))
}
