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

## Modificare il codice

Apri un file di testo su un branch e tocca **Modifica**; il **+** accanto al branch, o in una cartella, scrive un nuovo file. **Commit** chiede il messaggio e il branch: quello attuale oppure uno nuovo, e in quel caso l'app apre poi il modulo della pull request. Il pulsante col cestino elimina il file, con un commit a parte.

Serve il permesso di scrittura. Si modificano i file di testo fino a 1 MB e 10.000 righe, non tag, commit, file LFS o link simbolici. I branch protetti rifiutano il commit come rifiutano un push.

Quello che non hai ancora messo in un commit resta sul telefono come bozza, anche quando Android chiude l'app: la trovi in **Home** tra le Bozze, oppure riapri il file e tocca **Riprendi**. Uscendo dall'account le bozze si cancellano. Se nel frattempo qualcuno ha cambiato il file, l'app non lo sovrascrive: ti chiede se caricare l'ultima versione o sostituirla con la tua.

## Aggiornamenti

Quando si apre, l'app guarda le [release pubbliche di ErvisioRepo su GitHub](https://github.com/Ervisio/ErvisioRepo/releases), al massimo una volta all'ora. Se una contiene un APK con una versione maggiore te lo dice: **Aggiorna** lo scarica e Android ti chiede conferma. La prima volta Android chiede anche di permettere le installazioni da ErvisioRepo. **Più tardi** nasconde l'avviso per un giorno; nel **Profilo** puoi fare lo stesso controllo quando vuoi. Il controllo non invia né il tuo account né il tuo token.

La versione 0.1.0 non ha questo controllo: installa la 0.2.0 a mano una volta.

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

### Pubblicare un aggiornamento

Ogni release pubblicata su GitHub riceve l'APK da sola: il workflow `.github/workflows/release-android.yml` lo compila, lo firma, controlla la chiave e lo allega come `ErvisioRepo-<versione>.apk`. Per dare ai telefoni una versione nuova, aumenta `versionCode` e `versionName` in `android/app/build.gradle.kts` prima del tag. Se restano uguali, la release contiene l'APK ma a nessuno viene chiesto di aggiornare.

Al workflow servono questi secret, una volta sola, in **Settings › Secrets and variables › Actions** del repository GitHub:

| Secret | Valore |
|---|---|
| `ANDROID_KEYSTORE_BASE64` | Il keystore, da `base64 -w0 <keystore>` |
| `ANDROID_KEYSTORE_PASSWORD` | La sua password |
| `ANDROID_KEY_ALIAS` | Alias della chiave |
| `ANDROID_KEY_PASSWORD` | Password della chiave |

Per aggiungere l'APK a una release già uscita, apri **Actions › Release Android app › Run workflow** e scrivi il suo tag. Un APK si può anche allegare a mano con lo stesso nome. L'app legge la versione dal nome del file, perché il tag è la versione del server; salta bozze e pre-release e legge solo le ultime 30 release.

Un fork imposta il suo indirizzo con `-PupdatesUrl=https://api.github.com/repos/<owner>/<nome>/releases`; un valore vuoto spegne il controllo.

Dopo una modifica a `design/tokens.css`, `web/src/ui/Icon.tsx` o ai font del sito, lancia `python3 android/tools/gen_design.py` (servono `fonttools` e `brotli`).

Una build di debug può raggiungere un server di sviluppo senza TLS: dall'emulatore usa `http://10.0.2.2:3400`, con lo stesso indirizzo in `public_url`.
