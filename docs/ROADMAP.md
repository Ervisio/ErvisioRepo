# Roadmap: Ervisio come alternativa a GitHub

Decisioni prese con l'utente il 2026-12-22, dopo un'analisi in sola lettura del codice (v1.36.0) e dell'istanza git.ervisio.app. Le fasi di `docs/PLAN.md` restano valide; questo documento dice cosa viene adesso.

**Obiettivo:** un'alternativa a GitHub per persone, team e agenti AI. git.ervisio.app è il servizio pubblico principale; chiunque può installare la propria istanza.

**Come si lavora:** release piccole su `main`, più binari in parallelo. Le schermate chiave passano da varianti da confrontare (Variant Studio). L'app Android (`android/`, in sviluppo su un altro branch) non si tocca.

## Cosa ha trovato l'analisi

| Area | Causa vera |
|---|---|
| Blocco login | Un solo contatore per IP, condiviso da sito, Git, LFS e SSH e controllato prima della credenziale: un client con un token scaduto blocca anche la password giusta e i token validi dei job. Un accesso riuscito non lo azzera |
| Connettore lento | Il server risponde in 5-60 ms. Il tempo va nelle troppe chiamate: un file o una cartella alla volta, nessuna attesa sui run, risposte gonfie |
| Connettore limitato | `get_job_log` restituisce l'inizio dei log lunghi invece della fine, i file di testo oltre 1 MiB risultano binari, un doppio rinnovo del token cancella la connessione, nessun accesso Git |
| Actions lente | Il motore pesa circa il 5% del tempo dei job. Pesano le compilazioni da zero, la macchina scelta a caso e fino a 25 s di attesa prima di ogni job, perché i runner non vengono svegliati |
| Sito lento | Uno script unico da 1,7 MB, 3-5 giri di richieste in sequenza, tutto riscaricato a ogni ritorno sulla scheda |
| UI pesante | Intestazioni doppie, dieci larghezze di pagina, tre layout da mantenere, home costruita su PR e issue che oggi si usano poco |

## Binario A: accesso e sicurezza

- **Blocco:** contatori separati per sito, Git e SSH. Una credenziale valida non viene mai rifiutata per colpa dell'IP. Dopo troppi errori non si aspetta: si chiede una **prova extra** (passkey, codice 2FA o un piccolo calcolo del browser). Soglie modificabili da Admin senza riavvio.
- **Blocchi attivi:** elenco con IP, canale, app o token responsabile e pulsante «Sblocca». Avviso prima che un token scada, con rinnovo.
- **Sessioni:** «Resta connesso» con rinnovo mentre si usa il sito, dispositivo fidato per 30 giorni, conferma delle azioni delicate valida 15 minuti.
- **Registrazione:** aperta, con email attive: verifica obbligatoria, domini permessi, difesa dagli account automatici. Recupero dell'account anche da admin e da riga di comando.
- **Accesso tra prodotti:** approvazione da ErvisioAuth e codice QR, «Accedi con Ervisio» (OpenID Connect), GitHub e Google configurabili da Admin.

## Binario B: connettore AI

- **Correttezza:** log dalla fine, file grandi per righe, argomenti sconosciuti segnalati, link nelle risposte, codice non doppiamente codificato, rinnovo del token tollerante, interruttore «azioni distruttive» senza scappatoie.
- **Meno chiamate:** più file insieme, albero completo, modifiche parziali e patch, attesa di un run, panoramica del repo.
- **Accesso Git temporaneo:** credenziale di circa 1 ora per un solo repo, secondo i permessi, revocata con la connessione, con interruttore dedicato nel consenso.
- **Strumenti nuovi:** spiega il run fallito, pubblica modifica (branch, commit, PR), ricerca in tutti i repo, branch, tag e artifact, immagini, risorse e prompt.
- **Gestione:** profili con nome e scadenza, richiesta di permessi dalla chat, registro attività, limiti regolabili, prova della connessione, eventi inviati agli agenti.
- **Conferme:** restano nel client AI, come oggi.

## Binario C: Actions

1. **Correzioni sul motore attuale:** sveglia dei runner, `max-parallel` rispettato, stato del commit scritto solo quando cambia, artifact per tentativo, log separati dagli artifact nella conservazione, «Riesegui solo i falliti», motivo dell'attesa visibile, aggiornamento automatico dei runner.
2. **Motore nativo Ervisio:** sostituisce act. Convive con act, si attiva repo per repo e ricade su act per ciò che non copre ancora; act sparisce quando tutti i workflow passano. I file YAML di GitHub restano validi.
3. **Scheduler sul server:** impara durata, CPU e memoria di ogni job e sceglie la macchina, tenendo conto delle cache. Si può forzare, e la pagina spiega la scelta. Supporta le macchine di oggi (predefinite), una macchina dedicata, VM Hetzner a richiesta e i runner degli utenti.
4. **Isolamento:** container e livelli di fiducia. Repo di altri e PR da fork girano senza il Docker della macchina.
5. **Velocità:** cache di build per repo, attiva di default e conservata **7 giorni dall'ultimo uso**; l'utente può ridurla o spegnerla per repo, solo lo **staff** può renderla permanente. Cache di compilazione condivisa (sccache/ccache), immagini pronte con Rust, Go, Node, Bun e Android, lavoro già fatto non ripetuto, test divisi tra le macchine.
6. **Debug:** terminale nel job, «Spiega e correggi», prova senza commit (sui runner o in locale), nuovo tentativo automatico per i guasti di infrastruttura.
7. **Pagine:** riepilogo del run con artifact ed errori, statistiche e test, deploy con ritorno indietro, coda e flotta.
8. **Formati:** YAML di GitHub, file di estensioni accanto, formato Ervisio con tipi, editor visuale.

## Binario D: interfaccia e prestazioni

- **Struttura:** barra laterale richiudibile, scelta il 2026-12-22 dopo il confronto fra tre prototipi (barra in alto, barra laterale, vista divisa). Sostituisce la sola barra in alto decisa il 2026-11-10.
- **Pagina del repo:** README senza riquadro, con schede (README, CHANGELOG, LICENSE, CLAUDE.md, AGENTS.md); elenco file corto; opzione «presentazione» per i repo pubblici.
- **Home:** widget componibili.
- **Personalizzazione:** via Foglio e Corsie. Restano densità, larghezza, chiaro, scuro, nero puro e colore d'accento.
- **Uso:** Ctrl+K per tutto, aggiornamenti in tempo reale con un solo flusso, ricerca nelle impostazioni, opzioni avanzate raccolte.
- **Velocità:** script diviso per pagina, precaricamento, avatar ridimensionati, dati immutabili in cache. HTML pronto dal server per le pagine pubbliche.
- **Codice:** ricerca indicizzata su tutti i repo, simboli e definizioni, vai al file ovunque, diff con colori, contesto, file visti e commenti su più righe.

## Binario E: agenti e lavoro quotidiano

- Sala agenti, «Assegna a un agente», sessione dietro ogni commit, review guidata, revisore automatico, regole condivise per gli agenti, repo come contesto (`llms.txt`).
- Mappa dei branch, PR a pila, coda di merge, revert, cherry-pick e ripristino di un file dal sito.
- Cabina delle release, mappa dei prodotti, rapporto del mattino, ToDo collegati al codice, ambienti di sviluppo sui runner.

## Binario F: piattaforma pubblica

- **Gruppi di utenti e quote:** Free, Plus, Pro e Staff, modificabili da Admin. Limiti per spazio, minuti di Actions, artifact, pacchetti e cache, con pagina dei consumi. Lo staff non ha limiti.
- **AI integrata:** chiave dell'istanza configurata in Admin. Ogni utente parte **senza credito**; l'admin lo assegna al singolo o al gruppo (Plus 10 $, Pro 40 $, Staff illimitato). Periodo del credito da confermare: ipotesi mensile.
- **Registro pacchetti:** prima le immagini OCI (Fase 7 del piano), poi npm, Cargo, PyPI e Maven.
- **Ervisio Pages** con dominio personale e anteprime per branch.
- **Sicurezza del codice:** blocco dei segreti nel push, dipendenze vulnerabili con PR di aggiornamento, elenco dei componenti firmato.
- Wiki, discussioni e snippet. Moderazione e anti-abuso. Vetrina e comunità. Pagina di stato e tempi delle richieste in Admin.

## Ordine

| Release | Contenuto |
|---|---|
| 1.37 | Correzioni in tutti i binari: contatori del blocco, connettore corretto e con meno chiamate, sveglia dei runner, prima passata sulla velocità, README senza riquadro, un solo layout |
| 1.38 | Accesso Git per agenti, profili del connettore, prova extra e sessioni nuove, nuova struttura con barra laterale, cache di build per repo |
| 1.39 | Home a widget, Ctrl+K completo, flusso in tempo reale, riepilogo del run, scheduler con apprendimento |
| Dopo | Motore nativo dietro interruttore per repo, gruppi e quote, AI integrata, registro OCI, poi il resto dei binari E e F |

Isolamento, quote e moderazione precedono l'apertura delle Actions a utenti sconosciuti.
