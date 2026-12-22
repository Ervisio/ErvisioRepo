# repo-core
Purpose: the pre-Actions core of ErvisioRepo: CLI subcommands, process/git/storage primitives, hot-tier repo leases, event outbox and River jobs.
Entry points: cmd/ervisio-repo/main.go:dispatch, internal/sys/sys.go:Run, internal/git/git.go:Run, internal/gitstore/tier.go:Tier.Acquire, internal/storage/tier/tier.go (Tier, object placement), internal/storage/blob/blob.go (Store), internal/events/event.go:Emit, internal/events/bus.go:Bus, internal/jobs/jobs.go:Runner, internal/gittier/hub.go (hydration progress), internal/statuses/service.go
Flow (git op): caller → gitstore.Tier.Acquire(ctx, repoID, Read|Write) → Lease with hot bare-repo path (hydrates a cold repo first via gittier) → internal/git.Run/Exec(path, args) → sys.Run (no shell) → lease.Release().
Flow (event): domain tx → events.Emit(ctx, q.WithTx(tx), ev, payload) writes events_outbox in the same tx → after commit Bus.Kick → River drain job → one events_deliver job per registered Handler for that kind → handler runs (webhooks, auto-merge, notifications).
Flow (data bytes): service → storage/tier (policy per data type) → blob.Store drivers local/s3/sftp wrapped by retry, crypt, metered; row in storage_objects is inserted only after the primary write is verified.
CLI subcommands besides serve (main.go usage): migrate up|status, storage, prewarm, restore, user unlock|reset-password|make-admin|verify-email|reset-2fa (usercli.go), recovery-kit export|import, caddy setup|status|remove, version, hook (internal, run by managed git hooks, loads no config).
Invariants (CLAUDE.md rules 3-5):
- Processes start only in internal/sys (no shell, argv verbatim, env not inherited beyond Cmd.Env). Git runs only through internal/git, which fixes a clean env (no system/global config) and requires an absolute repo path.
- The repo path given to internal/git must come from gitstore Tier.Acquire (the only exception to the no-direct-FS rule); never cache the path past Release, eviction may remove it.
- All other data files go through internal/storage; no os.* on data paths.
- SQL only in internal/db/queries/*.sql compiled by sqlc into internal/db/dbgen; migrations are goose, forward only (no Down).
- Events are at-least-once: handlers must be idempotent. Emit under events.Quiet(ctx) records nothing (used by imports/sync to avoid webhook storms).
- Errors wrap with %w; REST errors are problem+json; slog without secrets.
Gotchas:
- CLAUDE.md says tier.Acquire, but it lives in internal/gitstore (Tier), not internal/storage/tier; the latter is the object-store placement tier. Do not confuse them.
- Do not call Acquire again for the same repo while holding a Write lease, and never open a transaction that takes LockRepoWrite on it: self-deadlock.
- A Read or Write lease blocks eviction; hold it only for the git command, and treat ErrBusy as HTTP 503 + Retry-After, ErrCold means no Hydrator configured.
- Emit needs a queries handle bound to the transaction of the change, otherwise the "event exists iff change committed" guarantee is lost; use Bus.Publish only for changes without their own tx.
- Outbox rows are pruned after 7 days; delivery retries are capped at 10 per handler.
- Tests exist but must not be extended or run (CLAUDE.md rule 6); verify with make build, go vet ./..., make lint, make check-generate.
- Generated code (dbgen, oapi, TS client) is versioned: edit api/openapi.yaml or queries then make generate, never the output.
- Hook chain (cmd/ervisio-repo/hook.go): events.PushHooks → ghsync.Hooks → protection.Hooks → presence.Hooks (file locks per branch, release on branch delete) → gitjournal. A push that only deletes refs has no quarantine directory: Quarantine is then the zero value and its Env() is nil.
Sign-in protection (2026-12-22):
- internal/auth/limiter.go: counters by Key{Channel web|git|ssh|mfa, Kind address|account|account_all}. Passwords and codes: `Reserve` before hashing (parallel attempts hold places, the others wait), then Fail/Succeed/Cancel. Tokens, SSH keys, passkeys: look up first, `Reject` only on failure (same credential once per window). Weight halves every 4 x max wait. A good sign-in halves a shared counter once per window, whoever signs in. Second factor codes ignore the presets: at most 5 free, waits up to 15 min or more (`mfaFreeFailures`, `mfaBackoffMax`; AuthSettings.tsx repeats the numbers). IPv6 by /64. LoginWait/Fail/Reset with string keys remain for the device-code limiters.
- State is in memory. Admin list/unlock: identity/locks.go (GET /admin/sign-in, DELETE /admin/sign-in/locks/{id}); the CLI reaches the running server with NOTIFY erepo_signin (`WatchUnlocks`).
- The whole [auth] section is live: config.AuthPolicy holds it, instancesettings.OnLive -> identity.Stack.ApplyPolicy. Read `policy.Get()` at each use, never copy a value at start. Other sections still need a restart (config.Live).
- `Tokens.Lookup` returns ErrNoToken; `LookupDetail` tells an expired or wrong-audience token (IsKnownToken), which is not a failure to count.
- auth.ProxyWatch records private peers that send X-Forwarded-For without being trusted (admin warning).
- Problem documents carry `code` (internal/httpapi/problem.go, auth.Code*): part of the API, translated by the SPA.
- Proof of work (internal/auth/proof.go, web only, auth.login_challenge): `Demand` says wait or puzzles, `Check` verifies a signed challenge, `ReserveWith` spends it. The ceiling is proofLimit (5x or 2x the free failures, half-life 12 h), not the puzzles, and a success gives no proof back to the shared counters (own accounts would wash them): change it only after counting the guesses per day again (table in docs/install.md). POST /auth/login/proof hands out challenges; web/src/lib/proof.worker.ts solves them.
- Sessions: `persistent` (keep me signed in), `confirmed_at`, `name`; auth.Lifetimes.Of(temporary). The cookie goes to the absolute maximum, the server enforces the idle time. identity.Client carries the choices of the browser (Temporary, TrustDevice, Proof, Devices).
- Trusted devices: identity/devices.go, cookie erepo_device (one token per account, at most 5). Any new change of password or second factors must call dropSignIns (identity: devices and sign-ins waiting for a code) or forgetDevices (mfa) in its transaction.
- Sensitive operations: httpapi/confirmapi.go lists them by operationId (confirmAlways, confirmSome). Add a new one there; only MethodSession is asked. ChangePassword and the second factor endpoints check it themselves because they also take a password or code. 403 `confirmation_required`; the SPA answers in auth/ConfirmIdentity.tsx and repeats the request (api/http.ts guardSensitive). AI connections ask when the destructive or the Git switch is on after the change, also when a request for more access from the chat is approved; build caches when the time goes past what everybody may choose.
- Access tokens about to expire: credentials/expiry.go (hourly job, columns expiry_notice*, mail token_expiring); GET /user/notices derives the notices from the tokens, NotificationCount.accountNotices feeds the bell.
- Next (not built): OIDC provider, approval from ErvisioAuth, QR sign-in, providers from Admin.
Interface data (1.38):
- /user/events (internal/httpapi/userevents.go) sends `refs` only unless the client asks with `events=refs,runs,todos,notifications`; with a token todos and notifications need user:read. A stream ends after 30 minutes so rights are checked again; EventSource reconnects by itself. Every stream (events, job log, presence) asks `Auth.Stands` at its pings whether its credential still stands: a new one must too. internal/refevents listens on erepo_refs and erepo_live; the triggers of migration 00722 notify ids, never contents, and each event is checked against what the reader may see.
- GET /user/repos/runs-state (runsstateapi.go): latest run that counts (not cancelled or skipped) of up to 200 repositories, anonymous allowed, same not_found/moved answers as refs-state.
- repos.hidden_sections only changes the navigation: endpoints and permissions of a hidden section are the same.
Related: map/deploy.md (caddy CLI, install), map/runner.md, map/plugin.md
