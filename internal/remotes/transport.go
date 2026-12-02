package remotes

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/git"
	"github.com/Ervisio/ErvisioRepo/internal/sys"
)

// Remote is an opened remote: its URL, its provider and the credential
// git and the API authenticate with.
type Remote struct {
	URL      URL
	Provider string
	// Kind is the kind of credential ("" for anonymous access).
	Kind string

	username, secret string
	hostKey          string
	credID           uuid.UUID
	s                *Service
}

// Open opens the remote u with the credential of ref for the server
// (jobs): the caller checked ref with Authorize when it was chosen. The
// provider is detected when empty.
func (s *Service) Open(ctx context.Context, ref Ref, u URL, provider string) (*Remote, error) {
	if err := s.guard.CheckHost(u.Host); err != nil {
		return nil, ErrBlocked
	}
	if provider == "" {
		provider = s.Detect(ctx, u, "")
	}
	r := &Remote{URL: u, Provider: provider, s: s}
	switch {
	case ref.CredentialID != uuid.Nil:
		row, err := s.q.GetRemoteCredential(ctx, ref.CredentialID)
		if noRows(err) {
			return nil, errors.New("the credential of the remote was deleted")
		}
		if err != nil {
			return nil, fmt.Errorf("get remote credential: %w", err)
		}
		c := row.RemoteCredential
		if !strings.EqualFold(c.Host, u.Host) {
			return nil, fmt.Errorf("the credential %q is for %s, not %s", c.Name, c.Host, u.Host)
		}
		secret, err := s.seal.Open(c.Secret, c.ID, purposeSecret)
		if err != nil {
			return nil, err
		}
		r.Kind, r.username, r.secret, r.hostKey, r.credID = c.Kind, c.Username, string(secret), c.HostKey, c.ID
		if err := s.q.TouchRemoteCredential(ctx, c.ID); err != nil {
			s.o.Log.WarnContext(ctx, "touch remote credential", "credential", c.ID, "error", err)
		}
	case ref.GitHubConnectionID != uuid.Nil:
		gh := s.gh()
		if gh == nil {
			return nil, errors.New("GitHub connections are not available")
		}
		tok, _, err := gh.ConnectionToken(ctx, ref.GitHubConnectionID)
		if err != nil {
			return nil, err
		}
		r.Kind, r.username, r.secret = KindToken, "x-access-token", tok
	}
	return r, nil
}

// OpenURL parses raw and opens it (see Open).
func (s *Service) OpenURL(ctx context.Context, ref Ref, raw, provider string) (*Remote, error) {
	u, err := ParseURL(raw)
	if err != nil {
		return nil, err
	}
	return s.Open(ctx, ref, u, provider)
}

// HasCredential reports whether the remote authenticates.
func (r *Remote) HasCredential() bool { return r.Kind != "" }

// Token returns the token of the remote, or "" when it has none (a
// password is not a token).
func (r *Remote) Token() string {
	if r.Kind == KindToken {
		return r.secret
	}
	return ""
}

// GitURL is the URL git fetches from and pushes to; it never holds the
// credential. GitLab answers a project URL without ".git" (the one copied
// from the browser) with a redirect, which git does not follow here
// (http.followRedirects is off), so the suffix is added for it.
func (r *Remote) GitURL() string {
	u := r.URL
	if r.Provider == ProviderGitLab && u.Scheme != "ssh" && !strings.HasSuffix(u.Path, ".git") {
		u.Path += ".git"
	}
	return u.String()
}

// GitEnv returns the environment of a git command (fetch, push,
// ls-remote) on the remote: the credential, the addresses the host may
// resolve to and the protocols git may use. https sends the credential as
// an HTTP header set through GIT_CONFIG_*; ssh runs the server binary as
// GIT_SSH with the key and the pinned host key in its environment.
func (r *Remote) GitEnv(ctx context.Context) ([]string, error) {
	if r.URL.Scheme == "ssh" {
		return r.sshEnv(ctx)
	}
	return r.httpEnv(ctx)
}

// basicUser is the user name sent with a token: the one saved with it,
// else the one the provider expects.
func (r *Remote) basicUser() string {
	if r.username != "" {
		return r.username
	}
	switch r.Provider {
	case ProviderGitHub:
		return "x-access-token"
	case ProviderGitLab:
		return "oauth2"
	case ProviderGitea:
		return "token"
	}
	return "git"
}

func (r *Remote) httpEnv(ctx context.Context) ([]string, error) {
	if r.Kind == KindSSH {
		return nil, errors.New("an SSH credential needs an ssh URL")
	}
	if r.Kind != "" && r.URL.Scheme != "https" {
		return nil, errors.New("credentials are sent over https only")
	}
	port := r.URL.Port
	if port == 0 {
		port = 443
		if r.URL.Scheme == "http" {
			port = 80
		}
	}
	addrs, err := r.s.guard.Resolve(ctx, r.URL.Host)
	if err != nil {
		return nil, blocked(err)
	}
	cfg := [][2]string{
		{"credential.helper", ""},
		// A redirect could lead git to a host the guard did not check.
		{"http.followRedirects", "false"},
		// curl connects to the addresses checked here, not to whatever
		// the name resolves to by then (DNS rebinding).
		{"http.curloptResolve", curlResolve(r.URL.Host, port, addrs)},
	}
	if r.Kind != "" {
		user := r.basicUser()
		if r.Kind == KindBasic {
			user = r.username
		}
		basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + r.secret))
		cfg = append(cfg, [2]string{"http.extraHeader", "Authorization: Basic " + basic})
	}
	env := configEnv(cfg)
	return append(env, "GIT_ALLOW_PROTOCOL="+r.URL.Scheme), nil
}

func curlResolve(host string, port int, addrs []netip.Addr) string {
	list := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a.Is6() && !a.Is4In6() {
			list = append(list, "["+a.String()+"]")
		} else {
			list = append(list, a.Unmap().String())
		}
	}
	return host + ":" + strconv.Itoa(port) + ":" + strings.Join(list, ",")
}

func configEnv(cfg [][2]string) []string {
	env := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(len(cfg))}
	for i, kv := range cfg {
		n := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+kv[0], "GIT_CONFIG_VALUE_"+n+"="+kv[1])
	}
	return env
}

func blocked(err error) error {
	if errors.Is(err, ErrBlocked) || strings.Contains(err.Error(), "not allowed") {
		return ErrBlocked
	}
	return fmt.Errorf("resolve the remote host: %w", err)
}

// Environment of the ssh-remote helper (see SSHMain).
const (
	envSSHRemote  = "ERVISIO_SSH_REMOTE"
	envSSHKey     = "ERVISIO_SSH_KEY"
	envSSHHostKey = "ERVISIO_SSH_HOST_KEY"
	envSSHGuard   = "ERVISIO_SSH_GUARD"
)

func (r *Remote) sshEnv(ctx context.Context) ([]string, error) {
	if r.Kind != KindSSH {
		return nil, errors.New("an ssh URL needs an SSH credential (a key generated by the server)")
	}
	exe := r.s.o.Executable
	if exe == "" {
		return nil, ErrNoSSH
	}
	hostKey, err := r.pinnedHostKey(ctx)
	if err != nil {
		return nil, err
	}
	return []string{
		"GIT_SSH=" + exe,
		"GIT_SSH_VARIANT=ssh",
		"GIT_ALLOW_PROTOCOL=ssh",
		envSSHRemote + "=1",
		envSSHKey + "=" + base64.StdEncoding.EncodeToString([]byte(r.secret)),
		envSSHHostKey + "=" + hostKey,
		envSSHGuard + "=" + encodeGuard(r.s.guard),
	}, nil
}

// pinnedHostKey returns the host key pinned on the credential, pinning
// the one the server shows now when there is none yet (trust on first
// use).
func (r *Remote) pinnedHostKey(ctx context.Context) (string, error) {
	if r.hostKey != "" {
		return r.hostKey, nil
	}
	key, err := ScanHostKey(ctx, r.s.guard, r.URL.Host, r.sshPort())
	if err != nil {
		return "", err
	}
	n, err := r.s.q.PinRemoteCredentialHostKey(ctx, dbgen.PinRemoteCredentialHostKeyParams{ID: r.credID, HostKey: key})
	if err != nil {
		return "", fmt.Errorf("pin host key: %w", err)
	}
	if n == 0 {
		// Pinned meanwhile by another connection: that one counts.
		row, err := r.s.q.GetRemoteCredential(ctx, r.credID)
		if err != nil {
			return "", fmt.Errorf("get remote credential: %w", err)
		}
		key = row.RemoteCredential.HostKey
	} else {
		r.s.o.Log.InfoContext(ctx, "ssh host key pinned", "credential", r.credID, "host", r.URL.Host)
	}
	r.hostKey = key
	return key, nil
}

func (r *Remote) sshPort() int {
	if r.URL.Port != 0 {
		return r.URL.Port
	}
	return 22
}

// lsTimeout bounds a git ls-remote.
const lsTimeout = 2 * time.Minute

// RemoteRefs is the result of LsRemote.
type RemoteRefs struct {
	// Head is the default branch ("" when the remote does not say).
	Head string
	// Refs maps the branches and tags to their commits.
	Refs map[string]string
}

// Branches counts the branches.
func (r RemoteRefs) Branches() int { return r.count("refs/heads/") }

// Tags counts the tags.
func (r RemoteRefs) Tags() int { return r.count("refs/tags/") }

func (r RemoteRefs) count(prefix string) int {
	n := 0
	for ref := range r.Refs {
		if strings.HasPrefix(ref, prefix) {
			n++
		}
	}
	return n
}

// ErrAuth: the remote refused the credentials, or asked for some.
var ErrAuth = errors.New("the remote asked for credentials or refused them (a private repository needs a credential)")

// LsRemote lists the branches and tags of the remote and its default
// branch. ErrAuth when the remote wants (other) credentials.
func (r *Remote) LsRemote(ctx context.Context) (RemoteRefs, error) {
	env, err := r.GitEnv(ctx)
	if err != nil {
		return RemoteRefs{}, err
	}
	out, err := git.Output(ctx, git.Cmd{Env: env, Timeout: lsTimeout,
		Args: []string{"ls-remote", "--symref", "--", r.GitURL()}})
	if err != nil {
		return RemoteRefs{}, classify(err)
	}
	res := RemoteRefs{Refs: map[string]string{}}
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\n")
		left, ref, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if target, sym := strings.CutPrefix(left, "ref: "); sym {
			if ref == "HEAD" {
				res.Head = strings.TrimPrefix(target, "refs/heads/")
			}
			continue
		}
		if strings.HasSuffix(ref, "^{}") || !strings.HasPrefix(ref, "refs/heads/") && !strings.HasPrefix(ref, "refs/tags/") {
			continue
		}
		res.Refs[ref] = left
	}
	return res, nil
}

// classify turns the failure of a git command on a remote into ErrAuth
// when the remote asked for credentials or refused them, and keeps only
// the git message otherwise.
func classify(err error) error {
	var ee *sys.ExitError
	if !errors.As(err, &ee) {
		return err
	}
	msg := strings.ToLower(ee.Stderr)
	for _, s := range []string{"terminal prompts disabled", "authentication failed", "could not read username",
		"could not read password", "permission denied", "http 401", "http 403", "error: 401", "error: 403",
		"repository not found", "access denied", "invalid username or password"} {
		if strings.Contains(msg, s) {
			return ErrAuth
		}
	}
	tail := strings.TrimSpace(ee.Stderr)
	if i := strings.LastIndex(tail, "\n"); i >= 0 {
		tail = strings.TrimSpace(tail[i+1:])
	}
	if tail == "" {
		return errors.New("git could not reach the remote")
	}
	return errors.New(tail)
}

// Classify is classify for the git commands of other packages on a
// remote opened here.
func Classify(err error) error { return classify(err) }
