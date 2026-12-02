package remotes

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// URL is a parsed Git remote: https (or http) or ssh. It never holds a
// password: credentials are saved apart and reach git through its
// environment.
type URL struct {
	Scheme string // https, http or ssh
	Host   string // host name or address, lower case, without brackets
	Port   int    // 0 for the default of the scheme
	// User is the ssh user ("git" when the URL names none) or the user
	// name an https URL carried (a hint for a basic credential).
	User string
	// Path starts with "/" and keeps the ".git" suffix when given.
	Path string
}

// maxURLLen bounds the length of a remote URL.
const maxURLLen = 2048

// refusals are the URL schemes of other version control systems or that
// the server does not fetch, with the reason shown to the user.
var refusals = map[string]string{
	"svn":     "Subversion repositories cannot be imported: only Git is supported",
	"svn+ssh": "Subversion repositories cannot be imported: only Git is supported",
	"hg":      "Mercurial repositories cannot be imported: only Git is supported",
	"bzr":     "Bazaar repositories cannot be imported: only Git is supported",
	"file":    "local paths cannot be imported: use an https or ssh URL",
	"git":     "the unauthenticated git:// protocol is not supported: use an https or ssh URL",
	"ftp":     "FTP is not supported: use an https or ssh URL",
}

// ParseURL parses and normalizes the URL of a Git remote: https://,
// http://, ssh:// or the scp-like user@host:path form. It refuses other
// version control systems with a clear message, passwords in the URL and
// local paths. Web addresses of known providers are mapped to their Git
// URL (a SourceForge project page to its git.code.sf.net repository).
func ParseURL(raw string) (URL, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return URL{}, invalidf("the URL is required")
	case len(raw) > maxURLLen:
		return URL{}, invalidf("the URL is too long")
	case strings.ContainsAny(raw, " \t\r\n\x00"):
		return URL{}, invalidf("the URL contains spaces or control characters")
	}
	if !strings.Contains(raw, "://") {
		return parseSCP(raw)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return URL{}, invalidf("the URL is not valid")
	}
	scheme := strings.ToLower(u.Scheme)
	if why, ok := refusals[scheme]; ok {
		return URL{}, invalidf("%s", why)
	}
	if scheme != "https" && scheme != "http" && scheme != "ssh" && scheme != "git+ssh" && scheme != "ssh+git" {
		return URL{}, invalidf("unsupported URL scheme %q: use https or ssh", u.Scheme)
	}
	if strings.HasPrefix(scheme, "git+") || strings.HasSuffix(scheme, "+git") {
		scheme = "ssh"
	}
	out := URL{Scheme: scheme, Host: strings.ToLower(u.Hostname()), Path: u.EscapedPath()}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			return URL{}, invalidf("do not put a password or token in the URL: save it as a credential")
		}
		out.User = u.User.Username()
	}
	if p := u.Port(); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 65535 {
			return URL{}, invalidf("the URL has an invalid port")
		}
		out.Port = n
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return URL{}, invalidf("the URL must not have a query or a fragment")
	}
	return out.finish()
}

// parseSCP parses the scp-like form user@host:path (always ssh).
func parseSCP(raw string) (URL, error) {
	hostPart, path, ok := strings.Cut(raw, ":")
	if !ok || hostPart == "" || path == "" || strings.Contains(hostPart, "/") {
		return URL{}, invalidf("the URL is not valid: use https://host/owner/repo or git@host:owner/repo")
	}
	user, host, hasUser := strings.Cut(hostPart, "@")
	if !hasUser {
		host, user = user, ""
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return URL{Scheme: "ssh", Host: strings.ToLower(strings.Trim(host, "[]")), User: user, Path: path}.finish()
}

// finish checks and normalizes a parsed URL.
func (u URL) finish() (URL, error) {
	if u.Host == "" {
		return URL{}, invalidf("the URL has no host")
	}
	if !validHost(u.Host) {
		return URL{}, invalidf("the URL has an invalid host")
	}
	for seg := range strings.SplitSeq(u.Path, "/") {
		if seg == "." || seg == ".." {
			return URL{}, invalidf("the URL path is not valid")
		}
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if u.Path == "" {
		return URL{}, invalidf("the URL names no repository")
	}
	if u.Scheme == "ssh" {
		if u.User == "" {
			u.User = "git"
		}
		if !validUser(u.User) {
			return URL{}, invalidf("the URL has an invalid user")
		}
	}
	switch {
	case u.Host == "svn.code.sf.net" || strings.HasPrefix(u.Host, "svn."):
		return URL{}, invalidf("%s", refusals["svn"])
	case u.Host == "hg.code.sf.net" || strings.HasPrefix(u.Host, "hg."):
		return URL{}, invalidf("%s", refusals["hg"])
	}
	return u.webToGit(), nil
}

func validHost(h string) bool {
	if net.ParseIP(h) != nil {
		return true
	}
	if len(h) > 253 {
		return false
	}
	for label := range strings.SplitSeq(h, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !alnum(c) && c != '-' && c != '_' {
				return false
			}
		}
	}
	return true
}

func alnum(c rune) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' }

func validUser(u string) bool {
	if len(u) > 64 || u[0] == '-' {
		return false
	}
	for _, c := range u {
		if !alnum(c) && !strings.ContainsRune("._-+", c) {
			return false
		}
	}
	return true
}

// webToGit maps the web address of a repository on a known provider to
// its Git URL: the SourceForge project pages to git.code.sf.net, extra
// path parts of a GitHub page ("/tree/main") and the "/-/" pages of
// GitLab away.
func (u URL) webToGit() URL {
	if u.Scheme == "ssh" {
		return u
	}
	parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	switch u.Host {
	case "sourceforge.net", "www.sourceforge.net":
		// /p/<project>/<repo>/... and /projects/<project>/...
		switch {
		case len(parts) >= 3 && parts[0] == "p":
			return URL{Scheme: "https", Host: "git.code.sf.net", Path: "/p/" + parts[1] + "/" + parts[2]}
		case len(parts) >= 2 && parts[0] == "projects":
			return URL{Scheme: "https", Host: "git.code.sf.net", Path: "/p/" + parts[1] + "/code"}
		}
	case "github.com", "www.github.com", "codeberg.org", "gitea.com":
		if len(parts) > 2 {
			u.Path = "/" + parts[0] + "/" + parts[1]
		}
		u.Host = strings.TrimPrefix(u.Host, "www.")
	}
	if i := strings.Index(u.Path, "/-/"); i > 0 {
		u.Path = u.Path[:i]
	}
	return u
}

// String is the URL git fetches from. It never holds a secret.
func (u URL) String() string {
	host := u.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if u.Port != 0 {
		host += ":" + strconv.Itoa(u.Port)
	}
	if u.Scheme == "ssh" {
		return "ssh://" + u.User + "@" + host + u.Path
	}
	return u.Scheme + "://" + host + u.Path
}

// Key identifies the repository independently of the protocol, the user,
// the case and the ".git" suffix ("github.com/owner/name"): it matches an
// imported repository with the parent a provider reports for a fork.
func (u URL) Key() string {
	p := strings.ToLower(strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git"))
	return strings.TrimPrefix(u.Host, "www.") + p
}

// RepoPath is the path of the repository without the leading "/" and the
// ".git" suffix ("owner/name", "group/sub/name").
func (u URL) RepoPath() string {
	return strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), ".git")
}

// OwnerName splits RepoPath into the namespace and the name of the
// repository; owner is empty for a single path segment.
func (u URL) OwnerName() (owner, name string) {
	p := u.RepoPath()
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i], p[i+1:]
	}
	return "", p
}

// WebBase is the https root of the host, where the provider API lives.
func (u URL) WebBase() string {
	host := u.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	scheme := u.Scheme
	if scheme == "ssh" {
		scheme = "https"
	} else if u.Port != 0 {
		host += ":" + strconv.Itoa(u.Port)
	}
	return scheme + "://" + host
}

// KeyOf returns the key of a raw URL, or "" when it does not parse.
func KeyOf(raw string) string {
	u, err := ParseURL(raw)
	if err != nil {
		return ""
	}
	return u.Key()
}
