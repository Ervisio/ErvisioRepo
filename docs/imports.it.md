# Import

**Nuovo > Importa** (o `POST /api/v1/imports`) copia un repository da un altro
server. La sorgente è un qualsiasi URL Git (https o ssh); il provider si
riconosce dall'host (github.com, gitlab.com, codeberg.org, sourceforge.net)
o, per un server self-hosted, dalla sua API. Una sorgente privata richiede una
credenziale del remoto (token, utente e password, o una chiave SSH generata dal
server).

## Modalità

- **new**: un repository normale.
- **fork**: un fork di un repository locale che ha storia in comune con la
  sorgente.
- **upstream**: il repository continua a seguire la sorgente come upstream
  (`refs/upstream/*`, sincronizzazione a richiesta o programmata).

Il **collegamento** lasciato alla sorgente dopo l'import è `none` (una volta
sola), `mirror`, `backup` o `sync`, come per GitHub (vedi
[Sincronizzazione con GitHub](github-sync.it.md)).

## Cosa si importa

I dati git (branch, tag) sempre. Gli altri tipi si scelgono in `include`; gli
oggetti Git LFS con `lfs`.

| Provider | Label | Milestone | Issue | Pull request | Release |
| --- | --- | --- | --- | --- | --- |
| GitHub (con una connessione) | sì | sì | sì, commenti, reazioni | sì, review, commenti di review | sì, asset |
| GitLab | sì | sì | sì, note, award emoji | merge request, discussioni, approvazioni | sì, link e upload |
| Gitea, Forgejo, Codeberg | sì | sì | sì, commenti, reazioni | sì, review, commenti di review | sì, allegati |
| SourceForge | con i ticket | sì | ticket, post delle discussioni | no | no |
| Altri server Git | no | no | no | no | no |

Le regole sono le stesse per tutti i provider:

- numeri e date restano quelli della sorgente;
- un autore corrisponde a un account locale quando quell'account accede con il
  provider (stesso issuer OIDC); altrimenti resta un account del provider
  (vedi [Autori](#autori)) e il contenuto appartiene a chi ha avviato
  l'import;
- le reazioni restano solo per gli utenti con un account locale;
- non partono webhook né notifiche;
- un import ripreso salta ciò che un tentativo precedente ha già importato;
- le head delle pull request restano in `refs/pull/N/head`, così le pull
  request chiuse e quelle da fork mostrano ancora i loro commit;
- un tipo che fallisce diventa una nota dell'import e gli altri tipi
  proseguono; i record lasciati fuori (un numero già usato da una issue locale,
  un asset troppo grande per la quota) sono contati in una nota.

### GitLab

Le issue mantengono i loro numeri. Le merge request vengono dopo il numero di
issue più alto: la merge request `!N` diventa `#(N + offset)` e l'offset è
nelle note dell'import. I riferimenti `!N` nei testi importati vengono
riscritti. La corrispondenza si sceglie al primo tentativo e resta uguale nei
successivi. Le issue confidenziali e le note di sistema non si importano. Le
note sul diff diventano commenti di review sulla loro riga; quelle che non si
possono collocare diventano commenti con il nome del file. Ogni approvazione
diventa una review di approvazione. I link delle release e i file caricati nel
progetto si importano come asset delle release.

### Gitea, Forgejo, Codeberg

Issue e pull request condividono una sola sequenza, quindi ogni numero resta
uguale. Le review in sospeso e le richieste di review non si importano.

### SourceForge

I ticket dei tracker del progetto diventano issue (aperte o chiuse in base agli
stati del tracker, con label e milestone) e i post delle loro discussioni
diventano commenti; gli allegati restano su SourceForge come link. Il primo
tracker mantiene i suoi numeri; i ticket dei tracker successivi vengono dopo il
numero più alto dei tracker precedenti, hanno come label il nome del tracker e
gli offset sono nelle note dell'import. I link `[#N]` e `[tracker:#N]` vengono
riscritti. Le merge request non sono nell'API di SourceForge e l'area «Files»
non è una release git: nessuna delle due si importa.

### GitHub e repository grandi

Con una connessione GitHub o una credenziale salvata le review delle pull
request si leggono con l'API GraphQL, una pagina di pull request per
richiesta, invece di una richiesta REST per ogni pull request; una pull
request con molte review, o tutte se GraphQL fallisce, passa da REST con lo
stesso risultato. Le reazioni si chiedono solo se un utente locale accede con
GitHub. Gli asset delle release si scaricano tre alla volta.

## Autori

Issue, pull request, commenti, revisioni, commenti di revisione e release
importati mostrano chi li ha scritti sulla sorgente. Un autore con un account
locale che accede con il provider appare come quell'account, con il link al
suo profilo Ervisio. Tutti gli altri restano account del provider: login,
nome e foto che hanno lì, un link al loro profilo sul provider e una piccola
icona del provider (GitHub, GitLab, Gitea, Forgejo, Codeberg, SourceForge)
accanto al nome. Le persone locali hanno una piccola icona Ervisio. Il
contenuto resta di chi ha avviato l'import, quindi i permessi (modifica,
eliminazione) seguono quell'utente.

Gli import fatti prima di questa versione scrivevano in cima al testo una
riga «_Originally by @login on Provider._». Un job in background legge
quelle righe, registra l'account del provider, gli attribuisce il contenuto e
toglie la riga. Gira su tutti i repository importati all'avvio, poi ogni
giorno (finito il lavoro non trova più nulla), e alla fine di ogni import.
Non chiama nessun provider.

Gli autori dei commit si riconoscono dall'indirizzo e-mail del commit:

1. un indirizzo verificato da un account locale mostra quell'account;
2. un indirizzo noreply di GitHub, GitLab o Codeberg
   (`12345+login@users.noreply.github.com`,
   `12345-login@users.noreply.gitlab.com`) indica direttamente l'account;
3. per i repository importati da GitHub o sincronizzati con GitHub (upstream,
   mirror, collegamento, sincronizzazione GitHub), ogni altro indirizzo si
   chiede a GitHub una volta sola: l'account che GitHub mostra per un commit
   di quell'indirizzo. La risposta, trovata o no, si salva e vale per tutti i
   repository. Con una connessione GitHub o una credenziale salvata (quella
   dell'import o del collegamento) vanno 50 indirizzi per richiesta GraphQL,
   fino a 1.000 l'ora; senza, 50 richieste anonime l'ora, entro il limite
   anonimo di GitHub.

La ricerca parte dopo il passo Git di un import, dopo una sincronizzazione
upstream o mirror che ha portato commit e, per i repository già esistenti,
una volta con un passaggio giornaliero. Legge solo i repository già sul disco
locale. Le pagine non chiamano mai un provider e gli indirizzi e-mail non
vengono mai mostrati né restituiti.

Nell'API REST `author` resta l'account locale; issue, commenti, commenti di
revisione e release aggiungono `authorUser` (`reviewerUser` nelle revisioni)
con `source` (`ervisio`, `github`, `gitlab`, `gitea`, `forgejo`, `codeberg`,
`sourceforge`, `other`) e `profileUrl`. Autori dei commit e contributori
hanno gli stessi due campi. L'API compatibile con GitHub `/api/v3`
restituisce login, avatar e `html_url` del provider.

## Avanzamento

Mentre un import è in corso, la pagina dell'import mostra sotto il passo in
corso cosa sta facendo (etichette, milestone, rami delle pull request, pull
request, revisioni, commenti di revisione, issue, commenti, release, file
delle release, dati di Actions, oggetti Git LFS), quanti elementi sono fatti
su quanti quando il provider lo dice, i byte dei file delle release e degli
oggetti LFS, una stima del tempo che manca in base al ritmo fin lì e la fine
di un'attesa per il limite di richieste del provider. **Le tue importazioni**
e il banner del repository mostrano una percentuale. Gli stessi dati sono il
campo `progress` di `GET /imports`, `GET /imports/{id}` e
`GET /repos/{owner}/{name}/import`. Si salvano ogni pochi secondi, quindi
restano dopo un riavvio; un import ripreso mantiene i conteggi raggiunti e
riparte da lì.

## Git LFS

Con `lfs`, dopo i dati git il server elenca i puntatori LFS raggiungibili dai
ref importati, chiede alla batch API della sorgente gli oggetti che il
repository non ha ancora e salva ciascuno dopo averne verificato sha256 e
dimensione. Gli oggetti contano nella quota di storage del proprietario; quando
la quota è piena l'import smette di chiederne. La credenziale della sorgente va
solo all'host della sorgente, salvo che la risposta batch indichi le proprie
intestazioni, e ogni indirizzo di download è controllato contro le reti
private. L'esito (importati, già presenti, mancanti sulla sorgente, falliti) è
una nota dell'import. Serve Git LFS attivo su questo server; senza, si importano
solo i file puntatore.
