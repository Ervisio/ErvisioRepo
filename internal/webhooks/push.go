package webhooks

import (
	"context"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
)

const (
	// maxPushCommits bounds the commits listed in a push payload; the newest
	// ones are kept.
	maxPushCommits = 20
	// maxPushRefs is the number of refs updated by one push above which the
	// payloads list no commits (a mirror or an import).
	maxPushRefs = 20
	// pushReadTimeout bounds the read of the commits: the event goes out
	// without them rather than late.
	pushReadTimeout = 20 * time.Second
)

// pushCommits reads the commits, the head_commit and the forced flag of a
// push payload. The repository was just pushed to, so it is on local disk;
// when it cannot be read the payload goes out without them.
func (b *builder) pushCommits(u events.RefUpdate) (commits []any, head any, forced bool) {
	h, _ := b.s.history.Load().(History)
	if h == nil {
		return []any{}, nil, false
	}
	ctx, cancel := context.WithTimeout(b.ctx, pushReadTimeout)
	defer cancel()
	p, err := h.Push(ctx, b.gitRepo, u.Ref, u.Old, u.New, maxPushCommits)
	if err != nil {
		b.s.o.Log.InfoContext(b.ctx, "commits of the push unknown", "repo", b.repoID, "ref", u.Ref, "error", err)
		return []any{}, nil, false
	}
	emails := []string{p.Head.Author.Email, p.Head.Committer.Email}
	for _, c := range p.Commits {
		emails = append(emails, c.Author.Email, c.Committer.Email)
	}
	accounts, err := h.Authors(ctx, emails)
	if err != nil {
		b.s.o.Log.InfoContext(b.ctx, "authors of the push unknown", "repo", b.repoID, "error", err)
	}
	commits = make([]any, 0, len(p.Commits))
	for _, c := range p.Commits {
		commits = append(commits, b.commitObj(c, accounts))
	}
	return commits, b.commitObj(p.Head, accounts), p.Forced
}

func (b *builder) commitObj(c gitbrowse.PushCommit, accounts map[string]gitbrowse.Account) obj {
	person := func(p gitbrowse.Person) obj {
		o := obj{"name": p.Name, "email": p.Email, "date": p.Date.UTC().Format(time.RFC3339)}
		if a, ok := accounts[strings.ToLower(strings.TrimSpace(p.Email))]; ok && a.Username != "" && a.Source == "" {
			o["username"] = a.Username
		}
		return o
	}
	list := func(s []string) []string {
		if s == nil {
			return []string{}
		}
		return s
	}
	return obj{"id": c.SHA, "tree_id": c.Tree, "distinct": true, "message": c.Message,
		"timestamp": c.Committer.Date.UTC().Format(time.RFC3339), "url": b.html + "/commit/" + c.SHA,
		"author": person(c.Author), "committer": person(c.Committer),
		"added": list(c.Added), "removed": list(c.Removed), "modified": list(c.Modified)}
}
