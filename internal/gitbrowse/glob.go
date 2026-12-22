package gitbrowse

import (
	"regexp"
	"strings"
)

// maxGlobLen bounds a glob argument.
const maxGlobLen = 1000

// pathGlob is a comma-separated list of path patterns: "*" and "?" stay
// inside a directory, "**" crosses them, "!" excludes, and a pattern without
// a slash matches the last element of the path at any depth.
type pathGlob struct {
	include, exclude []string
}

func parseGlob(s string) (pathGlob, error) {
	var g pathGlob
	if len(s) > maxGlobLen || strings.ContainsAny(s, "\x00\n") {
		return g, invalidf("glob is too long or not on one line")
	}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		p, not := strings.CutPrefix(p, "!")
		p = strings.TrimPrefix(strings.TrimPrefix(p, "./"), "/")
		if p == "" {
			continue
		}
		if strings.HasSuffix(p, "/") {
			p += "**"
		}
		if !strings.Contains(p, "/") {
			p = "**/" + p
		}
		if not {
			g.exclude = append(g.exclude, p)
		} else {
			g.include = append(g.include, p)
		}
	}
	return g, nil
}

func (g pathGlob) empty() bool { return len(g.include)+len(g.exclude) == 0 }

// pathspecs returns the git pathspecs that keep what g matches below dir
// ("" = everywhere).
func (g pathGlob) pathspecs(dir string) []string {
	if g.empty() {
		if dir == "" {
			return nil
		}
		return []string{":(literal)" + dir}
	}
	prefix := ""
	if dir != "" {
		prefix = globEscaper.Replace(dir) + "/"
	}
	var out []string
	for _, p := range g.include {
		out = append(out, ":(glob)"+prefix+p)
	}
	if len(out) == 0 {
		// Only exclusions: they need something to exclude from.
		if dir == "" {
			out = append(out, ":(glob)**")
		} else {
			out = append(out, ":(literal)"+dir)
		}
	}
	for _, p := range g.exclude {
		out = append(out, ":(exclude,glob)"+prefix+p)
	}
	return out
}

// globEscaper makes a path literal inside a glob pathspec.
var globEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)

// matcher returns whether a path (relative to the directory searched)
// matches g.
func (g pathGlob) matcher() func(p string) bool {
	in, ex := globRegexp(g.include), globRegexp(g.exclude)
	return func(p string) bool {
		return (in == nil || in.MatchString(p)) && (ex == nil || !ex.MatchString(p))
	}
}

func globRegexp(patterns []string) *regexp.Regexp {
	if len(patterns) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(`^(?:`)
	for i, p := range patterns {
		if i > 0 {
			b.WriteByte('|')
		}
		for p != "" {
			switch {
			case strings.HasPrefix(p, "**/"):
				b.WriteString(`(?:.*/)?`)
				p = p[3:]
			case strings.HasPrefix(p, "**"):
				b.WriteString(`.*`)
				p = p[2:]
			case p[0] == '*':
				b.WriteString(`[^/]*`)
				p = p[1:]
			case p[0] == '?':
				b.WriteString(`[^/]`)
				p = p[1:]
			default:
				n := strings.IndexAny(p, "*?")
				if n < 0 {
					n = len(p)
				}
				b.WriteString(regexp.QuoteMeta(p[:n]))
				p = p[n:]
			}
		}
	}
	b.WriteString(`)$`)
	return regexp.MustCompile(b.String())
}
