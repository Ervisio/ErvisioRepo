package gitbrowse

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// MaxGrepQuery bounds the length of a code search pattern.
const MaxGrepQuery = 256

// GrepMatch is one matching line.
type GrepMatch struct {
	Path string
	Line int
	Text string
	// Before and After are the lines around the match (GrepOptions.Context).
	Before, After []string
}

// GrepResult is the outcome of a code search.
type GrepResult struct {
	Ref     Resolved
	Matches []GrepMatch
	// Truncated: the result limit was reached or the search timed out.
	Truncated bool
}

// GrepOptions refine a code search.
type GrepOptions struct {
	Regexp     bool   // extended regular expression instead of a fixed string
	IgnoreCase bool   //
	Path       string // restrict to this directory or file
	Glob       string // restrict to the paths it matches (see pathGlob)
	Context    int    // lines around each match, at most MaxGrepContext
	Offset     int    // matches to skip
	Limit      int    // 0 = MaxGrepResults
}

// MaxGrepContext bounds the lines around a match.
const MaxGrepContext = 10

// maxGrepContextBlob is the largest file whose context lines are read.
const maxGrepContextBlob = 8 << 20

// maxGrepLine bounds the text of a match.
const maxGrepLine = 500

// Grep searches the text files of ref with git grep, stopping at the result
// limit or at the timeout.
func (s *Service) Grep(ctx context.Context, repo Repo, ref, query string, o GrepOptions) (GrepResult, error) {
	var res GrepResult
	if query == "" || len(query) > MaxGrepQuery || strings.ContainsAny(query, "\n\x00") {
		return res, invalidf("the query must be 1 to %d characters on one line", MaxGrepQuery)
	}
	if o.Path != "" {
		if err := git.ValidateTreePath(o.Path); err != nil {
			return res, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	glob, err := parseGlob(o.Glob)
	if err != nil {
		return res, err
	}
	limit := o.Limit
	if limit <= 0 || limit > s.o.MaxGrepResults {
		limit = s.o.MaxGrepResults
	}
	err = s.read(ctx, repo, func(rp string) error {
		var err error
		if res.Ref, err = s.resolve(ctx, rp, repo, ref); err != nil {
			return err
		}
		args := []string{"-c", "core.quotepath=false", "grep", "-z", "-n", "-I", "--no-color", "--full-name"}
		if o.Regexp {
			args = append(args, "-E")
		} else {
			args = append(args, "-F")
		}
		if o.IgnoreCase {
			args = append(args, "-i")
		}
		args = append(args, "-e", query, res.Ref.Commit, "--")
		args = append(args, glob.pathspecs(o.Path)...)
		gctx, cancel := context.WithTimeout(ctx, s.o.GrepTimeout)
		defer cancel()
		st, err := startStream(gctx, rp, s.o.GrepTimeout, args...)
		if err != nil {
			return fmt.Errorf("git grep: %w", err)
		}
		prefix := res.Ref.Commit + ":"
		br := bufio.NewReaderSize(st, 64<<10)
		skip := max(o.Offset, 0)
		for {
			line, rerr := br.ReadString('\n')
			if m, ok := parseGrepLine(strings.TrimSuffix(line, "\n"), prefix); ok && skip > 0 {
				skip--
			} else if ok {
				if len(res.Matches) == limit {
					res.Truncated = true
					break
				}
				res.Matches = append(res.Matches, m)
			}
			if rerr != nil {
				break
			}
		}
		werr := st.Close()
		switch {
		case res.Truncated:
		case gctx.Err() != nil && ctx.Err() == nil:
			res.Truncated = true // timed out: partial results
		case werr == nil, exitCode(werr) == 1: // 1 = no match
		case exitCode(werr) == 128 && o.Regexp:
			return invalidf("invalid regular expression")
		case errors.Is(werr, context.Canceled):
			return werr
		default:
			return fmt.Errorf("git grep: %w", werr)
		}
		return s.grepContext(ctx, rp, &res, min(o.Context, MaxGrepContext))
	})
	return res, err
}

// grepContext fills the n lines around each match, reading each file once.
func (s *Service) grepContext(ctx context.Context, rp string, res *GrepResult, n int) error {
	if n <= 0 || len(res.Matches) == 0 {
		return nil
	}
	batch, err := s.cat.Get(rp)
	if err != nil {
		return fmt.Errorf("read context: %w", err)
	}
	defer s.cat.Put(batch)
	var lines []string
	last := ""
	for i := range res.Matches {
		m := &res.Matches[i]
		if m.Path != last {
			_, data, err := batch.Object(ctx, res.Ref.Commit+":"+m.Path, maxGrepContextBlob)
			if errors.Is(err, git.ErrObjectTooLarge) {
				data = nil
			} else if err != nil {
				return fmt.Errorf("read context: %w", err)
			}
			lines, last = strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), m.Path
		}
		at := m.Line - 1
		if at < 0 || at >= len(lines) {
			continue
		}
		for _, l := range lines[max(at-n, 0):at] {
			m.Before = append(m.Before, cutGrepLine(strings.TrimSuffix(l, "\r")))
		}
		for _, l := range lines[at+1 : min(at+1+n, len(lines))] {
			m.After = append(m.After, cutGrepLine(strings.TrimSuffix(l, "\r")))
		}
	}
	return nil
}

func cutGrepLine(text string) string {
	if len(text) > maxGrepLine {
		return strings.ToValidUTF8(text[:maxGrepLine], "")
	}
	return text
}

// parseGrepLine parses "<commit>:<path>\0<line>\0<text>".
func parseGrepLine(line, prefix string) (GrepMatch, bool) {
	f := strings.SplitN(line, "\x00", 3)
	if len(f) != 3 || !strings.HasPrefix(f[0], prefix) {
		return GrepMatch{}, false
	}
	n, err := strconv.Atoi(f[1])
	if err != nil {
		return GrepMatch{}, false
	}
	return GrepMatch{Path: strings.TrimPrefix(f[0], prefix), Line: n, Text: cutGrepLine(f[2])}, true
}
