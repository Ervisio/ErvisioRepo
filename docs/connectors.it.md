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
- **Cosa può fare.** Per ogni area (codice, issue, pull request, controlli, stati, Actions, segreti, variabili, impostazioni del repository, file di workflow, deploy e, lato account, profilo, notifiche, attività, organizzazioni) scegli Nessuno, Lettura o Scrittura. La scrittura include la lettura. L'amministrazione dell'istanza compare solo se sei amministratore.
- **Accesso ai repository.** Tutti i tuoi repository (anche futuri), oppure solo quelli scelti: interi account e organizzazioni (contano anche i loro repository futuri) e singoli repository.
- **Consenti azioni distruttive.** Spento di default. Da spento, l'assistente non può eliminare repository, branch, tag, file o release (nemmeno unendo una pull request con «elimina branch»), riscrivere la cronologia di un branch o indebolire una regola di protezione dei branch o dei tag, anche dove ha la scrittura. Può sempre rendere una regola più severa.
- **Riepilogo.** Un riassunto in linguaggio semplice delle scelte. Autorizza le applica; Annulla invia all'assistente un rifiuto.

Se l'app è già collegata, la schermata parte dai permessi attuali e autorizzare li sostituisce.

## Controllare e revocare

Impostazioni > Connessioni AI elenca ogni assistente collegato con la data di collegamento, l'ultimo uso e i permessi. Modifica cambia permessi o repository senza ricollegare. Revoca elimina subito la connessione; l'assistente dovrà chiedere di nuovo il tuo consenso.

Attività recente mostra le chiamate dell'ultima ora rispetto al limite, quelle dell'ultimo giorno con quelle non riuscite e, se la apri, ogni chiamata: lo strumento, il repository, l'esito e l'ora. Cosa è stato chiesto e cosa è stato risposto non viene mai registrato.

Da ricollegare significa che l'accesso dell'assistente non è più valido, perché è scaduto o perché è stato riusato un vecchio accesso (segno che potrebbe essere stato copiato). Ricollega l'assistente dalle sue impostazioni: la schermata di consenso parte dai permessi che aveva.

Gli amministratori vedono tutte le app registrate in Amministrazione > Connettori AI e possono eliminarne una, il che revoca tutte le connessioni fatte tramite essa. In Amministrazione > Impostazioni > Connessioni AI si attivano o disattivano l'endpoint MCP e la registrazione automatica delle app, e si sceglie quante chiamate all'ora può fare ogni connessione (`mcp.calls_per_hour`, 10.000 di default: bastano per più agenti che lavorano insieme sulla stessa connessione). Le modifiche valgono dopo un riavvio.

## Cosa può fare l'assistente

- **Leggere il codice in fretta.** Una panoramica del repository in una sola chiamata, l'elenco completo dei file filtrato per nome, fino a 20 file o intervalli di righe insieme, la ricerca con le righe attorno a ogni risultato, e le immagini. File, patch e log lunghi arrivano a pagine.
- **Modificare il codice.** Modifiche che sostituiscono solo un pezzo di file, spostamenti di file e cartelle, e commit di molti file insieme, su un branch esistente o nuovo. Può anche creare branch e tag.
- **Lavorare sulle pull request.** Controlli, revisioni e discussioni sulle righe, risposte, e aggiornamento del branch rispetto alla base.
- **Seguire Actions.** Aspettare la fine di un'esecuzione invece di chiedere di continuo, leggere i passi falliti con le loro ultime righe, sapere perché un job aspetta e rieseguire solo i job falliti o uno solo.

## Buone pratiche

- Parti dalla lettura e aggiungi la scrittura solo dove serve.
- Preferisci i repository selezionati a tutti i repository.
- Tieni spente le azioni distruttive, a meno che un'attività non le richieda, e spegnile di nuovo dopo.
- Revoca le connessioni che non usi più.
