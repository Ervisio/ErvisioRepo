package kit

import (
	"strconv"
	"strings"
)

// RewriteRefs rewrites the references marker+number of a Markdown body
// ("!12" for a GitLab merge request, "#12"...) to what fn returns for
// the number, when fn knows it. Only plain references are touched: at
// the start of the text or after a space or an opening punctuation, not
// followed by a letter or a digit, and outside code (fenced blocks and
// inline code spans). A reference to another project ("group/p!12") is
// never rewritten.
func RewriteRefs(body, marker string, fn func(n int64) (string, bool)) string {
	if marker == "" || !strings.Contains(body, marker) {
		return body
	}
	return mapLines(body, func(line string) string { return rewriteLine(line, marker, fn) })
}

// ReplaceText applies fn to the text of a Markdown body outside code:
// fenced and indented blocks and inline code spans are left as they are.
// fn receives pieces of single lines.
func ReplaceText(body string, fn func(text string) string) string {
	return mapLines(body, func(line string) string {
		parts := strings.Split(line, "`")
		for i := 0; i < len(parts); i += 2 {
			parts[i] = fn(parts[i])
		}
		return strings.Join(parts, "`")
	})
}

// mapLines applies fn to the lines of body outside fenced and indented
// code blocks.
func mapLines(body string, fn func(line string) string) string {
	var b strings.Builder
	b.Grow(len(body))
	fence := ""
	for line := range strings.Lines(body) {
		trimmed := strings.TrimLeft(line, " ")
		if f := fenceOf(trimmed); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(trimmed, fence):
				fence = ""
			}
			b.WriteString(line)
			continue
		}
		if fence != "" || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			b.WriteString(line)
			continue
		}
		b.WriteString(fn(line))
	}
	return b.String()
}

// fenceOf returns the fence a line opens or closes ("```", "~~~"), or "".
func fenceOf(line string) string {
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(line, f) {
			return f
		}
	}
	return ""
}

func rewriteLine(line, marker string, fn func(int64) (string, bool)) string {
	var b strings.Builder
	inCode := false
	for i := 0; i < len(line); {
		c := line[i]
		if c == '`' {
			inCode = !inCode
			b.WriteByte(c)
			i++
			continue
		}
		if inCode || !strings.HasPrefix(line[i:], marker) || !refStart(line, i) {
			b.WriteByte(c)
			i++
			continue
		}
		j := i + len(marker)
		for j < len(line) && line[j] >= '0' && line[j] <= '9' {
			j++
		}
		if j == i+len(marker) || j-i-len(marker) > 12 || (j < len(line) && wordByte(line[j])) {
			b.WriteByte(c)
			i++
			continue
		}
		n, err := strconv.ParseInt(line[i+len(marker):j], 10, 64)
		repl, ok := "", false
		if err == nil {
			repl, ok = fn(n)
		}
		if !ok {
			b.WriteString(line[i:j])
		} else {
			b.WriteString(repl)
		}
		i = j
	}
	return b.String()
}

// refStart reports whether a reference may start at i: at the start of
// the line or after a space or an opening punctuation.
func refStart(line string, i int) bool {
	if i == 0 {
		return true
	}
	return strings.IndexByte(" \t([{,;:>\"'*_~", line[i-1]) >= 0
}

func wordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c >= 0x80
}
