package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

// Prewarm starts background hydrations (satisfied by *gittier.Prewarmer).
type Prewarm interface {
	Prewarm(ctx context.Context, id uuid.UUID) (state string, started bool, err error)
}

// Limits of the refs state endpoints.
const (
	maxRefsStateRepos = 200
	refsPingInterval  = 25 * time.Second
	// refsAccessTTL is how long a stream trusts a read permission it
	// checked before sending an event of that repository.
	refsAccessTTL = time.Minute
)

// refsStateResponse is answered by problemResponse and movedResponse.
type refsStateResponse interface {
	v1gen.GetRefsStateResponseObject
	v1gen.QueryRefsStatesResponseObject
	v1gen.PrewarmRepoResponseObject
}

var (
	_ refsStateResponse = problemResponse{}
	_ refsStateResponse = movedResponse{}
)

func (p problemResponse) VisitGetRefsStateResponse(w http.ResponseWriter) error { return p.write(w) }
func (p problemResponse) VisitQueryRefsStatesResponse(w http.ResponseWriter) error {
	return p.write(w)
}
func (p problemResponse) VisitPrewarmRepoResponse(w http.ResponseWriter) error { return p.write(w) }
func (m movedResponse) VisitGetRefsStateResponse(w http.ResponseWriter) error  { return m.write(w) }
func (m movedResponse) VisitQueryRefsStatesResponse(w http.ResponseWriter) error {
	return m.write(w)
}
func (m movedResponse) VisitPrewarmRepoResponse(w http.ResponseWriter) error { return m.write(w) }

func refsStateFail(err error, method, suffix string) (refsStateResponse, error) {
	r, err := reposFail(err, method, suffix)
	if err != nil {
		return nil, err
	}
	return r.(refsStateResponse), nil //nolint:forcetypeassert // reposFail answers problemResponse or movedResponse
}

// refsETag identifies the refs state of one repository: a repository
// created again under the same name starts a new sequence.
func refsETag(r repos.Repo) string {
	return `"` + r.ID.String() + "." + strconv.FormatInt(r.RefsSeq, 10) + `"`
}

// etagMatches implements the If-None-Match comparison (weak, list or *).
func etagMatches(header, etag string) bool {
	for t := range strings.SplitSeq(header, ",") {
		t = strings.TrimPrefix(strings.TrimSpace(t), "W/")
		if t == "*" || t == etag {
			return true
		}
	}
	return false
}

func (s *v1Server) GetRefsState(ctx context.Context, req v1gen.GetRefsStateRequestObject) (v1gen.GetRefsStateResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	repo, err := s.repos.Get(ctx, principal(ctx), req.Owner, req.Name)
	if err != nil {
		return refsStateFail(err, http.MethodGet, "/refs-state")
	}
	etag := refsETag(repo)
	if h := req.Params.IfNoneMatch; h != nil && etagMatches(*h, etag) {
		return v1gen.GetRefsState304Response{Headers: v1gen.GetRefsState304ResponseHeaders{ETag: etag}}, nil
	}
	noCache := "no-cache"
	return v1gen.GetRefsState200JSONResponse{
		Body:    v1gen.RefsState{Seq: repo.RefsSeq, UpdatedAt: repo.RefsUpdatedAt},
		Headers: v1gen.GetRefsState200ResponseHeaders{ETag: etag, CacheControl: &noCache},
	}, nil
}

func (s *v1Server) QueryRefsStates(ctx context.Context, req v1gen.QueryRefsStatesRequestObject) (v1gen.QueryRefsStatesResponseObject, error) {
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	if req.Body == nil || len(req.Body.Repos) == 0 || len(req.Body.Repos) > maxRefsStateRepos {
		return badRequest("repos must list 1 to " + strconv.Itoa(maxRefsStateRepos) + " repositories"), nil
	}
	p := principal(ctx)
	out := v1gen.RefsStateList{Repos: make([]v1gen.RefsStateEntry, 0, len(req.Body.Repos))}
	for _, q := range req.Body.Repos {
		e := v1gen.RefsStateEntry{Owner: q.Owner, Name: q.Name}
		repo, err := s.repos.Get(ctx, p, q.Owner, q.Name)
		var mv *repos.MovedError
		var ve *repos.ValidationError
		switch {
		case err == nil:
			e.Seq, e.UpdatedAt = &repo.RefsSeq, &repo.RefsUpdatedAt
		case errors.As(err, &mv):
			code, to := v1gen.RefsStateEntryErrorMoved, mv.Owner+"/"+mv.Name
			e.Error, e.MovedTo = &code, &to
		case errors.Is(err, repos.ErrNotFound), errors.Is(err, repos.ErrForbidden), errors.As(err, &ve):
			code := v1gen.RefsStateEntryErrorNotFound
			e.Error = &code
		default:
			return nil, err
		}
		out.Repos = append(out.Repos, e)
	}
	return v1gen.QueryRefsStates200JSONResponse(out), nil
}

func (s *v1Server) PrewarmRepo(ctx context.Context, req v1gen.PrewarmRepoRequestObject) (v1gen.PrewarmRepoResponseObject, error) {
	p := principal(ctx)
	if p.UserID == uuid.Nil || p.Automated() {
		return problemResponse{status: http.StatusUnauthorized, detail: "sign in required"}, nil
	}
	if s.repos == nil {
		return errReposUnavailable, nil
	}
	repo, err := s.repos.Get(ctx, p, req.Owner, req.Name)
	if err != nil {
		return refsStateFail(err, http.MethodPost, "/prewarm")
	}
	state, started := repo.StorageState, false
	if s.prewarm != nil {
		if state, started, err = s.prewarm.Prewarm(ctx, repo.ID); err != nil {
			return nil, err
		}
	}
	return v1gen.PrewarmRepo202JSONResponse{State: v1gen.PrewarmResultState(state), Started: started}, nil
}

// mountUserEvents mounts the refs event stream outside the request
// timeout. It accepts sessions and access tokens (repo:read).
func mountUserEvents(r chi.Router, d Deps) {
	r.With(d.Auth.LoadSession).Get("/api/v1/user/events", func(w http.ResponseWriter, req *http.Request) {
		streamUserEvents(w, req, d)
	})
}

// refsEventDTO is the RefsEvent schema, which no generated operation
// references.
type refsEventDTO struct {
	ID    uuid.UUID `json:"id"`
	Owner string    `json:"owner"`
	Name  string    `json:"name"`
	Seq   int64     `json:"seq"`
}

// streamUserEvents sends a refs event for every committed ref update of a
// repository the caller can read (and listed in ?repos=, when given), with
// a ping comment every refsPingInterval.
func streamUserEvents(w http.ResponseWriter, req *http.Request, d Deps) {
	if d.RefEvents == nil || d.Repos == nil {
		writeProblem(w, http.StatusServiceUnavailable, "events are not available")
		return
	}
	p, ok := streamPrincipal(w, req, auth.ScopeReadRepo)
	if !ok {
		return
	}
	if p.UserID == uuid.Nil {
		writeProblem(w, http.StatusUnauthorized, "sign in required")
		return
	}
	ctx := req.Context()
	var only map[uuid.UUID]bool
	if list := req.URL.Query().Get("repos"); list != "" {
		names := strings.Split(list, ",")
		if len(names) > maxRefsStateRepos {
			writeProblem(w, http.StatusBadRequest, "repos lists more than "+strconv.Itoa(maxRefsStateRepos)+" repositories")
			return
		}
		only = map[uuid.UUID]bool{}
		for _, full := range names {
			owner, name, ok := strings.Cut(strings.TrimSpace(full), "/")
			if !ok || owner == "" || name == "" {
				writeProblem(w, http.StatusBadRequest, "repos must be a comma-separated owner/name list")
				return
			}
			// Repositories the caller cannot see are left out silently.
			if r, err := d.Repos.Get(ctx, p, owner, name); err == nil {
				only[r.ID] = true
			}
		}
	}
	sub := d.RefEvents.Subscribe()
	defer sub.Close()
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(w, ": ok\n\n"); err != nil || rc.Flush() != nil {
		return
	}
	type access struct {
		repo repos.Repo
		ok   bool
		at   time.Time
	}
	seen := map[uuid.UUID]access{}
	readable := func(id uuid.UUID) (repos.Repo, bool) {
		if a, ok := seen[id]; ok && time.Since(a.at) < refsAccessTTL {
			return a.repo, a.ok
		}
		r, err := d.Repos.GetByID(ctx, p, id)
		a := access{repo: r, ok: err == nil, at: time.Now()}
		if len(seen) >= 4096 {
			clear(seen)
		}
		seen[id] = a
		return a.repo, a.ok
	}
	ping := time.NewTicker(refsPingInterval)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.Events():
			if !ok {
				return // events may have been lost: the client reconnects
			}
			if only != nil && !only[ev.RepoID] {
				continue
			}
			r, ok := readable(ev.RepoID)
			if !ok {
				continue
			}
			if writeSSE(w, "refs", refsEventDTO{ID: ev.RepoID, Owner: r.Owner, Name: r.Name, Seq: ev.Seq}) != nil || rc.Flush() != nil {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}
