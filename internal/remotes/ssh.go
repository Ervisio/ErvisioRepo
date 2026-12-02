package remotes

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Ervisio/ErvisioRepo/internal/netguard"
)

const sshDialTimeout = 30 * time.Second

// GenerateKey makes an ed25519 key pair: the private key in the OpenSSH
// format (to seal) and the public key in the authorized_keys format,
// commented with name.
func GenerateKey(name string) (private []byte, public string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, "", fmt.Errorf("generate ssh key: %w", err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		return nil, "", fmt.Errorf("encode ssh key: %w", err)
	}
	sp, err := ssh.NewPublicKey(pub)
	if err != nil {
		return nil, "", fmt.Errorf("encode ssh key: %w", err)
	}
	comment := "ervisio-repo"
	if c := strings.Join(strings.Fields(name), "-"); c != "" {
		comment += ":" + c
	}
	return pem.EncodeToMemory(block), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " " + comment, nil
}

// errHostKeySeen ends the handshake of ScanHostKey once the key is known.
var errHostKeySeen = errors.New("host key seen")

// ScanHostKey connects to the SSH server at host:port (through the guard)
// and returns its host key in the authorized_keys format, without
// authenticating.
func ScanHostKey(ctx context.Context, g *netguard.Guard, host string, port int) (string, error) {
	conn, err := dialGuarded(ctx, g, host, port)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close() }()
	var key string
	cfg := &ssh.ClientConfig{User: "git", Timeout: sshDialTimeout,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			key = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
			return errHostKeySeen
		}}
	_ = conn.SetDeadline(time.Now().Add(sshDialTimeout))
	_, _, _, err = ssh.NewClientConn(conn, net.JoinHostPort(host, strconv.Itoa(port)), cfg)
	if key != "" {
		return key, nil
	}
	if err == nil {
		err = errors.New("no host key")
	}
	return "", fmt.Errorf("ssh handshake with %s: %w", host, err)
}

func dialGuarded(ctx context.Context, g *netguard.Guard, host string, port int) (net.Conn, error) {
	if err := g.CheckHost(host); err != nil {
		return nil, ErrBlocked
	}
	conn, err := g.Dialer(sshDialTimeout).DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, netguard.ErrBlocked) {
			return nil, ErrBlocked
		}
		return nil, fmt.Errorf("connect to %s: %w", host, err)
	}
	return conn, nil
}

// checkSSH authenticates to the SSH server of the remote with its key.
func (r *Remote) checkSSH(ctx context.Context) error {
	hostKey, err := r.pinnedHostKey(ctx)
	if err != nil {
		return err
	}
	client, err := sshClient(ctx, r.s.guard, r.URL.Host, r.sshPort(), r.URL.User, []byte(r.secret), hostKey)
	if err != nil {
		return err
	}
	return client.Close()
}

func sshClient(ctx context.Context, g *netguard.Guard, host string, port int, user string, key []byte, hostKey string) (*ssh.Client, error) {
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, errors.New("the SSH key cannot be read")
	}
	pinned, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKey))
	if err != nil {
		return nil, errors.New("the pinned host key cannot be read")
	}
	conn, err := dialGuarded(ctx, g, host, port)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	cfg := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: hostKeyCheck(pinned), Timeout: sshDialTimeout}
	_ = conn.SetDeadline(time.Now().Add(sshDialTimeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("ssh %s: %w", host, err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

// hostKeyCheck accepts only the pinned key, with a message that says what
// to do when the server changed its key.
func hostKeyCheck(pinned ssh.PublicKey) ssh.HostKeyCallback {
	fixed := ssh.FixedHostKey(pinned)
	return func(host string, remote net.Addr, key ssh.PublicKey) error {
		if err := fixed(host, remote, key); err != nil {
			return errors.New("the SSH host key of the server changed since it was pinned: if the change is expected, reset the host key of the credential")
		}
		return nil
	}
}

// encodeGuard passes the guard settings to the ssh-remote helper.
func encodeGuard(g *netguard.Guard) string {
	if g.AllowPrivate() {
		return "private"
	}
	return strings.Join(g.CIDRs(), ",")
}

func decodeGuard(v string) (*netguard.Guard, error) {
	if v == "private" {
		return netguard.New(true, nil)
	}
	var cidrs []string
	for c := range strings.SplitSeq(v, ",") {
		if c = strings.TrimSpace(c); c != "" {
			cidrs = append(cidrs, c)
		}
	}
	return netguard.New(false, cidrs)
}

// IsSSHHelper reports whether the process was started by git as the
// GIT_SSH of a remote opened here (see SSHMain).
func IsSSHHelper() bool { return os.Getenv(envSSHRemote) == "1" }

// SSHMain is the ssh-remote helper: git runs the server binary as GIT_SSH
// (GIT_SSH_VARIANT=ssh) with args like
//
//	[-4|-6] [-p <port>] [-o SendEnv=GIT_PROTOCOL] <user>@<host> <command>
//
// and the key, the pinned host key and the address guard in the
// environment set by Remote.GitEnv. It connects through the guard, checks
// the host key, authenticates with the key, runs command and relays
// stdin, stdout and stderr. No shell and no OpenSSH are involved. It
// returns the exit status of the remote command.
func SSHMain(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, "ervisio-repo ssh: "+format+"\n", a...)
		return 255
	}
	port, sendProtocol := 22, false
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-p" && i+1 < len(args):
			n, err := strconv.Atoi(args[i+1])
			if err != nil || n < 1 || n > 65535 {
				return fail("invalid port")
			}
			port = n
			i++
		case a == "-o" && i+1 < len(args):
			if strings.EqualFold(args[i+1], "SendEnv=GIT_PROTOCOL") {
				sendProtocol = true
			}
			i++
		case a == "-4", a == "-6", a == "-T", a == "-x":
		case strings.HasPrefix(a, "-") && len(rest) == 0:
			return fail("unsupported option %q", a)
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) < 2 {
		return fail("usage: <user>@<host> <command>")
	}
	user, host, ok := strings.Cut(rest[0], "@")
	if !ok {
		user, host = "git", rest[0]
	}
	host = strings.Trim(host, "[]")
	command := strings.Join(rest[1:], " ")
	key, err := base64.StdEncoding.DecodeString(os.Getenv(envSSHKey))
	if err != nil || len(key) == 0 {
		return fail("no key")
	}
	g, err := decodeGuard(os.Getenv(envSSHGuard))
	if err != nil {
		return fail("invalid guard settings")
	}
	ctx, cancel := context.WithTimeout(context.Background(), sshDialTimeout)
	client, err := sshClient(ctx, g, host, port, user, key, os.Getenv(envSSHHostKey))
	cancel()
	if err != nil {
		return fail("%v", err)
	}
	defer func() { _ = client.Close() }()
	sess, err := client.NewSession()
	if err != nil {
		return fail("session: %v", err)
	}
	defer func() { _ = sess.Close() }()
	if v := os.Getenv("GIT_PROTOCOL"); sendProtocol && v != "" {
		_ = sess.Setenv("GIT_PROTOCOL", v) // servers may refuse it: protocol v0 then
	}
	sess.Stdin, sess.Stdout, sess.Stderr = stdin, stdout, stderr
	if err := sess.Run(command); err != nil {
		var ee *ssh.ExitError
		if errors.As(err, &ee) {
			return ee.ExitStatus()
		}
		return fail("%v", err)
	}
	return 0
}
