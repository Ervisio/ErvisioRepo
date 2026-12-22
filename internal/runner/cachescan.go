package runner

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/sirupsen/logrus"
)

// The cache of a tool is a mount in the container of the job: its folder and
// the ones above it are there before the first step, and no step can delete or
// move them. A job that does one of these things itself, or looks whether they
// are there, would end differently with a cache than without, so it gets none.

// folderCommands are the commands to which that makes a difference.
var folderCommands = map[string]bool{"rm": true, "rmdir": true, "rimraf": true, "mv": true, "mkdir": true, "ln": true, "cp": true,
	"rsync": true, "clone": true, "test": true, "[": true, "[[": true}

var (
	commandEnd = regexp.MustCompile(`[\n;|&()` + "`" + `]+`)
	variableRe = regexp.MustCompile(`\$(?:([A-Za-z_][A-Za-z0-9_]*)|\{([A-Za-z_][A-Za-z0-9_]*)(?::?-([^}]*))?\})`)
	bracesRe   = regexp.MustCompile(`^(.*?)\{([^{}]*,[^{}]*)\}(.*)$`)
)

// ownFolders returns the absolute paths, or patterns of paths, the scripts of
// a job delete, move, create or look for.
func ownFolders(scripts []string, env map[string]string, home string) []string {
	env = maps.Clone(env)
	env["HOME"] = home
	var out []string
	for _, script := range scripts {
		dir := "" // where it is, when known
		for _, part := range commandEnd.Split(strings.ReplaceAll(script, "\\\n", " "), -1) {
			words := strings.Fields(part)
			for i := range words {
				words[i] = strings.Trim(words[i], `"'`)
			}
			if len(words) > 0 && words[0] == "cd" {
				if dir = home; len(words) > 1 {
					dir = shellPath(words[1], env, home, dir)
				}
				continue
			}
			at := slices.IndexFunc(words, func(w string) bool { return folderCommands[path.Base(w)] })
			if at < 0 {
				continue
			}
			cmd, args := path.Base(words[at]), words[at+1:]
			if cmd == "mkdir" && slices.ContainsFunc(args, func(a string) bool {
				return a == "--parents" || strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "p")
			}) {
				continue
			}
			for i, arg := range args {
				switch {
				case strings.HasPrefix(arg, "-"),
					// Into a folder that has to be there anyway.
					(cmd == "cp" || cmd == "mv" || cmd == "ln") && i == len(args)-1 && strings.HasSuffix(arg, "/"),
					// Of a test only what follows -d, -e and the like.
					(cmd == "test" || cmd[0] == '[') && (i == 0 || len(args[i-1]) != 2 || args[i-1][0] != '-' || strings.Contains("nz", args[i-1][1:])):
					continue
				}
				for _, a := range expandBraces(arg) {
					if p := shellPath(a, env, home, dir); p != "" {
						out = append(out, p)
					}
				}
			}
		}
	}
	return out
}

// shellPath is the absolute path of a word of a script run in dir, "" when it
// cannot be told.
func shellPath(word string, env map[string]string, home, dir string) string {
	if word == "~" || strings.HasPrefix(word, "~/") {
		word = home + word[1:]
	}
	word = variableRe.ReplaceAllStringFunc(word, func(v string) string {
		m := variableRe.FindStringSubmatch(v)
		switch val := env[m[1]+m[2]]; {
		case val != "":
			return val
		case m[3] != "":
			return strings.Replace(m[3], "~", home, 1)
		}
		return v
	})
	switch {
	case strings.ContainsAny(word, "$~"):
		return ""
	case path.IsAbs(word):
		return path.Clean(word)
	case dir != "" && word != "":
		return path.Join(dir, word)
	}
	return ""
}

func expandBraces(word string) []string {
	m := bracesRe.FindStringSubmatch(word)
	if m == nil {
		return []string{word}
	}
	var out []string
	for _, alt := range strings.Split(m[2], ",") {
		out = append(out, expandBraces(m[1]+alt+m[3])...)
	}
	return out
}

// covers reports whether one of the paths is dir or a folder above it that
// belongs to the tools: not the home folder, nor what is above that.
func covers(paths []string, dir, home string) bool {
	for d := dir; d != "/" && d != home && !strings.HasPrefix(home, d+"/"); d = path.Dir(d) {
		if slices.ContainsFunc(paths, func(p string) bool {
			ok, err := path.Match(p, d)
			return p == d || ok && err == nil
		}) {
			return true
		}
	}
	return false
}

// busyWatch passes the log of a job on to hook and remembers whether a program
// found the folder of a cache in use: a script that ownFolders cannot read, in
// the repository or in an action, tried to delete or move it.
type busyWatch struct {
	logrus.Hook
	cache *jobCache
}

func (w busyWatch) Fire(e *logrus.Entry) error {
	if strings.Contains(strings.ToLower(e.Message), "resource busy") &&
		slices.ContainsFunc(w.cache.mounted, func(dir string) bool { return strings.Contains(e.Message, path.Base(dir)) }) {
		w.cache.busy.Store(true)
	}
	return w.Hook.Fire(e) //nolint:wrapcheck // passed through
}
