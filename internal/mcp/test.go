package mcp

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
)

// The test of a connection in the settings: one read for each area, as the
// connection would make it.

// States of a check.
const (
	CheckOK     = "ok"
	CheckFailed = "failed"
	CheckOff    = "off"
)

// Check is what the test found about one area.
type Check struct {
	// ID is repositories, git, or a permission or area.
	ID, State string
	// Level is what the connection allows there.
	Level  string
	Detail string
}

// TestResult is the outcome of the test of a connection.
type TestResult struct {
	Tools  int
	Checks []Check
}

// Test tries what connection who can read, through api. It changes nothing,
// and does not count as activity.
func (s *Server) Test(ctx context.Context, api http.Handler, who auth.Principal) TestResult {
	host := ""
	if u, err := url.Parse(s.o.PublicURL); err == nil {
		host = u.Host
	}
	cl := caller{p: who, api: api, client: clientInfo{remoteAddr: "127.0.0.1:0", host: host, userAgent: "ervisiorepo-connection-test"}}
	c := s.newCall(ctx, cl, "test")
	var res TestResult
	for _, t := range s.tools {
		if t.allowed(who) {
			res.Tools++
		}
	}
	add := func(id, state, detail string) {
		res.Checks = append(res.Checks, Check{ID: id, State: state, Level: who.Connector.Permissions[id], Detail: detail})
	}
	any1, admin, n, err := c.sampleRepos()
	switch {
	case err != nil:
		add("repositories", CheckFailed, err.Error())
	default:
		add("repositories", CheckOK, n)
	}
	// try reads p when the connection has permission id; on is false when
	// there is nothing to try it on.
	try := func(id, p string, q url.Values, on bool) {
		switch {
		case !who.ConnectorAllows(id, authz.AppRead):
			if id != authz.ConnectorAdmin || who.IsAdmin() {
				add(id, CheckOff, "")
			}
		case on:
			if _, err := c.do(http.MethodGet, p, q, nil); err != nil {
				add(id, CheckFailed, err.Error())
			} else {
				add(id, CheckOK, "")
			}
		}
	}
	one := url.Values{"limit": {"1"}}
	try(authz.AppContents, any1+"/branches", one, any1 != "")
	try(authz.AppIssues, any1+"/issues", one, any1 != "")
	try(authz.AppPullRequests, any1+"/pulls", one, any1 != "")
	try(authz.AppActions, any1+"/actions/runs", url.Values{"perPage": {"1"}}, any1 != "")
	try(authz.AppSecrets, admin+"/actions/secrets", nil, admin != "")
	try(authz.AppVariables, admin+"/actions/variables", nil, admin != "")
	try(authz.AppAdministration, admin+"/branch-protections", nil, admin != "")
	try(authz.ConnectorProfile, "/user", nil, true)
	try(authz.ConnectorNotifications, "/notifications", one, true)
	try(authz.ConnectorTodos, "/user/todos", nil, true)
	try(authz.ConnectorOrgs, "/orgs", nil, true)
	try(authz.ConnectorAdmin, "/admin/overview", nil, true)
	git := CheckOff
	if who.Connector.GitAccess && who.ConnectorAllows(authz.AppContents, authz.AppRead) {
		git = CheckOK
	}
	add("git", git, "")
	return res
}

// sampleRepos returns the path of a repository the connection covers and of
// one the user administers ("" for none), and how many it covers.
func (c *call) sampleRepos() (sample, admin, count string, err error) {
	r, err := c.do(http.MethodGet, "/user/repos", paging{page: 1, perPage: maxPerPage}.offsetQuery(nil), nil)
	if err != nil {
		return "", "", "", err
	}
	list, err := items(r, "")
	if err != nil {
		return "", "", "", err
	}
	more := len(list) == maxPerPage
	list = c.coverFilter(list, repoOfFullName)
	for _, e := range list {
		m := asMap(e)
		owner, name, _ := strings.Cut(s(m, "fullName"), "/")
		p := path("repos", owner, name)
		if sample == "" {
			sample = p
		}
		if admin == "" && s(m, "permission") == "admin" {
			admin = p
		}
	}
	count = strconv.Itoa(len(list))
	if more {
		count += "+"
	}
	return sample, admin, count, nil
}
