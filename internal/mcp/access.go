package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// What a connection lacks. A refused call ends with a link where the user
// adds exactly what was missing with one click (credentials.RequestAccess):
// the tools never grant anything themselves.

// Access is what the tools use of the connections besides the REST API,
// which does not serve it to them (*credentials.Service).
type Access interface {
	RequestAccess(ctx context.Context, p auth.Principal, need credentials.AccessNeed, reason, tool, ip string) (credentials.AccessRequest, error)
	IssueGitCredential(ctx context.Context, p auth.Principal, repo credentials.GitCredentialRepo, write bool, ip string) (credentials.GitCredential, error)
}

// Endings of the message of a refused call.
const (
	hintSettings = " Do not retry: the user can widen the permissions of this connection in Settings > AI connections."
	hintDenied   = " The user has denied this a short time ago: do not ask again."
	hintPending  = " Do not retry: this connection already has too many requests waiting in Settings > AI connections; ask the user to look at them."
)

// lacks notes that the connection needs permission name at level, or the
// destructive switch (auth.ScopeDestructive).
func (c *call) lacks(name, level string) {
	if name == auth.ScopeDestructive {
		c.need.Destructive = true
		return
	}
	if c.need.Permissions == nil {
		c.need.Permissions = authz.AppPermissions{}
	}
	c.need.Permissions[name] = level
}

// deniedError is a refusal that a wider connection would avoid.
func (c *call) deniedError(msg string) error {
	c.denied, c.widen = true, true
	if name, level, ok := auth.ConnectorLacks(msg); ok {
		c.lacks(name, level)
	}
	return errors.New(msg)
}

// forgive forgets the refusals of optional requests.
func (c *call) forgive() { c.denied, c.widen, c.need = false, false, credentials.AccessNeed{} }

// reaches reports whether the connection covers owner/name and its user can
// see it. An answer must not tell a repository that is hidden from the user
// from a name nobody has, also when the connection covers its whole owner.
func (c *call) reaches(owner, name string) bool {
	row, err := c.store.GetRepoByPath(c.ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
	if err != nil || !c.p.Connector.Covers(row.Repo.ID, row.Repo.OwnerID) {
		return false
	}
	r, err := c.send(http.MethodGet, path("repos", owner, name), nil, nil)
	return err == nil && r.ok()
}

// uncovered returns the repository of the API path p when status comes from
// the connection not covering it, "" otherwise. It says nothing about
// whether the repository exists: the message does not either.
func (c *call) uncovered(p string, status int) string {
	if c.p.Connector.AllRepos || c.store == nil || status != http.StatusNotFound && status != http.StatusForbidden {
		return ""
	}
	if rest, ok := strings.CutPrefix(apiPrefix+p, c.movedFrom); ok && c.movedFrom != "" && (rest == "" || rest[0] == '/') {
		p = strings.TrimPrefix(c.movedTo, apiPrefix) // it answered with its new name
	}
	seg := strings.Split(strings.Trim(p, "/"), "/")
	if len(seg) < 3 || seg[0] != "repos" {
		return ""
	}
	owner, name := unescape(seg[1]), unescape(seg[2])
	if c.reaches(owner, name) {
		return ""
	}
	if status == http.StatusNotFound {
		row, err := c.store.GetRepoByPath(c.ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
		if err == nil && row.Repo.Visibility == "public" {
			return "" // readable without being covered: something in it is missing
		}
	}
	return owner + "/" + name
}

// fail turns the error answer to a request on p into a tool error.
func (c *call) fail(p string, r *response) error {
	if repo := c.uncovered(p, r.status); repo != "" {
		if !slices.Contains(c.need.Repos, repo) {
			c.need.Repos = append(c.need.Repos, repo)
		}
		c.denied, c.widen = true, true
		if r.status == http.StatusNotFound {
			return fmt.Errorf("404 Not Found: the connection does not cover %s, or it does not exist", repo)
		}
		return fmt.Errorf("403 Forbidden: the connection does not cover %s", repo)
	}
	return c.problem(r)
}

// explain ends the message of a refused call with what the user can do.
func (c *call) explain(msg string) string {
	if !c.widen {
		return msg
	}
	msg = strings.TrimSuffix(msg, ".") + "."
	if c.access == nil || c.need.Empty() || c.web == "" {
		return msg + hintSettings
	}
	r, err := c.access.RequestAccess(c.ctx, c.p, c.need, "", c.tool, c.client.ip)
	switch {
	case errors.Is(err, credentials.ErrAccessDenied):
		return msg + hintDenied
	case errors.Is(err, credentials.ErrAccessPending):
		return msg + hintPending
	case err != nil || r.State != credentials.AccessPending:
		return msg + hintSettings
	}
	return msg + " Do not retry before the user allows it: give them this link, which adds only what is missing, then call " +
		"the tool again, also if it is not in your list yet.\n" + c.accessLink(r)
}

// accessLink is the page where the user decides on a request.
func (c *call) accessLink(r credentials.AccessRequest) string {
	return c.web + "/oauth/access/" + r.ID.String()
}

// settingsLink is the connection in the settings of the user.
func (c *call) settingsLink() string {
	return c.web + "/settings?section=ai-connections#" + c.p.Connector.ID.String()
}

// expiredMessage explains to renew the connection.
func (c *call) expiredMessage() string {
	g := c.p.Connector
	name := ""
	if g.Name != "" {
		name = fmt.Sprintf(" %q", g.Name)
	}
	return fmt.Sprintf("this connection%s expired on %s. Its permissions are kept: the user can renew it at %s and it works "+
		"again at once, without signing in. Do not retry before.", name, g.ExpiresAt.UTC().Format(time.RFC1123), c.settingsLink())
}

// requestAccessTool asks the user in advance.
func requestAccessTool() *tool {
	return &tool{name: "request_access", title: "Ask for more access", always: true, idempotent: true,
		desc: "Ask the user for what this connection lacks (see whoami). Returns a link to give them: nothing changes until they approve.",
		props: map[string]any{
			"permissions": pStrs(`e.g. "issues:write", "actions:read"`), "repos": pStrs("owner/name"),
			"destructive": pBool("Deletions and history rewrites"), "git": pBool("Clone and push with git (git_access)"),
			"reason": pStr("Shown to the user")},
		required: []string{"reason"}, run: requestAccess}
}

func requestAccess(c *call, a args) (any, error) {
	need := credentials.AccessNeed{Permissions: authz.AppPermissions{}, Repos: a.strs("repos"),
		Destructive: a.str("destructive") == "true", GitAccess: a.str("git") == "true"}
	for _, p := range a.strs("permissions") {
		name, level, _ := strings.Cut(p, ":")
		if level == "" {
			level = authz.AppWrite
		}
		need.Permissions[strings.TrimSpace(name)] = strings.TrimSpace(level)
	}
	if need.Empty() {
		return nil, errors.New("say what is needed: permissions, repos, destructive or git")
	}
	if c.store != nil {
		need.Repos = slices.DeleteFunc(need.Repos, func(full string) bool {
			owner, name, ok := strings.Cut(strings.TrimSuffix(full, ".git"), "/")
			return ok && c.reaches(owner, name)
		})
	}
	if c.access == nil || c.web == "" {
		return nil, errors.New("requests are not available on this instance: the user can change the connection in Settings > AI connections")
	}
	r, err := c.access.RequestAccess(c.ctx, c.p, need, a.str("reason"), c.tool, c.client.ip)
	if err != nil {
		c.denied = errors.Is(err, credentials.ErrAccessDenied)
		return nil, userError(err)
	}
	if r.State == "" {
		return map[string]any{"granted": true, "notice": "the connection already has all of this"}, nil
	}
	return map[string]any{"granted": false, "url": c.accessLink(r), "expires_at": r.ExpiresAt.UTC().Format(time.RFC3339),
		"asked": askedFor(r.AccessNeed), "notice": "give the url to the user; the access works as soon as they approve"}, nil
}

func askedFor(n credentials.AccessNeed) map[string]any {
	out := map[string]any{}
	if len(n.Permissions) > 0 {
		out["permissions"] = n.Permissions
	}
	if len(n.Repos) > 0 {
		out["repos"] = n.Repos
	}
	if n.Destructive {
		out["destructive"] = true
	}
	if n.GitAccess {
		out["git"] = true
	}
	return out
}

// userError passes on the errors made for the reader and hides the others.
func userError(err error) error {
	var input *credentials.AppInputError
	var denied *auth.ConnectorDenied
	if errors.As(err, &input) || errors.As(err, &denied) || errors.Is(err, credentials.ErrAccessDenied) ||
		errors.Is(err, credentials.ErrAccessPending) || errors.Is(err, credentials.ErrConnectorsDisabled) {
		return err
	}
	return errors.New("500 Internal Server Error: try again later")
}

// refuse answers the call of a tool the connection does not list: a client
// keeps the list for some minutes, and an agent may know the tool from
// another connection.
func (s *Server) refuse(ctx context.Context, cl caller, t *tool, req *sdk.CallToolRequest) *sdk.CallToolResult {
	c := s.newCall(ctx, cl, t.name)
	a, _ := t.parseArgs(rawArgs(req))
	if limit := s.overLimit(cl); limit != nil {
		s.audit(ctx, c, a, "rate_limited")
		return errorResult(limit.Error())
	}
	s.audit(ctx, c, a, "denied")
	if cl.p.Connector.Expired() {
		return errorResult(c.expiredMessage())
	}
	var why []string
	if t.git && !cl.p.Connector.GitAccess {
		c.widen, c.need.GitAccess = true, true
		why = append(why, credentials.MsgNoGitAccess)
	}
	if missing := t.missing(cl.p); missing != nil {
		why = append(why, c.refused(missing).Error())
	}
	// Ask for the repository too, instead of refusing the next call for it.
	status := http.StatusNotFound
	if t.git || levelOf(t.method) == authz.AppWrite {
		status = http.StatusForbidden
	}
	if owner, name, err := a.repo(); err == nil && c.widen {
		if repo := c.uncovered(path("repos", owner, name), status); repo != "" {
			c.need.Repos = []string{repo}
		}
	}
	return errorResult(c.explain("403 Forbidden: " + strings.Join(why, "; ")))
}
