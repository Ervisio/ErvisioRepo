package authz

import (
	"fmt"
	"slices"
)

// Permissions of an MCP connector grant (docs/MCP-PLAN.md M2): the App
// repository permissions plus the account areas below, each with level read
// or write. The effective access is always bounded by the user's own.

// Account areas of a connector grant.
const (
	ConnectorProfile       = "profile"
	ConnectorNotifications = "notifications"
	ConnectorTodos         = "todos"
	ConnectorOrgs          = "orgs"
	// ConnectorAdmin is the instance admin panel; it only counts for an
	// instance admin.
	ConnectorAdmin = "admin"
)

// ConnectorAccountAreas lists the account areas, in display order.
var ConnectorAccountAreas = []string{ConnectorProfile, ConnectorNotifications, ConnectorTodos, ConnectorOrgs, ConnectorAdmin}

// ConnectorRepoAreas are the repository permissions a connector grant
// offers on the consent page (the App ones, metadata implied).
var ConnectorRepoAreas = []string{AppContents, AppIssues, AppPullRequests, AppChecks, AppStatuses, AppActions,
	AppSecrets, AppVariables, AppAdministration, AppWorkflows, AppDeployments}

// OAuth scopes of the MCP authorization server. They only preset the
// consent page, which refines them into permissions.
const (
	ConnectorScopeRepoRead  = "repo:read"
	ConnectorScopeRepoWrite = "repo:write"
	ConnectorScopeUserRead  = "user:read"
	ConnectorScopeUserWrite = "user:write"
	ConnectorScopeAdmin     = "admin"
)

// ConnectorScopes lists the OAuth scopes in the order of the metadata.
var ConnectorScopes = []string{ConnectorScopeRepoRead, ConnectorScopeRepoWrite, ConnectorScopeUserRead,
	ConnectorScopeUserWrite, ConnectorScopeAdmin}

// connectorRepoDefaults are the repository areas a repo:* scope presets.
var connectorRepoDefaults = []string{AppContents, AppIssues, AppPullRequests, AppActions, AppChecks, AppStatuses}

// connectorUserDefaults are the account areas a user:* scope presets.
var connectorUserDefaults = []string{ConnectorProfile, ConnectorNotifications, ConnectorTodos, ConnectorOrgs}

// ConnectorDefaults returns the permissions the consent page starts from
// for scopes (unknown ones ignored). admin is whether the user is an
// instance admin: the admin scope presets nothing otherwise.
func ConnectorDefaults(scopes []string, admin bool) AppPermissions {
	out := AppPermissions{AppMetadata: AppRead}
	set := func(names []string, lvl string) {
		for _, n := range names {
			if level(lvl) > level(out[n]) {
				out[n] = lvl
			}
		}
	}
	for _, s := range scopes {
		switch s {
		case ConnectorScopeRepoRead:
			set(connectorRepoDefaults, AppRead)
		case ConnectorScopeRepoWrite:
			set(connectorRepoDefaults, AppWrite)
		case ConnectorScopeUserRead:
			set(connectorUserDefaults, AppRead)
		case ConnectorScopeUserWrite:
			set(connectorUserDefaults, AppWrite)
		case ConnectorScopeAdmin:
			if admin {
				set([]string{ConnectorAdmin}, AppWrite)
			}
		}
	}
	return out
}

// Ready-made choices of the consent page.
const (
	ConnectorPresetRead = "read"
	ConnectorPresetCode = "code"
	ConnectorPresetFull = "full"
)

// ConnectorPresets lists the ready-made choices, in display order.
var ConnectorPresets = []string{ConnectorPresetRead, ConnectorPresetCode, ConnectorPresetFull}

// ConnectorPresetPermissions are the permissions of a ready-made choice for
// a user (admin: an instance admin). The switches for destructive actions
// and Git access are apart and never part of one.
func ConnectorPresetPermissions(name string, admin bool) AppPermissions {
	switch name {
	case ConnectorPresetRead:
		p := ConnectorDefaults([]string{ConnectorScopeRepoRead, ConnectorScopeUserRead}, admin)
		p[AppDeployments] = AppRead
		return p
	case ConnectorPresetCode:
		p := ConnectorDefaults([]string{ConnectorScopeRepoWrite, ConnectorScopeUserRead}, admin)
		p[AppChecks], p[AppStatuses], p[AppDeployments] = AppRead, AppRead, AppRead
		return p
	case ConnectorPresetFull:
		p := AppPermissions{AppMetadata: AppRead}
		for _, n := range slices.Concat(ConnectorRepoAreas, ConnectorAccountAreas) {
			if n != ConnectorAdmin || admin {
				p[n] = AppWrite
			}
		}
		return p
	}
	return nil
}

// KnownConnectorPermission reports whether name is a permission a
// connector grant can hold.
func KnownConnectorPermission(name string) bool {
	return name == AppMetadata || slices.Contains(ConnectorRepoAreas, name) || slices.Contains(ConnectorAccountAreas, name)
}

// ConnectorWriteOnly reports whether permission name has no read level.
func ConnectorWriteOnly(name string) bool { return slices.Contains(appWriteOnly, name) }

// NormalizeConnectorPermissions validates p: known names, levels read or
// write ("none" or "" drops the entry) and metadata always readable. The
// admin area needs admin (the user is an instance admin).
func NormalizeConnectorPermissions(p AppPermissions, admin bool) (AppPermissions, error) {
	out := AppPermissions{AppMetadata: AppRead}
	for k, v := range p {
		if !KnownConnectorPermission(k) {
			return nil, fmt.Errorf("unknown permission %q", k)
		}
		switch v {
		case "", "none":
			if k != AppMetadata {
				delete(out, k)
			}
		case AppRead, AppWrite:
			if k == AppMetadata {
				continue
			}
			if v == AppRead && slices.Contains(appWriteOnly, k) {
				return nil, fmt.Errorf("permission %q can only be write", k)
			}
			if k == ConnectorAdmin && !admin {
				return nil, fmt.Errorf("the admin area needs an instance admin")
			}
			out[k] = v
		default:
			return nil, fmt.Errorf("permission %q: level must be read or write", k)
		}
	}
	return out, nil
}

// ConnectorHasRepoAccess reports whether p holds any repository
// permission besides metadata.
func ConnectorHasRepoAccess(p AppPermissions) bool {
	return slices.ContainsFunc(ConnectorRepoAreas, func(n string) bool { return level(p[n]) > 0 })
}

// ConnectorTokenScopes are the token scopes (auth.Scope*) a connector
// grant with p amounts to, so that the scope requirement of each REST
// operation applies as for personal access tokens. admin is whether the
// user is an instance admin.
func ConnectorTokenScopes(p AppPermissions, admin bool) []string {
	var out []string
	repo, user := 0, 0
	for _, n := range ConnectorRepoAreas {
		repo = max(repo, level(p[n]))
	}
	for _, n := range []string{ConnectorProfile, ConnectorNotifications, ConnectorTodos, ConnectorOrgs} {
		user = max(user, level(p[n]))
	}
	if repo >= 1 {
		out = append(out, ConnectorScopeRepoRead)
	}
	if repo >= 2 {
		out = append(out, ConnectorScopeRepoWrite)
	}
	if user >= 1 {
		out = append(out, ConnectorScopeUserRead)
	}
	if user >= 2 {
		out = append(out, ConnectorScopeUserWrite)
	}
	if p.Has(AppActions, AppWrite) || p.Has(AppWorkflows, AppWrite) {
		out = append(out, "actions:write")
	}
	if admin && level(p[ConnectorAdmin]) > 0 {
		out = append(out, ConnectorScopeAdmin)
	}
	return out
}
