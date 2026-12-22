package httpapi

import (
	"context"
	"github.com/Ervisio/ErvisioRepo/internal/apps"
	"log/slog"

	"github.com/Ervisio/ErvisioRepo/internal/audit"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/auth/mfa"
	"github.com/Ervisio/ErvisioRepo/internal/avatars"
	"github.com/Ervisio/ErvisioRepo/internal/codeshare"
	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/dashboard"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/ghapi"
	"github.com/Ervisio/ErvisioRepo/internal/ghsync"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi/v1gen"
	"github.com/Ervisio/ErvisioRepo/internal/imports"
	"github.com/Ervisio/ErvisioRepo/internal/mcp"
	"github.com/Ervisio/ErvisioRepo/internal/monitor"
	"github.com/Ervisio/ErvisioRepo/internal/notify"
	"github.com/Ervisio/ErvisioRepo/internal/remotes"
	"github.com/Ervisio/ErvisioRepo/internal/sso"
	"github.com/Ervisio/ErvisioRepo/internal/updates"
	"github.com/Ervisio/ErvisioRepo/internal/webhooks"
)

// v1Server implements the strict server generated from api/openapi.yaml.
type v1Server struct {
	log      *slog.Logger
	meta     Meta
	storage  Storage
	identity Identity
	cookies  auth.Cookies
	mfa      *mfa.Service
	orgs     Orgs
	repos    Repos
	audit    audit.Lister
	creds    *credentials.Service
	remote   remoteRelay
	shares   *codeshare.Service
	sessions *auth.Sessions
	sso      *sso.Manager
	tiering  Tiering
	releases Releases
	browse   *gitbrowse.Service
	// protection serves the branch protection and tag rule endpoints.
	protection Protection
	// github serves the GitHub connection and sync endpoints; nil answers 503.
	github *ghsync.Service
	// issues serves the issue, label and milestone endpoints; nil answers 503.
	issues Issues
	// webhooks serves the repository and organization hook endpoints; nil answers 503.
	webhooks *webhooks.Service
	// notify serves the notification and subscription endpoints; nil answers 503.
	notify *notify.Service

	// pulls serves the pull request, review and fork endpoints; nil answers 503.
	pulls Pulls
	// statuses serves the commit status and checks endpoints; nil answers 503.
	statuses Statuses
	// actions serves the Actions endpoints; nil answers 503.
	actions Actions
	// caches serves the Actions build cache endpoints; nil answers 503.
	caches ghapi.Caches
	// artifacts serves the workflow artifact endpoints; nil answers 503.
	artifacts ghapi.Artifacts
	// dashboard serves the home feeds and preferences; nil answers 503.
	dashboard *dashboard.Service
	// settings serves /admin/settings; nil answers 503.
	settings InstanceSettings
	// storageCfg serves the storage configuration endpoints; nil answers 503.
	storageCfg StorageConfig
	// avatars serves /user/avatar and /admin/storage/avatars; nil answers 503.
	avatars *avatars.Service
	// apps serves the App registration and installation endpoints; nil answers 503.
	apps *apps.Service
	// presence serves the presence and file lock endpoints; nil answers 503.
	presence Presence
	// updates serves /admin/updates; nil answers 503.
	updates *updates.Service
	// prewarm starts hydrations for POST .../prewarm; nil starts none.
	prewarm Prewarm
	// imports serves the imports and the upstreams; nil answers 503.
	imports *imports.Service
	// remotes serves the saved credentials of the Git remotes; nil answers 503.
	remotes *remotes.Service
	// db, jobs, monitor and mailHost feed the admin overview; nil parts are left out.
	db       dbgen.DBTX
	jobs     JobsStatus
	monitor  *monitor.Monitor
	mailHost string
	// proxies remembers the untrusted proxies in front of the server.
	proxies *auth.ProxyWatch
	// testConnection tries what an AI connection can do; nil answers 503.
	testConnection func(ctx context.Context, who auth.Principal) mcp.TestResult
}

var _ v1gen.StrictServerInterface = (*v1Server)(nil)

func (s *v1Server) GetMeta(context.Context, v1gen.GetMetaRequestObject) (v1gen.GetMetaResponseObject, error) {
	m := v1gen.GetMeta200JSONResponse{
		Name:         "ErvisioRepo",
		Version:      s.meta.Version,
		InstanceId:   s.meta.InstanceID,
		PublicUrl:    s.meta.PublicURL,
		Registration: v1gen.MetaRegistration(s.meta.Registration),
	}
	if s.meta.Commit != "" {
		m.Commit = &s.meta.Commit
	}
	// Kept for the clients that read it: the console is the only layout.
	l := v1gen.MetaDefaultLayout(config.LayoutConsole)
	m.DefaultLayout = &l
	if s.meta.AppRegistration != "" {
		a := v1gen.MetaAppRegistration(s.meta.AppRegistration)
		m.AppRegistration = &a
	}
	if p, ok := s.identity.(signInPolicy); ok {
		on, shortest, longest := p.MailEnabled(), p.PasswordMinLength(), auth.MaxPasswordBytes
		m.MailEnabled, m.PasswordMinLength, m.PasswordMaxBytes = &on, &shortest, &longest
	}
	return m, nil
}

// signInPolicy is the part of the account service that tells the sign-in
// pages what applies now (satisfied by *identity.Service).
type signInPolicy interface {
	MailEnabled() bool
	PasswordMinLength() int
	LoginProtection() bool
}
