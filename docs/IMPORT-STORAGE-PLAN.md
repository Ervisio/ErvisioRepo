# Import, storage e fetch del Desktop: piano

Stato: fatto in v1.24.0 (2026-12-02). Il fetch dai segmenti (A3) vale solo per il protocollo v2; i client v0/v1 idratano come prima. Estende `docs/PLAN.md` §11. Release unica alla fine (v1.24.0) con `eg` e ErvisioGit Desktop allineati.

## Scelte fatte (domande del 2026-12-02)

Import:
- Sorgenti: URL Git generico (https/ssh), GitHub senza connessione (repo pubblici), GitHub con connessione (come oggi), GitLab, Gitea/Forgejo/Codeberg, SourceForge (solo git; SVN e Mercurial rifiutati con messaggio chiaro).
- Metadati da GitLab, Gitea/Forgejo/Codeberg e SourceForge: issue con label e milestone, PR/merge request con review, release con asset, oggetti LFS.
- Tre modalità: **nuovo**, **fork di un repo locale** (il remoto entra nella rete di fork di un repo già su ErvisioRepo), **fork dell'upstream esterno** (legato all'originale esterno).
- Se il remoto è a sua volta un fork e l'originale è già su ErvisioRepo, l'import propone il collegamento e l'utente conferma.
- Fork dell'upstream esterno: Sincronizza (solo fast-forward), sync automatico periodico, confronto avanti/indietro, «Importa upstream» che lo trasforma in fork locale.
- Dopo l'import: una tantum di default, opzionale mirror / backup / sync come per GitHub, per qualsiasi remoto.
- Credenziali dei remoti sempre salvate (cifrate), di utente o di organizzazione, riusabili.
- Indirizzi privati bloccati come per i webhook, l'admin può aprire eccezioni.
- Punti di ingresso: web (Nuovo repo → Importa), CLI `eg`, ErvisioGit Desktop, API compatibili Gitea (`POST /api/v1/repos/migrate`) e vecchia GitHub (`PUT /api/v3/repos/{owner}/{repo}/import`), oltre alla REST `/api`.

Storage (server dedicato Hetzner, 500 GB NVMe; dati git 50–500 GB; Object Storage a Norimberga, StorageBox a Falkenstein):
- Primario di **tutti** i tipi di dati (git, LFS, release, Actions, registry) spostato da locale a Object Storage, online, con un solo riavvio. Il disco locale diventa cache; lo StorageBox resta replica di tutto.
- Budget locale ~300 GB; TTL dei repo invariato (14 giorni); repo «effimeri» solo oltre 20 GB.
- Idratazione veloce (pack + idx scaricati, niente `index-pack`) e preriscaldamento quando si apre il repo sul web o nel Desktop.
- Lentezza segnalata: pagine web del repo, < 1 minuto.

Fetch del Desktop:
- Il server risponde all'elenco dei ref dallo snapshot del journal, senza idratare né rinnovare il TTL.
- Se il client è indietro di pochi push, il fetch riceve i pack di quei push presi dal journal remoto, senza idratare.
- Il Desktop riceve i push in tempo reale e ogni 15 minuti fa un controllo leggero (stato dei ref); `git fetch` parte solo se qualcosa è cambiato. Le modifiche al Desktop le faccio in `../ErvisioRepoDesktop`.

## Fase A — Fetch senza idratare

A1. `RefsSnapshot.peeled` (ref → oggetto puntato dai tag annotati), scritto dal journal a ogni push; job che lo aggiunge agli snapshot dei repo caldi che non lo hanno. Snapshot vecchi senza `peeled` e con tag → si usa il percorso normale.

A2. Advertisement dallo snapshot (`internal/gittransport`, HTTP e SSH): per `git-upload-pack` su repo non caldo, con snapshot al seq di `repos.manifest_seq`:
- v0/v1: `info/refs` (HEAD, ref, `^{}`, capability uguali a quelle di `git upload-pack` della stessa versione);
- v2: risposta capability e comando `ls-refs` (con `symrefs`, `peel`, `ref-prefix`, `unborn`).
Niente `Acquire`, niente `last_access_at`. Ogni dubbio (snapshot assente o indietro, opzioni sconosciute) → percorso normale.

A3. Fetch dai segmenti: per `fetch` (v2) o POST upload-pack (v0/v1) su repo freddo, senza shallow/deepen/filter, se gli `have` del client contengono le punte di uno snapshot N della generazione corrente per ogni ref chiesto e i segmenti N+1..M sono nel manifest (al massimo 16 segmenti o 256 MiB), il server manda un pack costruito concatenando quei segmenti (nuovo header, trailer SHA-1 ricalcolato, sideband). I segmenti sono pack completi (`pack-objects` senza `--thin`), quindi la concatenazione è valida. Altrimenti si idrata come oggi.

A4. API (contract-first):
- `GET /repos/{owner}/{name}/refs-state` → `{seq, updatedAt}` con ETag;
- `POST /user/repos/refs-state` → stato di più repo in una chiamata;
- `GET /user/events` (SSE) → eventi `refs` dei repo leggibili dall'utente (canale LISTEN/NOTIFY `erepo_refs`, emesso dopo ogni aggiornamento dei ref);
- `POST /repos/{owner}/{name}/prewarm` → idratazione in background (lettore autenticato, limitata).

A5. Desktop: per i remoti di un account Ervisio usa lo stream `/user/events` (fetch del repo dopo un evento, con debounce) e ogni 15 minuti `refs-state` in blocco, salvando l'ultimo seq visto; `git fetch` solo se il seq è cambiato. Remoti non Ervisio: fetch periodico come oggi. Apertura o messa a fuoco di un repo → `prewarm`.

## Fase B — Storage

B1. Promozione del primario (`ervisio-repo storage promote <policy|all> --to <target>` e Admin > Storage):
1. controllo: il target nuovo è già replica della policy e la replica è completa (backfill esistente);
2. il cambio di primario va nell'overlay e si applica al riavvio. All'avvio, prima di servire, i manifest git vengono copiati dal vecchio primario al nuovo con controllo ETag;
3. le righe di `storage_objects` restano sul vecchio target (letto da `row.Target`) finché il job di rilocazione non verifica la copia sul nuovo primario, aggiorna la riga e libera il disco locale. Per LFS, release, Actions e registry la copia locale diventa una voce di cache, finché c'è budget;
4. il vecchio target locale resta configurato finché ha oggetti; lo StorageBox resta replica.
Cambia la regola del 2026-11-16 «il primario si sposta solo su policy vuote»: ora si sposta anche con oggetti, tramite rilocazione.

B2. Idratazione veloce: `.pack` e `.idx` scaricati in parallelo (8) in file temporanei e verificati con sha256, poi rinominati in `objects/pack` (prima il pack, poi l'idx) tramite `internal/git`. `index-pack` resta solo per idx mancanti o non validi. Poi `multi-pack-index` e `commit-graph` come oggi.

B3. Impostazioni modificabili da Admin > Storage: `storage.hot_cache.enabled`, `max_size` (300 GB su git.ervisio.app), `ttl` (14 giorni), `large_repo` (20 GB).

B4. Prewarm: pagina web di un repo freddo aperta da un utente autenticato (la pagina arriva subito da snapshot e cache, l'idratazione parte in background) e chiamata `prewarm` del Desktop. Nessun prewarm per anonimi e crawler.

B5. Documentazione en/it: procedura di migrazione e ruolo dei target.

## Fase C — Import da URL e fork

C1. Credenziali dei remoti: tabella `remote_credentials` (utente o org, provider, host, tipo `token`/`basic`/`ssh`, segreto cifrato con il sealer di ghsync). Per ssh il server genera la coppia di chiavi e mostra la pubblica da aggiungere al remoto. Le connessioni GitHub restano e compaiono nello stesso elenco.

C2. `POST /imports` (REST `/api`): `url`, `credentialId?`, `provider?` (riconosciuto da solo: github.com, gitlab.com, codeberg.org, sourceforge.net; self-hosted provando `/api/v4/version` e `/api/v1/version`), `owner`, `name`, `visibility`, `description`, `mode` (`new` | `fork` | `upstream`), `parent` (per `fork`), `link` (`none` | `mirror` | `backup` | `sync`), `include` (metadati), `lfs`. Stato in `GET /imports/{id}` e in `/repos/{owner}/{name}/import`. URL controllati contro gli indirizzi privati come in `[webhooks]`. GitHub senza connessione: git, LFS e release (le API anonime di GitHub non bastano per issue e PR).

C3. `mode: fork`: il padre deve esistere ed essere leggibile, e deve avere storia in comune (merge-base); poi rete di fork e pool come `CreateFork` (pool solo per padri pubblici).

C4. `mode: upstream`: tabella `repo_upstreams` (repo, url, provider, credenziale, sync automatico, intervallo). I ref dell'upstream sono in `refs/upstream/*`, nascosti all'advertisement. Si possono fare: Sincronizza (ff per branch), sync automatico (job River), confronto avanti/indietro, «Importa upstream» (import del padre e poi cambio del legame in fork locale).

C5. Rilevamento del padre: se l'API del provider dice che il remoto è un fork e l'URL del padre corrisponde a un repo già importato, collegato o in upstream, la risposta di anteprima (`POST /imports/preview`) lo propone.

C6. Mirror / backup / sync per qualsiasi remoto: il motore di `internal/ghsync` viene diviso in trasporto git generico + parti GitHub. La riconciliazione delle release resta solo GitHub.

C7. Web: pagina `/new/import`, «fork di …» nell'intestazione del repo, impostazioni Upstream e Collegamento remoto. i18n en/it.

C8. Compatibilità: `POST /api/v1/repos/migrate` (forma Gitea/Forgejo) e `PUT|GET|DELETE /api/v3/repos/{owner}/{repo}/import` (vecchia GitHub Source Imports), entrambi tradotti in C2.

C9. `eg repo import <url>` in `../ErvisioRepoCLI`.

C10. Desktop: «Clona» accetta un URL esterno → «Importa in ErvisioRepo e clona» (scelta dell'owner, attesa dell'import, poi clone).

## Fase D — Metadati da altri provider

D1. Interfaccia `Importer` per provider, estratta dall'import GitHub attuale: label, milestone, issue con commenti e reazioni, PR con review, commenti e `refs/pull/N/head`, release con asset, LFS. Stesse regole di oggi: numeri e date mantenuti, autori senza account locale come «originally by», niente webhook o notifiche, retry idempotente.

D2. GitLab (API v4; MR → PR, `refs/merge-requests/N/head`). D3. Gitea/Forgejo/Codeberg (API v1). D4. SourceForge (API Allura: ticket → issue, merge request → PR; i «Files» non sono release git e non si importano). D5. LFS per tutti tramite la batch API del remoto.

## Rischi e verifiche

- Advertisement dallo snapshot: deve essere identico a quello di git, capability comprese. Verifica a mano con `git ls-remote` e `git fetch` (v0, v1, v2) su un repo freddo; in dubbio si usa il percorso normale.
- Pack concatenati con oggetti duplicati tra segmenti: verificare che `index-pack` del client li accetti, altrimenti si scartano i duplicati.
- Promozione online: l'unico momento delicato è la copia dei manifest all'avvio, fatta prima di aprire le porte.
- Niente test nuovi (CLAUDE.md regola 6): build, vet, lint, typecheck, check-generate, check-i18n.
