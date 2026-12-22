package mcp

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

func gitAccessTool() *tool {
	return &tool{name: "git_access", title: "Get Git access", method: http.MethodGet, route: "/repos/{owner}/{name}/tree", git: true,
		writes: true,
		desc: "A temporary credential (about an hour) to clone, fetch and push one repository with git and Git LFS, with the " +
			"commands to use it. Keep it out of files, URLs and messages.",
		props:    props(repoProps, map[string]any{"read_only": pBool("No push, even if the connection may")}),
		required: []string{"repo"}, run: gitAccess}
}

func gitAccess(c *call, a args) (any, error) {
	owner, name, err := a.repo()
	if err != nil {
		return nil, err
	}
	// As the connection sees it: coverage, new name, permission.
	var repo struct {
		FullName   string `json:"fullName"`
		Permission string `json:"permission"`
	}
	if err := c.get(path("repos", owner, name), nil, &repo); err != nil {
		return nil, err
	}
	owner, name, _ = strings.Cut(repo.FullName, "/")
	if c.access == nil || c.store == nil || c.web == "" {
		return nil, errors.New("Git access is not available on this instance") //nolint:staticcheck // Git is a name
	}
	row, err := c.store.GetRepoByPath(c.ctx, dbgen.GetRepoByPathParams{Owner: owner, Name: name})
	if err != nil {
		return nil, userError(err)
	}
	perm, _ := authz.ParsePermission(repo.Permission)
	canPush := authz.Allowed(perm, authz.ActPush) && c.p.ConnectorAllows(authz.AppContents, authz.AppWrite)
	target := credentials.GitCredentialRepo{ID: row.Repo.ID, OwnerID: row.Repo.OwnerID, FullName: repo.FullName}
	if !c.p.Connector.Covers(target.ID, target.OwnerID) {
		c.denied, c.widen, c.need.Repos = true, true, []string{repo.FullName}
		return nil, fmt.Errorf("403 Forbidden: the connection does not cover %s", repo.FullName)
	}
	cred, err := c.access.IssueGitCredential(c.ctx, c.p, target, canPush && a.str("read_only") != "true", c.client.ip)
	if err != nil {
		return nil, userError(err)
	}
	clone := c.link(owner, name) + ".git"
	access := "read"
	if cred.Write {
		access = "write"
	}
	basic := base64.StdEncoding.EncodeToString([]byte(cred.Username + ":" + cred.Secret))
	out := map[string]any{"repo": repo.FullName, "access": access, "clone_url": clone, "username": cred.Username,
		"password": cred.Secret, "expires_at": cred.ExpiresAt.UTC().Format(time.RFC3339),
		// The header reaches git and git-lfs from the environment: nothing
		// secret in the URL, in .git/config or in the process list.
		"setup": fmt.Sprintf("export GIT_TERMINAL_PROMPT=0 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0='http.%s.extraHeader' "+
			"GIT_CONFIG_VALUE_0='Authorization: Basic %s'", clone, basic),
		"clone": "git clone " + clone,
		"notice": "run setup in each new shell, then git as usual; the credential opens only this repository. When git cannot " +
			"read a user name, it has ended: call git_access again"}
	var limits []string
	if cred.Write {
		if !c.p.AllowsDestructive() {
			limits = append(limits, "forced pushes, deletions and moved tags are refused")
		}
		if !c.p.ConnectorAllows(authz.AppWorkflows, authz.AppWrite) {
			limits = append(limits, "commits that change workflow files are refused")
		}
	} else if a.str("read_only") != "true" {
		limits = append(limits, "read only: the connection, or the user, may not push here")
	}
	if len(limits) > 0 {
		out["limits"] = limits
	}
	return out, nil
}
