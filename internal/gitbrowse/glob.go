package gitbrowse

import (
	"regexp"
	"strings"
)

// Limits of a glob argument.
const (
	maxGlobLen      = 1000
	maxGlobPatterns = 100
)

// pathGlob is a comma-separated list of path patterns: "*" and "?" stay
// inside a directory, "**" crosses them, "{a,b}" is either, "!" excludes, and
// a pattern without a slash matches the last element of the path at any
// depth. A pattern that matches a directory stands for what it contains.
type pathGlob struct {
	include, exclude []string
}

func parseGlob(s string) (pathGlob, error) {
	var g pathGlob
	if len(s) > maxGlobLen || strings.ContainsAny(s, "\x00\n") {
		return g, invalidf("glob is too long or not on one line")
	}
	for _, p := range splitGlob(s) {
		p, not := strings.CutPrefix(strings.TrimSpace(p), "!")
		list, ok := expandBraces(p, maxGlobPatterns-len(g.include)-len(g.exclude))
		if !ok {
			return g, invalidf("the glob has more than %d patterns", maxGlobPatterns)
		}
		for _, p := range list {
			p = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(p), "./"), "/")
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
	}
	return g, nil
}

// splitGlob splits s at the commas outside braces.
func splitGlob(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := range len(s) {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth = max(depth-1, 0)
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// expandBraces returns the patterns "{a,b}" stands for; false when they are
// more than limit. Braces without a pair stay as they are.
func expandBraces(p string, limit int) ([]string, bool) {
	from := strings.IndexByte(p, '{')
	depth, to := 0, -1
	for i := max(from, 0); from >= 0 && i < len(p) && to < 0; i++ {
		switch p[i] {
		case '{':
			depth++
		case '}':
			if depth--; depth == 0 {
				to = i
			}
		}
	}
	if to < 0 {
		return []string{p}, limit > 0
	}
	var out []string
	for _, choice := range splitGlob(p[from+1 : to]) {
		list, ok := expandBraces(p[:from]+choice+p[to+1:], limit-len(out))
		if !ok {
			return nil, false
		}
		out = append(out, list...)
	}
	return out, true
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
	add := func(magic string, patterns []string) {
		for _, p := range patterns {
			p = magic + prefix + globLiteral.Replace(p)
			out = append(out, p)
			if !strings.HasSuffix(p, "**") {
				out = append(out, p+"/**") // what a directory contains
			}
		}
	}
	add(":(glob)", g.include)
	if len(out) == 0 {
		// Only exclusions: they need something to exclude from.
		if dir == "" {
			out = append(out, ":(glob)**")
		} else {
			out = append(out, ":(literal)"+dir)
		}
	}
	add(":(exclude,glob)", g.exclude)
	return out
}

// globEscaper makes a path literal inside a glob pathspec, globLiteral the
// characters of a pattern that are special to git but not to pathGlob.
var (
	globEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`)
	globLiteral = strings.NewReplacer(`\`, `\\`, "[", `\[`)
)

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
	b.WriteString(`)(?:/.*)?$`)
	return regexp.MustCompile(b.String())
}
