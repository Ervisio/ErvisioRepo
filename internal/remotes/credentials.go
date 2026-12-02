package remotes

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
)

// maxSecretLen bounds a token or a password.
const maxSecretLen = 4096

// Credential is a saved credential, without its secret.
type Credential struct {
	ID               uuid.UUID
	Owner, OwnerKind string
	Name             string
	Provider         string
	// Host is the only host the credential is sent to.
	Host     string
	Kind     string
	Username string
	// PublicKey is the SSH key to register on the remote (kind ssh).
	PublicKey string
	// HostKey is the SSH host key pinned at the first connection ("" until
	// then).
	HostKey    string
	CreatedAt  time.Time
	UpdatedAt  time.Time
	LastUsedAt *time.Time
	// LastCheckedAt, LastCheckOK and LastCheckError are the result of the
	// last CheckCredential (nil and "" until the first).
	LastCheckedAt  *time.Time
	LastCheckOK    *bool
	LastCheckError string
}

func toCredential(c dbgen.RemoteCredential, owner, ownerKind string) Credential {
	return Credential{ID: c.ID, Owner: owner, OwnerKind: ownerKind, Name: c.Name, Provider: c.Provider,
		Host: c.Host, Kind: c.Kind, Username: c.Username, PublicKey: c.PublicKey, HostKey: c.HostKey,
		CreatedAt: c.CreatedAt.Time, UpdatedAt: c.UpdatedAt.Time, LastUsedAt: ts(c.LastUsedAt),
		LastCheckedAt: ts(c.LastCheckedAt), LastCheckOK: boolPtr(c.LastCheckOk), LastCheckError: c.LastCheckError}
}

func boolPtr(b pgtype.Bool) *bool {
	if !b.Valid {
		return nil
	}
	return &b.Bool
}

// CredentialInput creates a credential.
type CredentialInput struct {
	// Owner is the user or organization that owns it (the caller when
	// empty).
	Owner string
	Name  string
	// Host is the server the credential is for; URL can give it instead
	// (with the provider).
	Host string
	URL  string
	// Provider is detected from the host when empty.
	Provider string
	Kind     string
	Username string
	// Secret is the token or the password; SSH credentials get a new key
	// pair instead.
	Secret string
}

// CredentialUpdate changes a credential; nil fields stay.
type CredentialUpdate struct {
	Name     *string
	Username *string
	Secret   *string
	// RegenerateKey replaces the key pair of an SSH credential.
	RegenerateKey bool
	// ResetHostKey forgets the pinned host key: the next connection pins
	// the key the server shows then.
	ResetHostKey bool
}

func checkCredName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", invalidf("name must be 1 to 100 characters")
	}
	return name, nil
}

func checkUsername(u string) (string, error) {
	u = strings.TrimSpace(u)
	if len(u) > 255 || strings.ContainsAny(u, ":\r\n\x00") {
		return "", invalidf("invalid username")
	}
	return u, nil
}

func checkSecret(s string) error {
	if s == "" || len(s) > maxSecretLen || strings.ContainsAny(s, "\r\n\x00") {
		return invalidf("the token or password is missing or invalid")
	}
	return nil
}

// ownerNamespace resolves the owner of credentials for who.
func (s *Service) ownerNamespace(ctx context.Context, who auth.Principal, owner string) (dbgen.GetNamespaceByNameRow, error) {
	if owner == "" {
		owner = who.Username
	}
	ns, err := s.q.GetNamespaceByName(ctx, owner)
	if noRows(err) {
		return ns, ErrNotFound
	}
	if err != nil {
		return ns, fmt.Errorf("get namespace: %w", err)
	}
	ok, err := s.canManage(ctx, who, ns.ID, ns.Kind)
	if err != nil {
		return ns, err
	}
	if !ok {
		return ns, ErrNotFound
	}
	return ns, nil
}

// ListCredentials returns the credentials of owner (the caller when empty).
func (s *Service) ListCredentials(ctx context.Context, who auth.Principal, owner string) ([]Credential, error) {
	ns, err := s.ownerNamespace(ctx, who, owner)
	if err != nil {
		return nil, err
	}
	rows, err := s.q.ListRemoteCredentials(ctx, ns.ID)
	if err != nil {
		return nil, fmt.Errorf("list remote credentials: %w", err)
	}
	out := make([]Credential, 0, len(rows))
	for _, r := range rows {
		out = append(out, toCredential(r.RemoteCredential, r.OwnerName, r.OwnerKind))
	}
	return out, nil
}

// CreateCredential saves a credential, its secret sealed. An SSH
// credential gets a new ed25519 key pair whose public key is returned.
func (s *Service) CreateCredential(ctx context.Context, who auth.Principal, in CredentialInput) (Credential, error) {
	if !s.seal.OK() {
		return Credential{}, ErrNoMasterKey
	}
	ns, err := s.ownerNamespace(ctx, who, in.Owner)
	if err != nil {
		return Credential{}, err
	}
	name, err := checkCredName(in.Name)
	if err != nil {
		return Credential{}, err
	}
	host, provider := strings.ToLower(strings.TrimSpace(in.Host)), in.Provider
	if in.URL != "" {
		u, err := ParseURL(in.URL)
		if err != nil {
			return Credential{}, err
		}
		host = u.Host
		if provider == "" {
			provider = s.Detect(ctx, u, "")
		}
	}
	if host == "" || !validHost(host) {
		return Credential{}, invalidf("host is required (or a repository URL)")
	}
	if err := s.guard.CheckHost(host); err != nil {
		return Credential{}, ErrBlocked
	}
	if provider == "" {
		provider = providerOfHost(host)
	}
	if !slices.Contains(Providers, provider) {
		return Credential{}, invalidf("unknown provider %q", provider)
	}
	username, err := checkUsername(in.Username)
	if err != nil {
		return Credential{}, err
	}
	id := uuid.New()
	var secret []byte
	public := ""
	switch in.Kind {
	case KindToken:
		if err := checkSecret(in.Secret); err != nil {
			return Credential{}, err
		}
		secret = []byte(in.Secret)
	case KindBasic:
		if username == "" {
			return Credential{}, invalidf("username is required for a basic credential")
		}
		if err := checkSecret(in.Secret); err != nil {
			return Credential{}, err
		}
		secret = []byte(in.Secret)
	case KindSSH:
		if in.Secret != "" {
			return Credential{}, invalidf("SSH credentials get a key generated by the server: do not send one")
		}
		if username == "" {
			username = "git"
		}
		priv, pub, err := GenerateKey(name)
		if err != nil {
			return Credential{}, err
		}
		secret, public = priv, pub
	default:
		return Credential{}, invalidf("kind must be token, basic or ssh")
	}
	sealed, err := s.seal.Seal(secret, id, purposeSecret)
	if err != nil {
		return Credential{}, err
	}
	row, err := s.q.InsertRemoteCredential(ctx, dbgen.InsertRemoteCredentialParams{ID: id, OwnerID: ns.ID,
		Name: name, Provider: provider, Host: host, Kind: in.Kind, Username: username, Secret: sealed,
		PublicKey: public, CreatedBy: nullUser(who.UserID)})
	if isUnique(err) {
		return Credential{}, ErrNameTaken
	}
	if err != nil {
		return Credential{}, fmt.Errorf("insert remote credential: %w", err)
	}
	s.o.Log.InfoContext(ctx, "remote credential created", "credential", id, "owner", ns.Name, "kind", in.Kind, "host", host)
	return toCredential(row, ns.Name, ns.Kind), nil
}

// managed loads a credential who manages.
func (s *Service) managed(ctx context.Context, who auth.Principal, id uuid.UUID) (dbgen.GetRemoteCredentialRow, error) {
	row, err := s.q.GetRemoteCredential(ctx, id)
	if noRows(err) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, fmt.Errorf("get remote credential: %w", err)
	}
	ok, err := s.canManage(ctx, who, row.RemoteCredential.OwnerID, row.OwnerKind)
	if err != nil {
		return row, err
	}
	if !ok {
		return row, ErrNotFound
	}
	return row, nil
}

// GetCredential returns a credential who manages.
func (s *Service) GetCredential(ctx context.Context, who auth.Principal, id uuid.UUID) (Credential, error) {
	row, err := s.managed(ctx, who, id)
	if err != nil {
		return Credential{}, err
	}
	return toCredential(row.RemoteCredential, row.OwnerName, row.OwnerKind), nil
}

// UpdateCredential changes a credential who manages.
func (s *Service) UpdateCredential(ctx context.Context, who auth.Principal, id uuid.UUID, in CredentialUpdate) (Credential, error) {
	row, err := s.managed(ctx, who, id)
	if err != nil {
		return Credential{}, err
	}
	c := row.RemoteCredential
	p := dbgen.UpdateRemoteCredentialParams{ID: c.ID, Name: c.Name, Username: c.Username, Secret: c.Secret,
		PublicKey: c.PublicKey, HostKey: c.HostKey}
	if in.Name != nil {
		if p.Name, err = checkCredName(*in.Name); err != nil {
			return Credential{}, err
		}
	}
	if in.Username != nil {
		if p.Username, err = checkUsername(*in.Username); err != nil {
			return Credential{}, err
		}
		if p.Username == "" && c.Kind != KindToken {
			return Credential{}, invalidf("username is required for this kind of credential")
		}
	}
	if in.Secret != nil || in.RegenerateKey {
		if !s.seal.OK() {
			return Credential{}, ErrNoMasterKey
		}
	}
	switch {
	case in.Secret != nil && c.Kind == KindSSH:
		return Credential{}, invalidf("SSH credentials have no secret to set: regenerate the key instead")
	case in.Secret != nil:
		if err := checkSecret(*in.Secret); err != nil {
			return Credential{}, err
		}
		if p.Secret, err = s.seal.Seal([]byte(*in.Secret), c.ID, purposeSecret); err != nil {
			return Credential{}, err
		}
	case in.RegenerateKey && c.Kind != KindSSH:
		return Credential{}, invalidf("only SSH credentials have a key pair")
	case in.RegenerateKey:
		priv, pub, err := GenerateKey(p.Name)
		if err != nil {
			return Credential{}, err
		}
		if p.Secret, err = s.seal.Seal(priv, c.ID, purposeSecret); err != nil {
			return Credential{}, err
		}
		p.PublicKey = pub
	}
	if in.ResetHostKey {
		p.HostKey = ""
	}
	out, err := s.q.UpdateRemoteCredential(ctx, p)
	if isUnique(err) {
		return Credential{}, ErrNameTaken
	}
	if err != nil {
		return Credential{}, fmt.Errorf("update remote credential: %w", err)
	}
	return toCredential(out, row.OwnerName, row.OwnerKind), nil
}

// DeleteCredential removes a credential who manages; ErrInUse while a
// link or an upstream needs it.
func (s *Service) DeleteCredential(ctx context.Context, who auth.Principal, id uuid.UUID) error {
	if _, err := s.managed(ctx, who, id); err != nil {
		return err
	}
	n, err := s.q.CountRemoteCredentialUses(ctx, uuid.NullUUID{UUID: id, Valid: true})
	if err != nil {
		return fmt.Errorf("count credential uses: %w", err)
	}
	if n > 0 {
		return ErrInUse
	}
	if _, err := s.q.DeleteRemoteCredential(ctx, id); err != nil {
		return fmt.Errorf("delete remote credential: %w", err)
	}
	return nil
}

// CheckCredential tries a credential: against the repository at rawURL
// when given (git ls-remote), else against the API of its provider (a
// token or a password) or the SSH server of its host (an SSH key, whose
// host key is pinned on the way). ok is false with a message safe to show
// when the remote refuses it. The result is kept on the credential.
func (s *Service) CheckCredential(ctx context.Context, who auth.Principal, id uuid.UUID, rawURL string) (bool, string, error) {
	row, err := s.managed(ctx, who, id)
	if err != nil {
		return false, "", err
	}
	ok, detail, err := s.check(ctx, row.RemoteCredential, rawURL)
	if err != nil {
		return false, "", err
	}
	detail = strings.ToValidUTF8(detail, "")
	if len(detail) > maxCheckError {
		detail = strings.ToValidUTF8(detail[:maxCheckError], "")
	}
	err = s.q.SetRemoteCredentialCheck(ctx, dbgen.SetRemoteCredentialCheckParams{ID: id,
		LastCheckOk: pgtype.Bool{Bool: ok, Valid: true}, LastCheckError: detail})
	if err != nil {
		return false, "", fmt.Errorf("save credential check: %w", err)
	}
	return ok, detail, nil
}

// maxCheckError bounds the stored message of a failed check.
const maxCheckError = 1000

func (s *Service) check(ctx context.Context, c dbgen.RemoteCredential, rawURL string) (bool, string, error) {
	if rawURL != "" {
		u, err := ParseURL(rawURL)
		if err != nil {
			return false, "", err
		}
		r, err := s.Open(ctx, Ref{CredentialID: c.ID}, u, c.Provider)
		if err != nil {
			return false, SafeError(err), nil
		}
		if _, err := r.LsRemote(ctx); err != nil {
			return false, SafeError(err), nil
		}
		return true, "", nil
	}
	if c.Kind == KindSSH {
		r, err := s.Open(ctx, Ref{CredentialID: c.ID}, URL{Scheme: "ssh", Host: c.Host, User: c.Username, Path: "/"}, c.Provider)
		if err != nil {
			return false, SafeError(err), nil
		}
		if err := r.checkSSH(ctx); err != nil {
			return false, SafeError(err), nil
		}
		return true, "", nil
	}
	r, err := s.Open(ctx, Ref{CredentialID: c.ID}, URL{Scheme: "https", Host: c.Host, Path: "/"}, c.Provider)
	if err != nil {
		return false, SafeError(err), nil
	}
	api, ok := r.API()
	if !ok || r.Provider == ProviderSourceForge {
		return false, "this credential can only be checked against a repository URL", nil
	}
	if err := api.CheckAuth(ctx); err != nil {
		return false, SafeError(err), nil
	}
	return true, "", nil
}

// Ref names the credential of a remote: a saved credential, a GitHub
// connection, or neither (anonymous access to a public repository).
type Ref struct {
	CredentialID       uuid.UUID
	GitHubConnectionID uuid.UUID
}

// None reports whether the remote is accessed anonymously.
func (r Ref) None() bool { return r.CredentialID == uuid.Nil && r.GitHubConnectionID == uuid.Nil }

// CredentialNull is CredentialID as a nullable column.
func (r Ref) CredentialNull() uuid.NullUUID {
	return uuid.NullUUID{UUID: r.CredentialID, Valid: r.CredentialID != uuid.Nil}
}

// ConnectionNull is GitHubConnectionID as a nullable column.
func (r Ref) ConnectionNull() uuid.NullUUID {
	return uuid.NullUUID{UUID: r.GitHubConnectionID, Valid: r.GitHubConnectionID != uuid.Nil}
}

// Authorize checks that who may use ref for a repository of the namespace
// ownerID and that it suits the remote u: a saved credential of that
// namespace, of the caller or of a namespace the caller manages, for the
// host of u; or a GitHub connection the caller may use, for the server of
// u. It returns the provider the credential is for ("" without one).
func (s *Service) Authorize(ctx context.Context, who auth.Principal, ref Ref, ownerID uuid.UUID, u URL) (string, error) {
	if ref.CredentialID != uuid.Nil && ref.GitHubConnectionID != uuid.Nil {
		return "", invalidf("give a credential or a GitHub connection, not both")
	}
	switch {
	case ref.CredentialID != uuid.Nil:
		row, err := s.q.GetRemoteCredential(ctx, ref.CredentialID)
		if noRows(err) {
			return "", ErrNotFound
		}
		if err != nil {
			return "", fmt.Errorf("get remote credential: %w", err)
		}
		c := row.RemoteCredential
		if c.OwnerID != ownerID && c.OwnerID != who.UserID {
			ok, err := s.canManage(ctx, who, c.OwnerID, row.OwnerKind)
			if err != nil {
				return "", err
			}
			if !ok {
				return "", ErrNotFound
			}
		}
		if !strings.EqualFold(c.Host, u.Host) {
			return "", invalidf("the credential %q is for %s, not %s", c.Name, c.Host, u.Host)
		}
		if (c.Kind == KindSSH) != (u.Scheme == "ssh") {
			if c.Kind == KindSSH {
				return "", invalidf("the credential %q is an SSH key: use an ssh URL", c.Name)
			}
			return "", invalidf("the credential %q is not an SSH key: use an https URL", c.Name)
		}
		return c.Provider, nil
	case ref.GitHubConnectionID != uuid.Nil:
		gh := s.gh()
		if gh == nil {
			return "", errors.New("GitHub connections are not available")
		}
		base, err := gh.UsableConnection(ctx, who, ref.GitHubConnectionID, ownerID)
		if err != nil {
			return "", err
		}
		if !sameHost(base, u.Host) {
			return "", invalidf("the GitHub connection is for %s, not %s", base, u.Host)
		}
		if u.Scheme == "ssh" {
			return "", invalidf("a GitHub connection works with an https URL only")
		}
		return ProviderGitHub, nil
	}
	return "", nil
}

func sameHost(base, host string) bool {
	u, err := ParseURL(base + "/x")
	return err == nil && strings.EqualFold(u.Host, host)
}
