package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// Requests of the AI connections for more access. A connection asks (a call
// was refused, or the request_access tool); the user approves or denies in
// the browser. Nothing is granted before that, and an approval adds exactly
// what was asked for.

const (
	// AccessRequestTTL is how long a request waits for the user.
	AccessRequestTTL = 24 * time.Hour
	// maxPendingRequests bounds the requests of a connection that wait.
	maxPendingRequests = 10
	// deniedQuiet is how long the same request is not made again after a
	// denial.
	deniedQuiet    = time.Hour
	maxAccessRepos = 20
	maxReasonRunes = 300
)

// Audit actions of the requests.
const (
	ActionConnectorAccessRequested = "connector.access_requested"
	ActionConnectorAccessApproved  = "connector.access_approved"
	ActionConnectorAccessDenied    = "connector.access_denied"
)

// Errors of the requests.
var (
	// ErrAccessDenied: the user has just denied the same request.
	ErrAccessDenied = errors.New("the user denied this access a short time ago")
	// ErrAccessPending: too many requests wait for the user.
	ErrAccessPending = fmt.Errorf("the connection already has %d requests waiting for the user", maxPendingRequests)
	// ErrAccessDecided: the request was decided or has expired.
	ErrAccessDecided = errors.New("this request was already decided or has expired")
)

// AccessNeed is what a connection asks for on top of its grant.
type AccessNeed struct {
	Permissions authz.AppPermissions
	// Repos are "owner/name", as the app wrote them.
	Repos       []string
	Destructive bool
	GitAccess   bool
}

// Empty reports whether nothing is asked for.
func (n AccessNeed) Empty() bool {
	return len(n.Permissions) == 0 && len(n.Repos) == 0 && !n.Destructive && !n.GitAccess
}

func (n AccessNeed) equal(m AccessNeed) bool {
	return n.Destructive == m.Destructive && n.GitAccess == m.GitAccess && slices.Equal(n.Repos, m.Repos) &&
		n.Permissions.Covers(m.Permissions) && m.Permissions.Covers(n.Permissions)
}

// States of a request.
const (
	AccessPending  = "pending"
	AccessApproved = "approved"
	AccessDenied   = "denied"
	AccessExpired  = "expired"
)

// AccessRequest is a request for more access.
type AccessRequest struct {
	ID             uuid.UUID
	ConnectionID   uuid.UUID
	ConnectionName string
	Client         ConnectorClient
	AccessNeed
	// Reason was written by the app: plain text nobody verified.
	Reason    string
	Tool      string
	State     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

// RequestAccess records what the connection of p asks for and returns the
// request, the pending one when it asked already. What the connection has is
// left out; without anything missing the request is empty (ID uuid.Nil).
func (s *Service) RequestAccess(ctx context.Context, p auth.Principal, need AccessNeed, reason, tool, ip string) (AccessRequest, error) {
	g := p.Connector
	if g == nil {
		return AccessRequest{}, auth.ErrNoToken
	}
	need, err := missing(p, need)
	if err != nil || need.Empty() {
		return AccessRequest{}, err
	}
	raw, err := json.Marshal(need.Permissions)
	if err != nil {
		return AccessRequest{}, fmt.Errorf("encode permissions: %w", err)
	}
	id, err := newID()
	if err != nil {
		return AccessRequest{}, err
	}
	var row dbgen.ConnectorAccessRequest
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		// One at a time, for the limit and to find the same request.
		if err := q.LockConnectorGrant(ctx, g.ID); err != nil {
			return fmt.Errorf("lock connector grant: %w", err)
		}
		recent, err := q.ListRecentAccessRequests(ctx, dbgen.ListRecentAccessRequestsParams{GrantID: g.ID,
			DeniedAfter: pgTime(s.now().Add(-deniedQuiet))})
		if err != nil {
			return fmt.Errorf("list access requests: %w", err)
		}
		pending := 0
		for _, r := range recent {
			n, err := needOf(r)
			if err != nil {
				return err
			}
			if !r.DecidedAt.Valid {
				pending++
			}
			if !n.equal(need) {
				continue
			}
			if r.DecidedAt.Valid {
				return ErrAccessDenied
			}
			row = r
			return nil
		}
		if pending >= maxPendingRequests {
			return ErrAccessPending
		}
		row, err = q.InsertAccessRequest(ctx, dbgen.InsertAccessRequestParams{ID: id, GrantID: g.ID, Permissions: raw,
			Repos: need.Repos, Destructive: need.Destructive, GitAccess: need.GitAccess, Reason: plainText(reason, maxReasonRunes),
			Tool: plainText(tool, 100), ExpiresAt: pgTime(s.now().Add(AccessRequestTTL))})
		if err != nil {
			return fmt.Errorf("insert access request: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: ActionConnectorAccessRequested,
			TargetType: "connector_grant", TargetID: g.ID.String(), IP: ip, Data: needData(id, need)})
	})
	if err != nil {
		return AccessRequest{}, err
	}
	return accessRequestOf(row, s.now())
}

func needData(id uuid.UUID, n AccessNeed) map[string]any {
	return map[string]any{"request_id": id.String(), "permissions": n.Permissions, "repos": n.Repos,
		"destructive": n.Destructive, "git_access": n.GitAccess}
}

// missing validates what a connection asks for and leaves out what it has.
func missing(p auth.Principal, in AccessNeed) (AccessNeed, error) {
	out := AccessNeed{Permissions: authz.AppPermissions{}, Repos: []string{}}
	for name, level := range in.Permissions {
		if authz.ConnectorWriteOnly(name) {
			level = authz.AppWrite
		}
		switch {
		case !authz.KnownConnectorPermission(name) || level != authz.AppRead && level != authz.AppWrite:
			return AccessNeed{}, inputErr("unknown permission %s:%s", plainText(name, 40), plainText(level, 40))
		case name == authz.ConnectorAdmin && !p.IsAdmin():
			return AccessNeed{}, inputErr("the user is not an administrator of this instance")
		case !p.Connector.Permissions.Has(name, level):
			out.Permissions[name] = level
		}
	}
	for _, r := range in.Repos {
		r = strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(r), "/"), ".git"))
		owner, name, ok := strings.Cut(r, "/")
		if !ok || owner == "" || name == "" || len(r) > 200 || r != plainText(r, 200) || strings.ContainsAny(name, "/ ") {
			return AccessNeed{}, inputErr("a repository must be owner/name")
		}
		if !p.Connector.AllRepos && !slices.Contains(out.Repos, r) {
			out.Repos = append(out.Repos, r)
		}
	}
	if len(out.Repos) > maxAccessRepos {
		return AccessNeed{}, inputErr("ask for at most %d repositories at a time", maxAccessRepos)
	}
	slices.Sort(out.Repos)
	out.Destructive = in.Destructive && !p.Connector.Destructive
	out.GitAccess = in.GitAccess && !p.Connector.GitAccess
	return out, nil
}

// plainText makes text of an app safe to show: one line, without control
// and direction characters, at most limit characters.
func plainText(s string, limit int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r): // also bidi controls and zero-width characters
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > limit {
		s = string(r[:limit]) + "..."
	}
	return s
}

func needOf(r dbgen.ConnectorAccessRequest) (AccessNeed, error) {
	n := AccessNeed{Permissions: authz.AppPermissions{}, Repos: r.Repos, Destructive: r.Destructive, GitAccess: r.GitAccess}
	if err := json.Unmarshal(r.Permissions, &n.Permissions); err != nil {
		return n, fmt.Errorf("decode requested permissions: %w", err)
	}
	return n, nil
}

func accessRequestOf(r dbgen.ConnectorAccessRequest, now time.Time) (AccessRequest, error) {
	n, err := needOf(r)
	out := AccessRequest{ID: r.ID, ConnectionID: r.GrantID, AccessNeed: n, Reason: r.Reason, Tool: r.Tool,
		State: AccessPending, CreatedAt: r.CreatedAt.Time, ExpiresAt: r.ExpiresAt.Time}
	switch {
	case r.DecidedAt.Valid && r.Approved.Bool:
		out.State = AccessApproved
	case r.DecidedAt.Valid:
		out.State = AccessDenied
	case !r.ExpiresAt.Time.After(now):
		out.State = AccessExpired
	}
	return out, err
}

func userAccessRequest(r dbgen.GetUserAccessRequestRow, now time.Time) (AccessRequest, error) {
	out, err := accessRequestOf(dbgen.ConnectorAccessRequest{ID: r.ID, GrantID: r.GrantID, Permissions: r.Permissions, Repos: r.Repos,
		Destructive: r.Destructive, GitAccess: r.GitAccess, Reason: r.Reason, Tool: r.Tool, CreatedAt: r.CreatedAt,
		ExpiresAt: r.ExpiresAt, DecidedAt: r.DecidedAt, Approved: r.Approved}, now)
	out.ConnectionName = r.GrantName
	out.Client = ConnectorClient{ClientID: r.ClientID, Name: r.ClientName, ClientURI: r.HomepageUrl, LogoURI: r.LogoUrl,
		RedirectURIs: r.CallbackUrls, CreatedAt: r.ClientCreatedAt.Time}
	return out, err
}

// ListAccessRequests returns the requests that wait for userID, newest first.
func (s *Service) ListAccessRequests(ctx context.Context, userID uuid.UUID) ([]AccessRequest, error) {
	rows, err := s.q.ListUserAccessRequests(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list access requests: %w", err)
	}
	out := make([]AccessRequest, 0, len(rows))
	for _, r := range rows {
		a, err := userAccessRequest(dbgen.GetUserAccessRequestRow(r), s.now())
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

// GetAccessRequest returns a request made to userID, or ErrNotFound.
func (s *Service) GetAccessRequest(ctx context.Context, userID, id uuid.UUID) (AccessRequest, error) {
	r, err := s.q.GetUserAccessRequest(ctx, dbgen.GetUserAccessRequestParams{UserID: userID, RequestID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return AccessRequest{}, ErrNotFound
	}
	if err != nil {
		return AccessRequest{}, fmt.Errorf("get access request: %w", err)
	}
	return userAccessRequest(r, s.now())
}

// DecideAccessRequest records the decision of p on a request. Approving adds
// what it asks for to the connection; repos are the repositories it names,
// found as the user.
func (s *Service) DecideAccessRequest(ctx context.Context, p auth.Principal, id uuid.UUID, approve bool, repos []uuid.UUID, ip string) (AccessRequest, error) {
	req, err := s.GetAccessRequest(ctx, p.UserID, id)
	if err != nil {
		return AccessRequest{}, err
	}
	if approve && len(repos) == 0 && len(req.Permissions) == 0 && !req.Destructive && !req.GitAccess {
		return AccessRequest{}, inputErr("none of the repositories exists or is open to you")
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		cur, err := q.GetConnectorGrantForUpdate(ctx, dbgen.GetConnectorGrantForUpdateParams{GrantID: req.ConnectionID, UserID: p.UserID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get connector grant: %w", err)
		}
		n, err := q.DecideAccessRequest(ctx, dbgen.DecideAccessRequestParams{Approved: pgtype.Bool{Bool: approve, Valid: true}, RequestID: id})
		if err != nil {
			return fmt.Errorf("decide access request: %w", err)
		}
		if n == 0 {
			return ErrAccessDecided
		}
		action := ActionConnectorAccessDenied
		if approve {
			action = ActionConnectorAccessApproved
			up, err := widened(cur, req.AccessNeed, repos)
			if err != nil {
				return err
			}
			if err := s.changeGrant(ctx, q, p, cur, up, ip); err != nil {
				return err
			}
		}
		return audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: action, TargetType: "connector_grant",
			TargetID: cur.ID.String(), IP: ip, Data: needData(id, req.AccessNeed)})
	})
	if err != nil {
		return AccessRequest{}, err
	}
	return s.GetAccessRequest(ctx, p.UserID, id)
}

// widened is the change that adds need to cur. It never takes anything away.
func widened(cur dbgen.ConnectorGrant, need AccessNeed, repos []uuid.UUID) (ConnectionUpdate, error) {
	perms := authz.AppPermissions{}
	if err := json.Unmarshal(cur.Permissions, &perms); err != nil {
		return ConnectionUpdate{}, fmt.Errorf("decode connector permissions: %w", err)
	}
	for name, level := range need.Permissions {
		if !perms.Has(name, level) {
			perms[name] = level
		}
	}
	up := ConnectionUpdate{Permissions: perms}
	yes := true
	if need.Destructive {
		up.Destructive = &yes
	}
	if need.GitAccess {
		up.GitAccess = &yes
	}
	if cur.RepoSelection == RepoSelectionSelected && len(repos) > 0 {
		ids := slices.Clone(cur.RepoIds)
		for _, r := range repos {
			if !slices.Contains(ids, r) {
				ids = append(ids, r)
			}
		}
		up.RepoIDs = &ids
	}
	return up, nil
}
