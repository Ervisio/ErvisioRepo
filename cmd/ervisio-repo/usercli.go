package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/db"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/instancesettings"
)

const userUsage = "user needs unlock, reset-password, make-admin, verify-email or reset-2fa"

// userCmd recovers accounts from the server itself, for whoever can read its
// configuration:
//
//	ervisio-repo user unlock <login> | --address <ip> | --all
//	ervisio-repo user reset-password <login> [--password-stdin]
//	ervisio-repo user make-admin <login>
//	ervisio-repo user verify-email <login> [--email <address>]
//	ervisio-repo user reset-2fa <login>
//
// The changes go to the database, where a running server sees them at once;
// sign-in delays live in its memory and are lifted by a notification.
func userCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: %s", errUsage, userUsage)
	}
	sub, args := args[0], args[1:]
	fs := flag.NewFlagSet("user "+sub, flag.ContinueOnError)
	fs.SetOutput(stderr)
	path := fs.String("config", defaultConfig, "path to the TOML configuration file")
	var address, email *string
	var all, fromStdin *bool
	switch sub {
	case "unlock":
		address = fs.String("address", "", "unlock a client address instead of an account")
		all = fs.Bool("all", false, "lift every sign-in delay")
	case "reset-password":
		fromStdin = fs.Bool("password-stdin", false, "set the password read from standard input instead of printing a link")
	case "verify-email":
		email = fs.String("email", "", "address to verify (default: the primary one)")
	case "make-admin", "reset-2fa":
	default:
		return fmt.Errorf("%w: unknown user command %q; %s", errUsage, sub, userUsage)
	}
	// The login may come before the flags.
	var login string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		login, args = args[0], args[1:]
	}
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	rest := fs.Args()
	if login == "" && len(rest) > 0 {
		login, rest = rest[0], rest[1:]
	}
	if len(rest) > 0 {
		return fmt.Errorf("%w: unexpected arguments %v", errUsage, rest)
	}
	if sub == "unlock" {
		if n := count(login != "", *address != "", *all); n != 1 {
			return fmt.Errorf("%w: user unlock needs one of <login>, --address or --all", errUsage)
		}
		if *address != "" {
			if _, err := netip.ParseAddr(*address); err != nil {
				return fmt.Errorf("%w: --address: %v", errUsage, err)
			}
		}
	} else if login == "" {
		return fmt.Errorf("%w: user %s needs a <login>", errUsage, sub)
	}

	svc, closeDB, err := openIdentity(ctx, *path, stderr)
	if err != nil {
		return err
	}
	defer closeDB()
	var none uuid.UUID // the command line has no account
	client := identity.Client{}
	switch sub {
	case "unlock":
		if login != "" {
			err = svc.UnlockAccount(ctx, none, login, client)
		} else {
			err = svc.UnlockAddress(ctx, none, *address, client)
		}
		if err == nil {
			fmt.Fprintln(stdout, "Sign-in delays lifted. A running server applies it at once; a stopped one keeps none.")
		}
	case "reset-password":
		if *fromStdin {
			var password string
			if password, err = readPassword(stdin); err != nil {
				return err
			}
			if err = svc.SetPassword(ctx, none, login, password, client); err == nil {
				fmt.Fprintf(stdout, "Password of %s changed; every session of the account is closed.\n", login)
			}
			break
		}
		var l identity.ResetLink
		if l, err = svc.AdminResetLink(ctx, none, login, client); err == nil {
			fmt.Fprintf(stdout, "%s\n", l.URL)
			fmt.Fprintf(stderr, "One-time link to choose a new password for %s, valid until %s.\n", login, l.ExpiresAt.Local().Format(time.DateTime))
		}
	case "make-admin":
		role := identity.RoleAdmin
		var u identity.AdminUser
		if u, err = svc.AdminUpdateUser(ctx, none, login, identity.AdminUserUpdate{Role: &role}, client); err == nil {
			fmt.Fprintf(stdout, "%s is an instance administrator.\n", u.Username)
			if u.SuspendedAt != nil {
				fmt.Fprintln(stderr, "warning: the account is suspended and cannot sign in until an administrator reactivates it.")
			}
		}
	case "verify-email":
		var a string
		if a, err = svc.AdminVerifyEmail(ctx, none, login, *email, client); err == nil {
			fmt.Fprintf(stdout, "%s is verified.\n", a)
		}
	case "reset-2fa":
		if err = svc.AdminReset2FA(ctx, none, login, client); err == nil {
			fmt.Fprintf(stdout, "Authenticator app, passkeys and recovery codes of %s removed.\n", login)
		}
	}
	if errors.Is(err, identity.ErrNotFound) {
		return fmt.Errorf("no account named %q", login)
	}
	if err != nil {
		return fmt.Errorf("user %s: %w", sub, err)
	}
	return nil
}

func count(conds ...bool) int {
	n := 0
	for _, c := range conds {
		if c {
			n++
		}
	}
	return n
}

// openIdentity builds the account service on the database of the server,
// with the settings saved in the web admin.
func openIdentity(ctx context.Context, path string, stderr io.Writer) (*identity.Service, func(), error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, nil, err
	}
	log := newLogger(config.Log{Level: "warn", Format: "text"}, stderr)
	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return nil, nil, err
	}
	settings := instancesettings.New(instancesettings.Options{Pool: pool, LookupEnv: os.LookupEnv, Log: log})
	if cfg, err = settings.Apply(ctx, cfg); err != nil {
		log.Warn("instance settings not applied", "err", err)
	}
	ids, err := identity.Setup(cfg, pool, nil, log, nil)
	if err != nil {
		pool.Close()
		return nil, nil, err
	}
	return ids.Service, pool.Close, nil
}

// readPassword reads one line from r.
func readPassword(r io.Reader) (string, error) {
	line, err := bufio.NewReader(io.LimitReader(r, 4096)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return "", errors.New("no password on standard input")
	}
	return line, nil
}
