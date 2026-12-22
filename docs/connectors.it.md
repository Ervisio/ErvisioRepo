# Collegare ErvisioRepo a Claude o ChatGPT

ErvisioRepo parla MCP (Model Context Protocol), quindi un assistente AI può lavorare nei tuoi repository per tuo conto: sfogliare il codice, leggere e scrivere issue e pull request, seguire le esecuzioni di Actions e gestire il tuo account. Accedi con il normale login di ErvisioRepo e scegli, in una schermata di consenso, cosa può fare l'assistente. Versione inglese: [connectors.md](connectors.md).

L'assistente non ottiene mai più di quanto può fare il tuo account, e solo ciò che consenti nella schermata di consenso.

## L'indirizzo MCP

L'indirizzo è l'URL pubblico dell'istanza seguito da `/mcp`:

```
https://<tuo-host>/mcp
```

Deve essere raggiungibile da internet dal servizio AI (Claude e ChatGPT si collegano dai loro server) ed esposto in HTTPS. Le app si registrano da sole, quindi non serve creare a mano un'app OAuth. Un amministratore può controllare cosa si è registrato in Amministrazione > Connettori AI.

## Claude

1. Apri Impostazioni > Connettori e scegli Aggiungi connettore personalizzato.
2. Inserisci un nome (per esempio ErvisioRepo) e l'indirizzo `https://<tuo-host>/mcp`. Lascia vuoti i campi del client OAuth.
3. Scegli Connetti. Il browser apre ErvisioRepo; accedi se serve.
4. Controlla la schermata di consenso (vedi sotto) e scegli Autorizza. Torni a Claude.

## ChatGPT

1. Apri Impostazioni > App e connettori > Impostazioni avanzate e attiva la modalità sviluppatore (la disponibilità dipende dal tuo piano ChatGPT).
2. Tornato in App e connettori, scegli Crea e inserisci un nome e l'indirizzo `https://<tuo-host>/mcp`. Come autenticazione scegli OAuth e lascia vuoti i campi del client.
3. Scegli Crea, poi Connetti. Accedi a ErvisioRepo e autorizza come descritto sotto.

I nomi dei menu cambiano ogni tanto: cerca il punto in cui si aggiunge un connettore MCP personalizzato.

## La schermata di consenso

- **L'app.** Il nome e l'host a cui verrai rimandato. Un'app che si è registrata da sola mostra l'etichetta Non verificata: nessuno ha controllato chi la gestisce. Continua solo se hai avviato tu la connessione e controlla l'host.
- **Connessione.** Compare quando l'app è già collegata. Scegli la connessione da riusare, con i permessi che ha, oppure una nuova: ognuna ha nome, permessi, repository e durata propri, quindi la stessa app può avere insieme una «Sola lettura» e una «Lavoro sul codice».
- **Cosa può fare.** Per una nuova connessione, una scelta già pronta:
  - Sola lettura: legge codice, issue, pull request ed esecuzioni e non cambia nulla.
  - Lavoro sul codice: modifica file, issue e pull request e avvia i workflow. Non i file di workflow, le impostazioni o i segreti.
  - Tutto quello che posso fare io: tutti i permessi.
  - Come l'ultima volta: le scelte dell'ultima connessione che hai creato o modificato.
  - Personalizzata: scegli tu ogni area.
- **Personalizzata.** Per ogni area (codice, issue, pull request, controlli, stati, Actions, segreti, variabili, impostazioni del repository, file di workflow, deploy e, lato account, profilo, notifiche, attività, organizzazioni) scegli Nessuno, Lettura o Scrittura. La scrittura include la lettura. L'amministrazione dell'istanza compare solo se sei amministratore. Senza **File di workflow** l'assistente non può cambiare nulla in `.github/workflows` e `.ervisio/workflows` di un repository, in nessun modo, né far seguire al repository uno esterno che potrebbe farlo. Può comunque unire ciò che hanno scritto altri, e creare un fork o importare un repository che ha dei workflow. Gli script eseguiti dai workflow sono codice come il resto: questo permesso non li riguarda.
- **Accesso ai repository.** Tutti i tuoi repository (anche futuri), oppure solo quelli scelti: interi account e organizzazioni (contano anche i loro repository futuri) e singoli repository.
- **Consenti l'accesso Git.** Spento di default. L'assistente può chiedere una password temporanea per clonare e fare push con Git (vedi [sotto](#clonare-e-fare-push-con-git)).
- **Consenti azioni distruttive.** Spento di default. Da spento, l'assistente non può eliminare repository, branch, tag, file o release (nemmeno unendo una pull request con «elimina branch»), riscrivere la cronologia di un branch, indebolire una regola di protezione dei branch o dei tag o l'approvazione di un ambiente di Actions, o invitare un proprietario in un'organizzazione, anche dove ha la scrittura. Può sempre rendere una regola più severa.
- **Nome e durata.** Una connessione può smettere da sola dopo 1 ora, 1 giorno o 30 giorni, oppure non scadere mai.
- **Riepilogo.** Un riassunto in linguaggio semplice delle scelte. Autorizza le applica; Annulla invia all'assistente un rifiuto.

## Controllare e revocare

Impostazioni > Connessioni AI elenca ogni connessione con il nome, la data di collegamento, l'ultimo uso e i permessi. Modifica cambia nome, permessi, repository o durata senza ricollegare. Prova esegue una lettura per ogni area, come farebbe l'assistente, e mostra cosa funziona. Revoca elimina subito la connessione; l'assistente dovrà chiedere di nuovo il tuo consenso.

Una connessione scaduta conserva i suoi permessi per 90 giorni. L'assistente dice che è scaduta e dà il link per rinnovarla: scegli una nuova durata e riprende subito, senza un nuovo accesso.

Attività recente mostra le chiamate dell'ultima ora rispetto al limite, quelle dell'ultimo giorno con quelle non riuscite e, se la apri, ogni chiamata: lo strumento, il repository, l'esito e l'ora. Elenca anche ogni password Git data e ogni push, con i branch e il motivo quando è stato rifiutato. Cosa è stato chiesto e cosa è stato risposto non viene mai registrato.

Da ricollegare significa che l'accesso dell'assistente non è più valido, perché è scaduto o perché è stato riusato un vecchio accesso (segno che potrebbe essere stato copiato). Ricollega l'assistente dalle sue impostazioni: la schermata di consenso parte dai permessi che aveva.

Gli amministratori vedono tutte le app registrate in Amministrazione > Connettori AI e possono eliminarne una, il che revoca tutte le connessioni fatte tramite essa. In Amministrazione > Impostazioni > Connessioni AI si attivano o disattivano l'endpoint MCP e la registrazione automatica delle app, e si sceglie quante chiamate all'ora può fare ogni connessione (`mcp.calls_per_hour`, 10.000 di default: bastano per più agenti che lavorano insieme sulla stessa connessione). Le modifiche valgono dopo un riavvio.

## Quando all'assistente manca un permesso

Una chiamata rifiutata finisce con un link. Aprilo: la pagina dice cosa manca, per esempio «Modificare: Issue» o l'accesso a un repository, e Consenti aggiunge esattamente quello alla connessione. L'assistente può quindi riprovare. Può anche chiedere in anticipo, per esempio all'inizio di un lavoro lungo.

Senza il tuo clic non viene mai aggiunto nulla. Ciò che l'assistente scrive per spiegare la richiesta è mostrato a parte, come testo che nessuno ha verificato: decidi in base all'elenco di ciò che si aggiunge, non a quel testo. Una richiesta scade dopo un giorno, ogni connessione può averne al massimo dieci in attesa (le trovi anche in Impostazioni > Connessioni AI) e dopo un rifiuto all'assistente viene detto di non chiedere la stessa cosa per un'ora.

## Clonare e fare push con Git

Con Consenti l'accesso Git acceso, l'assistente può chiedere una password per Git su HTTPS e Git LFS. Serve agli agenti che lavorano in un terminale, come Claude Code.

- Vale per un repository e circa un'ora, in lettura o anche per il push secondo i permessi della connessione. Non apre altro: né le pagine web, né l'API, né altri repository, nemmeno pubblici.
- Ciò che la connessione non può fare è rifiutato anche in un push: senza azioni distruttive nessun push forzato, nessuna eliminazione di branch e tag, nessun tag spostato; senza File di workflow nessun commit che li modifica. Un commit può comunque eliminare file, come in ogni lavoro sul codice: la cronologia li conserva. Le regole di protezione del repository valgono come per te.
- Smette di funzionare quando scade, quando la connessione viene revocata o scade, e quando cambi ciò che la connessione può fare. I link di download dei file LFS già dati durano fino a 15 minuti in più, se i file sono su Object Storage.
- Ne viene conservata solo un'impronta. L'assistente la vede nella conversazione, come ogni risposta: per questo dura così poco.

## Cosa può fare l'assistente

- **Leggere il codice in fretta.** Una panoramica del repository in una sola chiamata, l'elenco completo dei file filtrato per nome, fino a 20 file o intervalli di righe insieme, la ricerca con le righe attorno a ogni risultato, in un repository o in tutti insieme, e le immagini. File, patch e log lunghi arrivano a pagine.
- **Modificare il codice.** Modifiche che sostituiscono solo un pezzo di file, spostamenti di file e cartelle, e commit di molti file insieme, su un branch esistente o nuovo. Può anche creare branch e tag, e in un solo passo fare il commit su un nuovo branch e aprire la pull request.
- **Lavorare sulle pull request.** Controlli, revisioni e discussioni sulle righe, risposte, e aggiornamento del branch rispetto alla base.
- **Seguire Actions.** Aspettare la fine di un'esecuzione invece di chiedere di continuo, leggere i passi falliti con le loro ultime righe, sapere perché un job aspetta e rieseguire solo i job falliti o uno solo. Per un'esecuzione fallita può avere in una chiamata le righe di errore, le righe del workflow interessate, cosa è cambiato dall'ultima esecuzione riuscita e gli errori simili. Può elencare gli artifact di un'esecuzione e leggere i file di testo che contengono.
- **Partire da una richiesta pronta.** Le app che mostrano prompt e risorse offrono «Review a pull request», «Fix the failed run» e «Prepare a release», e possono allegare il README, le istruzioni per gli agenti o qualsiasi file di un repository.

## Buone pratiche

- Parti dalla lettura e aggiungi la scrittura solo dove serve.
- Preferisci i repository selezionati a tutti i repository.
- Tieni spente le azioni distruttive, a meno che un'attività non le richieda, e spegnile di nuovo dopo.
- Per un lavoro che richiede più permessi del solito, crea una seconda connessione con scadenza invece di allargare quella di tutti i giorni.
- Revoca le connessioni che non usi più.
