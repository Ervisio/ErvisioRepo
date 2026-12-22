# Connettore MCP — piano

Obiettivo: collegare ErvisioRepo a un assistente AI (Claude, ChatGPT, qualsiasi client MCP) con un login OAuth, e da lì fare tutto ciò che si fa dalla UI: vedere e gestire repo, codice, issue, PR, Actions, release, account e organizzazioni. L'utente sceglie al consenso cosa può fare l'AI e su quali repo.

## Decisioni (2026-12-15)

| Tema | Scelta |
|---|---|
| Tool | ~50 tool curati per area, più un tool generico `api_request` sulla REST `/api/v1`, limitato dagli stessi permessi |
| Permessi | Permessi per area (lettura/scrittura), più «tutti i repo» o repo/org selezionati, come i token fine-grained di GitHub |
| Azioni distruttive | Permesso separato «azioni distruttive», spento di default; i tool hanno l'annotazione `destructiveHint`, così il client chiede conferma |
| Protocollo | SDK Go ufficiale `github.com/modelcontextprotocol/go-sdk` (v1.9.x): è una dipendenza nuova in `go.mod`, da citare nel report |

## Cosa esiste già

- Il server OAuth della fase A1 (`internal/credentials/oauthweb.go`): consenso SPA su `/login/oauth/authorize`, PKCE S256, codici monouso, token `erp_` legati a un grant, device flow.
- Il modello di permessi delle App, `authz.AppPermissions`: contents, issues, pull_requests, actions, administration, workflows, members…, con livelli `read`/`write`. Già applicato per i token user-to-server (`Principal.UserApp`): permessi dell'App ∩ permessi dell'utente, limitati ai repo coperti.
- Una REST completa (`api/openapi.yaml`, 481 operazioni) con authz, validazione e audit.

## Cosa manca

1. Discovery OAuth standard: RFC 9728 (protected resource metadata) e RFC 8414 (authorization server metadata).
2. Dynamic Client Registration (RFC 7591), perché Claude e ChatGPT si registrano da soli. Se la versione MCP in uso lo prevede, anche i Client ID Metadata Documents.
3. Endpoint OAuth standard (`/oauth/authorize`, `/oauth/token`) con errori RFC 6749, parametro `resource` (RFC 8707) e refresh token con rotazione. Gli endpoint GitHub-style `/login/oauth/*` restano invariati.
4. Un grant «connettore» con permessi, repo e flag distruttivo, applicato in authz.
5. Il server MCP (`/mcp`, Streamable HTTP) e il catalogo dei tool.
6. Le pagine di UI: consenso, Impostazioni › Connessioni AI, Admin › Connettori AI.

## Architettura

```
Claude / ChatGPT ──OAuth 2.1 + PKCE──▶ /oauth/authorize ─▶ SPA consenso ─▶ grant connettore
        │                              /oauth/token     ─▶ access token erp_ (1 h) + refresh erpr_ (ruotato)
        └──Bearer──▶ /mcp (go-sdk, Streamable HTTP, stateless)
                        └─ tool ─▶ dispatch in-process sul router REST /api/v1 con il Principal del token
```

- **I tool passano dalla REST in-process.** Ogni tool costruisce una o più richieste `/api/v1` e le serve con il router `httpapi` già montato, usando il Principal del token. Niente HTTP di loopback: si chiama `ServeHTTP` su un recorder. Così authz, validazione, audit ed errori `problem+json` restano quelli della REST. `api_request` usa lo stesso meccanismo.
- **Il grant connettore** è un nuovo `Principal.Connector *ConnectorGrant` con permessi (`authz.AppPermissions`), `AllRepos`/`RepoIDs`/`OwnerIDs` e `Destructive`. Si applica negli stessi punti di `UserApp`: effettivo = permessi del grant ∩ permessi dell'utente. Una richiesta `DELETE`, o un'operazione marcata distruttiva nella REST, senza `Destructive` riceve 403.
- **Audience.** Il token è legato alla risorsa `<base>/mcp` (RFC 8707) e vale solo lì: niente token passthrough e niente uso del token connettore su `/api/v1` diretto, Git HTTP o `/api/v3`.

## Fasi

### M1 — Authorization server per MCP
- `GET /.well-known/oauth-protected-resource` e `/.well-known/oauth-protected-resource/mcp` (RFC 9728): `resource`, `authorization_servers`, `scopes_supported`, `bearer_methods_supported`.
- `GET /.well-known/oauth-authorization-server` (RFC 8414): issuer, authorize, token, registration, revocation, `code_challenge_methods_supported: [S256]`, `grant_types_supported: [authorization_code, refresh_token]`, `token_endpoint_auth_methods_supported: [none, client_secret_post]`.
- `POST /oauth/register` (RFC 7591): solo client pubblici (`none`). I `redirect_uris` devono essere https o loopback. Rate limit per IP. Si attiva con l'impostazione d'istanza `mcp.enabled` (default on) e `mcp.dynamic_registration` (default on). I client finiscono in `oauth_apps` con `kind = 'connector'`, senza owner, con `last_used_at` per la pulizia di quelli mai usati (job giornaliero, 30 giorni).
- `GET /oauth/authorize`: valida e reindirizza alla SPA di consenso; PKCE obbligatorio, `resource` uguale a `<base>/mcp` (se manca vale quello).
- `POST /oauth/token` (form, JSON RFC 6749): `authorization_code` e `refresh_token`. Access token 1 h. Il refresh token ruota a ogni uso; se uno già usato viene ripresentato, il grant viene revocato.
- `POST /oauth/revoke` (RFC 7009).
- Migrazione: `oauth_apps.kind`, `connector_grants`, `oauth_refresh_tokens`, `oauth_codes.resource`, `oauth_codes.grant_draft`.
- Contratto prima: endpoint in `api/openapi.yaml` (tranne `/mcp`, scritto a mano come presence), poi `make generate`.

### M2 — Grant connettore e permessi
- `connector_grants`: user, client, permessi (jsonb come `AppPermissions` più le aree account: `profile`, `notifications`, `todos`, `orgs`, `admin`), `repo_selection` (`all` | `selected`), `repo_ids[]`, `owner_ids[]` (org intere, repo futuri inclusi), `destructive`, created/last_used.
- `Principal.Connector` risolto dal token in `auth/middleware.go`, con controlli in `repos/service.go` e nei servizi che oggi guardano `UserApp`. `admin` vale solo se l'utente è admin d'istanza.
- Il consenso precompila i permessi da `scope` (vedi sotto); l'utente può solo restringerli o allargarli entro ciò che gli è permesso.
- REST: `GET/PATCH/DELETE /user/connections[/{id}]` per elencare, modificare e revocare; `GET/DELETE /admin/connectors[/{clientId}]` per i client registrati.

Scope OAuth esposti (granularità grossa, che il consenso raffina):

| scope | default al consenso |
|---|---|
| `repo:read` | contents/issues/PR/actions/releases in lettura |
| `repo:write` | le stesse aree in scrittura |
| `user:read` / `user:write` | profilo, notifiche, ToDo, org |
| `admin` | pannello admin (solo admin d'istanza) |

Il flag distruttivo non è uno scope: si attiva solo con la spunta esplicita al consenso o nella pagina Connessioni.

### M3 — Server MCP
- `internal/mcp`: server go-sdk, Streamable HTTP su `/mcp`, stateless (niente sessioni lato server, va bene dietro Caddy e con più repliche).
- Auth: Bearer obbligatorio. Su 401 risponde con `WWW-Authenticate: Bearer resource_metadata="<base>/.well-known/oauth-protected-resource/mcp"`; su permesso mancante 403 con `error="insufficient_scope"`.
- Registro dei tool: nome, descrizione, input/output schema, permesso richiesto (area + livello), annotazioni `readOnlyHint` / `destructiveHint` / `idempotentHint`. `tools/list` mostra solo i tool che il grant consente.
- Limiti: output troncato (file 256 KiB, log ultimi 2000 righe, liste paginate con cursore), rate limit per grant, audit `connector.tool` con nome del tool, repo ed esito, senza argomenti né contenuti.
- `instructions` del server: breve guida per il modello (come indicare un repo, come paginare, quando usare `api_request`).

### M4 — Catalogo tool

| Area | Tool |
|---|---|
| Account | `whoami`, `update_profile`, `list_notifications`, `mark_notifications_read`, `list_my_todos`, `update_todo` |
| Org | `list_orgs`, `get_org`, `list_org_members`, `invite_org_member`, `remove_org_member`* |
| Repo | `list_repos`, `search_repos`, `get_repo`, `create_repo`, `update_repo`, `fork_repo`, `import_repo`, `set_repo_visibility`*, `transfer_repo`*, `delete_repo`* |
| Codice | `list_tree`, `read_file`, `search_code`, `list_commits`, `get_commit`, `compare`, `write_files` (uno o più file in un commit), `delete_files`* |
| Branch/tag | `list_branches`, `create_branch`, `delete_branch`*, `set_default_branch`, `get_branch_protection`, `set_branch_protection`, `list_tags`, `create_tag`, `delete_tag`* |
| Issue | `list_issues`, `get_issue`, `create_issue`, `update_issue`, `comment_issue`, `list_labels`, `list_milestones` |
| PR | `list_pulls`, `get_pull`, `get_pull_diff`, `create_pull`, `update_pull`, `review_pull`, `merge_pull` |
| Actions | `list_workflows`, `list_runs`, `get_run`, `get_job_log`, `dispatch_workflow`, `rerun`, `cancel_run`, `list_secrets` (solo nomi), `set_secret`, `delete_secret`* |
| Release | `list_releases`, `get_release`, `create_release`, `update_release`, `delete_release`* |
| Admin | `admin_overview`, `admin_list_users`, `admin_runners` |
| Generico | `api_request` (method, path sotto `/api/v1`, query, body) |

Dopo la 1.36 il catalogo ha anche `repo_overview`, `read_files`, `edit_files`, `create_ref`, `delete_ref`*, `wait_run` e `review_thread`; l'elenco aggiornato è in `.context/map/connector.md`.

`*` = distruttivo: annotazione `destructiveHint` e richiede il flag.

`api_request` ha una blocklist fissa: token e PAT, chiavi SSH/GPG, OAuth App e App, `/user/connections`, password/MFA/email, valori dei segreti. Così l'AI non può allargarsi i permessi da sola né leggere credenziali. Ogni `DELETE` richiede il flag distruttivo.

### M5 — UI, documentazione, rilascio
- Consenso (`web/src/pages/oauth/ConnectorConsent.tsx`): nome del client con l'etichetta «non verificato» e l'host del redirect ben visibile, matrice permessi per area (nessuno / lettura / scrittura), scelta repo (tutti / org / repo con picker), interruttore «azioni distruttive» spento, riepilogo leggibile.
- Impostazioni › Connessioni AI: elenco dei grant (client, ultimo uso, permessi, repo), modifica, revoca.
- Admin › Connettori AI: interruttori `mcp.enabled` / `dynamic_registration`, client registrati, revoca globale.
- i18n `en/it` (namespace `connectors`), design secondo Console (`design/DESIGN.md`).
- Documentazione utente en/it: «Collegare ErvisioRepo a Claude / ChatGPT» (URL `https://<host>/mcp`).
- Release minore con asset runner come sempre.

## Sicurezza

- PKCE S256 obbligatorio, redirect URI confrontati esattamente con quelli registrati (la porta di un indirizzo loopback può cambiare), `state` passato invariato.
- Token legato all'audience `/mcp`, refresh con rotazione a famiglie (una per accesso) e un minuto di tolleranza; il riuso successivo revoca solo la famiglia, il grant resta. Revoca immediata dalla pagina Connessioni.
- I client registrati da soli sono sempre «non verificati»: il consenso mostra l'host del redirect, non solo il nome dichiarato.
- Il connettore non vede mai segreti in chiaro né credenziali e non può creare token.
- Log `slog` e audit senza token né contenuti.

## Verifiche

Per le regole del repo (niente test né CI): `make build`, `go vet ./...`, `make lint`, typecheck/lint web, `make check-generate`, `make check-i18n`. Per la prova funzionale serve un'istanza viva: collegare Claude (connettore personalizzato) a git.ervisio.app dopo l'aggiornamento.
