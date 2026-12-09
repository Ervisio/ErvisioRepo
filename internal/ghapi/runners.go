package ghapi

import (
	"hash/fnv"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/actions"
)

// GitHub self-hosted runner endpoints (repository and organization level)
// over the Actions runner service. A runner keeps its UUID behind a numeric
// id; the permission checks are the ones of the service scopes: repository
// settings access for /repos, organization admin for /orgs.

type ghRunnerLabel struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type ghRunner struct {
	ID        int64           `json:"id"`
	Name      string          `json:"name"`
	OS        string          `json:"os"`
	Status    string          `json:"status"`
	Busy      bool            `json:"busy"`
	Ephemeral bool            `json:"ephemeral"`
	Labels    []ghRunnerLabel `json:"labels"`
}

// runnerOS maps the OS a runner reported to GitHub's names.
func runnerOS(m *actions.RunnerMetrics) string {
	if m == nil {
		return "unknown"
	}
	switch os := strings.ToLower(m.OS); {
	case strings.Contains(os, "linux"):
		return "linux"
	case strings.Contains(os, "windows"):
		return "windows"
	case strings.Contains(os, "darwin"), strings.Contains(os, "mac"):
		return "macos"
	}
	return "unknown"
}

// labelID is a stable positive id for a label name (GitHub labels have
// ids; here they are derived from the name).
func labelID(name string) int64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToLower(name)))
	return int64(h.Sum32()) + 1
}

// runnerLabels lists the declared labels (name part of name:backend),
// then the custom and the automatic ones, once each.
func runnerLabels(r actions.Runner) []ghRunnerLabel {
	out := make([]ghRunnerLabel, 0, len(r.Labels)+len(r.CustomLabels)+len(r.AutoLabels))
	seen := map[string]bool{}
	add := func(name, kind string) {
		name, _, _ = strings.Cut(name, ":")
		k := strings.ToLower(strings.TrimSpace(name))
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, ghRunnerLabel{ID: labelID(k), Name: name, Type: kind})
	}
	for _, l := range r.Labels {
		add(l, "read-only")
	}
	for _, l := range r.CustomLabels {
		add(l, "custom")
	}
	for _, l := range r.AutoLabels {
		add(l, "read-only")
	}
	return out
}

func (c *call) runnerObj(r actions.Runner) ghRunner {
	status := "offline"
	if r.Online {
		status = "online"
	}
	return ghRunner{ID: c.ids.of(r.ID), Name: r.Name, OS: runnerOS(r.Metrics), Status: status, Busy: r.Busy,
		Ephemeral: r.Ephemeral, Labels: runnerLabels(r)}
}

// runnerScope resolves the scope of the request: the organization of
// /orgs/{org} or the repository of /repos/{owner}/{repo}. The service
// checks the caller may manage it.
func (c *call) runnerScope() (Actions, actions.Scope, bool, error) {
	svc, err := c.actionsSvc()
	if err != nil {
		return nil, actions.Scope{}, false, err
	}
	if org := chi.URLParam(c.r, "org"); org != "" {
		sc, err := svc.OwnerScope(c.ctx, c.who, org)
		return svc, sc, true, err
	}
	sc, err := svc.RepoScope(c.ctx, c.who, c.owner, c.repo, "")
	return svc, sc, false, err
}

// runnersOf lists the runners of the scope: for a repository every runner
// that can take its jobs, for an organization the ones registered there.
func (c *call) runnersOf(svc Actions, sc actions.Scope, org bool) ([]actions.Runner, error) {
	if org {
		return svc.ListRunners(c.ctx, c.who, sc)
	}
	return svc.ListRepoRunners(c.ctx, c.who, sc)
}

func (c *call) listRunners() error {
	if err := c.read(); err != nil {
		return err
	}
	svc, sc, org, err := c.runnerScope()
	if err != nil {
		return err
	}
	list, err := c.runnersOf(svc, sc, org)
	if err != nil {
		return err
	}
	if name := c.query("name"); name != "" {
		kept := list[:0]
		for _, r := range list {
			if r.Name == name {
				kept = append(kept, r)
			}
		}
		list = kept
	}
	p := c.pager()
	page, more := slice(p, list)
	us := make([]uuid.UUID, len(page))
	for i, r := range page {
		us[i] = r.ID
	}
	c.ids.prefetch(us...)
	out := make([]ghRunner, 0, len(page))
	for _, r := range page {
		out = append(out, c.runnerObj(r))
	}
	c.link(p, more)
	return c.ok(http.StatusOK, map[string]any{"total_count": len(list), "runners": out})
}

func (c *call) getRunner() error {
	if err := c.read(); err != nil {
		return err
	}
	svc, sc, org, err := c.runnerScope()
	if err != nil {
		return err
	}
	id, err := c.ids.parse(chi.URLParam(c.r, "runner"))
	if err != nil {
		return err
	}
	list, err := c.runnersOf(svc, sc, org)
	if err != nil {
		return err
	}
	for _, r := range list {
		if r.ID == id {
			return c.ok(http.StatusOK, c.runnerObj(r))
		}
	}
	return errNotFound
}

// deleteRunner removes a runner registered at the scope of the request.
func (c *call) deleteRunner() error {
	if err := c.write(); err != nil {
		return err
	}
	svc, sc, _, err := c.runnerScope()
	if err != nil {
		return err
	}
	id, err := c.ids.parse(chi.URLParam(c.r, "runner"))
	if err != nil {
		return err
	}
	if err := svc.DeleteRunner(c.ctx, sc, id); err != nil {
		return err
	}
	return c.noContent()
}

// runnerRegistrationToken issues the token `config` of a runner takes.
func (c *call) runnerRegistrationToken() error {
	if err := c.write(); err != nil {
		return err
	}
	svc, sc, _, err := c.runnerScope()
	if err != nil {
		return err
	}
	t, err := svc.CreateRegistrationToken(c.ctx, c.who, sc)
	if err != nil {
		return err
	}
	return c.ok(http.StatusCreated, map[string]string{"token": t.Token, "expires_at": ts(t.ExpiresAt)})
}
