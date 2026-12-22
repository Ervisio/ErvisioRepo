package gitbrowse

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/git"
)

// maxPushFiles bounds the paths listed for one push.
const maxPushFiles = 1000

// PushCommit is a commit of a push with the paths it touches (none for a
// merge commit).
type PushCommit struct {
	Commit
	Tree                     string
	Added, Removed, Modified []string
}

// Push describes one ref update.
type Push struct {
	// Commits are the newest commits the update brought, oldest first.
	Commits []PushCommit
	// Head is the commit the ref points at.
	Head PushCommit
	// Forced: the previous commit is not in the history of the new one.
	Forced bool
}

// Push reads the update of ref from oldOID to newOID (all zeros or empty
// for a new ref) with at most limit commits. A new branch lists what it has
// beyond the default branch, a new tag nothing but its head.
func (s *Service) Push(ctx context.Context, repo Repo, ref, oldOID, newOID string, limit int) (Push, error) {
	created := strings.Trim(oldOID, "0") == ""
	if !isOID(newOID) || (!created && !isOID(oldOID)) {
		return Push{}, invalidf("invalid commit id")
	}
	limit = min(max(limit, 1), MaxLogLimit)
	var p Push
	err := s.read(ctx, repo, func(rp string) error {
		// An annotated tag points at a tag object.
		out, err := run(ctx, rp, readTimeout, "rev-parse", "--verify", "--quiet", newOID+"^{commit}")
		if err != nil {
			return fmt.Errorf("rev-parse: %w", err)
		}
		head := strings.TrimSpace(string(out))
		if !isOID(head) {
			return invalidf("not a commit")
		}
		var revs []string
		switch def := "refs/heads/" + repo.DefaultBranch; {
		case !created:
			revs = []string{head, "^" + oldOID}
			ok, err := git.IsAncestor(ctx, rp, nil, oldOID, head)
			if err != nil {
				return fmt.Errorf("merge-base: %w", err)
			}
			p.Forced = !ok
		case strings.HasPrefix(ref, "refs/tags/"):
		case ref == def || repo.DefaultBranch == "":
			revs = []string{head}
		default:
			revs = []string{head}
			if _, err := run(ctx, rp, readTimeout, "rev-parse", "--verify", "--quiet", def); err == nil {
				revs = append(revs, "^"+def)
			}
		}
		if len(revs) > 0 {
			if p.Commits, err = pushCommits(ctx, rp, limit, revs...); err != nil {
				return err
			}
			slices.Reverse(p.Commits)
		}
		if n := len(p.Commits); n > 0 && p.Commits[n-1].SHA == head {
			p.Head = p.Commits[n-1]
			return nil
		}
		list, err := pushCommits(ctx, rp, 1, head)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return notFoundf("commit %q", head)
		}
		p.Head = list[0]
		return nil
	})
	return p, err
}

// pushCommits lists commits newest first with their trees and paths.
func pushCommits(ctx context.Context, rp string, limit int, revs ...string) ([]PushCommit, error) {
	list, err := commitsOf(ctx, rp, limit, revs...)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	args := append([]string{"log", "-z", "--name-status", "--no-renames", "--format=format:%x1e%H%x1f%T",
		"--max-count=" + strconv.Itoa(limit)}, revs...)
	out, err := run(ctx, rp, readTimeout, append(args, "--")...)
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	files := parsePushFiles(out)
	res := make([]PushCommit, len(list))
	for i, c := range list {
		res[i] = files[c.SHA]
		res[i].Commit = c
	}
	return res, nil
}

// parsePushFiles parses log -z --name-status: a "RS commit US tree" record,
// then a status and a path for each file.
func parsePushFiles(out []byte) map[string]PushCommit {
	res := map[string]PushCommit{}
	var sha string
	var cur PushCommit
	total := 0
	f := bytes.Split(out, []byte{0})
	for i := 0; i < len(f); i++ {
		tok := strings.TrimLeft(string(f[i]), "\n")
		if rec, ok := strings.CutPrefix(tok, "\x1e"); ok {
			if sha != "" {
				res[sha] = cur
			}
			var status string
			sha, rec, _ = strings.Cut(rec, "\x1f")
			// The first status follows the record on a line of its own.
			rec, status, _ = strings.Cut(rec, "\n")
			cur = PushCommit{Tree: rec}
			if tok = status; tok == "" {
				continue
			}
		}
		if tok == "" || i+1 >= len(f) {
			continue
		}
		i++
		if total++; total > maxPushFiles {
			continue
		}
		switch path := string(f[i]); tok[0] {
		case 'A':
			cur.Added = append(cur.Added, path)
		case 'D':
			cur.Removed = append(cur.Removed, path)
		default:
			cur.Modified = append(cur.Modified, path)
		}
	}
	if sha != "" {
		res[sha] = cur
	}
	return res
}
