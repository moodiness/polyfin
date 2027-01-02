import type en from '../en/home'

/** The GPU methods, as the server names them. */
const gpuMethodNames: Record<string, string> = {
  cuda: 'NVIDIA',
  vaapi: 'VAAPI',
  videotoolbox: 'VideoToolbox',
  qsv: 'QSV',
  amf: 'AMF',
}

const home: typeof en = {
  quickConnect: {
    title: 'Quick Connect',
    description:
      'Accedi a un’applicazione per TV o telefono senza digitare la password: scegli Quick Connect in un’applicazione Jellyfin, o apri l’app di Silo su una TV, poi inserisci il codice che mostra.',
    code: 'Codice Quick Connect',
    codeHint: 'I codici scadono dopo 10 minuti.',
    lookingUp: 'Ricerca del dispositivo…',
    requestTitle: 'Dispositivo in attesa di approvazione',
    device: 'Dispositivo',
    app: 'Applicazione',
    requested: 'Richiesta',
    address: 'Indirizzo',
    network: {
      own: 'Il tuo indirizzo',
      local: 'La tua rete locale',
      other: 'Un’altra rete',
    },
    claims:
      'Il nome e l’applicazione li indica il dispositivo stesso. L’indirizzo è quello da cui Polyfin ha ricevuto la richiesta.',
    otherNetwork:
      'Questo dispositivo fa la richiesta da una rete diversa dalla tua. Approvalo solo se hai avviato tu questo accesso, su un dispositivo che hai davanti.',
    site: 'Pagina web',
    hiddenSite: 'Una pagina che nasconde il suo indirizzo',
    fromWebPage:
      'Una pagina web ha chiesto questo accesso, non un’app su un dispositivo. Lo script del browser di Polyfin non lo chiede mai da una pagina web: se stai accedendo dal suo menu, questo non è il suo codice. Non approvarlo, a meno che tu non sappia con certezza chi l’ha chiesto.',
    linked:
      'Sei arrivato qui da un link o da un codice QR. Per approvare questo dispositivo, digita il codice mostrato sul suo schermo.',
    linkedHint: 'Digita il codice che il dispositivo mostra. I codici scadono dopo 10 minuti.',
    identity:
      'Il tuo account usa l’accesso in due passaggi, e questo dispositivo accederà senza. Conferma che sei tu.',
    approve: 'Approva e accedi su questo dispositivo',
    approving: 'Approvazione…',
    approved: (device: string, user: string) => `${device} ha ora eseguito l’accesso come ${user}.`,
    another: 'Approva un altro dispositivo',
    steps: [
      'Sul dispositivo, scegli Quick Connect in un’applicazione Jellyfin, o apri l’app di Silo su una TV.',
      'Digita qui il codice che mostra: 6 cifre per Jellyfin, 8 per Silo.',
      'Controlla il dispositivo, poi approvalo.',
    ],
    stepsLabel: 'Come funziona',
  },
  notFound: {
    title: 'Pagina non trovata',
    description: 'Questa pagina non esiste.',
    home: 'Torna alla Home',
  },
  dashboard: {
    whatsNew: {
      title: 'Novità',
      new: 'Da leggere',
      installed: 'Versione installata',
      all: 'Tutte le versioni',
      highlights: {
        '0.195.0':
          'Le app TV hanno più tempo per recuperare le versioni mancanti dopo la riproduzione. In Versioni puoi aprire la scheda esatta richiesta dalla TV. Se il cast e la troupe non cambiano, l’aggiornamento è più rapido. Un elenco Xtream non valido non sostituisce più i tuoi canali.',
        '0.194.0':
          'Aggiornare lo stesso catalogo su più dispositivi insieme è più veloce. Android TV riceve la lista delle versioni alla prima apertura della scheda. Se il lettore passa dall’ID dell’episodio a quello del file, i sottotitoli restano attivi per i prossimi episodi.',
        '0.193.0':
          'Gli episodi visti o in pausa si caricano più velocemente quando apri una serie o una stagione. Se chiedi solo i film in «Continua a guardare», gli episodi già identificati vengono saltati. I server a 32 bit ora gestiscono pagine molto grandi.',
        '0.192.0':
          'Con una cronologia lunga, i filtri di «Continua a guardare» sono più veloci. Le serie nascoste non causano più episodi duplicati tra le pagine. I canali TV in diretta si dividono meglio lo spazio per tornare indietro.',
        '0.191.0':
          'Se la cronologia è lunga, l’elenco degli episodi visti di una serie o di una stagione si carica più velocemente. Lo stesso vale per «Continua a guardare» quando un’app richiede i titoli di una sola libreria.',
        '0.190.0':
          'Il filtro per età degli episodi richiede meno query. La diagnostica TV confronta le versioni inviate nella scheda e alla riproduzione. I canali possono essere abbinati anche se un’altra guida non è disponibile.',
        '0.189.0':
          'Le app che richiedono i sottotitoli impressi nel video ora possono mostrare le tracce ASS e SSA. Con le copie Xtream attive, un film salvato con il suo ID IMDb può ritrovare la versione tramite TMDB e apparire una sola volta nella ricerca.',
        '0.188.0':
          'Se un componente aggiuntivo è temporaneamente indisponibile, dopo dieci minuti Polyfin riprova a caricare gli episodi per «Prossimo» e «In arrivo». Il controllo dei canali con più guide TV è più veloce.',
        '0.187.0':
          'Avvia la versione scelta mentre gli altri componenti aggiuntivi continuano la ricerca. Le schede richiedono meno letture dal database. Se riprogrammi una registrazione annullata, vengono applicate le nuove impostazioni.',
        '0.186.0':
          'La ricerca, i cataloghi combinati e gli elenchi intelligenti raggruppano le schede dello stesso film o della stessa serie. Se un catalogo collega IMDb e TMDB, trovi le versioni di entrambi gli identificativi in una sola scheda.',
        '0.185.0':
          'L’ordine per data di aggiunta resta stabile mentre il catalogo si carica. I lettori DLNA caricano le schede in gruppo. Dopo aver unito le righe, la cartella «Prossimo» salvata dal lettore non mostra più gli episodi due volte.',
        '0.184.0':
          'La guida TV si aggiorna più velocemente per i canali con Replay. Durante lo scorrimento le pagine già caricate restano disponibili e il totale dei titoli è corretto anche quando l’ultima pagina è piena.',
        '0.183.0':
          'Polyfin conserva la guida TV e riprova a scaricare gli elenchi dei canali mancanti. Il conteggio degli episodi per stagione e il salvataggio dei progressi sono più rapidi. Ora è possibile usare un server PostgreSQL 19 esterno.',
        '0.182.0':
          'Se ieri hai finito un episodio, in «Continua a guardare» il prossimo viene prima di un film messo in pausa il mese scorso.',
        '0.181.0':
          'In Il mio account › Prossimo ora puoi unire «Continua a guardare» e «Prossimo» in tutte le app. Gli amministratori possono scegliere l’impostazione predefinita in Impostazioni › Generali.',
        '0.180.0':
          'Se la tua app non può mostrare i sottotitoli, Polyfin conserva la tua scelta per il prossimo episodio. Se il problema si è già verificato per una serie, seleziona di nuovo la traccia in un’app compatibile.',
        '0.179.0':
          'In Versioni puoi confrontare la lista inviata da Polyfin con ciò che la TV mostra e riproduce. Una lista Xtream chiusa male non elimina più canali. Attivare un altro catalogo mantiene i tentativi programmati.',
        '0.178.0':
          'In Il mio account › Prossimo puoi riunire in una sola riga i film e gli episodi iniziati e i prossimi episodi delle altre serie. Per impostazione predefinita il lettore web mantiene le due righe separate.',
        '0.177.0':
          'Un aggiornamento tardivo da un altro dispositivo non sostituisce più la tua ultima scelta di versione. I palinsesti brevi si aggiornano prima quando cambi guida. I cataloghi grandi usano meno memoria e puoi riaprire la configurazione dalla pagina iniziale.',
        '0.176.0':
          'Se una stagione compare anche come serie a sé, «Prossimo» salta gli episodi che hai già visto nell’altra scheda. La cronologia e i punti di ripresa restano invariati.',
        '0.175.0':
          'La guida TV riconosce i canali rinominati e mostra i programmi anche nelle altre sezioni. Dopo un guasto di un addon, le app TV possono recuperare le versioni che arrivano in ritardo. Se apri un’anteprima senza guardarla, la tua scelta resta invariata sugli altri dispositivi.',
        '0.174.0':
          'Polyfin legge più velocemente i nomi del cast nei cataloghi e riutilizza l’ordine delle versioni quando è ancora valido. Se tutti i canali corrispondono per identificativo, la ricerca nelle altre guide TV si ferma. Anche i filtri degli elenchi lunghi sono più rapidi.',
        '0.173.0':
          'Sul telefono, i pulsanti per salvare e annullare le modifiche restano sopra la tastiera. Puoi filtrare gli elenchi lunghi e vedere il risultato selezionato anche quando ruoti il telefono. Se il server rifiuta un valore, il modulo torna al campo da correggere.',
        '0.172.0':
          'Lo stato di salute mostra quali richieste agli add-on sono fallite anche dopo un controllo della connessione riuscito. Se la pagina del catalogo è vuota, Polyfin rispetta l’attesa richiesta dalla fonte. Quando Silo salva i progressi sul dispositivo, il punto di ripresa nella libreria resta invariato.',
        '0.171.0':
          'Gli elenchi degli episodi e i cataloghi ordinati si caricano più velocemente. Se scegli un file, la riproduzione può iniziare appena la fonte lo conferma, anche se altre fonti devono ancora rispondere.',
        '0.170.0':
          'Se GitHub non trova un Mac disponibile per compilare Polyfin Desktop, la compilazione riparte in automatico. Restano attivi tutti i controlli sui pacchetti di installazione.',
        '0.169.0':
          'Quando una sezione del componente aggiuntivo TV torna disponibile, Polyfin confronta i canali con la guida salvata. Il rapporto indica quanti canali sono visibili per il tuo profilo e quanti hanno un programma in onda.',
        '0.168.0':
          'Aprire un titolo in Moonfin non riduce più il tempo di attesa durante l’aggiornamento su Android TV. In Versioni puoi verificare se la scelta salvata è stata inviata all’app TV e in quale posizione.',
        '0.167.0':
          'Sul telefono, i menu si aprono sulla pagina corrente. Cancella la ricerca nelle impostazioni per ritrovare le tue modifiche. Quando torna disponibile la lista dei canali, la TV in diretta può riutilizzare la guida salvata.',
        '0.166.0':
          'Sul telefono, apri Sezioni accanto al campo di ricerca per passare a qualsiasi sezione delle impostazioni. Puoi cercare le impostazioni digitando le parole in qualsiasi ordine.',
        '0.165.0':
          'Quando un addon TV cambia gli identificativi dei canali, Polyfin li associa ai programmi già salvati. Dopo un’interruzione, le ricerche simultanee condividono la prima risposta.',
        '0.164.0':
          'Il report della guida IPTV mostra quanti canali sono visibili per il tuo profilo e quanti hanno un programma in onda. La pagina iniziale può usare una seconda guida anche se i canali tardano a caricarsi.',
        '0.163.0':
          'Le app TV possono mostrare fin da subito le versioni che arrivano in ritardo, compresa quella salvata. La guida si aggiorna prima e un filtro mostra i canali senza un programma in onda.',
        '0.162.0':
          'La disponibilità del catalogo segnala i problemi delle fonti e mantiene visibili i titoli delle altre fonti. Se un errore lascia la pagina vuota, Polyfin riprova una volta dopo cinque secondi.',
        '0.161.0':
          'Il catalogo può verificare un film o una serie già nota mentre carica gli altri elenchi di episodi. Se una fonte raggiunge il limite di richieste, puoi aggiornare i risultati dopo qualche secondo.',
        '0.160.0':
          'Ora puoi vedere in anteprima e copiare rapporti anonimi sui vuoti nella guida TV, i canali IPTV, le versioni mancanti e le estensioni lente.',
        '0.159.0':
          'Se la guida TV ha un vuoto, la pagina iniziale e la griglia possono mostrare il programma in onda da un’altra guida dello stesso canale. Il programma successivo mantiene il suo orario.',
        '0.158.0':
          'Android TV e Moonfin possono leggere parti dei video HTTPS direttamente da fonti compatibili per risparmiare banda sul server. Puoi attivare questa opzione nelle impostazioni di riproduzione.',
        '0.157.0':
          'Le liste intelligenti ora mostrano generi, anni e tag dei titoli che puoi vedere. Combina i filtri per trovare un film in più librerie.',
        '0.156.0':
          'Il catalogo indica quando ripetere una verifica. Dopo il riavvio del server, se il lettore si ferma senza comunicare la posizione, il punto di ripresa rimane salvato.',
        '0.155.0':
          'Il catalogo mostra la prima versione compatibile mentre le altre fonti rispondono. Se una fonte è temporaneamente indisponibile, aggiornare la pagina evita di ripetere subito la stessa richiesta.',
        '0.154.0':
          'Polyfin ricorda la versione riprodotta anche se l’app richiede di nuovo i dettagli. Le guide TV brevi si aggiornano prima e Moonfin può attendere le versioni mancanti alla riapertura di un titolo.',
        '0.153.0':
          'Consulta gli ultimi aggiornamenti dalla pagina iniziale. Il browser ricorda quali versioni ha letto ciascun amministratore.',
        '0.152.0':
          'Se una fonte è occupata, Polyfin può riprovare a convertire i sottotitoli immagine alla prima riproduzione dopo l’attesa. Gli altri file restano disponibili.',
        '0.151.0':
          'La versione scelta si avvia senza aspettare le estensioni più lente. Polyfin rileva anche i file copiati nelle nuove cartelle di una condivisione SMB.',
        '0.150.0':
          'Nelle ricerche e nelle stagioni, Polyfin verifica prima i titoli con link recenti. Puoi anche sfogliare i canali TV in diretta per categoria.',
        '0.149.0':
          'I menu con molte versioni si aprono più velocemente. Se un’estensione è occupata, Polyfin continua ad aggiornare le fonti sugli altri server.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Buonasera' : hour >= 12 ? 'Buon pomeriggio' : 'Buongiorno'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'Nessuna riproduzione in corso' : playing === 1 ? 'Una riproduzione in corso' : `${playing} riproduzioni in corso`}${
          problems === 0
            ? ' e niente da controllare. Tutto funziona normalmente.'
            : problems === 1
              ? ', e una cosa da controllare.'
              : `, e ${problems} cose da controllare.`
        }`,
      description: 'Cosa è in riproduzione sul server e cosa è successo di recente.',
      conversions: 'Conversioni video',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} di ${limit}` : `${count} in corso · nessun limite`,
      bandwidth: 'Banda',
      sentToApps: 'inviati alle app',
      receivedFromSources: 'ricevuti dalle fonti',
      notCounted: (plays: number) =>
        plays === 1
          ? 'Un’app legge la fonte da sé: i suoi dati non sono contati.'
          : `${plays} app leggono la fonte da sé: i loro dati non sono contati.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Periodo',
        /** The choices of the period, short, as buttons; `periods` names them in full. */
        ranges: {
          '15m': '15 min',
          '1h': '1 h',
          '6h': '6 h',
          '24h': '24 h',
        } as Record<string, string>,
        periods: {
          '15m': 'Ultimi 15 minuti',
          '1h': 'Ultima ora',
          '6h': 'Ultime 6 ore',
          '24h': 'Ultime 24 ore',
        } as Record<string, string>,
        chart: 'Banda nel periodo',
        /** Read by screen readers with the chart. */
        chartHelp: 'Le frecce sinistra e destra leggono ogni momento.',
        sentTotal: 'Inviati alle app nel periodo:',
        receivedTotal: 'Ricevuti dalle fonti nel periodo:',
        /** Shown before the period's totals. */
        periodTotal: 'Totale del periodo',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Non registrato',
      },
      uptime: 'In esecuzione da',
      problems: 'Da controllare',
      problemsEmpty: 'Niente da controllare',
      problemsEmptyHelp:
        'Polyfin controlla dischi, origini, guide, backup e operazioni. Tutto ciò che richiede la tua attenzione compare qui.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'Nuova versione',
      update: (version: string, running: string) =>
        `Polyfin ${version} è disponibile. Questo server esegue la versione ${running}.`,
      releaseNotes: 'Note di rilascio',
      open: 'Apri',
      openHealth: 'Apri Stato del sistema',
      serverTitle: 'Stato del server',
      version: 'Versione',
      database: 'Database',
      databaseSize: (size: string) => `${size} su disco`,
      cache: 'Cache',
      cacheOf: (limit: string) => `di ${limit}`,
      cacheNoLimit: 'nessun limite',
      cacheOff: 'Disattivata',
      cacheUnit: 'Cache in uso',
      graphics: 'Scheda grafica',
      graphicsNone: 'Nessuna',
      graphicsCpu: 'Le conversioni usano il processore',
      hdrSupported: 'HDR supportato',
    },
    getStarted: {
      title: 'Per iniziare',
      progress: (done: number, total: number) => `${done} su ${total} passaggi completati`,
      next: 'Prossimo',
      showSteps: (count: number) => `Tutti i ${count} passaggi`,
      hideSteps: 'Nascondi i passaggi',
      reopen: 'Mostra i passaggi di configurazione',
      skip: 'Salta questo passaggio',
      restore: 'Ripristina i passaggi saltati',
      dismiss: 'Nascondi',
      done: 'Fatto',
      todo: 'Da fare',
      steps: {
        metadata: {
          title: 'Aggiungi un addon di metadati',
          help: 'Dà ai titoli locandine, trame ed episodi.',
        },
        library: {
          title: 'Scegli le tue librerie',
          help: 'I cataloghi delle tue fonti che le app mostrano come librerie.',
        },
        users: {
          title: 'Crea utenti o un link di invito',
          help: 'Un account per ogni persona con cui condividi Polyfin.',
        },
        backups: {
          title: 'Esegui il backup del database ogni giorno',
          help: 'Una copia degli account, delle impostazioni e di ciò che tutti hanno guardato.',
        },
        secretKey: {
          title: 'Imposta POLYFIN_SECRET_KEY',
          help: 'Cifra le chiavi e le password che Polyfin memorizza. Impostala, poi riavvia.',
        },
        address: {
          title: 'Servi HTTPS o imposta un indirizzo pubblico',
          help: 'Le app fuori casa si connettono in sicurezza, e le notifiche rimandano a Polyfin.',
        },
        discovery: {
          title: 'Fai trovare Polyfin alle app della tua rete',
          help: 'Rispondi al rilevamento sulla rete locale con l’indirizzo che le app raggiungono.',
        },
      },
    },
    server: {
      restart: 'Riavvia',
      updateNow: 'Aggiorna ora',
      install: (version: string) => `Installa Polyfin ${version}`,
      downloading: (percent: number) => `Download: ${percent}%`,
      confirmWith: 'Conferma con',
      withPassword: 'Password',
      withCode: 'Codice in due passaggi',
      password: 'La tua password',
      code: 'Codice della tua app, o un codice di recupero',
      identityHelp: 'Ognuna di queste azioni lo chiede di nuovo.',
      restartTitle: 'Riavvia Polyfin',
      restartText:
        'Polyfin interrompe ciò che sta facendo, riproduzioni e registrazioni comprese, e termina. Le app si riconnettono appena risponde.',
      restartBy: {
        desktop: 'Polyfin Desktop lo riavvia da solo.',
        confirmed:
          'La politica di riavvio del suo container, o il suo gestore di servizi, lo riavvia, come confermato nelle impostazioni generali.',
      },
      unknownTitle: 'Polyfin potrebbe non tornare',
      unknown: {
        container:
          'Polyfin non vede la politica di riavvio del suo container. Senza una politica che lo riavvii, come unless-stopped o always, Polyfin resta fermo finché non viene avviato sull’host.',
        other:
          'Polyfin non sa se un gestore di servizi lo riavvia. Senza, Polyfin resta fermo finché non viene avviato sull’host.',
      },
      unknownHelp:
        'Una volta configurato, attiva «Polyfin viene riavviato quando si ferma» nelle impostazioni generali, e questo avviso scompare.',
      restartConfirm: 'Riavvia',
      restartAnyway: 'Riavvia comunque',
      stopsPlaybacks: (count: number) =>
        count === 1
          ? 'Questa riproduzione si interrompe:'
          : `Queste ${count} riproduzioni si interrompono:`,
      restarting: 'Riavvio…',
      waitingTitle: 'Polyfin si sta riavviando',
      waiting: 'In attesa che Polyfin risponda di nuovo…',
      waitingLong: (seconds: number) =>
        `Polyfin non risponde da ${seconds} secondi. Se niente lo riavvia, avvialo sull’host.`,
      secretTitle: 'Crea un nuovo segreto di firma',
      secretText:
        'Polyfin crea un nuovo segreto di firma, poi si riavvia: interrompe ciò che sta facendo, riproduzioni e registrazioni comprese, e termina. Tutti gli indirizzi di riproduzione, i link delle dirette, gli indirizzi delle immagini e i link di Configura che ha dato prima smettono di funzionare. Le app restano connesse, e richiedono ciò che riproducono appena risponde.',
      secretConfirm: 'Crea e riavvia',
      secretAnyway: 'Crea e riavvia comunque',
      installTitle: (version: string) => `Installa Polyfin ${version}`,
      installText:
        'Polyfin Desktop scarica la nuova versione e la verifica, poi ferma Polyfin, la installa e la avvia, come Installa Polyfin nel suo menu. Riproduzioni e registrazioni si fermano nel frattempo.',
      installConfirm: 'Installa',
      installing: 'Richiesta…',
      installWaitingTitle: (version: string) => `Installazione di Polyfin ${version}`,
      installStopping:
        'Polyfin si ferma per installare la nuova versione. In attesa che risponda di nuovo…',
      installFailed:
        'Polyfin Desktop non è riuscito a installare l’aggiornamento: la cartella dei log spiega perché. Polyfin continua come prima.',
      updateTitle: 'Aggiorna ora',
      updateText:
        'Polyfin chiede allo strumento di aggiornamento impostato nelle impostazioni generali di aggiornare ora. Cosa fa dopo dipende dallo strumento: se sostituisce il container di Polyfin, Polyfin si ferma per un momento.',
      updateConfirm: 'Invia la richiesta',
      sending: 'Invio…',
      answer: (status: number) => `Lo strumento di aggiornamento ha risposto HTTP ${status}.`,
      answerEmpty: 'La sua risposta non contiene testo.',
      watching:
        'Se lo strumento sostituisce il container di Polyfin, questa pagina si ricarica appena Polyfin risponde di nuovo.',
      gone: 'Polyfin si è fermato prima della risposta dello strumento: probabilmente lo sta sostituendo. In attesa che Polyfin risponda di nuovo…',
      tooSoon: 'È stato chiesto meno di un minuto fa. Riprova tra un momento.',
      close: 'Chiudi',
    },
    live: {
      title: 'In riproduzione',
      empty: 'Nessuna riproduzione in corso.',
      emptyHelp: 'Le riproduzioni dalle applicazioni Jellyfin compaiono qui entro pochi secondi.',
      autoRefresh: 'Aggiornamento ogni 3 secondi.',
      paused: 'In pausa',
      unknownTitle: 'Titolo non trovato',
      movie: (year: number) => (year > 0 ? `Film, ${year}` : 'Film'),
      liveChannel: 'Diretta',
      progress: (title: string) => `Posizione di riproduzione di ${title}`,
      remaining: (time: string) => `${time} rimanenti`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `di ${time}`,
      startedAt: (time: string) => `Iniziata ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} su ${device}` : device),
      sharedLink: 'Link condiviso',
      downloadOn: (app: string, device: string) =>
        app ? `Download, ${app} su ${device}` : 'Download',
      downloading: 'Download in corso',
      downloadProgress: (title: string) => `Avanzamento del download di ${title}`,
      downloadNotControllable:
        'Un download convertito per la visione offline. Si interrompe quando l’applicazione lo annulla.',
      howItPlays: 'Modalità di riproduzione',
      details: 'Dettagli',
      delivery: {
        directPlay: 'Riproduzione diretta',
        remux: 'Remux',
        conversion: 'Conversione',
        videoConversion: 'Conversione video',
        audioConversion: 'Conversione audio',
        trackConversion: 'Conversione audio',
        stream: 'Streaming',
      } as Record<string, string>,
      deliveryHelp: {
        directPlay: 'L’applicazione legge il file così com’è.',
        remux: 'Polyfin riconfeziona il file per l’applicazione, senza ricodificarlo.',
        conversion: 'Polyfin ricodifica ciò che l’applicazione non riesce a riprodurre.',
        videoConversion:
          'Polyfin converte il video, e anche l’audio se l’applicazione ne ha bisogno.',
        audioConversion: 'Polyfin converte solo l’audio. Il video viene inviato così com’è.',
        trackConversion: 'Polyfin converte il brano in un formato o un bitrate che l’app accetta.',
        stream:
          'Polyfin trasmette il file all’applicazione. I dettagli ricompaiono quando l’applicazione richiede altri dati.',
      } as Record<string, string>,
      why: 'Perché',
      source: 'Origine',
      sent: 'Inviato',
      encoder: 'Codificatore',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'CPU',
      copied: 'Copiato',
      toneMapped: 'Da HDR a SDR',
      burned: 'Sottotitoli impressi',
      qualityGroup: 'Gruppo di qualità',
      original: 'Originale',
      sizeLimit: 'Più piccolo dell’originale',
      qualityPlayed: 'Qualità riprodotta',
      switchedVersion: 'Versione di ripiego',
      bandwidth: {
        sent: (rate: string) => `${rate} verso l’app`,
        received: (rate: string) => `${rate} dalla fonte`,
        redirected: 'L’app legge la fonte da sé',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'Indirizzo dell’app',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'rete locale' : 'internet'}`,
        path: 'Percorso',
        throughPolyfin: 'Tramite Polyfin',
        sourceHost: 'Host della fonte',
        sourceSees: 'La fonte vede',
        polyfinNetwork: 'La rete di Polyfin',
        appNetwork: 'La rete dell’app',
        routes: {
          interface: (name: string) => `Interfaccia di rete ${name}`,
          proxy: (address: string) => `Proxy SOCKS5 ${address}`,
          wireguard: (server: string) => `Server WireGuard ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Add-on',
        torrent: 'Torrent',
        localFolder: 'Cartella locale',
        networkShare: 'Condivisione di rete',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 peer' : `${count} peer`),
      qualityAmong: (played: string, offered: string) => `${played}, tra ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `L’applicazione è scesa sotto ${height}`,
        gpu: (height: string) => `${height} al massimo: convertito dalla scheda grafica`,
        processor: (height: string) => `${height} al massimo: convertito dal processore`,
        toneMapping: (height: string) => `${height} al massimo: HDR convertito dal processore`,
        gpuToneMapping: (height: string) =>
          `${height} al massimo: la scheda grafica converte l’HDR in tempo solo fin lì`,
        qualityGroup: (height: string) => `Gruppo di qualità: ${height}`,
        serverMax: (height: string) => `Qualità massima dei video convertiti: ${height}`,
        app: (height: string) => `Qualità consentita dall’applicazione: ${height}`,
        appBitrate: (rate: string) => `Bitrate consentito dall’applicazione: ${rate}`,
        userBitrate: (rate: string) => `Qualità massima dell’utente: ${rate}`,
      },
      unknown: 'Sconosciuto',
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits} bit`,
      stop: 'Interrompi',
      stopFor: (user: string) => `Interrompi la riproduzione di ${user}`,
      stopTitle: 'Interrompere questa riproduzione?',
      stopConfirm: (user: string, title: string) =>
        `Interrompere «${title}» sul dispositivo di ${user}? L’applicazione smette subito di riprodurre.`,
      stopped: 'È stato chiesto all’applicazione di interrompere.',
      message: 'Invia un messaggio',
      messageTo: (user: string) => `Invia un messaggio a ${user}`,
      messageLabel: (device: string) => `Messaggio da mostrare su ${device}`,
      messageHint: 'Mostrato sul dispositivo per 10 secondi. Massimo 500 caratteri.',
      send: 'Invia',
      messageSent: 'Messaggio inviato.',
      notControllable: 'Questa applicazione non accetta il controllo remoto.',
      sharedNotControllable:
        'Un ospite che guarda tramite un link di condivisione. Per interromperlo, revoca il link nella pagina dell’utente.',
    },
    reasons: {
      ContainerNotSupported: 'Formato del file non supportato',
      VideoCodecNotSupported: 'Codec video non supportato',
      AudioCodecNotSupported: 'Codec audio non supportato',
      SubtitleCodecNotSupported: 'Formato dei sottotitoli non supportato',
      AudioIsExternal: 'Audio in un file separato',
      SecondaryAudioNotSupported: 'Seconda traccia audio non supportata',
      VideoProfileNotSupported: 'Profilo video non supportato',
      VideoLevelNotSupported: 'Livello video non supportato',
      VideoResolutionNotSupported: 'Risoluzione troppo alta',
      VideoBitDepthNotSupported: 'Profondità di bit video non supportata',
      VideoFramerateNotSupported: 'Frequenza dei fotogrammi non supportata',
      RefFramesNotSupported: 'Troppi fotogrammi di riferimento',
      AnamorphicVideoNotSupported: 'Video anamorfico non supportato',
      InterlacedVideoNotSupported: 'Video interlacciato non supportato',
      VideoCodecTagNotSupported: 'Tag del codec video non supportato',
      VideoBitrateNotSupported: 'Bitrate video troppo alto',
      AudioChannelsNotSupported: 'Troppi canali audio',
      AudioProfileNotSupported: 'Profilo audio non supportato',
      AudioSampleRateNotSupported: 'Frequenza di campionamento audio non supportata',
      AudioBitDepthNotSupported: 'Profondità di bit audio non supportata',
      AudioBitrateNotSupported: 'Bitrate audio troppo alto',
      ContainerBitrateExceedsLimit: 'Oltre il limite di bitrate',
      UnknownVideoStreamInfo: 'Video non descritto',
      UnknownAudioStreamInfo: 'Audio non descritto',
      DirectPlayError: 'Riproduzione diretta non riuscita',
      VideoRangeTypeNotSupported: 'HDR non supportato',
      StreamCountExceedsLimit: 'Troppe tracce',
    } as Record<string, string>,
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'Tu',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `Stai guardando ${title} su ${device}.`,
      lede: 'Approva un dispositivo con Quick Connect, scegli le tue fonti e imposta il tuo account.',
      sourceCount: (count: number) =>
        count === 0 ? 'Ancora nessuna' : count === 1 ? '1 fonte' : `${count} fonti`,
    },
    activity: {
      title: 'Attività recente',
      openLog: 'Apri il registro',
      empty: 'Ancora nessuna attività.',
      emptyHelp:
        'Accessi, riproduzioni e modifiche al server compaiono qui man mano che avvengono.',
      warning: 'Avviso',
      error: 'Errore',
      filter: 'Mostra',
      filters: {
        all: 'Tutto',
        problems: 'Problemi',
        signIns: 'Accessi',
        backOnline: 'Di nuovo online',
        playback: 'Riproduzione',
        users: 'Utenti',
        server: 'Server e add-on',
        recordings: 'Registrazioni',
      },
      search: 'Cerca in tutta l’attività',
      user: 'Utente',
      allUsers: 'Tutti gli utenti',
      more: 'Altro',
      moreFilters: 'Altri filtri',
      listLabel: 'Ultimi eventi',
      noMatch: 'Nessun evento corrispondente.',
      noMatchHelp: 'Scegli un altro filtro o cancella la ricerca.',
      count: (shown: number, total: number) =>
        `${shown} ${shown === 1 ? 'evento' : 'eventi'} su ${total}.`,
      autoRefresh: 'Si aggiorna ogni 15 secondi.',
    },
  },
}

export default home
