package mcp

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/authz"
)

// Account, organization and admin tools.
func accountTools() []*tool {
	return []*tool{
		{name: "whoami", title: "Who am I", always: true, method: http.MethodGet,
			desc:  "The signed-in user and what this connection may do (permissions, repositories, destructive actions).",
			props: map[string]any{}, run: whoami},
		{name: "update_profile", title: "Update profile", method: http.MethodPatch, route: "/user/profile", idempotent: true,
			desc: "Change the display name or the interface language of the user.",
			props: map[string]any{"display_name": pStr(""),
				"locale": pEnum("", "en", "it")},
			run: updateProfile},
		{name: "list_notifications", title: "List notifications", method: http.MethodGet, route: "/notifications",
			desc: "Notification threads of the user, newest first; unread only unless all is true.",
			props: props(pageProps, map[string]any{"all": pBool("Include read threads"),
				"participating": pBool("Only threads the user takes part in")}),
			run: listNotifications},
		{name: "mark_notifications_read", title: "Mark notifications read", method: http.MethodPut,
			route: "/notifications", idempotent: true,
			desc:  "Mark one notification thread read (thread_id), or every notification up to now.",
			props: map[string]any{"thread_id": pStr("From list_notifications; all if omitted")},
			run:   markNotificationsRead},
		{name: "list_my_todos", title: "List my ToDo items", method: http.MethodGet, route: "/user/todos",
			desc:  "ToDo items assigned to the user across repository and organization boards.",
			props: map[string]any{"state": pEnum("Default open", "open", "done", "all")},
			run:   listMyTodos},
		{name: "update_todo", title: "Update a ToDo item", method: http.MethodPatch,
			route: "/repos/{owner}/{name}/todo/items/{id}", idempotent: true,
			desc: `Change a ToDo item. board is the repository ("owner/name") or the organization name of its board.`,
			props: map[string]any{"board": pStr(`Repository "owner/name" or organization name`),
				"item_id": pStr(""), "title": pStr(""),
				"status":   pEnum("", "todo", "doing", "done"),
				"priority": pEnum("", "none", "low", "medium", "high"),
				"due":      pStr("YYYY-MM-DD; empty clears it"), "notes": pStr(""),
				"assignee_id": pStr("User id; empty clears it")},
			required: []string{"board", "item_id"}, run: updateTodo},

		{name: "list_orgs", title: "List my organizations", method: http.MethodGet, route: "/orgs",
			desc: "Organizations the user is a member of, with the user's role.", props: map[string]any{},
			run: func(c *call, _ args) (any, error) {
				r, err := c.do(http.MethodGet, "/orgs", nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r, "name", "displayName", "description", "role")
			}},
		{name: "get_org", title: "Get an organization", method: http.MethodGet, route: "/orgs/{org}",
			desc: "Profile and settings of an organization.", props: map[string]any{"org": pStr("")},
			required: []string{"org"},
			run: func(c *call, a args) (any, error) {
				org, err := a.need("org")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("orgs", org), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "list_org_members", title: "List organization members", method: http.MethodGet,
			route: "/orgs/{org}/members", desc: "Members of an organization and their roles.",
			props: map[string]any{"org": pStr("")}, required: []string{"org"},
			run: func(c *call, a args) (any, error) {
				org, err := a.need("org")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodGet, path("orgs", org, "members"), nil, nil)
				if err != nil {
					return nil, err
				}
				return c.result(r)
			}},
		{name: "invite_org_member", title: "Invite to an organization", method: http.MethodPost,
			route: "/orgs/{org}/invites", mayDestroy: true,
			desc: "Invite someone to an organization by e-mail; an owner needs destructive actions.",
			props: map[string]any{"org": pStr(""), "email": pStr(""),
				"role":  pEnum("", "member", "admin", "owner"),
				"teams": pStrs("Teams to join")},
			required: []string{"org", "email", "role"},
			run: func(c *call, a args) (any, error) {
				org, err := a.need("org")
				if err != nil {
					return nil, err
				}
				r, err := c.do(http.MethodPost, path("orgs", org, "invites"), nil, a.body("email", "role", "teams"))
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				// The accept token is a credential: the invitee gets it by mail.
				return drop(v, "token"), err
			}},
		{name: "remove_org_member", title: "Remove an organization member", method: http.MethodDelete,
			route: "/orgs/{org}/members/{username}", destructive: true, idempotent: true,
			desc:     "Remove a member from an organization.",
			props:    map[string]any{"org": pStr(""), "username": pStr("")},
			required: []string{"org", "username"},
			run: func(c *call, a args) (any, error) {
				org, err := a.need("org")
				if err != nil {
					return nil, err
				}
				user, err := a.need("username")
				if err != nil {
					return nil, err
				}
				if _, err := c.do(http.MethodDelete, path("orgs", org, "members", user), nil, nil); err != nil {
					return nil, err
				}
				return map[string]any{"removed": user}, nil
			}},

		{name: "admin_overview", title: "Instance overview", method: http.MethodGet, route: "/admin/overview",
			desc:  "Instance health for administrators: counts, services and the current request rate.",
			props: map[string]any{}, run: adminOverview},
		{name: "admin_list_users", title: "List users (admin)", method: http.MethodGet, route: "/admin/users",
			desc: "Users of the instance, for administrators.",
			props: props(pageProps, map[string]any{"q": pStr("Username, name or e-mail"),
				"role":      pEnum("", "admin", "user", "restricted"),
				"suspended": pBool("")}),
			run: func(c *call, a args) (any, error) {
				pg, err := a.paging()
				if err != nil {
					return nil, err
				}
				q := pg.offsetQuery(nil)
				for _, k := range []string{"q", "role", "suspended"} {
					if v := a.str(k); v != "" {
						q.Set(k, v)
					}
				}
				r, err := c.do(http.MethodGet, "/admin/users", q, nil)
				if err != nil {
					return nil, err
				}
				list, err := items(r, "items")
				if err != nil {
					return nil, err
				}
				return pg.list(list, int64(len(list)) == pg.perPage), nil
			}},
		{name: "admin_runners", title: "List runners (admin)", method: http.MethodGet, route: "/admin/actions/runners",
			desc: "Actions runners of the instance with their status, labels and running jobs.", props: map[string]any{},
			run: func(c *call, _ args) (any, error) {
				r, err := c.do(http.MethodGet, "/admin/actions/runners", nil, nil)
				if err != nil {
					return nil, err
				}
				v, err := c.result(r)
				return drop(v, "metrics", "selfUpdate"), err
			}},
	}
}

func whoami(c *call, _ args) (any, error) {
	out := map[string]any{"username": c.p.Username, "role": c.p.Role}
	if c.p.ConnectorAllows(authz.ConnectorProfile, authz.AppRead) {
		if r, err := c.do(http.MethodGet, "/user", nil, nil); err == nil {
			if v, err := c.result(r, "username", "displayName", "role", "locale"); err == nil {
				if m, ok := v.(map[string]any); ok {
					out = m
				}
			}
		}
	}
	g := c.p.Connector
	repos := "all repositories the user can reach"
	if !g.AllRepos {
		repos = "selected repositories and organizations only"
	}
	conn := map[string]any{"permissions": g.Permissions, "repositories": repos,
		"destructive_actions": g.Destructive, "git_access": g.GitAccess}
	if g.Name != "" {
		conn["name"] = g.Name
	}
	if !g.ExpiresAt.IsZero() {
		conn["expires_at"] = g.ExpiresAt.UTC().Format(time.RFC3339)
	}
	// What request_access can ask for.
	var missing []string
	for _, n := range slices.Concat(authz.ConnectorRepoAreas, authz.ConnectorAccountAreas) {
		if !g.Permissions.Has(n, authz.AppWrite) && (n != authz.ConnectorAdmin || c.p.IsAdmin()) {
			missing = append(missing, n+":"+authz.AppWrite)
		}
	}
	if missing != nil {
		conn["not_granted"] = missing
	}
	out["connection"] = conn
	return out, nil
}

func updateProfile(c *call, a args) (any, error) {
	var cur struct {
		DisplayName string `json:"displayName"`
		Locale      string `json:"locale"`
	}
	if err := c.get("/user", nil, &cur); err != nil {
		return nil, err
	}
	body := map[string]any{"displayName": cur.DisplayName, "locale": cur.Locale}
	if a.has("display_name") {
		body["displayName"] = a.str("display_name")
	}
	if a.has("locale") {
		body["locale"] = a.str("locale")
	}
	r, err := c.do(http.MethodPatch, "/user/profile", nil, body)
	if err != nil {
		return nil, err
	}
	return c.result(r, "username", "displayName", "locale")
}

func listNotifications(c *call, a args) (any, error) {
	pg, err := a.paging()
	if err != nil {
		return nil, err
	}
	q := pg.offsetQuery(nil)
	for _, k := range []string{"all", "participating"} {
		if v := a.str(k); v != "" {
			q.Set(k, v)
		}
	}
	r, err := c.do(http.MethodGet, "/notifications", q, nil)
	if err != nil {
		return nil, err
	}
	list, err := items(r, "")
	if err != nil {
		return nil, err
	}
	more := int64(len(list)) == pg.perPage
	list = c.coverFilter(list, repoOfOwnerRepo)
	return pg.list(drop(list, "repoId").([]any), more), nil
}

func markNotificationsRead(c *call, a args) (any, error) {
	if id := a.str("thread_id"); id != "" {
		if _, err := c.do(http.MethodPatch, path("notifications", "threads", id), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"read": id}, nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := c.do(http.MethodPut, "/notifications", nil, map[string]any{"lastReadAt": now}); err != nil {
		return nil, err
	}
	return map[string]any{"read": "all", "until": now}, nil
}

func listMyTodos(c *call, a args) (any, error) {
	q := url.Values{}
	if v := a.str("state"); v != "" {
		q.Set("state", v)
	}
	r, err := c.do(http.MethodGet, "/user/todos", q, nil)
	if err != nil {
		return nil, err
	}
	list, err := items(r, "items")
	if err != nil {
		return nil, err
	}
	list = c.coverFilter(list, func(m map[string]any) (string, string, string) {
		b, _ := m["board"].(map[string]any)
		if b == nil || s(b, "kind") != "repo" {
			return "", "", "" // organization boards are not repositories
		}
		return repoOfFullName(b)
	})
	return map[string]any{"items": list}, nil
}

func updateTodo(c *call, a args) (any, error) {
	board, err := a.need("board")
	if err != nil {
		return nil, err
	}
	id, err := a.need("item_id")
	if err != nil {
		return nil, err
	}
	p := path("orgs", board, "todo", "items", id)
	if owner, name, ok := strings.Cut(board, "/"); ok {
		p = path("repos", owner, name, "todo", "items", id)
	}
	body := a.body("title", "status", "priority", "notes", "due", "assignee_id=assigneeId")
	r, err := c.do(http.MethodPatch, p, nil, body)
	if err != nil {
		return nil, err
	}
	return c.result(r)
}

func adminOverview(c *call, _ args) (any, error) {
	r, err := c.do(http.MethodGet, "/admin/overview", nil, nil)
	if err != nil {
		return nil, err
	}
	v, err := c.result(r)
	// The time series are for charts.
	return drop(v, "requests", "jobs", "disk", "start", "stepSeconds"), err
}
