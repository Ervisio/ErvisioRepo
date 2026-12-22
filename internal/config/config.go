// Package config loads the server configuration from a TOML file, applies
// EREPO_* environment overrides and validates the result.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/BurntSushi/toml"
)

// Config is the full server configuration.
type Config struct {
	// File is the path Load read the configuration from; empty after Parse.
	File string `toml:"-"`

	Server   Server   `toml:"server"`
	Database Database `toml:"database"`
	Security Security `toml:"security"`
	Actions  Actions  `toml:"actions"`
	Log      Log      `toml:"log"`
	Storage  Storage  `toml:"storage"`
	Auth     Auth     `toml:"auth"`
	Mail     Mail     `toml:"mail"`
	Git      Git      `toml:"git"`
	SSH      SSH      `toml:"ssh"`
	Webhooks Webhooks `toml:"webhooks"`
	Imports  Imports  `toml:"imports"`
	UI       UI       `toml:"ui"`
	Settings Settings `toml:"settings"`
	Updates  Updates  `toml:"updates"`
	MCP      MCP      `toml:"mcp"`
}

// MCP configures the connector for AI assistants (docs/MCP-PLAN.md): the
// OAuth authorization server under /oauth and the /mcp endpoint.
type MCP struct {
	// Enabled turns on the OAuth discovery, registration, consent and
	// token endpoints of the connectors.
	Enabled bool `toml:"enabled"`
	// DynamicRegistration lets AI clients register themselves (RFC 7591,
	// POST /oauth/register).
	DynamicRegistration bool `toml:"dynamic_registration"`
	// CallsPerHour bounds the tool calls of one connection.
	CallsPerHour int `toml:"calls_per_hour"`
}

// Updates configures the check for new ErvisioRepo releases and the
// hand-off to the Docker updater (deploy/docker/updater.sh).
type Updates struct {
	// Check looks for new releases on GitHub every few hours; false never
	// contacts GitHub (air-gapped instances).
	Check bool `toml:"check"`
	// Repository is the GitHub "owner/name" the releases come from.
	Repository string `toml:"repository"`
	// Dir is the folder shared with the updater container: the server
	// writes request.json there, the updater writes status.json and
	// update.log.
	Dir string `toml:"dir"`
}

// Values of ui.default_layout. The console is the only layout since 1.37;
// the others are still accepted, so that existing files and overrides stay
// valid, and mean the console.
const (
	LayoutConsole = "console"
	LayoutFoglio  = "foglio"
	LayoutCorsie  = "corsie"
)

// UI holds the instance-wide defaults of the web interface.
type UI struct {
	// DefaultLayout has no effect any more (see LayoutConsole).
	DefaultLayout string `toml:"default_layout"`
}

// Settings controls the instance settings editable from the web admin.
type Settings struct {
	// Locked lists editable keys ("section.key") that the web admin may
	// not change: they keep the value of this file.
	Locked []string `toml:"locked"`
}

type Server struct {
	PublicURL    string `toml:"public_url"`
	Listen       string `toml:"listen"`
	SSHListen    string `toml:"ssh_listen"`
	PluginSocket string `toml:"plugin_socket"` // empty disables the plugin API
	// TrustedProxies are the CIDRs of reverse proxies (Caddy) whose
	// X-Forwarded-For header is believed when computing the client IP.
	TrustedProxies []string `toml:"trusted_proxies"`
}

type Database struct {
	URL      string `toml:"url"`
	MaxConns int32  `toml:"max_conns"`
}

// Registration modes.
const (
	RegistrationOpen   = "open"
	RegistrationInvite = "invite"
	RegistrationClosed = "closed"
)

// Values of security.user_directory: who a user can find in the user
// search of the assignee and reviewer pickers.
const (
	// UserDirectoryShared limits the search to the people the caller
	// shares an organization or a repository with.
	UserDirectoryShared = "shared"
	// UserDirectoryInstance lets every user find every active user.
	UserDirectoryInstance = "instance"
)

// Values of security.app_registration: who may register OAuth apps and
// Apps.
const (
	// AppRegistrationEveryone lets every user register apps for their
	// account and for the organizations they own.
	AppRegistrationEveryone = "everyone"
	// AppRegistrationOrgOwners allows organization apps only, registered
	// by the owners of the organization.
	AppRegistrationOrgOwners = "org_owners"
	// AppRegistrationAdmins limits registration to instance admins.
	AppRegistrationAdmins = "admins"
)

// Values of auth.login_challenge.
const (
	LoginChallengeProof = "proof"
	LoginChallengeWait  = "wait"
)

// Values of auth.require_2fa.
const (
	Require2FAOff    = "off"
	Require2FAAdmins = "admins"
	Require2FAAll    = "all"
)

type Security struct {
	MasterKeyFile string `toml:"master_key_file"`
	Registration  string `toml:"registration"`
	// UserDirectory is shared (default) or instance; see UserDirectory*.
	UserDirectory string `toml:"user_directory"`
	// AppRegistration is everyone (default), org_owners or admins; see
	// AppRegistration*.
	AppRegistration string `toml:"app_registration"`
}

type Actions struct {
	Enabled           bool   `toml:"enabled"`
	DefaultActionsURL string `toml:"default_actions_url"` // github | mirror-only
	// MaxJobTimeout caps timeout-minutes of every job; it is also the
	// timeout of jobs that set none.
	MaxJobTimeout Duration `toml:"max_job_timeout"`
	// RunnerOfflineAfter marks a runner offline when it has not polled for
	// this long; a running job nobody reports for twice as long is lost.
	RunnerOfflineAfter Duration `toml:"runner_offline_after"`
	// MaxQueueTime fails a job that waited this long for a runner; 0
	// disables the limit.
	MaxQueueTime Duration `toml:"max_queue_time"`
	// RegistrationTokenTTL is the lifetime of runner registration tokens.
	RegistrationTokenTTL Duration `toml:"registration_token_ttl"`
	// MaxJobsPerRun bounds the jobs of one run (matrix included).
	MaxJobsPerRun int `toml:"max_jobs_per_run"`
	// CacheMaxRepoSize bounds the actions/cache entries of one repository;
	// the least recently used entries are evicted beyond it.
	CacheMaxRepoSize Size `toml:"cache_max_repo_size"`
	// CacheTTL evicts cache entries not restored for this long.
	CacheTTL Duration `toml:"cache_ttl"`
	// ArtifactRetention is the default and maximum lifetime of artifacts.
	ArtifactRetention Duration `toml:"artifact_retention"`
	// UnreleasedRetention deletes the artifacts of runs not tied to a
	// release (not triggered by a release, not on a tag, no release on their
	// commit) once they are this old; 0 keeps them for ArtifactRetention
	// like any other.
	UnreleasedRetention Duration `toml:"unreleased_retention"`
	// LogRetention deletes the job logs and summaries of runs not tied to a
	// release once they are this old; 0 keeps them.
	LogRetention Duration `toml:"log_retention"`
	// RunnerAutoUpdate updates the instance runners to the version of the
	// server while they are idle, one at a time.
	RunnerAutoUpdate bool `toml:"runner_auto_update"`
	// BuildCache lets the runners keep caches and build folders between the
	// jobs of a repository. BuildCacheRepoSize bounds what one repository
	// keeps on one runner (0 = no limit) and BuildCacheRunnerSize what a
	// runner keeps for all of them (0 = a quarter of its disk).
	BuildCache           bool `toml:"build_cache"`
	BuildCacheRepoSize   Size `toml:"build_cache_repo_size"`
	BuildCacheRunnerSize Size `toml:"build_cache_runner_size"`
}

type Log struct {
	Level  string `toml:"level"`  // debug | info | warn | error
	Format string `toml:"format"` // json | text
}

// Auth configures local authentication and sessions (PLAN §8.1).
type Auth struct {
	// Argon2id cost parameters for password hashes. Existing hashes made with
	// other parameters are upgraded at the next successful login.
	Argon2Memory      Size `toml:"argon2_memory"`
	Argon2Iterations  int  `toml:"argon2_iterations"`
	Argon2Parallelism int  `toml:"argon2_parallelism"`
	// Argon2MaxConcurrent bounds simultaneous hash computations (memory DoS).
	Argon2MaxConcurrent int `toml:"argon2_max_concurrent"`
	PasswordMinLength   int `toml:"password_min_length"`

	// A browser that stays signed in is signed out after SessionIdleTimeout
	// without use and, however much it is used, SessionMaxAge after the
	// sign-in. One that does not (the choice is on the sign-in page) after
	// SessionTemporaryTimeout without use, or when the browser closes.
	SessionIdleTimeout      Duration `toml:"session_idle_timeout"`
	SessionMaxAge           Duration `toml:"session_max_age"`
	SessionTemporaryTimeout Duration `toml:"session_temporary_timeout"`
	// ConfirmTTL is how long a session may make sensitive changes after the
	// user proved who they are.
	ConfirmTTL Duration `toml:"confirm_ttl"`
	// TrustedDeviceTTL is how long a browser can skip the second factor when
	// the user asks for it; 0 does not allow it.
	TrustedDeviceTTL Duration `toml:"trusted_device_ttl"`

	// RequireVerifiedEmail refuses login until the address is verified. It
	// only applies when [mail] is enabled.
	RequireVerifiedEmail bool `toml:"require_verified_email"`

	// LoginProtection slows down repeated sign-in failures. Off, only the
	// second factor codes stay protected.
	LoginProtection bool `toml:"login_protection"`
	// LoginChallenge is what the website asks after the free failures: "proof"
	// (a short computation of the browser) or "wait". Clients that cannot give
	// a proof wait in both cases.
	LoginChallenge string `toml:"login_challenge"`
	// After the free failures each further failure doubles the wait, from
	// LoginBackoffBase up to LoginBackoffMax. Failures are counted per
	// account and client address, per account from every address (much
	// higher, so that a stranger cannot keep the owner out) and per client
	// address, separately for the web, git over HTTPS and git over SSH.
	LoginFreeFailuresAccount    int      `toml:"login_free_failures_account"`
	LoginFreeFailuresAccountAll int      `toml:"login_free_failures_account_all"`
	LoginFreeFailuresIP         int      `toml:"login_free_failures_ip"`
	LoginBackoffBase            Duration `toml:"login_backoff_base"`
	LoginBackoffMax             Duration `toml:"login_backoff_max"`
	// ActionsPerIPPerHour limits registrations and mail-sending requests.
	ActionsPerIPPerHour int `toml:"actions_per_ip_per_hour"`

	VerifyTokenTTL Duration `toml:"verify_token_ttl"`
	ResetTokenTTL  Duration `toml:"reset_token_ttl"`
	InviteTTL      Duration `toml:"invite_ttl"`
	// Require2FA makes a second factor mandatory: "off", "admins" or "all".
	// Organizations can also require it of their members.
	Require2FA string `toml:"require_2fa"`

	// TokenMaxTTL bounds the lifetime of personal access tokens. Every
	// token expires (PLAN §8.1), so it must be positive.
	TokenMaxTTL Duration `toml:"token_max_ttl"`
	// OIDC lists the external identity providers ([[auth.oidc]]).
	OIDC []OIDCProvider `toml:"oidc"`
}

// Mail configures outgoing SMTP mail (verification and password reset).
type Mail struct {
	Enabled bool   `toml:"enabled"`
	Host    string `toml:"host"`
	Port    int    `toml:"port"`
	// TLS is "starttls" (required), "tls" (implicit TLS) or "none" (only for
	// local relays such as Mailpit).
	TLS          string `toml:"tls"`
	Username     string `toml:"username"`
	PasswordFile string `toml:"password_file"`
	From         string `toml:"from"`
	// HeloName defaults to the host of server.public_url.
	HeloName string   `toml:"helo_name"`
	Timeout  Duration `toml:"timeout"`
}

// Webhooks configures outgoing webhook deliveries (PLAN §5.7).
type Webhooks struct {
	// AllowPrivate lets hooks reach loopback, private, link-local, CGNAT and
	// other non-public addresses. Off by default (SSRF protection).
	AllowPrivate bool `toml:"allow_private"`
	// AllowedCIDRs are non-public networks hooks may reach even when
	// AllowPrivate is off (for example an internal CI host).
	AllowedCIDRs []string `toml:"allowed_cidrs"`
	// Timeout bounds one delivery attempt (connect, request and response).
	Timeout Duration `toml:"timeout"`
	// MaxAttempts is the number of attempts of a delivery, retried with an
	// exponential backoff.
	MaxAttempts int `toml:"max_attempts"`
}

// Imports configures the imports from other Git servers and the links
// (mirror, backup, sync, upstream) to them: like webhooks, they never reach
// non-public addresses unless the admin allows them.
type Imports struct {
	// AllowPrivate lets imports and links reach loopback, private,
	// link-local, CGNAT and other non-public addresses.
	AllowPrivate bool `toml:"allow_private"`
	// AllowedCIDRs are non-public networks they may reach even when
	// AllowPrivate is off (for example a Git server of the LAN).
	AllowedCIDRs []string `toml:"allowed_cidrs"`
}

// Storage describes the physical targets and, for each data type, the policy
// that places it on them (PLAN §4.2).
type Storage struct {
	Targets []Target          `toml:"target"`
	Policy  map[string]Policy `toml:"policy"`
	// HotPath is the local directory holding the hot (checked out) bare
	// repositories, laid out as <hot_path>/git/<aa>/<uuid>.git, and the
	// eviction trash <hot_path>/.trash. It must not be a blob namespace:
	// when empty it defaults to "<path>/.hot" of the local target that is the
	// git policy's cache, or else its primary (blob keys never start with '.').
	HotPath string `toml:"hot_path"`
	// Paranoid runs git fsck on every hydrated repository before serving it.
	Paranoid bool `toml:"paranoid"`
	// HydrateParallel bounds the journal packs downloaded at once when a
	// cold repository is brought back to the local disk (0: default 8).
	HydrateParallel int `toml:"hydrate_parallel"`
	// HotCache keeps recently used data of remote targets on the local disk
	// (see WithHotCache).
	HotCache HotCache `toml:"hot_cache"`
}

// HotDirName is the directory created inside a local target when
// storage.hot_path is not set.
const HotDirName = ".hot"

// Target is a physical storage. Which fields apply depends on Kind.
type Target struct {
	Name    string `toml:"name"`
	Kind    string `toml:"kind"` // local | s3 | sftp | webdav
	Encrypt bool   `toml:"encrypt"`

	// local
	Path          string  `toml:"path"`
	Budget        Size    `toml:"budget"`
	HighWatermark float64 `toml:"high_watermark"`
	LowWatermark  float64 `toml:"low_watermark"`

	// s3
	Endpoint        string `toml:"endpoint"`
	Bucket          string `toml:"bucket"`
	Region          string `toml:"region"`
	PathStyle       bool   `toml:"path_style"`
	CredentialsFile string `toml:"credentials_file"`
	// Prefix is an optional key prefix inside the bucket, ending with '/'.
	Prefix string `toml:"prefix"`

	// sftp and webdav
	Host     string `toml:"host"`
	Port     int    `toml:"port"`
	User     string `toml:"user"`
	KeyFile  string `toml:"key_file"`
	MaxConns int    `toml:"max_conns"`
	// KnownHostsFile verifies the SFTP server key (OpenSSH known_hosts format).
	KnownHostsFile string `toml:"known_hosts_file"`
	// Root is the remote SFTP directory holding the objects (default: login directory).
	Root string `toml:"root"`
	URL  string `toml:"url"`
	// PasswordFile holds the account password (webdav, and sftp as an
	// alternative or an addition to key_file).
	PasswordFile string `toml:"password_file"`

	// Inline credentials. They are never read from the TOML file: targets
	// created in the web admin keep them sealed in the database, and the
	// storage overlay fills these fields at start. The drivers prefer them
	// over the file paths above. Never log a Target value with %+v.
	AccessKey      string `toml:"-"` // s3
	SecretKey      string `toml:"-"` // s3
	KeyPEM         string `toml:"-"` // sftp private key
	KeyPassphrase  string `toml:"-"` // sftp, optional
	Password       string `toml:"-"` // sftp password, instead of or besides the key
	KnownHostsData string `toml:"-"` // sftp known_hosts content
	// Guarded makes the drivers refuse link-local, cloud metadata, unspecified
	// and multicast addresses when they connect. Set for targets that come
	// from the web admin.
	Guarded bool `toml:"-"`
}

// Policy says where one data type lives.
type Policy struct {
	Primary  string   `toml:"primary"`
	Replicas []string `toml:"replicas"`
	// Cache is a local target, CacheNone, or empty for the automatic hot
	// cache (see WithHotCache).
	Cache string `toml:"cache"`
	// CacheTTL evicts cached data idle for that long; 0 uses the hot cache
	// default.
	CacheTTL   Duration `toml:"cache_ttl"`
	CacheShare float64  `toml:"cache_share"`
	Durability string   `toml:"durability"` // sync | async
	Retention  Duration `toml:"retention"`
	// CacheAuto is set by WithHotCache on a cache it chose.
	CacheAuto bool `toml:"-"`
	// Draining lists old primaries whose objects are still being moved to
	// Primary after a promotion (see storagecfg). Reads find objects there
	// until the relocation job has moved them. One also listed in Replicas
	// stays a replica: only its rows move, its copies are kept. Set by the
	// storage overlay.
	Draining []string `toml:"-"`
}

// Default returns the configuration used for every key the file leaves out.
func Default() Config {
	return Config{
		Server: Server{
			Listen:       "127.0.0.1:3400",
			SSHListen:    ":2222",
			PluginSocket: "/run/ervisio-repo/api.sock",
		},
		Database: Database{MaxConns: 10},
		Security: Security{
			MasterKeyFile:   "/etc/ervisio-repo/master.key",
			Registration:    RegistrationInvite,
			UserDirectory:   UserDirectoryShared,
			AppRegistration: AppRegistrationEveryone,
		},
		Actions: Actions{Enabled: true, DefaultActionsURL: "github", MaxJobTimeout: Duration(6 * time.Hour),
			RunnerOfflineAfter: Duration(2 * time.Minute), MaxQueueTime: Duration(24 * time.Hour), RegistrationTokenTTL: Duration(time.Hour), MaxJobsPerRun: 512,
			CacheMaxRepoSize: 10 << 30, CacheTTL: Duration(7 * 24 * time.Hour),
			ArtifactRetention: Duration(90 * 24 * time.Hour), UnreleasedRetention: Duration(24 * time.Hour),
			LogRetention: Duration(90 * 24 * time.Hour), RunnerAutoUpdate: true, BuildCache: true, BuildCacheRepoSize: 20 << 30},
		Log: Log{Level: "info", Format: "json"},
		Auth: Auth{
			Argon2Memory:                64 << 20,
			Argon2Iterations:            3,
			Argon2Parallelism:           2,
			Argon2MaxConcurrent:         4,
			PasswordMinLength:           10,
			SessionIdleTimeout:          Duration(30 * 24 * time.Hour),
			SessionMaxAge:               Duration(90 * 24 * time.Hour),
			SessionTemporaryTimeout:     Duration(2 * time.Hour),
			ConfirmTTL:                  Duration(15 * time.Minute),
			TrustedDeviceTTL:            Duration(30 * 24 * time.Hour),
			RequireVerifiedEmail:        true,
			LoginProtection:             true,
			LoginChallenge:              LoginChallengeProof,
			LoginFreeFailuresAccount:    5,
			LoginFreeFailuresAccountAll: 100,
			LoginFreeFailuresIP:         20,
			LoginBackoffBase:            Duration(time.Second),
			LoginBackoffMax:             Duration(2 * time.Minute),
			ActionsPerIPPerHour:         20,
			VerifyTokenTTL:              Duration(48 * time.Hour),
			ResetTokenTTL:               Duration(time.Hour),
			InviteTTL:                   Duration(7 * 24 * time.Hour),
			Require2FA:                  Require2FAOff,
			TokenMaxTTL:                 Duration(366 * 24 * time.Hour),
		},
		Mail:     Mail{Port: 587, TLS: "starttls", Timeout: Duration(30 * time.Second)},
		Git:      defaultGit(),
		SSH:      defaultSSH(),
		Webhooks: Webhooks{Timeout: Duration(10 * time.Second), MaxAttempts: 8},
		UI:       UI{DefaultLayout: LayoutConsole},
		Storage:  Storage{HotCache: HotCache{Enabled: true}},
		Updates:  Updates{Check: true, Repository: "Ervisio/ErvisioRepo", Dir: "/run/ervisio-repo/updater"},
		MCP:      MCP{Enabled: true, DynamicRegistration: true, CallsPerHour: 10_000},
	}
}

// Load reads the file at path, applies environment overrides and validates.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	cfg, err := Parse(data, os.LookupEnv)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	cfg.File = path
	return cfg, nil
}

// Parse decodes TOML strictly (unknown keys are errors), applies overrides
// from lookupEnv and validates. All problems found are reported together.
func Parse(data []byte, lookupEnv func(string) (string, bool)) (*Config, error) {
	cfg := Default()
	md, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&cfg)
	if err != nil {
		return nil, fmt.Errorf("parse toml: %w", err)
	}
	var errs []error
	for _, key := range md.Undecoded() {
		errs = append(errs, &FieldError{Path: key.String(), Msg: "unknown key"})
	}
	if lookupEnv != nil {
		errs = append(errs, applyEnv(&cfg, lookupEnv)...)
	}
	if !md.IsDefined("auth", "login_backoff_max") && !envSet(lookupEnv, "auth.login_backoff_max") {
		// The default used to be higher: a file that only sets the first
		// wait must stay valid.
		cfg.Auth.LoginBackoffMax = max(cfg.Auth.LoginBackoffMax, cfg.Auth.LoginBackoffBase)
	}
	if !md.IsDefined("auth", "login_free_failures_account_all") && !envSet(lookupEnv, "auth.login_free_failures_account_all") {
		cfg.Auth.LoginFreeFailuresAccountAll = max(cfg.Auth.LoginFreeFailuresAccountAll, cfg.Auth.LoginFreeFailuresAccount)
	}
	if !md.IsDefined("auth", "session_idle_timeout") && !envSet(lookupEnv, "auth.session_idle_timeout") {
		// The default used to be 14 days: a file that only shortens the
		// maximum age must stay valid.
		cfg.Auth.SessionIdleTimeout = min(cfg.Auth.SessionIdleTimeout, cfg.Auth.SessionMaxAge)
	}
	applyStorageDefaults(&cfg.Storage)
	applyOIDCDefaults(cfg.Auth.OIDC)
	errs = append(errs, cfg.validate()...)
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &cfg, nil
}

func envSet(lookupEnv func(string) (string, bool), path string) bool {
	if lookupEnv == nil {
		return false
	}
	_, ok := lookupEnv(EnvName(path))
	return ok
}

// Validate checks the whole configuration, as Parse does after decoding.
func (c *Config) Validate() error { return errors.Join(c.validate()...) }

// FieldError is a problem with a single configuration key.
type FieldError struct {
	Path string // e.g. "server.public_url" or "env EREPO_DATABASE_MAX_CONNS"
	Msg  string
}

func (e *FieldError) Error() string { return e.Path + ": " + e.Msg }

func (s *Storage) target(name string) *Target {
	for i := range s.Targets {
		if s.Targets[i].Name == name {
			return &s.Targets[i]
		}
	}
	return nil
}

func applyStorageDefaults(s *Storage) {
	for i := range s.Targets {
		t := &s.Targets[i]
		switch t.Kind {
		case "local":
			if t.HighWatermark == 0 {
				t.HighWatermark = 0.90
			}
			if t.LowWatermark == 0 {
				t.LowWatermark = 0.75
			}
		case "sftp":
			if t.Port == 0 {
				t.Port = 22
			}
			if t.MaxConns == 0 {
				t.MaxConns = 4
			}
		}
	}
	if p, ok := s.Policy["git"]; ok && s.HotPath == "" {
		for _, name := range []string{p.Cache, p.Primary} {
			if t := s.target(name); name != "" && t != nil && t.Kind == "local" && t.Path != "" {
				s.HotPath = filepath.Join(t.Path, HotDirName)
				break
			}
		}
		// A remote git primary without a local cache: the hot repositories
		// go on the first local target.
		if t := s.HotTarget(); s.HotPath == "" && t != nil {
			s.HotPath = filepath.Join(t.Path, HotDirName)
		}
	}
	// Release assets and LFS objects (also issue attachments) live where
	// the repositories live unless configured: shipped configs only set
	// git and actions, and uploads failed with 503 without these.
	if g, ok := s.Policy["git"]; ok {
		for _, name := range []string{"lfs", "releases"} {
			if _, ok := s.Policy[name]; !ok {
				s.Policy[name] = Policy{Primary: g.Primary, Replicas: slices.Clone(g.Replicas), Durability: g.Durability}
			}
		}
	}
	for name, p := range s.Policy {
		if p.Durability == "" {
			p.Durability = "sync"
			s.Policy[name] = p
		}
	}
}
