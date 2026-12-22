# App Android

L'app di ErvisioRepo per Android 8 e successivi. Funziona con qualsiasi server ErvisioRepo.

## Installazione

Apri l'APK sul telefono e consenti l'installazione da quella origine quando Android lo chiede.

## Accesso

1. Tocca **Entra in git.ervisio.app**. Per un altro server tocca **Usa un altro server**, scrivi il suo indirizzo e tocca **Entra con il browser**.
2. Il browser si apre sulla pagina di accesso del server. Controlla che il codice sia quello mostrato dall'app, poi autorizzala. La pagina chiama l'app "eg (ErvisioRepo CLI)": le due usano lo stesso accesso.
3. Torna all'app.

L'app non vede mai la password. L'accesso dura quanto permette il server (un anno, se l'amministratore non l'ha cambiato), poi l'app chiede di entrare di nuovo. Per revocarlo prima, apri **Impostazioni › Token di accesso personali** sul sito e rimuovi il token con il nome del telefono. Uscire dall'app toglie il token solo dal telefono.

## Cosa trovi

- **Home**: le tue ToDo aperte e i tuoi progetti, ognuno con lo stato dell'ultimo run.
- **Un progetto**: Codice, ToDo, Pull e Actions nella barra; Issue, Release, Commit, Branch, Tag e Impostazioni in Altro. Tocca il nome del progetto per passare a un altro.
- **Notifiche**: toccane una per aprirla. Nel **Profilo** puoi attivare le notifiche sul telefono. L'app chiede al server ogni 15 minuti circa, e Android può ritardare il controllo per risparmiare batteria.

Creazione dei progetti, collaboratori, secret, input dei workflow avviati a mano e amministrazione restano sul sito.

## Compilazione

Servono JDK 17 o successivo e l'SDK Android (platform 37.0, build tools 37.0.0).

```sh
cd android
./gradlew assembleRelease lint
```

L'APK di release viene firmato quando ci sono queste variabili, altrimenti resta senza firma:

| Variabile | Valore |
|---|---|
| `EREPO_ANDROID_KEYSTORE` | Percorso del keystore |
| `EREPO_ANDROID_KEYSTORE_PASSWORD` | La sua password |
| `EREPO_ANDROID_KEY_ALIAS` | Alias della chiave |
| `EREPO_ANDROID_KEY_PASSWORD` | Password della chiave |

Conserva il keystore al sicuro e fuori dal repository: Android installa un aggiornamento solo se è firmato con la stessa chiave.

Dopo una modifica a `design/tokens.css`, `web/src/ui/Icon.tsx` o ai font del sito, lancia `python3 android/tools/gen_design.py` (servono `fonttools` e `brotli`).

Una build di debug può raggiungere un server di sviluppo senza TLS: dall'emulatore usa `http://10.0.2.2:3400`, con lo stesso indirizzo in `public_url`.
