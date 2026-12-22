package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// search_code without a repository: the same search on every repository the
// connection covers, a few at a time and for a bounded time. What is left is
// for the next page.

const (
	searchAllTime    = 25 * time.Second
	searchAllWorkers = 3
	// searchAllRepos bounds the repositories of one call, searchAllPerRepo
	// the matches of each.
	searchAllRepos   = 300
	searchAllPerRepo = 20
	// searchAllWait is how long a search waits for its turn.
	searchAllWait = 15 * time.Second
)

// searchSlots bounds the searches of this kind at work on the server: each
// one reads every repository of somebody.
var searchSlots = make(chan struct{}, 2)

// joinOwner keeps accepting the repository in two arguments (owner and
// repo): with a repo, owner is not the filter.
func joinOwner(a args) {
	repo := a.str("repo")
	if owner := a.str("owner"); owner != "" && repo != "" {
		if !strings.Contains(repo, "/") {
			a["repo"] = owner + "/" + repo
		}
		delete(a, "owner")
	}
}

type repoMatches struct {
	repo string
	res  codeMatches
	err  error
	done bool
}

// searchAll searches the repositories from skip on with q, for at most limit
// matches.
func (c *call) searchAll(only string, q url.Values, limit, skip int) (any, error) {
	repos, more, err := c.coveredRepos(only, skip, searchAllRepos)
	if err != nil {
		return nil, err
	}
	if len(repos) == 0 {
		return nil, errors.New("404 Not Found: the connection covers no such repository")
	}
	select {
	case searchSlots <- struct{}{}:
		defer func() { <-searchSlots }()
	case <-time.After(searchAllWait):
		return nil, errors.New("503 Service Unavailable: other searches in all repositories are running: try again, or give repo")
	case <-c.ctx.Done():
		return nil, errors.New("the request was cancelled")
	}
	q.Set("limit", strconv.Itoa(min(limit, searchAllPerRepo)))
	ctx, cancel := context.WithTimeout(c.ctx, searchAllTime)
	defer cancel()
	out := make([]repoMatches, len(repos))
	var mu sync.Mutex
	next, found := 0, 0
	var wg sync.WaitGroup
	for range searchAllWorkers {
		wg.Go(func() {
			for {
				mu.Lock()
				i := next
				if i >= len(repos) || found >= limit || ctx.Err() != nil {
					mu.Unlock()
					return
				}
				next++
				mu.Unlock()
				one := *c // the calls keep state
				one.ctx = ctx
				owner, name, _ := strings.Cut(repos[i], "/")
				m := repoMatches{repo: repos[i]}
				m.err = one.get(path("repos", owner, name, "search", "code"), q, &m.res)
				m.done = ctx.Err() == nil
				mu.Lock()
				out[i] = m
				found += len(m.res.Matches)
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	// Whole repositories only, in order: the next page starts at the first
	// one that was not searched to the end.
	var b strings.Builder
	shown, searched := 0, 0
	var failed []string
	for _, m := range out {
		if !m.done || b.Len() > pageBytes || shown >= limit {
			break
		}
		searched++
		if m.err != nil {
			if !strings.HasPrefix(m.err.Error(), "404") { // empty, or without this ref
				failed = append(failed, m.repo)
			}
			continue
		}
		if len(m.res.Matches) == 0 {
			continue
		}
		text, n := matchText(m.res.Matches, pageBytes)
		shown += n
		fmt.Fprintf(&b, "== %s\n%s", m.repo, text)
		if n < len(m.res.Matches) || m.res.Truncated {
			fmt.Fprintf(&b, "(more matches: search_code repo=%s)\n", m.repo)
		}
		b.WriteByte('\n')
	}
	h := (&header{}).line("repositories searched: %d", searched).line("matches: %d", shown)
	if searched < len(repos) || more {
		if searched == 0 {
			return nil, fmt.Errorf("the search in %s took too long: search it alone with repo, path or glob", repos[0])
		}
		h.line("next: offset=%d (more repositories)", skip+searched)
	}
	if len(failed) > 0 {
		h.line("not searched (being prepared, or an invalid query): %s", strings.Join(failed[:min(len(failed), 20)], ", "))
	}
	o := &output{}
	o.text(h.String())
	o.text(b.String())
	return o, nil
}

// coveredRepos lists the repositories of the user the connection covers,
// from skip on, at most limit; more says whether others follow.
func (c *call) coveredRepos(owner string, skip, limit int) (names []string, more bool, err error) {
	seen := 0
	for page := int64(1); ; page++ {
		pg := paging{page: page, perPage: maxPerPage}
		r, err := c.do(http.MethodGet, "/user/repos", pg.offsetQuery(nil), nil)
		if err != nil {
			return nil, false, err
		}
		list, err := items(r, "")
		if err != nil {
			return nil, false, err
		}
		last := len(list) < maxPerPage
		for _, e := range c.coverFilter(list, repoOfFullName) {
			full := s(asMap(e), "fullName")
			if o, _, _ := strings.Cut(full, "/"); owner != "" && !strings.EqualFold(o, owner) {
				continue
			}
			if seen++; seen <= skip {
				continue
			}
			if len(names) == limit {
				return names, true, nil
			}
			names = append(names, full)
		}
		if last {
			return names, false, nil
		}
	}
}
