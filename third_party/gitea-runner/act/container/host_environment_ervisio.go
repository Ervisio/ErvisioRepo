package container

import (
	"os"
	"path/filepath"
	"strings"

	"gitea.com/gitea/runner/act/lookpath"
)

// Ervisio patch (see third_party/gitea-runner/PATCHES.md).

// withGitBash puts the bin directory of Git for Windows in front of a
// Windows PATH when `bash` is missing from it or is WSL's launcher, so
// `shell: bash` steps (composite actions use it a lot) find Git Bash as on
// GitHub's Windows images. The directory holds only bash, sh and git.
func withGitBash(path string) string {
	env := &localEnv{env: map[string]string{"PATH": path, "PATHEXT": os.Getenv("PATHEXT")}}
	if bash, err := lookpath.LookPath2("bash", env); err == nil && !isWSLBash(bash) {
		return path
	}
	dir := gitBashDir(env)
	if dir == "" {
		return path
	}
	return dir + string(filepath.ListSeparator) + path
}

// isWSLBash reports whether bash is the WSL launcher (System32 or the
// WindowsApps alias), which runs scripts inside a Linux distribution.
func isWSLBash(bash string) bool {
	dir := strings.ToLower(filepath.Dir(bash))
	system32 := strings.ToLower(filepath.Join(os.Getenv("SystemRoot"), "System32"))
	return dir == system32 || strings.Contains(dir, `\windowsapps`)
}

// gitBashDir finds the directory of Git for Windows' bash.exe: next to the
// git on PATH first (portable builds such as MinGit have no bash), then the
// usual install locations. Empty when there is none.
func gitBashDir(env *localEnv) string {
	var roots []string
	if git, err := lookpath.LookPath2("git", env); err == nil {
		dir := filepath.Dir(git)
		roots = append(roots, filepath.Dir(dir))
		if strings.EqualFold(filepath.Base(dir), "bin") && strings.EqualFold(filepath.Base(filepath.Dir(dir)), "mingw64") {
			roots = append(roots, filepath.Dir(filepath.Dir(dir)))
		}
	}
	for _, k := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if v := os.Getenv(k); v != "" {
			roots = append(roots, filepath.Join(v, "Git"))
		}
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		roots = append(roots, filepath.Join(v, "Programs", "Git"))
	}
	for _, root := range roots {
		dir := filepath.Join(root, "bin")
		if fi, err := os.Stat(filepath.Join(dir, "bash.exe")); err == nil && !fi.IsDir() {
			return dir
		}
	}
	return ""
}
