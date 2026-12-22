package httpapi

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/refevents"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
)

const (
	eventsPingInterval = 25 * time.Second
	// eventsMaxAge ends a stream now and then, whatever its state: the client
	// opens it again with its credentials. One that lost them ends with the
	// next ping.
	eventsMaxAge = 30 * time.Minute
	// eventsAccessTTL is how long a stream trusts a permission it checked
	// before sending an event.
	eventsAccessTTL = time.Minute
	// eventsAccessMax bounds the permissions a stream remembers.
	eventsAccessMax = 4096
)

// eventKinds maps the events parameter to the kinds of the hub.
var eventKinds = map[string]string{
	"refs":          refevents.KindRefs,
	"runs":          refevents.KindRun,
	"todos":         refevents.KindTodo,
	"notifications": refevents.KindInbox,
}

// mountUserEvents mounts the event stream outside the request timeout. It
// accepts sessions and access tokens (repo:read).
func mountUserEvents(r chi.Router, d Deps) {
	r.With(d.Auth.LoadSession).Get("/api/v1/user/events", func(w http.ResponseWriter, req *http.Request) {
		streamUserEvents(w, req, d)
	})
}

// The data of the events: the schemas RefsEvent, RunEvent and TodoEvent,
// which no generated operation references.
type (
	refsEventDTO struct {
		ID    uuid.UUID `json:"id"`
		Owner string    `json:"owner"`
		Name  string    `json:"name"`
		Seq   int64     `json:"seq"`
	}
	runEventDTO struct {
		Owner      string    `json:"owner"`
		Name       string    `json:"name"`
		RunID      uuid.UUID `json:"runId"`
		Status     string    `json:"status"`
		Conclusion string    `json:"conclusion"`
	}
	todoEventDTO struct {
		Owner string `json:"owner,omitempty"`
		Name  string `json:"name,omitempty"`
		Org   string `json:"org,omitempty"`
	}
)

// eventKindsOf reads the events parameter; nil and false when a name is
// unknown.
func eventKindsOf(param string) ([]string, bool) {
	if param == "" {
		return []string{refevents.KindRefs}, true
	}
	var kinds []string
	for name := range strings.SplitSeq(param, ",") {
		k, ok := eventKinds[strings.TrimSpace(name)]
		if !ok {
			return nil, false
		}
		if !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	return kinds, true
}

// streamUserEvents sends the changes the caller asked for (?events=) and
// may see, with a ping comment every eventsPingInterval.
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
	kinds, ok := eventKindsOf(req.URL.Query().Get("events"))
	if !ok {
		writeProblem(w, http.StatusBadRequest, "events may list refs, runs, todos and notifications")
		return
	}
	if slices.Contains(kinds, refevents.KindTodo) || slices.Contains(kinds, refevents.KindInbox) {
		if _, ok := streamPrincipal(w, req, auth.ScopeReadUser); !ok {
			return
		}
	}
	ctx := req.Context()
	only, ok := eventRepos(w, req, d, p)
	if !ok {
		return
	}
	sub := d.RefEvents.Subscribe(kinds...)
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
	db, _ := d.DB.(dbgen.DBTX)
	view := eventView{who: p, repos: d.Repos, db: db, only: only}
	ping := time.NewTicker(eventsPingInterval)
	defer ping.Stop()
	end := time.NewTimer(eventsMaxAge)
	defer end.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-end.C:
			return
		case ev, ok := <-sub.Events():
			if !ok {
				return // events may have been lost: the client reconnects
			}
			name, data, ok := view.render(ctx, ev)
			if !ok {
				continue
			}
			if writeSSE(w, name, data) != nil || rc.Flush() != nil {
				return
			}
		case <-ping.C:
			if !d.Auth.Stands(req, p) {
				return // signed out, revoked, suspended or with another role
			}
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		}
	}
}

// eventRepos reads the repos parameter: nil for every repository, false
// when the answer has been written.
func eventRepos(w http.ResponseWriter, req *http.Request, d Deps, p auth.Principal) (map[uuid.UUID]bool, bool) {
	list := req.URL.Query().Get("repos")
	if list == "" {
		return nil, true
	}
	names := strings.Split(list, ",")
	if len(names) > maxRefsStateRepos {
		writeProblem(w, http.StatusBadRequest, "repos lists more than "+strconv.Itoa(maxRefsStateRepos)+" repositories")
		return nil, false
	}
	only := map[uuid.UUID]bool{}
	for _, full := range names {
		owner, name, ok := strings.Cut(strings.TrimSpace(full), "/")
		if !ok || owner == "" || name == "" {
			writeProblem(w, http.StatusBadRequest, "repos must be a comma-separated owner/name list")
			return nil, false
		}
		// Repositories the caller cannot see are left out silently.
		if r, err := d.Repos.Get(req.Context(), p, owner, name); err == nil {
			only[r.ID] = true
		}
	}
	return only, true
}

// eventView decides what one stream may show, remembering each answer for
// eventsAccessTTL.
type eventView struct {
	who   auth.Principal
	repos Repos
	db    dbgen.DBTX
	only  map[uuid.UUID]bool

	readable map[uuid.UUID]seenRepo
	todos    map[uuid.UUID]seenTodo
}

type seenRepo struct {
	repo repos.Repo
	ok   bool
	at   time.Time
}

type seenTodo struct {
	list todoEventDTO
	ok   bool
	at   time.Time
}

// render returns the name and data of an event, false when the caller may
// not see it.
func (v *eventView) render(ctx context.Context, ev refevents.Event) (string, any, bool) {
	if ev.RepoID != uuid.Nil && v.only != nil && !v.only[ev.RepoID] {
		return "", nil, false
	}
	switch ev.Kind {
	case refevents.KindRefs:
		r, ok := v.repo(ctx, ev.RepoID)
		return "refs", refsEventDTO{ID: ev.RepoID, Owner: r.Owner, Name: r.Name, Seq: ev.Seq}, ok
	case refevents.KindRun:
		r, ok := v.repo(ctx, ev.RepoID)
		return "run", runEventDTO{Owner: r.Owner, Name: r.Name, RunID: ev.RunID, Status: ev.Status, Conclusion: ev.Conclusion}, ok
	case refevents.KindTodo:
		list, ok := v.todo(ctx, ev)
		return "todo", list, ok
	case refevents.KindInbox:
		return "notifications", struct{}{}, ev.UserID == v.who.UserID
	}
	return "", nil, false
}

func (v *eventView) repo(ctx context.Context, id uuid.UUID) (repos.Repo, bool) {
	if a, ok := v.readable[id]; ok && time.Since(a.at) < eventsAccessTTL {
		return a.repo, a.ok
	}
	r, err := v.repos.GetByID(ctx, v.who, id)
	if v.readable == nil || len(v.readable) >= eventsAccessMax {
		v.readable = map[uuid.UUID]seenRepo{}
	}
	v.readable[id] = seenRepo{repo: r, ok: err == nil, at: time.Now()}
	return r, err == nil
}

// todo names the changed Todo list when the caller can open it, by the
// rules of the Todo API: a public repository does not make its list public.
func (v *eventView) todo(ctx context.Context, ev refevents.Event) (todoEventDTO, bool) {
	if v.db == nil || !todoPerson(v.who) {
		return todoEventDTO{}, false
	}
	id := ev.RepoID
	if id == uuid.Nil {
		id = ev.OrgID
	}
	if a, ok := v.todos[id]; ok && time.Since(a.at) < eventsAccessTTL {
		return a.list, a.ok
	}
	list, ok := v.openTodo(ctx, ev)
	if v.todos == nil || len(v.todos) >= eventsAccessMax {
		v.todos = map[uuid.UUID]seenTodo{}
	}
	v.todos[id] = seenTodo{list: list, ok: ok, at: time.Now()}
	return list, ok
}

func (v *eventView) openTodo(ctx context.Context, ev refevents.Event) (todoEventDTO, bool) {
	q := dbgen.New(v.db)
	if ev.RepoID != uuid.Nil {
		row, err := q.GetRepo(ctx, ev.RepoID)
		if err != nil {
			return todoEventDTO{}, false
		}
		ok, err := todoRepoAccess(ctx, q, v.who, row.Repo, row.OwnerKind)
		return todoEventDTO{Owner: row.OwnerName, Name: row.Repo.Name}, err == nil && ok
	}
	if ok, err := todoOrgAccess(ctx, q, v.who.UserID, ev.OrgID); err != nil || !ok {
		return todoEventDTO{}, false
	}
	org, err := q.NotifyUserName(ctx, ev.OrgID)
	return todoEventDTO{Org: org}, err == nil
}
