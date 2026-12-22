package credentials

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/authz"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
)

// Connections: the connector grants as the user manages them (Settings >
// AI connections) and the registered clients as admins see them.

// Connection is a connector grant of a user.
type Connection struct {
	ID            uuid.UUID
	Client        ConnectorClient
	Permissions   authz.AppPermissions
	RepoSelection string
	Repos         []ConnectionRepo
	Owners        []ConnectionOwner
	Destructive   bool
	// ReconnectNeeded: no sign-in of the client is valid any more; the
	// grant waits for the next one.
	ReconnectNeeded bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
	LastUsedAt      *time.Time
}

// ConnectionRepo is a repository selected in a connection.
type ConnectionRepo struct {
	ID    uuid.UUID
	Owner string
	Name  string
}

// ConnectionOwner is a whole user or organization selected in a
// connection.
type ConnectionOwner struct {
	ID   uuid.UUID
	Name string
	Kind string
}

// connectionRow holds the grant columns shared by the queries.
type connectionRow struct {
	ID            uuid.UUID
	Permissions   []byte
	RepoSelection string
	RepoIds       []uuid.UUID
	OwnerIds      []uuid.UUID
	Destructive   bool
	Reconnect     bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
	LastUsedAt    *time.Time
}

// connection resolves the names of the repositories and owners of a grant.
// Deleted ones are left out.
func (s *Service) connection(ctx context.Context, c ConnectorClient, r connectionRow) (Connection, error) {
	perms := authz.AppPermissions{}
	if err := json.Unmarshal(r.Permissions, &perms); err != nil {
		return Connection{}, fmt.Errorf("decode connector permissions: %w", err)
	}
	out := Connection{ID: r.ID, Client: c, Permissions: perms, RepoSelection: r.RepoSelection, Destructive: r.Destructive,
		ReconnectNeeded: r.Reconnect, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, LastUsedAt: r.LastUsedAt,
		Repos: []ConnectionRepo{}, Owners: []ConnectionOwner{}}
	if len(r.RepoIds) > 0 {
		rows, err := s.q.ListRepoNamesByIDs(ctx, r.RepoIds)
		if err != nil {
			return Connection{}, fmt.Errorf("list repos: %w", err)
		}
		for _, x := range rows {
			out.Repos = append(out.Repos, ConnectionRepo{ID: x.ID, Owner: x.Owner, Name: x.Name})
		}
	}
	if len(r.OwnerIds) > 0 {
		rows, err := s.q.ListNamespacesByIDs(ctx, r.OwnerIds)
		if err != nil {
			return Connection{}, fmt.Errorf("list owners: %w", err)
		}
		for _, x := range rows {
			out.Owners = append(out.Owners, ConnectionOwner{ID: x.ID, Name: x.Name, Kind: x.Kind})
		}
	}
	return out, nil
}

func connectionOf(r dbgen.ListUserConnectorGrantsRow) (ConnectorClient, connectionRow) {
	c := ConnectorClient{ID: r.AppID, ClientID: r.ClientID, Name: r.ClientName, ClientURI: r.HomepageUrl,
		LogoURI: r.LogoUrl, RedirectURIs: r.CallbackUrls}
	return c, connectionRow{ID: r.ID, Permissions: r.Permissions, RepoSelection: r.RepoSelection, RepoIds: r.RepoIds,
		OwnerIds: r.OwnerIds, Destructive: r.Destructive, Reconnect: r.ReconnectNeeded, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time,
		LastUsedAt: ts(r.LastUsedAt)}
}

// ListConnections returns the connections of userID, last used first.
func (s *Service) ListConnections(ctx context.Context, userID uuid.UUID) ([]Connection, error) {
	rows, err := s.q.ListUserConnectorGrants(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list connector grants: %w", err)
	}
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		c, row := connectionOf(r)
		conn, err := s.connection(ctx, c, row)
		if err != nil {
			return nil, err
		}
		out = append(out, conn)
	}
	return out, nil
}

// GetConnection returns a connection of userID, or ErrNotFound.
func (s *Service) GetConnection(ctx context.Context, userID, id uuid.UUID) (Connection, error) {
	r, err := s.q.GetUserConnectorGrant(ctx, dbgen.GetUserConnectorGrantParams{UserID: userID, GrantID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, ErrNotFound
	}
	if err != nil {
		return Connection{}, fmt.Errorf("get connector grant: %w", err)
	}
	c, row := connectionOf(dbgen.ListUserConnectorGrantsRow(r))
	return s.connection(ctx, c, row)
}

// ConnectionEvent is something a connection did, or a change of its grant.
type ConnectionEvent struct {
	ID     uuid.UUID
	At     time.Time
	Action string
	// Tool, Repo and Outcome describe a tool call; empty for the others.
	Tool    string
	Repo    string
	Outcome string
}

// ConnectionUsage counts the tool calls of a connection.
type ConnectionUsage struct {
	LastHour, LastDay, FailedLastDay int64
	// HourlyLimit is mcp.calls_per_hour.
	HourlyLimit int
}

// ConnectionActivity returns up to limit events of a connection of userID,
// newest first and older than before (uuid.Nil: the newest), whether there
// are more, and its usage. It reads the audit log, which holds no arguments
// and no content.
func (s *Service) ConnectionActivity(ctx context.Context, userID, id, before uuid.UUID, limit int) ([]ConnectionEvent, bool, ConnectionUsage, error) {
	usage := ConnectionUsage{HourlyLimit: s.callsPerHour}
	if _, err := s.q.GetUserConnectorGrant(ctx, dbgen.GetUserConnectorGrantParams{UserID: userID, GrantID: id}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, usage, ErrNotFound
		}
		return nil, false, usage, fmt.Errorf("get connector grant: %w", err)
	}
	rows, err := s.q.ListConnectorActivity(ctx, dbgen.ListConnectorActivityParams{GrantID: id.String(),
		Before: uuid.NullUUID{UUID: before, Valid: before != uuid.Nil}, MaxRows: int32(limit + 1)}) //nolint:gosec // at most 100
	if err != nil {
		return nil, false, usage, fmt.Errorf("list connector activity: %w", err)
	}
	more := len(rows) > limit
	rows = rows[:min(len(rows), limit)]
	out := make([]ConnectionEvent, 0, len(rows))
	for _, r := range rows {
		var data struct {
			Tool    string `json:"tool"`
			Repo    string `json:"repo"`
			Outcome string `json:"outcome"`
		}
		if err := json.Unmarshal(r.Data, &data); err != nil {
			return nil, false, usage, fmt.Errorf("decode audit data: %w", err)
		}
		out = append(out, ConnectionEvent{ID: r.ID, At: r.At.Time, Action: r.Action, Tool: data.Tool, Repo: data.Repo,
			Outcome: data.Outcome})
	}
	now := s.now()
	u, err := s.q.GetConnectorUsage(ctx, dbgen.GetConnectorUsageParams{HourAgo: pgTime(now.Add(-time.Hour)),
		GrantID: id.String(), SinceID: uuidAt(now.Add(-24 * time.Hour))})
	if err != nil {
		return nil, false, usage, fmt.Errorf("get connector usage: %w", err)
	}
	usage.LastHour, usage.LastDay, usage.FailedLastDay = u.LastHour, u.Total, u.Failed
	return out, more, usage, nil
}

// uuidAt is the lowest UUIDv7 made at t: ids after it are newer.
func uuidAt(t time.Time) uuid.UUID {
	var id uuid.UUID
	ms := t.UnixMilli()
	for i := range 6 {
		id[i] = byte(ms >> (40 - 8*i)) //nolint:gosec // the 48-bit timestamp, byte by byte
	}
	id[6], id[8] = 0x70, 0x80
	return id
}

// ConnectionUpdate changes a connection; nil fields stay.
type ConnectionUpdate struct {
	Permissions   authz.AppPermissions
	RepoSelection *string
	RepoIDs       *[]uuid.UUID
	OwnerIDs      *[]uuid.UUID
	Destructive   *bool
}

// UpdateConnection changes a connection of p. Its tokens keep working with
// the new permissions from their next request.
func (s *Service) UpdateConnection(ctx context.Context, p auth.Principal, id uuid.UUID, in ConnectionUpdate, ip string) (Connection, error) {
	cur, err := s.GetConnection(ctx, p.UserID, id)
	if err != nil {
		return Connection{}, err
	}
	perms, selection, destructive := cur.Permissions, cur.RepoSelection, cur.Destructive
	repoIDs := make([]uuid.UUID, 0, len(cur.Repos))
	for _, r := range cur.Repos {
		repoIDs = append(repoIDs, r.ID)
	}
	ownerIDs := make([]uuid.UUID, 0, len(cur.Owners))
	for _, o := range cur.Owners {
		ownerIDs = append(ownerIDs, o.ID)
	}
	if in.Permissions != nil {
		perms = in.Permissions
	}
	if in.RepoSelection != nil {
		selection = *in.RepoSelection
	}
	if in.RepoIDs != nil {
		repoIDs = *in.RepoIDs
	}
	if in.OwnerIDs != nil {
		ownerIDs = *in.OwnerIDs
	}
	if in.Destructive != nil {
		destructive = *in.Destructive
	}
	spec, err := s.grantInput(ctx, p, perms, selection, repoIDs, ownerIDs, destructive)
	if err != nil {
		return Connection{}, err
	}
	raw, err := json.Marshal(spec.perms)
	if err != nil {
		return Connection{}, fmt.Errorf("encode permissions: %w", err)
	}
	err = s.tx(ctx, func(q *dbgen.Queries) error {
		n, err := q.UpdateConnectorGrant(ctx, dbgen.UpdateConnectorGrantParams{Permissions: raw, RepoSelection: spec.selection,
			RepoIds: spec.repoIDs, OwnerIds: spec.ownerIDs, Destructive: spec.destructive, UserID: p.UserID, GrantID: id})
		if err != nil {
			return fmt.Errorf("update connector grant: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, q, audit.Event{Actor: p.UserID, Action: ActionConnectorGrantUpdated,
			TargetType: "connector_grant", TargetID: id.String(), IP: ip, Data: grantData(cur.Client.ClientID, spec)})
	})
	if err != nil {
		return Connection{}, err
	}
	return s.GetConnection(ctx, p.UserID, id)
}

// RevokeConnection deletes a connection of userID with its tokens.
func (s *Service) RevokeConnection(ctx context.Context, userID, id uuid.UUID, ip string) error {
	return s.tx(ctx, func(q *dbgen.Queries) error {
		appID, err := q.DeleteUserConnectorGrant(ctx, dbgen.DeleteUserConnectorGrantParams{UserID: userID, GrantID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("delete connector grant: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: userID, Action: ActionConnectorGrantRevoked,
			TargetType: "connector_grant", TargetID: id.String(), IP: ip,
			Data: map[string]any{"app_id": appID.String(), "by": "user"}})
	})
}

// ListConnectorClients returns the registered MCP clients (admins).
func (s *Service) ListConnectorClients(ctx context.Context) ([]ConnectorClient, error) {
	rows, err := s.q.ListConnectorClients(ctx)
	if err != nil {
		return nil, fmt.Errorf("list connector clients: %w", err)
	}
	out := make([]ConnectorClient, 0, len(rows))
	for _, r := range rows {
		out = append(out, ConnectorClient{ID: r.ID, ClientID: r.ClientID, Name: r.Name, ClientURI: r.HomepageUrl,
			LogoURI: r.LogoUrl, RedirectURIs: r.CallbackUrls, CreatedAt: r.CreatedAt.Time, LastUsedAt: ts(r.LastUsedAt),
			Users: int(r.Users)})
	}
	return out, nil
}

// DeleteConnectorClient removes a registered MCP client with every
// connection and token of it (admins).
func (s *Service) DeleteConnectorClient(ctx context.Context, actor uuid.UUID, clientID, ip string) error {
	return s.tx(ctx, func(q *dbgen.Queries) error {
		row, err := q.DeleteConnectorClient(ctx, clientID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("delete connector client: %w", err)
		}
		return audit.Record(ctx, q, audit.Event{Actor: actor, Action: ActionConnectorClientDeleted, TargetType: "oauth_app",
			TargetID: row.ID.String(), IP: ip, Data: map[string]any{"client_id": clientID, "name": row.Name}})
	})
}

// ConnectorCleanupArgs removes the connector clients never used and the
// expired refresh tokens.
type ConnectorCleanupArgs struct{}

func (ConnectorCleanupArgs) Kind() string { return "connector_cleanup" }

// ConnectorCleanupInterval is how often ConnectorCleanupArgs runs.
const ConnectorCleanupInterval = 24 * time.Hour

// ConnectorJobsOption registers the daily connector cleanup.
func ConnectorJobsOption(pool *pgxpool.Pool, log *slog.Logger) jobs.Option {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return func(r *jobs.Registry) {
		river.AddWorker(r.Workers, &connectorCleanupWorker{q: dbgen.New(pool), log: log})
		r.Periodic = append(r.Periodic, river.NewPeriodicJob(river.PeriodicInterval(ConnectorCleanupInterval),
			func() (river.JobArgs, *river.InsertOpts) { return ConnectorCleanupArgs{}, nil },
			&river.PeriodicJobOpts{RunOnStart: true}))
	}
}

type connectorCleanupWorker struct {
	river.WorkerDefaults[ConnectorCleanupArgs]
	q   *dbgen.Queries
	log *slog.Logger
}

func (w *connectorCleanupWorker) Work(ctx context.Context, _ *river.Job[ConnectorCleanupArgs]) error {
	clients, err := w.q.DeleteStaleConnectorClients(ctx, pgTime(time.Now().Add(-ConnectorStaleAfter)))
	if err != nil {
		return fmt.Errorf("delete stale connector clients: %w", err)
	}
	refresh, err := w.q.DeleteExpiredRefreshTokens(ctx)
	if err != nil {
		return fmt.Errorf("delete expired refresh tokens: %w", err)
	}
	if clients+refresh > 0 {
		w.log.InfoContext(ctx, "connector cleanup", "clients", clients, "refresh_tokens", refresh)
	}
	return nil
}
