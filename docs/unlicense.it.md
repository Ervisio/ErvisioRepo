# Unlicense

Unlicense è un’applicazione facoltativa per l’installazione Ervisio. Configura il servizio Python separatamente. Inoltra sia il dominio Git sia `unlicense.ervisio.app` al server HTTP di ErvisioRepo, preservando Host. Usa HTTPS su entrambi e mantieni privato il servizio Python.

1. Imposta lo stesso valore casuale `UNLICENSE_PROXY_SECRET` di almeno 32 caratteri nei due servizi, tramite un file di ambiente protetto.
2. Imposta `UNLICENSE_UPSTREAM=http://127.0.0.1:8758` su ErvisioRepo quando i due container condividono la rete locale. Un servizio remoto privato richiede TLS. In assenza di configurazione il sottodominio reindirizza a `https://ervisio.app/`.
3. La chiave master dell’istanza permette di salvare cifrate le chiavi del provider e di Claude. Conservala separatamente dai backup. Ogni chiave è vincolata all’account e al suo utilizzo.
4. Abilita il permesso in Amministrazione → Utenti → Accesso. Tutti partono disabilitati, amministratori inclusi. La revoca elimina le autorizzazioni già rilasciate. Ogni richiesta verifica sessione e permesso.

Il cookie principale resta sul dominio Git. Una prova del browser e un codice monouso valido 45 secondi collegano un secondo cookie alla stessa sessione. Gli accessi negati vengono reindirizzati senza pagina di errore. Escludi dai log intestazioni, parametri e corpi delle richieste.

Il servizio legge e scrive con i permessi dell’utente. I nuovi repository sono privati. Il commit richiede permesso di scrittura e un branch ancora alla revisione importata. I file esclusi non vengono eliminati automaticamente. Se il primo commit fallisce può rimanere un repository vuoto. La pubblicazione ammette fino a 20.000 modifiche, 256 MiB di dati modificati e 512 MiB di richiesta, nel rispetto di limiti per file, controlli Git e quota. L’editor web ordinario mantiene i propri limiti.
