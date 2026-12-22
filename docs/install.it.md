# Installare Ervisio Repo

Due modi supportati: pacchetto Linux nativo oppure Docker Compose. Versione inglese: [install.md](install.md).

Il primo account che registri diventa l'amministratore dell'istanza. Entrambe le installazioni partono con registrazione solo su invito, che non blocca il primo account.

## Nativa (Debian, Ubuntu, famiglia RHEL)

Requisiti: systemd, `git` e PostgreSQL 14 o successivo (locale o remoto).

```sh
curl -fsSL https://raw.githubusercontent.com/Ervisio/ErvisioRepo/main/deploy/install.sh | sudo sh
# una release specifica:  ... | sudo sh -s -- --version 1.2.3
```

Lo script riconosce distribuzione e architettura (per ora solo amd64), scarica il `.deb` o `.rpm`, verifica `SHA256SUMS` e la sua firma ed25519 (serve openssl 3) e installa. Puoi anche installare a mano un pacchetto dalla pagina delle release.

Cosa configura il pacchetto:

- Binari in `/usr/lib/ervisio-repo/versions/<versione>`, un link simbolico `current` e i link in `/usr/bin` (`ervisio-repo`, `ervisio-runner`, `erepo`).
- Utente di sistema `ervisio-repo`, dati in `/var/lib/ervisio-repo`, configurazione in `/etc/ervisio-repo/config.toml` (conservata negli aggiornamenti) e una `master.key` generata accanto. Fanne una copia: senza la chiave i segreti salvati non sono recuperabili.
- Unit protette `ervisio-repo.service` e `ervisio-runner.service` con slice cgroup dedicate. Il runner parte solo quando esiste `/etc/ervisio-repo/runner.toml`.
- Con un PostgreSQL locale attivo, vengono creati un ruolo e un database `ervisio_repo` per l'utente `ervisio-repo` (autenticazione peer).

Poi:

```sh
sudo nano /etc/ervisio-repo/config.toml        # imposta server.public_url
sudo runuser -u ervisio-repo -- ervisio-repo migrate up --config /etc/ervisio-repo/config.toml
sudo systemctl enable --now ervisio-repo
```

Apri l'URL pubblico e registrati. Rimuovere il pacchetto conserva dati, configurazione e master key.

## Docker Compose

Requisiti: Docker Engine 24+ (o Docker Desktop) con il plugin Compose.

```sh
cd deploy/docker
./setup.sh                      # Windows: setup.bat
./setup.sh --non-interactive --url https://git.example.com --admin-email me@example.com --ervisio no
```

`setup.sh` scrive `.env`, `config/config.toml` e `config/master.key`, costruisce l'immagine e avvia lo stack `ervisiorepo` (`postgres` e `app`). Rilanciarlo conserva segreti e configurazione. `--ervisio yes` abilita il socket di amministrazione usato dal plugin opzionale per Ervisio Console, condiviso in `${ERVISIO_SOCKET_DIR}` (montato in `/run/ervisio-repo`).

L'app ascolta su `127.0.0.1:3400` (web e API) e `127.0.0.1:2222` (SSH); cambia `BIND_ADDRESS`, `APP_PORT` e `SSH_PORT` in `.env`. Le reti sono due: `private` (Postgres, interna) e `ervisiorepo_edge`, a cui si unisce solo `app` (alias `ervisiorepo-app`) perché un Caddy in container lo raggiunga.

`setup.sh` chiede anche se avviare il runner Actions integrato (`--runner yes|no`, predefinito yes); vedi [Runner](#runner). Profilo opzionale:

```sh
docker compose --profile backup up -d    # sidecar per l'archiviazione dei WAL (vedi docs/backup.it.md)
```

### Aggiornamenti

**Admin > Aggiornamenti** mostra la versione in esecuzione e le release pubblicate su GitHub da allora (controllo ogni 6 ore; `updates.check = false` lo disattiva). Con Docker l'aggiornamento parte da lì:

- `setup.sh` avvia anche il servizio `updater` (`--updater yes|no`, predefinito yes, profilo `updater` in `COMPOSE_PROFILES`). È un container `docker:cli` ed è l'unico oltre al runner con il socket Docker, che sull'host equivale a root: non pubblica porte e non sta sulla rete del database. Il server non riceve mai il socket: scrive la versione richiesta in `run/updater/request.json`, verificata sulle release di GitHub.
- L'updater esegue `update.sh`: backup di `.env`, `compose.yaml`, `config/config.toml` e dump del database in `backups/<ora>/` (restano i cinque più recenti), `compose.yaml` e script della nuova release, `ERVISIO_VERSION` in `.env` (tutte le altre chiavi restano), `docker compose pull` e `up --wait`. Se un passo fallisce, `.env` e `compose.yaml` tornano com'erano e ripartono i container precedenti. `config/master.key` non viene mai toccata.
- **Aggiornamenti automatici** (interruttore nella stessa pagina): una nuova release viene installata un'ora dopo la pubblicazione; una versione che fallisce non viene ritentata per 24 ore.

Senza updater, o da terminale, lo stesso aggiornamento è un solo comando sull'host:

```sh
curl -fsSL https://raw.githubusercontent.com/Ervisio/ErvisioRepo/main/deploy/docker/update.sh | sudo sh
# opzioni: --dir /opt/ervisio-repo/deploy/docker  --version 1.2.3  --yes  --no-db-backup
```

In un checkout git `update.sh` non tocca `compose.yaml` e gli script (usa `git pull`) e cambia solo la versione dell'immagine. I pacchetti nativi si aggiornano con `install.sh` come sopra, poi `sudo systemctl restart ervisio-repo`; la pagina mostra anche questo comando. Le migrazioni girano all'avvio della nuova versione e un rollback non le annulla: per tornare indietro c'è il dump del database.

## Runner

I runner eseguono i job di Actions. Li fornisce chi gestisce l'istanza, come i runner ospitati di GitHub: i runner registrati in **Admin > Runner** formano un pool condiviso che prende i job di tutti i repository, quindi gli utenti scrivono solo `runs-on: ubuntu-latest` senza configurare nulla. I runner di organizzazione e di repository (nelle rispettive Impostazioni > Actions) sono un'aggiunta facoltativa per chi vuole macchine dedicate.

Ogni nuovo runner ha queste etichette: `ubuntu-latest`, `ubuntu-24.04`, `ubuntu-22.04`, `self-hosted`, `linux` e `x64` o `arm64`, tutte con job in container Docker dalle immagini di `deploy/runner-images` (`ghcr.io/catthehacker/ubuntu:act-*`). Le etichette aggiuntive (`--labels gpu,big`) si sommano a quelle predefinite con la stessa immagine; `nome=docker://immagine` associa un'etichetta a un'altra immagine.

**Distribuzione del carico.** I runner si collegano solo in uscita e interrogano il server in long-poll. Un job va al primo runner che lo chiede e ha tutte le etichette di `runs-on`; un runner chiede solo quando ha uno slot libero, quindi un runner occupato non trattiene i job a scapito di quelli liberi. `capacity` (job contemporanei) vale di default metà delle CPU, almeno 1; si imposta con `--capacity N` all'installazione o con `runner.capacity` nella configurazione. Più macchine con le stesse etichette si dividono la coda: un runner sul server e altri su host separati distribuiscono il carico.

### Runner integrato sul server

- **Docker Compose**: `./setup.sh` (o `./setup.sh --runner yes`) scrive `COMPOSE_PROFILES=runner` in `.env`, avvia `app`, crea un token di registrazione d'istanza con `ervisio-repo actions runner-token` dentro il container `app` e lo salva in `data/runner/registration-token` (permessi 0600). Il container `runner` (`ervisio-runner daemon`) si registra come `builtin` al primo avvio, cancella il file del token e tiene credenziale e `config.toml` generato in `data/runner`. I token scadono dopo `actions.registration_token_ttl` (1h): non esiste un segreto condiviso a lunga durata. `RUNNER_LABELS` e `RUNNER_CAPACITY` in `.env` impostano etichette aggiuntive e capacità prima del primo avvio.
- **Pacchetti nativi**: `sudo ervisio-repo actions runner-setup` registra il runner `builtin` sull'indirizzo locale del server, scrive `/etc/ervisio-repo/runner.toml` e abilita `ervisio-runner.service` (servono Docker e il gruppo `docker`). Opzioni: `--labels`, `--capacity`, `--url`, `--no-start`.

Admin > Runner mostra in alto lo stato del runner integrato. Per stampare un token di qualsiasi ambito dalla shell del server: `ervisio-repo actions runner-token --scope instance|org/<owner>|repo/<owner>/<name>`.

I container dei job clonano il repository da `public_url` del server: deve essere raggiungibile dagli host dei runner (non `localhost`).

### Aggiungere un runner su un altro server Linux

Sul nuovo server (Debian, Ubuntu, Fedora, RHEL, Rocky o Alma, amd64 o arm64) basta un comando:

```sh
curl -fsSL https://git.example.com/runner/install.sh | sudo sh
```

1. Lo script riconosce la distribuzione e, se Docker manca, installa Docker Engine dal repository ufficiale (`download.docker.com`, apt o dnf) e lo abilita. `--no-docker` salta Docker ed esegue i job sull'host (vedi Modalità host).
2. Scarica `ervisio-runner` della stessa versione del server dalla release GitHub e ne verifica lo SHA-256.
3. Stampa un codice e un link: apri `https://git.example.com/runner/approve` (dopo l'accesso) e inserisci il codice, oppure segui il link diretto `…/runner/approve?code=ABCD-EFGH`. La pagina mostra la macchina (nome host, sistema, architettura, CPU, memoria, Docker, versione del runner, IP della richiesta) e permette di cambiare nome, etichette e capacità e di scegliere l'ambito: **Istanza** (amministratori), un'organizzazione (i suoi proprietari) o un repository (i suoi amministratori). Approva o Rifiuta. Sul server non serve digitare nulla: lo script attende anche senza terminale e il codice scade dopo 15 minuti.
4. All'approvazione lo script riceve un token di registrazione monouso (mai un token utente), registra il runner, scrive `/etc/ervisio-runner/config.toml` (capacità predefinita metà delle CPU, almeno 1; etichette `ubuntu-latest`, `ubuntu-24.04`, `ubuntu-22.04`, `self-hosted`, `linux`, l'architettura), crea l'utente di sistema `ervisio-runner` nel gruppo `docker` e abilita `ervisio-runner.service`.
5. Installa `ervisio-runner-prune.timer` (giornaliero, con ritardo casuale fino a 1h, recupera le esecuzioni perse): rimuove container, reti e cache di build Docker inutilizzati da 7 giorni, i volumi anonimi inutilizzati, le immagini scaricate o costruite da più di 7 giorni, cache e workspace del runner non toccati da 14 giorni. Quando la directory dati di Docker ha meno del 15% libero rimuove anche le immagini più recenti. Tre tipi di immagini restano sempre: quelle dei container esistenti, quelle che il runner costruisce sulla macchina e quelle elencate in `/var/lib/ervisio-runner/keep-images`, dove il runner scrive le immagini delle sue etichette e quelle usate da un job negli ultimi 7 giorni. Log: `journalctl -u ervisio-runner-prune`. Non viene installato con `--no-docker`.
6. Stampa un riepilogo: nome, etichette, capacità, `systemctl status ervisio-runner` e il comando di disinstallazione.

Le opzioni vanno dopo `sh -s --`: `--name`, `--labels gpu,big`, `--capacity N`, `--no-docker`, `--version X.Y.Z`, `--token errt_…` (salta l'approvazione, per l'automazione), `--url` (predefinito: il server che ha servito lo script), `--yes`. Rieseguito su una macchina già installata, lo script chiede se registrare di nuovo; senza terminale (o con `--upgrade`) sostituisce solo il binario; `--reconfigure` registra di nuovo.

I codici sono limitati per IP (20 all'ora), i codici sbagliati nella pagina di approvazione rallentano i tentativi; approvazioni e rifiuti finiscono nel registro di audit.

### Altre piattaforme e installazioni non interattive

**Nuovo runner** in Admin > Runner (o nelle impostazioni Actions di organizzazione/repository) mostra il comando sopra. Sotto **Avanzate / non interattivo** crea un token di registrazione (valido 1h) e mostra i comandi con token:

- **Linux** (systemd): `curl -fsSL https://git.example.com/runner/install.sh | sudo sh -s -- --token errt_…`. Senza `sudo` installa in `~/.local/bin` con un'unità systemd utente (`loginctl enable-linger` la tiene attiva dopo il logout) e non installa Docker.
- **macOS** (launchd): `curl -fsSL https://git.example.com/runner/install.sh | sh` (approvazione col codice) oppure con `-s -- --token errt_…`; installa `~/.local/bin/ervisio-runner` e il LaunchAgent `dev.ervisio.runner` (log in `~/Library/Application Support/ervisio-runner/logs`). I job richiedono Docker Desktop avviato.
- **Windows**: in PowerShell come amministratore, `irm https://git.example.com/runner/install.ps1 | iex` (approvazione col codice) oppure `& ([scriptblock]::Create((irm https://git.example.com/runner/install.ps1))) -Token errt_…` installa `%ProgramFiles%\ErvisioRunner\ervisio-runner.exe`, tiene configurazione e stato in `%ProgramData%\ervisio-runner` (solo SYSTEM e Administrators) e registra l'attività pianificata `ErvisioRunner` (all'avvio, come SYSTEM, riavviata in caso di errore). Docker Desktop con container Linux non viene installato automaticamente.
- **Docker**: un comando `docker run … --entrypoint ervisio-runner ghcr.io/ervisio/ervisio-repo:<versione> daemon …`; il runner si registra da `ERVISIO_RUNNER_URL`/`ERVISIO_RUNNER_TOKEN` (anche `_NAME`, `_LABELS`, `_CAPACITY`) e tiene lo stato nel volume `ervisio-runner`.

Gli script sono serviti su `/runner/install.sh` e `/runner/install.ps1` con URL e versione del server già inseriti, e scaricano `ervisio-runner_<ver>_<os>_<arch>.tar.gz` (`.zip` su Windows) verificato con `ervisio-runner_<ver>_checksums.txt`.

**Aggiornamenti.** I runner dell'istanza seguono da soli la versione del server (`actions.runner_auto_update`, attivo di default, in Admin > Impostazioni > Actions): il server lo chiede a un runner libero alla volta, e al successivo solo quando il precedente è tornato con la nuova versione, così una release che non parte si ferma alla prima macchina. Un runner che non torna mostra **Non è tornato dopo l'aggiornamento** e trattiene gli altri. Restano fuori i runner con la versione bloccata (⋯ > **Mantieni questa versione**), una versione già fallita su quel runner e i runner Windows, che aggiorni dal menu ⋯. I runner precedenti alla 1.16 non sanno aggiornarsi: mostrano **Da aggiornare a mano**, con il comando da eseguire una volta sulla macchina nella riga espansa (`install.sh --upgrade`, o di nuovo `install.ps1` su Windows). L'aggiornamento conserva la configurazione: con `cpus = "2"` e `memory = "4g"`, i valori predefiniti prima della 1.34, l'installer ricorda che `"auto"` dà al job tutta la macchina. I runner in container seguono la loro immagine.

**Stato, pausa e carico.** Gli elenchi dei runner mostrano stato (online, inattivo, occupato, in pausa, offline), job in esecuzione / capacità (comunicata dal runner), etichette, versione e ultimo contatto. **Pausa** lascia finire i job in corso senza prenderne di nuovi (per la manutenzione); **Riprendi** lo riattiva. La capacità si imposta all'installazione (`--capacity`) o in `runner.capacity` della configurazione (riavvia il servizio).

**Etichette dell'amministratore ed etichette automatiche.** Oltre alle etichette che il runner dichiara, un job viene confrontato con altri due insiemi. **Etichette personalizzate**: Admin > Runner > ⋯ > **Modifica etichette** (o `PUT /admin/actions/runners/{id}/labels`) assegna nomi come `emulator` o `opengl` a un runner dell'istanza; restano dopo i riavvii e non richiedono nulla sulla macchina. **Etichette automatiche**, dall'ultimo rapporto sulle risorse del runner: `size-small` (2 CPU, 3 GiB), `size-medium` (4, 7 GiB), `size-large` (8, 15 GiB), `size-xlarge` (16, 30 GiB), ognuna di quelle che la macchina raggiunge (una macchina large ha small, medium e large, quindi `size-medium` vuol dire «almeno medium»); `gpu` quando ha una GPU; `kvm` quando i container dei job ricevono `/dev/kvm`. Un job con `runs-on: [emulator]` o `runs-on: [linux, size-large]` aspetta un runner che le abbia tutte. Un job abbinato solo tramite queste etichette gira sulla prima etichetta Docker del runner, oppure sull'host se il runner ha solo etichette host.

**Container dei job.** Hanno un limite di 65536 file aperti (`container.nofile`, come sui runner ospitati da GitHub) e ricevono `/dev/kvm` quando la macchina lo ha e Docker è locale (`container.kvm`). Le VPS cloud di solito non hanno KVM (nessun `vmx`/`svm` in `/proc/cpuinfo`): gli emulatori Android richiedono un server dedicato, un'istanza metal o una macchina Windows con Windows Hypervisor Platform. `container.memory` (predefinito `4g`) è un limite rigido: aumentalo per Android (Gradle) e per build Rust grandi.

**Modalità host.** `--no-docker` (o `--host`; `-HostMode` su Windows) esegue i job direttamente sulla macchina come utente del runner, con etichette `self-hosted`, sistema operativo e architettura: nessun isolamento, usala solo per repository fidati.

**Sicurezza.** L'utente `ervisio-runner` è nel gruppo `docker`, il che equivale a essere root su quell'host: usa macchine dedicate. Le pull request da fork di collaboratori esterni attendono approvazione e non ricevono mai segreti.

**Disinstallazione.** `curl -fsSL https://git.example.com/runner/install.sh | sudo sh -s -- --uninstall` ferma e rimuove servizio, timer di pulizia, utente, binario, configurazione, stato e cache di build, e toglie il runner dal server (`ervisio-runner deregister`); se il server non è raggiungibile, eliminalo in Admin > Runner. `-Uninstall` su Windows; `docker rm -f ervisio-runner` per Docker (poi eliminalo dall'interfaccia).

### Cache di build sui runner

Ogni runner tiene sul proprio disco ciò che i job di un repository scaricano e compilano, così il job successivo rifà solo ciò che è cambiato. È attiva per tutti i repository e i workflow non vanno toccati. Serve un runner dalla 1.38.

- **Cosa conserva.** Le cache di Cargo (registro e Git), npm, Yarn, Bun, Go (moduli e pacchetti compilati), pip, uv, Gradle, ccache, sccache e cargo-xwin, dove le mettono questi strumenti: le cartelle abituali nella home, o dove dice una variabile dell'immagine, del workflow o del job. Nel workspace, la cartella `target` di Rust, ovunque sia, più le cartelle indicate nelle impostazioni. Non il repository di Maven, perché `mvn install` ci mette il progetto stesso. pnpm ci guadagna solo se una variabile come `npm_config_store_dir` mette il suo archivio in una cartella fuori dal workspace: da solo lo mette accanto al progetto, dove il checkout successivo lo toglie.
- **Modalità host.** Senza container gli strumenti continuano a usare la home dell'utente del runner, come prima; il runner aggiunge le cartelle di build, che prima si perdevano con il workspace.
- **Stesso risultato di una build pulita.** Di `target` si conservano solo i crate di terze parti: il codice del repository viene sempre ricompilato, qualunque data abbiano i suoi file, e binari e installer di una build precedente non ricompaiono. I test di Go vengono rieseguiti in ogni job. Le cartelle che indichi tu tornano esattamente com'erano: indica solo quelle di strumenti che controllano cosa non è aggiornato. `actions/checkout` non le svuota, nemmeno se viene eseguito due volte.
- **Chi condivide cosa.** Una cache appartiene a un solo repository. Ogni branch ha la propria e parte da quella del branch predefinito. Una pull request parte dal suo branch base e salva solo per sé. Le pull request dai fork leggono soltanto, e se il repository non è pubblico non ricevono niente. I run avviati da commenti, issue o `pull_request_target` leggono soltanto. I tag ne condividono una; quelli con una regola sui tag ne hanno una separata.
- **Quando si salva.** Solo quando un job finisce da sé e riesce (o fallisce dopo essere partito senza cache). Un job annullato o interrotto non salva niente. I job dello stesso repository in corso insieme non vedono i file l'uno dell'altro; se due costruiscono la stessa cartella vale quella di chi finisce per ultimo.
- **Impostazioni.** Impostazioni del repository > Actions > **Cache di build**: attiva o no, da 1 a 7 giorni dall'ultimo uso (7 se non cambi niente), altre cartelle. Solo lo staff dell'istanza, oggi i suoi amministratori, può tenerla più a lungo o senza limite di tempo.
- **Vederla e svuotarla.** Actions > **Cache** elenca ciò che ogni runner conserva, con dimensione e ultimo uso; chi mantiene il repository elimina una voce o tutto, e i runner offline lo fanno quando tornano. In cima a ogni job c'è scritto da quale run è partito, o perché è partito senza.
- **Spazio.** Al massimo `actions.build_cache_repo_size` (20 GiB) per repository su ogni runner e `actions.build_cache_runner_size` per tutti insieme (0: un quarto del disco); si elimina prima ciò che non si usa da più tempo. Quando resta libero meno di un decimo del disco (al massimo 10 GiB) il runner elimina altro. Ciò che un job sta usando non si tocca mai. Admin > Runner mostra lo spazio usato. `actions.build_cache = false` la disattiva dappertutto e la elimina.
- **Sulla macchina.** `[build_cache]` nella configurazione del runner ha `enabled` e `max_size` (per esempio `"50g"`). I job nei container usano il volume Docker `ervisio-runner-cache-<id>` e un piccolo container di servizio con lo stesso nome, senza rete. Servono Docker sulla stessa macchina Linux con i dati su un disco locale (ext4, XFS, Btrfs) e container i cui programmi girano come root; il runner lo prova una volta all'avvio, e dove non funziona il job prosegue senza e spiega perché. Le cartelle delle cache degli strumenti sono montate, quindi uno step non può eliminarle o spostarle. Un job i cui step lo fanno, oppure creano una di queste cartelle o controllano se esiste (`rm -rf ~/.npm`, `mkdir ~/.cargo`), gira senza la cache di quello strumento, e lo dice all'inizio. Se invece lo fa uno script del repository il runner non può saperlo: quello step fallisce una volta con "Device or resource busy" e da lì in poi il job non riceve più cartelle montate, finché non svuoti la cache di build. `rm -rf ~/.npm/*` funziona sempre. Dopo un aggiornamento dell'immagine dei job la cache riparte da zero.

`actions/cache` funziona come prima e mantiene i suoi limiti (`actions.cache_max_repo_size`, `actions.cache_ttl`): è condivisa da tutti i runner, quindi aiuta ancora il primo job su una macchina nuova. Un runner libero che ha già la cache di un repository riceve per primo i suoi job; gli altri lo aspettano al massimo 3 secondi.

### Run, log e nuovi tentativi

- **Perché un job aspetta.** Lo dice la pagina del run: nessun runner con le sue etichette (e quale manca), tutti i runner occupati con il posto in coda, runner offline, un gruppo di concorrenza o `max-parallel` con il link al job che lo occupa, oppure un'approvazione. I job finiti mostrano quanto hanno aspettato.
- **File di workflow non valido.** Un push con un file di workflow illeggibile (un errore al suo interno, testo non UTF-8, oltre 512 KiB) crea un run fallito con il messaggio e, quando si conosce, il link alla riga. Gli altri workflow del push partono normalmente.
- **Rieseguire.** **Riesegui i job falliti** e **Riesegui il job** ripetono solo quei job e quelli che ne dipendono; gli altri restano, con output, artefatti e log. Ogni tentativo si può rileggere dal menu dei tentativi. Un ambiente va approvato di nuovo.
- **Macchina persa.** Un job il cui runner scompare, o che il runner non riesce ad avviare (Docker fermo, immagine non scaricabile), torna in coda una volta, su un altro runner se c'è. I job con un ambiente, o con `contents: write` o `packages: write`, non vengono mai ripetuti da soli: falliscono e decidi tu. Dopo un riavvio del server i runner hanno il tempo di tornare (il doppio di `actions.runner_offline_after`).
- **Riepiloghi dei job.** Ciò che i passaggi scrivono in `GITHUB_STEP_SUMMARY` (al massimo 1 MiB per passaggio e 8 MiB per job) compare nella pagina del run, accanto agli artefatti. Serve un runner dalla 1.37.
- **Per quanto restano i risultati.** Artefatti dei run non legati a una release: `actions.unreleased_retention` (24 h). Log e riepiloghi dei job di quei run: `actions.log_retention` (90 giorni, 0 li conserva). I run legati a una release (avviati da essa, su un tag o sul suo commit) conservano i log, e gli artefatti per `actions.artifact_retention`. Sono tutte in Admin > Impostazioni > Actions; le modifiche valgono dopo un riavvio.

### Runner on demand (macchine spente quando sono inattive)

Una macchina costosa (per esempio un'istanza EC2) può restare spenta e accendersi solo quando un job ne ha bisogno.

1. Prepara qualcosa che accenda la macchina con una chiamata HTTPS protetta da token, per esempio una Lambda AWS con Function URL che chiama `ec2:StartInstances` e controlla un header come `x-token`.
2. Installa il runner sulla macchina con `--idle-shutdown 15m`: dopo 15 minuti senza job smette di prendere lavoro, lascia finire i job in corso e spegne la macchina (lo spegnimento lo fa un'unità root, `ervisio-runner-poweroff.path`; l'utente del runner resta senza privilegi). `--idle-shutdown 0` lo disattiva.
3. In Admin > Runner apri il menu ⋯ del runner, **Avvio on demand…**: URL di avvio, header del token (`x-token`; vuoto invia `Authorization: Bearer`), token (salvato cifrato con la master key) e intervallo minimo (predefinito 180 s).

Quando il runner è offline (nessun contatto da 75 s) e un job in coda corrisponde alle sue etichette, il server fa una POST all'URL di avvio, al massimo una volta per intervallo; se un runner online potrebbe prendere il job, aspetta prima 90 s. Una chiamata rifiutata (4xx come 401/403, per esempio fasce orarie bloccate) si riprova dopo 10 minuti, gli altri errori (409 mentre la macchina si sta ancora spegnendo, rete, 5xx) dopo un minuto. **Avvia ora** nello stesso menu chiama subito l'URL. La riga del runner mostra il chip **On demand** e l'esito dell'ultima chiamata. Solo i runner d'istanza possono essere on demand.

**Cross-compilazione per Windows e macOS.** Docker su Linux esegue solo container Linux. `deploy/runner-images/cross/Dockerfile` aggiunge all'immagine dei job mingw-w64, zig, clang, NSIS, osslsigncode e wine: costruiscila sulla macchina del runner (`docker build -t ervisio/runner-cross:24.04 deploy/runner-images/cross`) e aggiungi un'etichetta come `"highpriority-cross=docker://ervisio/runner-cross:24.04"` a `runner.labels`. Produce binari Windows e macOS, ma non può firmare o notarizzare per Apple né provare sui sistemi veri.

### AWS CodeBuild come riserva di runner

AWS CodeBuild può prendere i job quando i runner self-hosted sono occupati o spenti, oppure quando un job ha bisogno di una macchina grande. Per ogni job di questo tipo il server avvia un build CodeBuild: il build scarica `ervisio-runner` della versione del server dalla release GitHub, registra un runner effimero che può prendere solo quel job, lo esegue e termina. CodeBuild si paga a minuti di build.

**Su AWS** (stessa regione delle altre risorse AWS, per esempio `eu-west-3`):

1. CodeBuild › **Crea progetto**: nome `ervisio-runner`; tipo di progetto **Progetto predefinito** (non "Runner project", che è per GitHub/GitLab); provider di origine **Nessuna origine**; ambiente: on demand, immagine gestita, EC2, **Ubuntu**, runtime Standard, immagine `aws/codebuild/standard:7.0` (o 8.0), architettura x86_64, dimensione qualsiasi (il server la sceglie per ogni job); spunta **Privilegiato** (Docker); nuovo ruolo di servizio; buildspec **Inserisci comandi di build** con un segnaposto come `echo ervisio` (il server manda il suo a ogni avvio); nessun artefatto; log CloudWatch attivi.
2. IAM › **Crea utente** `ervisio-codebuild` senza accesso alla console, con questa policy inline (il tuo account id):
   ```json
   {"Version": "2012-10-17", "Statement": [{"Effect": "Allow",
     "Action": ["codebuild:StartBuild", "codebuild:StopBuild", "codebuild:BatchGetBuilds", "codebuild:BatchGetProjects"],
     "Resource": "arn:aws:codebuild:eu-west-3:<ACCOUNT_ID>:project/ervisio-runner"}]}
   ```
   Poi **Credenziali di sicurezza › Crea chiave di accesso** (applicazione in esecuzione fuori da AWS) e copia le due chiavi.

**In Ervisio**, Admin > Runner > **AWS CodeBuild › Configura…**: regione, progetto, access key id, secret access key (salvata cifrata con la master key, quindi serve `security.master_key_file`), dimensioni ammesse e dimensione predefinita, overflow (attivo di default: un job in coda da 120 s con tutte le etichette `runs-on` tra `ubuntu-latest, ubuntu-24.04, ubuntu-22.04, self-hosted, linux, x64`), numero massimo di build in parallelo (predefinito 4). **Prova la connessione** legge il progetto con la chiave salvata; poi attivalo.

**Scegliere CodeBuild in un workflow.** `runs-on: codebuild` usa la dimensione predefinita; `runs-on: codebuild-large` (oppure `small`, `medium`, `xlarge`, `2xlarge`, se ammesse) chiede quella dimensione e parte subito, senza l'attesa dell'overflow. Le dimensioni sono i compute type CodeBuild `BUILD_GENERAL1_*`: small 2 vCPU / 3 GB, medium 4 / 7 GB, large 8 / 15 GB, xlarge 36 / 72 GB, 2xlarge 72 / 144 GB (la disponibilità dipende dalla regione).

Come funziona:

- I job girano nelle stesse immagini Docker degli altri runner (`ubuntu-latest` → `catthehacker/ubuntu:act-24.04`), scaricate a ogni build. La **modalità host** li esegue invece direttamente nel container CodeBuild: parte prima, ma gli strumenti sono quelli dell'immagine CodeBuild.
- Se un runner self-hosted prende il job prima, o il job viene annullato, il server ferma il build. Un build che fallisce prima di prendere il job viene riprovato una volta; dopo due errori il job resta in coda per i runner self-hosted. Dopo un errore AWS non parte nessun nuovo build per 5 minuti (1 minuto se AWS rallenta le richieste).
- Il timeout del build è quello del job più 20 minuti; un build può aspettare fino a 30 minuti nella coda di CodeBuild (gli account AWS nuovi permettono pochi build in parallelo: aumenta la quota se i build restano in coda).
- Il token di registrazione viaggia come variabile d'ambiente in chiaro del build: chi può leggere il build su AWS lo vede, ma funziona una volta sola e scade entro un'ora. La credenziale del runner e il token del job non escono dal build.
- I build hanno bisogno dei pacchetti del runner nella release GitHub della versione del server (`ervisio-runner_<versione>_linux_amd64.tar.gz`); un server di sviluppo deve impostare **Versione del runner** su una rilasciata.
- Gli ultimi build sono elencati sotto la sezione, con il link alla console AWS. Solo gli admin dell'istanza possono configurarla.

## Pubblicare dietro Caddy

```sh
sudo ervisio-repo caddy setup --host git.example.com
ervisio-repo caddy status
ervisio-repo caddy remove
```

`caddy` cerca un Caddy installato come servizio di sistema o in esecuzione in un container Docker, scrive un blocco gestito (`ervisio-repo.caddy` accanto al Caddyfile, importato da questo) con upload grandi, nessun timeout sugli stream Git e compressione che salta i tipi di contenuto Git, lo valida e ricarica Caddy. Se validazione o ricarica falliscono, ripristina la configurazione precedente. Opzioni utili:

- `--dry-run`: mostra la modifica senza scrivere.
- `--instance system|<container>`: sceglie quando girano più istanze Caddy.
- `--config` (predefinito `/etc/ervisio-repo/config.toml`): la configurazione del server, dove il comando aggiunge Caddy a `server.trusted_proxies` (vedi sotto). Se il file non c'è, stampa la riga da aggiungere.
- `--upstream` (predefinito `127.0.0.1:3400`), `--container-upstream` (predefinito `ervisiorepo-app:3400`), `--network` (predefinito `ervisiorepo_edge`): come Caddy raggiunge il server. Un Caddy in container viene collegato da solo alla rete edge.

Se non trova un Caddy utilizzabile, il comando stampa lo snippet da incollare a mano. Poi imposta `server.public_url` sul nuovo indirizzo `https://` e riavvia il servizio.

### Proxy fidati

Dietro un reverse proxy il server vede l'indirizzo del proxy e non quello del visitatore, a meno che non se ne fidi: `server.trusted_proxies` elenca le reti di cui vale l'header `X-Forwarded-For`. Senza, tutti i visitatori condividono un solo indirizzo e quindi i limiti di accesso: gli errori di una persona rallentano tutti.

- `setup.sh` lo scrive per lo stack Docker finché `BIND_ADDRESS` è un indirizzo di loopback (il valore predefinito). Un `config.toml` esistente senza questa impostazione la riceve quando esegui di nuovo `./setup.sh`.
- Le nuove installazioni deb e rpm si fidano di un proxy sulla stessa macchina; nelle altre `ervisio-repo caddy setup` aggiunge Caddy.
- Se `BIND_ADDRESS` è un altro indirizzo, elenca solo quello del tuo proxy: un client in una rete fidata può farsi passare per qualcun altro.

Se un proxy su un indirizzo privato inoltra i visitatori e non è fidato, ogni pagina di amministrazione mostra un avviso con un pulsante che lo aggiunge. Poi riavvia il server.

## Protezione dell'accesso

Dopo alcune password sbagliate il sito chiede una prova al browser: un breve calcolo che fa da solo mentre la persona scrive, circa un secondo su un computer all'inizio, fino a 3-4 secondi dopo molti errori (circa 25 su un telefono lento). Nessuno deve risolvere niente né aspettare. Con una passkey la prova non serve.

La prova rende costoso indovinare; a fermare chi ci prova è un limite ai tentativi che passano con una prova: 25 per un account da uno stesso indirizzo con le impostazioni predefinite, e svaniscono piano (la metà in 12 ore). Oltre quel limite, e per chi non può dare una prova (Git via HTTPS e SSH, i programmi che usano l'API REST, i browser senza Web Worker), i tentativi successivi aspettano, sempre di più fino a un massimo.

**Admin > Autenticazione** ha scelte pronte (Morbida, Equilibrata, Severa, Personalizzata, Spenta), spiega a parole cosa fanno e le applica, come ogni impostazione di quella pagina, appena salvi. Quella predefinita, Equilibrata, permette 5 errori; le sue attese partono da 1 secondo e raddoppiano fino a 2 minuti. **Dopo troppi errori, sul sito** sceglie tra la prova e le attese per tutti.

Tentativi al giorno che passano, misurati sui contatori veri con un attaccante che risolve subito ogni prova. "Prima" è con le sole attese, come nella 1.37:

| | Un account, un indirizzo | Molti account, un indirizzo | Un account, migliaia di indirizzi |
|---|---|---|---|
| Morbida | 7.006 prima, 7.011 ora | 25.989 prima, 25.997 ora | 100.026 prima, 100.026 ora |
| Equilibrata | 1.394 prima, 1.397 ora | 3.136 prima, 3.140 ora | 12.865 prima, 12.868 ora |
| Severa | 168 prima, 170 ora | 270 prima, 273 ora | 911 prima, 913 ora |

Il primo giorno i tentativi con la prova ne aggiungono qualche decina, al massimo il 12% (Severa, molti account da un indirizzo: 319 invece di 286).

- Gli errori si contano per account e indirizzo, quindi un estraneo che continua a provare il tuo nome non ti tiene fuori dal tuo indirizzo; per account da ovunque, con un limite molto più alto; e per indirizzo. Gli indirizzi IPv6 contano per rete /64.
- Sito, Git via HTTPS (Git LFS compreso) e Git via SSH hanno conteggi separati. Un token, un token di job, una chiave SSH o una passkey validi non aspettano mai, qualunque cosa sia successa dallo stesso indirizzo. Lo stesso token morto riprovato da un programma conta una volta per finestra.
- Gli errori svaniscono con il tempo e un accesso corretto abbassa il conteggio dell'indirizzo.
- I codici a due fattori hanno un limite a parte, qualunque sia la scelta, anche con la protezione spenta: al massimo 5 codici sbagliati, poi attese fino a 15 minuti.

**In attesa adesso**, nella stessa pagina, elenca gli account e gli indirizzi oltre i tentativi liberi con l'ultimo errore (l'inizio di un token, l'impronta di una chiave SSH, il programma) e il pulsante **Sblocca**. Blocchi e sblocchi sono nel registro di audit. Un riavvio toglie tutti i blocchi.

In `config.toml`, sotto `[auth]`: `login_protection`, `login_challenge` (`"proof"` o `"wait"`), `login_free_failures_account`, `login_free_failures_account_all`, `login_free_failures_ip`, `login_backoff_base`, `login_backoff_max`.

## Sessioni, dispositivi fidati e conferme

Tutto questo si trova in **Admin > Autenticazione** e, in `config.toml`, sotto `[auth]`.

- **Resta connesso** è una scelta nella pagina di accesso, anche con una passkey o un provider esterno. Se è attiva, la sessione dura finché viene usata almeno una volta ogni 30 giorni (`session_idle_timeout`), fino a 90 giorni (`session_max_age`): un browser usato ogni giorno chiede la password quattro volte l'anno, uno dimenticato da qualche parte si chiude da solo in un mese. Se è spenta, finisce quando si chiude il browser, dopo 2 ore senza uso (`session_temporary_timeout`) e comunque dopo 24 ore, perché alcuni browser riaprono le vecchie schede. Le sessioni aperte prima della 1.38 valgono come "attiva". Un'istanza che ha impostato i propri valori li mantiene.
- **Dispositivi fidati.** Al passaggio del secondo fattore ognuno può scegliere di non ricevere più la richiesta del codice su quel dispositivo per 30 giorni (`trusted_device_ttl`, `"0"` lo disattiva subito per tutti). La password viene sempre chiesta. Il dispositivo è riconosciuto da un cookie tutto suo; cambiare o reimpostare la password, o qualsiasi modifica ai secondi fattori, li dimentica tutti. **Impostazioni > Sessioni** li elenca insieme alle sessioni aperte, e un amministratore può dimenticare quelli di un utente in **Admin > Utenti**.
- **Le modifiche delicate** chiedono di nuovo chi sei con la password, una passkey o un codice: token di accesso, chiavi SSH e GPG, indirizzi email, password, secondi fattori e account collegati; eliminare o trasferire un repository, eliminare un'organizzazione, nominare o invitare un proprietario; rendere interno o pubblico un repository; creare, modificare e installare app, e autorizzare programmi che possono scrivere; le connessioni AI con azioni distruttive o accesso Git; una cache di build conservata più di 7 giorni; impostazioni di amministrazione, utenti, storage e aggiornamenti; registrazione dei runner. Una risposta, o l'accesso stesso, vale 15 minuti (`confirm_ttl`, da `"1m"` a `"24h"`). Riguarda solo il browser: token di accesso, riga di comando, connessioni AI e app funzionano come prima.
- **Token di accesso in scadenza.** Il proprietario viene avvisato 7 giorni e 1 giorno prima, nelle notifiche del sito e per email se l'istanza la invia (e se la persona riceve le notifiche per email). **Rinnova**, lì e in **Impostazioni > Token**, ridà allo stesso token la durata che aveva: non c'è niente da cambiare dove è in uso. Un token scaduto non si può rinnovare.

Gli script che accedono con il cookie di sessione invece che con un token di accesso ricevono `403` con il codice `confirmation_required` su queste operazioni, se sono passati più di 15 minuti dall'accesso: `POST /api/v1/user/confirmation` con la password conferma la sessione.

## Recuperare un account

Senza email nessuno riceve i link di reset. Un amministratore può aprire l'utente in **Admin > Utenti** e creare un **link per reimpostare la password** da consegnare come preferisce (funziona una volta, per il tempo impostato in `auth.reset_token_ttl`), oppure segnare l'indirizzo email come verificato.

Se nessun amministratore riesce ad accedere, usa la riga di comando sul server, con un utente che può leggere la configurazione:

```sh
ervisio-repo user reset-password <login>                    # stampa un link monouso
ervisio-repo user reset-password <login> --password-stdin   # imposta la password letta dallo standard input
ervisio-repo user unlock <login>                            # oppure --address <ip>, o --all
ervisio-repo user reset-2fa <login>                         # toglie app di autenticazione, passkey e codici di recupero
ervisio-repo user make-admin <login>
ervisio-repo user verify-email <login> [--email <indirizzo>]
```

Installazione nativa: `sudo runuser -u ervisio-repo -- ervisio-repo user ...`. Docker: `docker compose exec app ervisio-repo user ...`. Un server in esecuzione applica la modifica subito; ognuna è nel registro di audit.

## Storage esterno dall'admin web

Oltre a `[[storage.target]]` in `config.toml`, un amministratore dell'istanza può aggiungere destinazioni S3 compatibili e SFTP in **Admin > Storage** e cambiare dove viene salvato ogni tipo di dati (`git`, `lfs`, `actions`, ...).

- **Credenziali.** Chiave di accesso e chiave segreta S3, chiave privata SFTP (con passphrase facoltativa) o password, e righe degli host noti si scrivono nel modulo e vengono cifrate nel database con la chiave master (`security.master_key_file`). Non vengono mai mostrate di nuovo: la pagina dice solo se ognuna è salvata, e un campo vuoto mantiene il valore salvato. Senza chiave master le credenziali non si possono salvare. Non perdere la chiave: senza di essa le credenziali salvate non sono leggibili. Una destinazione SFTP accede con una chiave privata o con una password (**Metodo di accesso**); salvarne una sostituisce l'altra.
- **Prova la connessione** funziona sul modulo prima di salvare, con lo stesso giro di scrittura, lettura, elenco e cancellazione di `ervisio-repo storage test`.
- **Policy.** Repliche e cache si possono cambiare in qualsiasi momento. La primaria si cambia liberamente solo finché la policy non contiene oggetti; quando ne contiene, si promuove una delle sue repliche (vedi [Spostare la primaria su una destinazione remota](#spostare-la-primaria-su-una-destinazione-remota)). Una cache deve essere una destinazione locale.
- **Riavvio.** Le modifiche si applicano al prossimo avvio del server; la pagina lo ricorda fino ad allora.
- **Limiti.** Le destinazioni di `config.toml` sono in sola lettura qui e i loro nomi non si possono riusare. Nome, tipo e cifratura di una destinazione non si cambiano dopo la creazione. Una destinazione non si elimina finché una policy la usa o ci sono oggetti salvati su di essa. Finché ci sono oggetti, la posizione (endpoint, regione, bucket, prefisso, host, porta, utente, radice) è bloccata; si possono sostituire solo le credenziali. Se cambiano endpoint o host, credenziali e host noti vanno inseriti di nuovo. Qui non si possono creare destinazioni `local` né WebDAV. Le connessioni dal server alle destinazioni rifiutano indirizzi link-local, metadati cloud (`169.254.0.0/16`, `fd00:ec2::/32`), non specificati e multicast; gli indirizzi privati sono permessi. `ervisio-repo storage test` conosce solo le destinazioni del file.
- **Repliche aggiunte dopo.** Una nuova replica riceve i nuovi oggetti. Quelli salvati prima vengono copiati solo quando la verifica periodica li trova mancanti, quindi la copia completa dei dati vecchi è lenta. Una destinazione tolta da una policy viene semplicemente ignorata; i suoi oggetti restano dove sono.
- **Se all'avvio la configurazione salvata non si può applicare** (per esempio è cambiata la chiave master), il server scrive un avviso e parte con il solo `config.toml`, a meno che sposti una primaria: in quel caso rifiuta di partire, perché gli oggetti diventerebbero introvabili.
- **Stato.** Se la configurazione salvata non è stata applicata, Admin > Storage ne mostra il motivo. Una destinazione eliminata mentre è in uso resta in elenco come "Rimossa dopo il riavvio".

### Cache calda

Lo storage è infrastruttura dell'istanza e lo gestiscono solo gli admin. Quando un tipo di dato tiene i suoi dati su una destinazione remota (S3, SFTP o WebDAV), il server tiene in automatico sul disco locale ciò che è in uso, senza una cache da configurare per ogni tipo:

- **Cosa resta in locale.** Tutto ciò che è stato letto o scritto di recente. I repository Git vengono copiati sul disco locale al primo accesso (fetch, clone, push, navigazione dalla UI web) e restano lì finché vengono usati. Oggetti LFS, asset delle release, blob del registry e artifact e cache di Actions vengono copiati sul disco locale quando sono scritti o letti la prima volta. Le scritture vengono confermate solo quando sono al sicuro sul primario remoto (e, per git con `durability = "sync"`, nel suo journal remoto): la copia locale non è mai l'unica.
- **Quando passa sul remoto.** Dopo un periodo senza letture né scritture la copia locale viene rimossa e il dato torna a essere servito dallo storage remoto, per poi essere ricopiato al prossimo accesso. Valori predefiniti: 14 giorni per i repository (riportare in locale un repository freddo costa il suo download completo), 7 giorni per oggetti LFS, asset delle release e blob del registry, 3 giorni per i dati di Actions (gli artifact si scaricano subito dopo il run, le cache vengono rilette da ogni run che le usa). L'ultimo uso viene registrato al massimo una volta al minuto per repository o oggetto, quindi le letture non costano scritture in più.
- **Budget del disco.** Con un `budget` sulla destinazione locale, circa il 35% è riservato ai file in cache (LFS 15%, registry 10%, release 5%, Actions 5%, solo per i tipi di dato che usano la cache calda) e il resto ai repository. Oltre `high_watermark` (predefinito 90%) i dati meno usati passano sul remoto fino a `low_watermark` (predefinito 75%). I repository fissati non si spostano mai.
- **Impostazione.** **Admin > Storage > Cache calda** la attiva o disattiva (predefinito: attiva) e imposta un solo "sposta sul remoto dopo N giorni di inattività" per tutti i tipi di dato (vuoto: i valori predefiniti sopra). Un tipo di dato può usare un valore suo, o spegnere la sua cache, dalla finestra della sua policy (**Cache**: Automatica, Nessuna cache o una destinazione locale). Lo stesso in `config.toml`: `[storage.hot_cache] enabled = true`, `ttl = "10d"`; per tipo di dato `cache = "none"` o `cache_ttl = "30d"` in `[storage.policy.<tipo>]`. Le modifiche valgono dal prossimo riavvio.
- **Visibilità.** La scheda Cache calda mostra separatamente la dimensione Git di tutti i repository, quella dei soli repository caldi e lo spazio usato dai file in cache. La dimensione Git conta i pack del journal corrente (o gli oggetti Git raggiungibili in assenza del journal), escludendo repliche, file Git LFS e altri allegati. Non corrisponde allo spazio fisico occupato su disco. Cercando un repository o incollandone l'URL si vedono anche posizione, ultimo utilizzo e rimozione prevista dalla cache. La **dimensione massima** fissa il budget della cache locale (predefinito 20 GB, `max_size`). I repository oltre la soglia **Non tenere in cache i repository oltre** (predefinito 2 GB, `large_repo`), o tutti con la cache spenta, vengono presi a ogni uso e tolti subito dopo. La posizione nello storage è visibile solo agli amministratori.
- **Installazioni solo locali.** Quando il primario di un tipo di dato è una destinazione locale non cambia nulla: non c'è una copia remota a cui tornare, quindi non viene rimosso niente. Gli avatar non passano dalla cache (sono piccoli e serviti con cache HTTP di lunga durata).

La **dimensione totale del repository**, nella panoramica, negli elenchi e nella ricerca dello storage, misura i dati logici attribuiti al repository: Git, ogni oggetto LFS collegato una sola volta, file delle release, allegati delle issue, cache Actions completate, artefatti finalizzati e non scaduti e log dei job conservati (archivi gzip o byte del testo prima dell'archiviazione). Esclude upload in corso, dati eliminati, metadati del database, repliche, cache di storage e avatar condivisi, per cui non è registrata una dimensione per repository. Non è la misura della cache calda né una quota.

### Spostare la primaria su una destinazione remota

Un tipo di dato che contiene già oggetti può spostare la primaria su una delle sue repliche, per esempio dal disco locale all'Object Storage. Il server resta in linea; serve un solo riavvio.

Cosa succede alla primaria attuale dipende dal suo tipo. Un **disco locale** viene svuotato e liberato, e dopo fa da cache calda. Una **destinazione remota** (S3, SFTP, WebDAV), per esempio una Storage Box che era la primaria di LFS, **resta come replica**: diventa replica subito, così anche gli oggetti scritti durante e dopo lo spostamento vengono copiati lì, e le sue copie non vengono mai cancellate.

1. **Completa la replica.** In **Admin > Storage** usa **Sincronizza ora** su ogni tipo di dato da spostare e aspetta che non ci sia più nulla in attesa. La promozione viene rifiutata finché su una replica mancano oggetti scritti da più di 15 minuti.
2. **Promuovi.** Nell'elenco delle destinazioni apri il menu **⋯** della destinazione e scegli **Rendi primario**, poi i tipi di dato da spostare; oppure, nella finestra di un tipo di dato, scegli **Rendi primaria una replica** e indica la replica. La finestra dice per ogni tipo di dato cosa succede alla sua primaria attuale. Da shell: `ervisio-repo storage promote --policy <nome|all> --to <destinazione> [--config PERCORSO]`. Per Git serve una destinazione S3 o locale (i manifest si scrivono con scritture condizionali). La destinazione esce dalle repliche; la vecchia primaria diventa "in svuotamento" e, se è remota, anche replica. Fino al riavvio la modifica si annulla rimettendo la vecchia primaria nella finestra della policy (e spuntando di nuovo come replica la destinazione promossa).
3. **Attiva la cache calda automatica** (**Admin > Storage > Cache calda**) quando Git lascia il disco locale, e impostane la dimensione. Con la cache calda spenta ogni repository lascia il disco locale 2 minuti dopo l'ultimo uso e viene ricostruito dall'archiviazione remota al successivo accesso, e clone, fetch e pagine del repository diventano lenti.
4. **Riavvia.** All'avvio, prima di accettare connessioni, il server copia i manifest Git dalla vecchia primaria alla nuova (solo quelli mancanti o più vecchi). Se la copia fallisce il server non parte: controlla che entrambe le destinazioni siano raggiungibili e riavvia.
5. **Aspetta.** Le nuove scritture vanno sulla nuova primaria e ogni oggetto resta leggibile da entrambe. Ogni 5 minuti un passaggio in background sposta gli oggetti: controlla che ognuno sia sulla nuova primaria (lo copia e ne verifica lo sha256 se non è certo) e lo registra lì. Su una vecchia primaria remota la copia resta come copia di replica. Una vecchia primaria locale viene liberata: gli oggetti Git vengono cancellati; gli altri file restano come voci della cache calda se la vecchia primaria è la destinazione locale della cache e c'è spazio, altrimenti vengono cancellati. I download delle release passano dal server finché il loro oggetto non è stato spostato. L'avanzamento è in **Admin > Storage** (Spostamento sul nuovo primario) e in `ervisio-repo storage relocation [--config PERCORSO]`; gli oggetti falliti vengono ritentati al passaggio successivo.
6. **Fine.** Quando non resta nulla, la vecchia primaria smette di essere "in svuotamento" (evento di audit `storage.relocation_finished`). Una vecchia primaria remota resta semplicemente replica. Da una vecchia primaria locale il passaggio cancella prima gli avanzi di quel tipo di dato; il disco continua a servire come cache calda e per le copie di lavoro Git; la sua dimensione si imposta in **Admin > Storage > Cache calda** (**Dimensione massima**, **Non tenere in cache i repository oltre**, giorni di inattività).

Le promozioni salvate con la 1.24.0 mantengono il comportamento precedente (la vecchia primaria viene svuotata, anche se remota). Per tenere la vecchia primaria remota di una promozione così, spuntala di nuovo come replica nella finestra della policy, riavvia e poi usa **Sincronizza ora** su quel tipo di dato per ricopiare ciò che era già stato tolto.

I repository freddi tornano in locale scaricando i pack insieme ai loro indici, 8 alla volta (`[storage] hydrate_parallel`, fino a 64), verificando lo sha256 di ogni file; `git index-pack` parte solo quando un indice manca o non corrisponde.

### Avatar

Gli utenti caricano un avatar in **Impostazioni > Profilo** (PNG, JPEG o GIF fino a 2 MiB; il server lo ritaglia a quadrato, lo ridimensiona a 460x460 e salva un PNG senza metadati). Le immagini sono indirizzate per contenuto (`avatars/<sha256>.png`), quindi i loro URL non cambiano mai.

- **Dove.** In **Admin > Storage > Avatar** scegli l'archiviazione locale (la prima destinazione `local`, predefinita) o una destinazione attiva (S3 o SFTP). La modifica vale subito per i nuovi caricamenti; gli avatar esistenti non vengono spostati e il server continua a servirli dalla destinazione attiva che li contiene.
- **Distribuzione.** `GET /avatars/<sha256>.png` su questo server, pubblico, con `Cache-Control: public, max-age=31536000, immutable`. `?s=48`, `?s=96` e `?s=192` restituiscono una copia più piccola, creata alla prima richiesta e salvata accanto all'originale come `avatars/<sha256>-<lato>.png`; l'interfaccia web chiede quella adatta allo schermo.
- **CDN.** Imposta **URL pubblico di base** perché i nuovi URL degli avatar puntino a `<base>/avatars/<sha256>.png`. La CDN può usare come origine questo server (percorso `/avatars/`) oppure direttamente il bucket della destinazione S3 (oggetti sotto `avatars/`, dopo il prefisso della destinazione; non funziona con una destinazione cifrata). Le immagini su una CDN si caricano sempre a grandezza piena. Altrimenti gli URL degli avatar sono assoluti su `server.public_url`.

### Recupero

- `ervisio-repo storage overlay show [--config PERCORSO]` elenca la configurazione salvata (senza credenziali) e gli oggetti di ogni policy. Le destinazioni in svuotamento di una promozione compaiono con la loro policy. `ervisio-repo storage overlay clear [--config PERCORSO] [--force]` la azzera, così il prossimo avvio usa solo `config.toml`. `clear` rifiuta se sposterebbe la primaria di una policy che contiene oggetti; `--force` lo supera, solo se quegli oggetti si trovano anche sotto la primaria del file.
- **Configurazione salvata corrotta.** Il server rifiuta di partire e indica la chiave `storage.overlay`. Non cancellare la riga a mano: contiene la primaria delle tue policy. Usa `storage overlay clear --force` dopo aver controllato le primarie in `config.toml`.
- **Chiave master persa o cambiata.** Le credenziali salvate non si possono decifrare. Il server parte con il solo `config.toml` (rifiuta solo se così sposterebbe una primaria). Ripristina la vecchia chiave, oppure esegui `storage overlay clear` e inserisci di nuovo le credenziali.
- **Oggetti fuori posto.** All'avvio il server conta gli oggetti per policy e destinazione. Se una policy ha oggetti sotto una destinazione che la configurazione salvata non rende più primaria, quella configurazione non viene applicata.
