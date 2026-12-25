package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/Ervisio/ErvisioRepo/internal/apps"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"

	"github.com/Ervisio/ErvisioRepo/internal/actions"
	"github.com/Ervisio/ErvisioRepo/internal/auth"
	"github.com/Ervisio/ErvisioRepo/internal/auth/mfa"
	"github.com/Ervisio/ErvisioRepo/internal/avatars"
	"github.com/Ervisio/ErvisioRepo/internal/buildinfo"
	"github.com/Ervisio/ErvisioRepo/internal/config"
	"github.com/Ervisio/ErvisioRepo/internal/credentials"
	"github.com/Ervisio/ErvisioRepo/internal/dashboard"
	"github.com/Ervisio/ErvisioRepo/internal/db"
	"github.com/Ervisio/ErvisioRepo/internal/db/dbgen"
	"github.com/Ervisio/ErvisioRepo/internal/defaultbranch"
	"github.com/Ervisio/ErvisioRepo/internal/events"
	"github.com/Ervisio/ErvisioRepo/internal/gitbrowse"
	"github.com/Ervisio/ErvisioRepo/internal/githooks"
	"github.com/Ervisio/ErvisioRepo/internal/gitstore"
	"github.com/Ervisio/ErvisioRepo/internal/httpapi"
	"github.com/Ervisio/ErvisioRepo/internal/identity"
	"github.com/Ervisio/ErvisioRepo/internal/imports/gitea"
	"github.com/Ervisio/ErvisioRepo/internal/imports/gitlab"
	"github.com/Ervisio/ErvisioRepo/internal/imports/kit"
	"github.com/Ervisio/ErvisioRepo/internal/imports/sourceforge"
	"github.com/Ervisio/ErvisioRepo/internal/instancesettings"
	"github.com/Ervisio/ErvisioRepo/internal/issues"
	"github.com/Ervisio/ErvisioRepo/internal/jobs"
	"github.com/Ervisio/ErvisioRepo/internal/mail"
	"github.com/Ervisio/ErvisioRepo/internal/mcp"
	"github.com/Ervisio/ErvisioRepo/internal/monitor"
	"github.com/Ervisio/ErvisioRepo/internal/notify"
	"github.com/Ervisio/ErvisioRepo/internal/orgs"
	"github.com/Ervisio/ErvisioRepo/internal/pluginapi"
	"github.com/Ervisio/ErvisioRepo/internal/presence"
	"github.com/Ervisio/ErvisioRepo/internal/pulls"
	"github.com/Ervisio/ErvisioRepo/internal/refevents"
	"github.com/Ervisio/ErvisioRepo/internal/releases"
	"github.com/Ervisio/ErvisioRepo/internal/repos"
	"github.com/Ervisio/ErvisioRepo/internal/sso"
	"github.com/Ervisio/ErvisioRepo/internal/statuses"
	"github.com/Ervisio/ErvisioRepo/internal/storage/storagecfg"
	"github.com/Ervisio/ErvisioRepo/internal/storage/tier"
	"github.com/Ervisio/ErvisioRepo/internal/unlicense"
	"github.com/Ervisio/ErvisioRepo/internal/updates"
	"github.com/Ervisio/ErvisioRepo/internal/webhooks"
	"github.com/Ervisio/ErvisioRepo/web"
)

const shutdownTimeout = 30 * time.Second

// serve runs the server until ctx is cancelled. When ln is nil it listens on
// cfg.Server.Listen.
func serve(ctx context.Context, cfg *config.Config, log *slog.Logger, ln net.Listener) error {
	startedAt := time.Now()
	info := buildinfo.Get()
	log.Info("starting ervisio-repo", "version", info.Version, "commit", info.Commit)

	pool, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool, log); err != nil {
		return err
	}
	instanceID, err := db.EnsureInstanceID(ctx, dbgen.New(pool))
	if err != nil {
		return err
	}

	// Instance settings saved from the web admin override config.toml; a
	// bad override is skipped and a database error leaves the file values.
	settingsOpt := instancesettings.Options{Pool: pool, LookupEnv: os.LookupEnv, Log: log}
	if cfg.File != "" {
		settingsOpt.ReadFile = pluginapi.FileConfig(cfg.File).Read
	}
	settingsSvc := instancesettings.New(settingsOpt)
	fileLog := cfg.Log
	if cfg, err = settingsSvc.Apply(ctx, cfg); err != nil {
		log.Warn("instance settings not applied", "err", err)
	}
	if cfg.Log != fileLog {
		log = newLogger(cfg.Log, os.Stderr)
	}

	registry := prometheus.NewRegistry()
	registry.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	// The tier enqueues replication on the runner, which runs the tier's
	// jobs: the runner is assigned right after the tier is built.
	var runner *jobs.Runner
	storage, stores, storageState, err := openStorage(ctx, cfg, dbgen.New(pool), registry, log,
		func(ctx context.Context, ref tier.ObjectRef) error { return runner.EnqueueReplication(ctx, ref) })
	if err != nil {
		return err
	}
	defer tier.CloseStores(stores)
	// From here on cfg carries the storage overlay of the web admin.
	cfg = storageState.cfg
	storageCfg, err := storagecfg.NewService(storagecfg.Options{Pool: pool, File: storageState.file,
		Running: cfg.Storage, RunningDoc: storageState.doc, StoredAtStart: storageState.stored,
		Fallback: storageState.fallback, FallbackCause: storageState.cause, MasterKey: storageState.key, Log: log})
	if err != nil {
		return err
	}

	mailPassword, err := readSecretFile(cfg.Mail.PasswordFile)
	if err != nil {
		return fmt.Errorf("mail password: %w", err)
	}
	sender, err := mail.New(cfg.Mail, mailPassword, log)
	if err != nil {
		return err
	}
	mailer := identity.MailerFor(cfg, dbgen.New(pool), sender, log)

	tiering, err := setupGitTiering(cfg, pool, storage, log)
	if err != nil {
		return err
	}
	var gitTier *gitstore.Tier
	if tiering != nil {
		gitTier = tiering.Tier
		defer tiering.Evictor.Close()
	}
	orgMailer := orgs.MailerFor(cfg, dbgen.New(pool), sender, log)
	jobOpts := []jobs.Option{jobs.WithStorage(storage, log), storageCfg.RelocationJobsOption(storage), identity.JobsOption(mailer),
		orgs.JobsOption(orgMailer)}
	jobOpts = append(jobOpts, releases.JobsOption(dbgen.New(pool), storage, log))
	if gitTier != nil {
		jobOpts = append(jobOpts, repos.JobsOption(gitTier, log))
		jobOpts = append(jobOpts, tiering.jobOptions(log)...)
	}
	lfsSrv, err := setupLFS(cfg, pool, storage, gitTier, log)
	if err != nil {
		return err
	}
	// Presence and file locks: the lock changes of the LFS API reach the
	// presence streams, and the hooks enforce the locks on push.
	presenceSvc := presence.New(presence.Options{Pool: pool, Log: log.With("component", "presence")})
	if lfsSrv != nil {
		jobOpts = append(jobOpts, lfsSrv.JobsOption())
		lfsSrv.SetLockEvents(presenceSvc)
	}
	if opt, ok := backupJobOption(cfg, storage, log); ok {
		jobOpts = append(jobOpts, opt)
	}
	bus := events.NewBus(pool, log.With("component", "events"))
	jobOpts = append(jobOpts, bus.JobsOption(), issues.JobsOption(dbgen.New(pool), storage, log))
	hooks, notifier, err := setupNotifications(cfg, pool, sender, log)
	if err != nil {
		return err
	}
	jobOpts = append(jobOpts, hooks.JobsOption(), notifier.JobsOption())
	journal, err := setupGitJournal(ctx, cfg, pool, gitTier, bus, presenceSvc, log)
	if err != nil {
		return err
	}
	defer journal.Close()
	if journal != nil && journal.Jobs != nil {
		jobOpts = append(jobOpts, journal.Jobs)
	}
	if journal != nil {
		jobOpts = append(jobOpts, journal.GitHub.JobsOption(), journal.Imports.JobsOption(), defaultbranch.JobsOption(journal.Head))
	}
	actionsSvc, err := setupActions(cfg, pool, storage, log)
	if err != nil {
		return err
	}
	if actionsSvc != nil {
		jobOpts = append(jobOpts, actionsSvc.JobsOption())
	}
	results, err := setupActionsResults(cfg, pool, storage, actionsSvc, log)
	if err != nil {
		return err
	}
	jobOpts = append(jobOpts, results.jobs...)
	updatesSvc := updates.New(updates.Options{Queries: dbgen.New(pool), Current: info.Version,
		Check: cfg.Updates.Check, Repository: cfg.Updates.Repository, Dir: cfg.Updates.Dir,
		Deploy: os.Getenv("ERVISIO_DEPLOY"), DeployDir: os.Getenv("ERVISIO_DEPLOY_DIR"), Log: log})
	jobOpts = append(jobOpts, updatesSvc.JobsOption(), credentials.ConnectorJobsOption(pool, log))
	expiry := &credentials.ExpiryWarnings{Pool: pool, PublicURL: cfg.Server.PublicURL, Log: log}
	if cfg.Mail.Enabled {
		expiry.Sender = sender
	}
	jobOpts = append(jobOpts, expiry.JobsOption())
	runner, err = jobs.New(pool, log, jobOpts...)
	if err != nil {
		return err
	}
	bus.SetClient(runner.Client())
	hooks.SetEnqueuer(runner)
	notifier.SetEnqueuer(runner)
	if journal != nil && journal.Journal != nil {
		journal.Journal.SetEnqueuer(runner)
	}
	if journal != nil {
		journal.GitHub.SetEnqueuer(runner)
		journal.GitHub.SetHooks(journal.Hooks)
		journal.Imports.SetEnqueuer(runner)
	}
	ids, err := identity.Setup(cfg, pool, runner, log, nil)
	if err != nil {
		return err
	}
	// The sign-in policy saved in the web admin applies without a restart.
	mailer.Policy, orgMailer.Policy = ids.Policy, ids.Policy
	settingsSvc.OnLive(func(c *config.Config) { ids.ApplyPolicy(c.Auth) })
	go ids.Service.WatchUnlocks(ctx)
	mfaSvc, err := setupMFA(cfg, pool, ids, log)
	if err != nil {
		return err
	}
	ssoMgr, err := setupSSO(cfg, pool, ids, mfaSvc, log)
	if err != nil {
		return err
	}
	proxies, err := auth.ParseTrustedProxies(cfg.Server.TrustedProxies)
	if err != nil {
		return err
	}
	proxyWatch := &auth.ProxyWatch{}
	if n, err := ids.Service.CountUsers(ctx); err == nil && n == 0 {
		log.Warn("no accounts yet: the first user to register becomes the instance admin")
	}
	if err := runner.Start(ctx); err != nil {
		return err
	}
	storageCfg.SetJobs(storageJobs{runner: runner, git: gitTier, log: log})
	if err := storageCfg.BackfillNewReplicas(ctx); err != nil {
		log.Warn("storage replicas", "error", err)
	}
	defer func() {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		if err := runner.Stop(stopCtx); err != nil {
			log.Error("stop job queue", "error", err)
		}
	}()

	appsSvc := apps.New(apps.Options{Pool: pool, Webhooks: hooks, AppRegistration: cfg.Security.AppRegistration,
		Log: log.With("component", "apps")})
	creds := credentials.New(credentials.Options{Pool: pool, Log: log,
		TokenMaxTTL: time.Duration(cfg.Auth.TokenMaxTTL), Policy: ids.Policy, PublicURL: cfg.Server.PublicURL,
		AppRegistration: cfg.Security.AppRegistration, MCPEnabled: cfg.MCP.Enabled,
		MCPDynamicRegistration: cfg.MCP.DynamicRegistration, MCPCallsPerHour: cfg.MCP.CallsPerHour})
	var git *gitTransports
	var repoSvc *repos.Service
	if gitTier != nil {
		repoSvc = repos.New(repos.Options{Pool: pool, Tier: gitTier, Head: journal.Head, Jobs: runner, Log: log})
		if git, err = setupGitTransports(cfg, pool, gitTier, repoSvc, journal.TransportHooks(gitTier, dbgen.New(pool), log), ids, creds, proxies, proxyWatch, lfsSrv,
			actionsJobTokens(actionsSvc), appsSvc, log); err != nil {
			return err
		}
	}

	if !web.HasIndex() {
		log.Warn("web UI not embedded; run `make web` before building the server")
	}
	mon := monitor.New()
	go mon.SampleDisk(ctx, func() (int64, int64, bool) {
		_, d, ok := storage.LocalDisk()
		return d.Used, d.Total, ok
	})
	mailHost := ""
	if cfg.Mail.Enabled {
		mailHost = cfg.Mail.Host
	}
	deps := httpapi.Deps{
		Log:      log,
		DB:       pool,
		Jobs:     runner,
		Monitor:  mon,
		MailHost: mailHost,
		Meta: httpapi.Meta{
			Version:         info.Version,
			Commit:          info.Commit,
			InstanceID:      instanceID,
			PublicURL:       cfg.Server.PublicURL,
			Registration:    cfg.Security.Registration,
			AppRegistration: cfg.Security.AppRegistration,
		},
		Settings:    settingsSvc,
		Updates:     updatesSvc,
		Web:         web.FS(),
		HasIndex:    web.HasIndex(),
		Registry:    registry,
		Storage:     storage,
		StorageCfg:  storageCfg,
		Avatars:     avatars.New(avatars.Options{Pool: pool, Targets: storage, ServerURL: cfg.Server.PublicURL, Log: log}),
		Identity:    ids.Service,
		MFA:         mfaSvc,
		Orgs:        orgs.New(orgs.Options{Pool: pool, Jobs: runner, Log: log, Config: cfg, Policy: ids.Policy}),
		Audit:       dbgen.New(pool),
		Credentials: creds,
		Apps:        appsSvc,
		SSO:         ssoMgr,
		Auth: &auth.Middleware{
			Sessions: ids.Sessions, Tokens: &auth.Tokens{Store: dbgen.New(pool), Jobs: actionsJobTokens(actionsSvc), Apps: appsSvc,
				Connectors: creds},
			Cookies: auth.CookiesFor(cfg.Server.PublicURL), TrustedProxies: proxies, Proxies: proxyWatch, Log: log,
		},
	}
	if repoSvc != nil {
		deps.Repos = repoSvc
		presenceSvc.SetRepos(repoSvc)
		deps.Presence = presenceSvc
		go presenceSvc.Run(ctx)
		refHub := refevents.NewHub(pool, log.With("component", "ref-events"))
		go refHub.Run(ctx)
		deps.RefEvents = refHub
		var rj releases.Journal
		if journal != nil && journal.Journal != nil {
			rj = journal.Journal
		}
		relSvc := releases.New(releases.Options{Pool: pool, Repos: repoSvc, Git: gitTier, Journal: rj, Storage: storage, Bus: bus, Log: log})
		deps.Releases = relSvc
		deps.Git = git.HTTP
		deps.Tiering = tiering.Admin
		deps.Hydration = tiering.Hydrator
		deps.Prewarm = tiering.Prewarmer
		browse, err := setupBrowse(ctx, cfg, pool, gitTier, journal, tiering.Prewarmer, log)
		if err != nil {
			return err
		}
		defer browse.Close()
		deps.Browse = browse
		hooks.SetHistory(browse)
		deps.LFS = lfsSrv
		issueSvc := issues.New(issues.Options{Pool: pool, Repos: repoSvc, Browse: browse, Storage: storage, Bus: bus,
			MaxAttachmentSize: issues.DefaultMaxAttachmentSize, Log: log.With("component", "issues")})
		bus.Register("issues.autoclose", issueSvc.PushHandler(), events.KindPush)
		deps.Issues = issueSvc

		// Pull requests, reviews and forks.
		pullOpts := pulls.Options{Pool: pool, Repos: repoSvc, Browse: browse, Tier: gitTier, Issues: issueSvc, Bus: bus,
			Log: log.With("component", "pulls")}
		if journal != nil {
			pullOpts.Hooks, pullOpts.Protection = journal.Hooks, journal.Protection
		}
		pullSvc := pulls.New(pullOpts)
		// Deleting a repository closes the pull requests whose head lived
		// there and drops the pool of an empty fork network.
		repoSvc.OnDelete(pullSvc)
		bus.Register("pulls.sync", pullSvc.PushHandler(), events.KindPush)
		// Commit statuses and checks: the required status checks of branch
		// protection, and a new status or check re-evaluates auto-merge.
		statusSvc := statuses.New(statuses.Options{Pool: pool, Repos: repoSvc, Browse: browse, Bus: bus,
			Log: log.With("component", "statuses")})
		bus.Register("pulls.automerge", pullSvc.AutoMergeHandler(), events.KindStatus, events.KindCheckRun,
			events.KindCheckSuite, events.KindPullReview)
		if journal != nil {
			journal.Protection.SetSources(pullSvc, statusSvc)
		}
		deps.Pulls = pullSvc
		deps.Statuses = statusSvc
		if actionsSvc != nil {
			ad := actions.Deps{Repos: repoSvc, Browse: browse, Statuses: statusSvc, Payloads: hooks, Jobs: runner, Bus: bus}
			if journal != nil {
				ad.GitHub = journal.GitHub
				// Refresh of the GitHub run history after every sync run.
				journal.GitHub.SetAfterRun(actionsSvc.RefreshGitHubRuns)
			}
			wireActions(ctx, actionsSvc, ad, bus)
			deps.ActionsRunner = actionsSvc.RunnerHandler()
			deps.Actions = actionsSvc
			deps.ActionsLegacyJobAPI = actionsSvc.LegacyJobAPI
			deps.ActionsResults = results.handler
			if results.artifacts != nil {
				deps.ActionsArtifacts = results.artifacts
			}
			if results.caches != nil {
				deps.ActionsCaches = results.caches
			}
		}

		hooks.SetRepos(repoSvc)
		notifier.SetRepos(repoSvc)
		bus.Register("webhooks.deliver", hooks.EventHandler(), webhooks.EventKinds...)
		bus.Register("notify", notifier.EventHandler(), notify.EventKinds...)
		deps.Webhooks, deps.Notify = hooks, notifier
		dash := dashboard.New(pool)
		bus.Register("activity.record", dash.EventHandler(), dashboard.EventKinds...)
		deps.Dashboard = dash
		if journal != nil {
			journal.Protection.SetRepos(repoSvc)
			deps.Protection = journal.Protection
			journal.GitHub.SetRepos(repoSvc)
			bus.Register("ghsync.push", journal.GitHub.EventHandler(), events.KindPush)
			// GitHub import of the non-git data (labels, milestones, issues,
			// pull requests, releases, Actions configuration and runs).
			imps := append(issueSvc.GitHubImporters(),
				pullSvc.GitHubImporter(issueSvc.ImportGitHubComments), relSvc.GitHubImporter())
			if actionsSvc != nil {
				imps = append(imps, actionsSvc.GitHubImporter())
			}
			journal.GitHub.SetImporters(imps...)
			journal.GitHub.SetReleaseSync(relSvc.SyncGitHubReleases)
			deps.GitHub = journal.GitHub
			// Imports from any Git URL, upstreams and remote links.
			journal.Imports.SetRepos(repoSvc)
			journal.Imports.SetForks(pullSvc)
			svcs := kit.Services{GitHub: journal.GitHub, Issues: issueSvc, Pulls: pullSvc, Releases: relSvc, Tier: gitTier}
			reg := journal.Imports.Registry()
			reg.Register(gitlab.New(svcs))
			reg.Register(gitea.New(svcs))
			reg.Register(sourceforge.New(svcs))
			if lfsSrv != nil {
				journal.Imports.SetLFS(lfsSrv)
			}
			deps.Imports, deps.Remotes = journal.Imports, journal.Remotes
		}
	}
	mcpSrv := mcp.New(mcp.Options{Store: dbgen.New(pool), Access: creds, Log: log.With("component", "mcp"),
		Version: info.Version, PublicURL: cfg.Server.PublicURL, CallsPerHour: cfg.MCP.CallsPerHour})
	deps.MCP, deps.MCPTest = mcpSrv.Handler, mcpSrv.Test
	handler, err := unlicense.Wrap(httpapi.NewRouter(deps), dbgen.New(pool), ids.Sessions, cfg.Server.PublicURL,
		os.Getenv("UNLICENSE_UPSTREAM"), os.Getenv("UNLICENSE_PROXY_SECRET"), storageState.key, repoSvc, deps.Browse)
	if err != nil {
		return err
	}

	if cfg.Server.PluginSocket != "" {
		popt := pluginapi.Options{Config: cfg, Version: info.Version, Commit: info.Commit, StartedAt: startedAt,
			Storage: storage, Runners: dbgen.New(pool), Counts: dbgen.New(pool), Overrides: settingsSvc, Logger: log}
		if actionsSvc != nil {
			popt.RunnerAdmin = pluginRunners{actionsSvc}
		}
		if cfg.File != "" {
			popt.File = pluginapi.FileConfig(cfg.File)
		}
		plugin, err := pluginapi.New(popt)
		if err != nil {
			return err
		}
		go func() {
			if err := plugin.ListenAndServe(ctx, cfg.Server.PluginSocket); err != nil {
				log.Error("plugin API", "error", err)
			}
		}()
	}

	if ln == nil {
		ln, err = net.Listen("tcp", cfg.Server.Listen)
		if err != nil {
			return fmt.Errorf("listen: %w", err)
		}
	}
	// No WriteTimeout: streaming responses (SSE, git) are long-lived; normal
	// requests are bounded by the router's timeout middleware.
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	log.Info("http server listening", "addr", ln.Addr().String(), "public_url", cfg.Server.PublicURL)

	sshErrc := make(chan error, 1)
	if git != nil && git.SSH != nil {
		sshLn, err := net.Listen("tcp", cfg.Server.SSHListen)
		if err != nil {
			_ = srv.Close()
			return fmt.Errorf("ssh listen: %w", err)
		}
		go func() { sshErrc <- git.SSH.Serve(sshLn) }()
		log.Info("ssh server listening", "addr", sshLn.Addr().String())
	}

	select {
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	case err := <-sshErrc:
		_ = srv.Close()
		return fmt.Errorf("ssh server: %w", err)
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if git != nil && git.SSH != nil {
		if err := git.SSH.Shutdown(shutCtx); err != nil {
			log.Error("ssh shutdown", "error", err)
		}
	}
	if err := srv.Shutdown(shutCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http shutdown: %w", err)
	}
	return nil
}

// setupSSO reads the client secrets of the [[auth.oidc]] providers and
// builds the OIDC manager; it returns nil when no provider is configured.
func setupSSO(cfg *config.Config, pool *pgxpool.Pool, ids *identity.Stack, mfaSvc *mfa.Service, log *slog.Logger) (*sso.Manager, error) {
	if len(cfg.Auth.OIDC) == 0 {
		return nil, nil
	}
	secrets := make(map[string]string, len(cfg.Auth.OIDC))
	for _, p := range cfg.Auth.OIDC {
		secret, err := readSecretFile(p.ClientSecretFile)
		if err != nil {
			return nil, fmt.Errorf("oidc provider %s client secret: %w", p.Name, err)
		}
		secrets[p.Name] = secret
	}
	var gate sso.GateFunc
	if mfaSvc != nil {
		gate = mfaSvc.Gate
	}
	return sso.New(sso.Options{Pool: pool, Identity: ids.Service, Providers: cfg.Auth.OIDC, Secrets: secrets,
		PublicURL: cfg.Server.PublicURL, Cookies: auth.CookiesFor(cfg.Server.PublicURL), Log: log,
		Limiter: ids.Limiter, Gate: gate}), nil
}

// readSecretFile returns the trimmed content of an operator-configured
// secret file, or "" when path is empty.
func readSecretFile(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // operator-configured secret file, not request data
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	return strings.TrimRight(string(raw), "\r\n"), nil
}

// pluginRunners manages the instance runners for the plugin API through the
// same service calls as the web admin, acting as the instance admin.
type pluginRunners struct{ svc *actions.Service }

var pluginPrincipal = auth.Principal{Username: "ervisio-plugin", Role: auth.RoleAdmin}

func (p pluginRunners) CreateInstanceRegistrationToken(ctx context.Context) (string, time.Time, error) {
	sc, err := p.svc.InstanceScope(pluginPrincipal)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("instance scope: %w", err)
	}
	t, err := p.svc.CreateRegistrationToken(ctx, pluginPrincipal, sc)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("registration token: %w", err)
	}
	return t.Token, t.ExpiresAt, nil
}

func (p pluginRunners) DeleteInstanceRunner(ctx context.Context, id uuid.UUID) error {
	sc, err := p.svc.InstanceScope(pluginPrincipal)
	if err != nil {
		return fmt.Errorf("instance scope: %w", err)
	}
	if err := p.svc.DeleteRunner(ctx, sc, id); err != nil {
		if errors.Is(err, actions.ErrNotFound) {
			return pluginapi.ErrNotFound
		}
		return fmt.Errorf("delete runner: %w", err)
	}
	return nil
}

// setupBrowse builds the code browsing service. Web edits go through the
// hook server, so that the journal records them like pushes.
func setupBrowse(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, t *gitstore.Tier, j *gitJournal, hydrator gitbrowse.Hydrator, log *slog.Logger) (*gitbrowse.Service, error) {
	var hooks *githooks.Server
	if j != nil {
		hooks = j.Hooks
	}
	host := "localhost"
	if u, err := url.Parse(cfg.Server.PublicURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	opt := gitbrowse.Options{Tier: t, Hooks: hooks, DB: pool, NoReplyDomain: "users.noreply." + host,
		Hydrator: hydrator, Log: log.With("component", "git-browse")}
	if j != nil && j.GitHub != nil {
		// Cold repositories linked to GitHub list their files from there
		// while they are hydrated.
		opt.Remote = newGitHubObjects(j.GitHub)
	}
	s, err := gitbrowse.New(opt)
	if err != nil {
		return nil, fmt.Errorf("code browsing: %w", err)
	}
	if err := s.BindClaudeAuthor(ctx, cfg.Server.PublicURL); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}
