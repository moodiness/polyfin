import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
    diagnostics: {
      title: 'Diagnostica',
      help: (limit: number) =>
        `Fino a ${limit} richieste PlaybackInfo nelle ultime 24 ore, cancellate al riavvio. Le app possono richiedere un titolo senza riprodurlo.`,
      refresh: 'Aggiorna',
      allApps: 'Tutte le app',
      empty: 'Ancora nessuna richiesta',
      emptyHint: 'Apri un titolo in un’app Jellyfin e aggiorna la pagina.',
      requests: 'Richieste',
      errors: 'Errori',
      confirmed: 'Riproduzioni segnalate',
      switches: 'Cambi di origine',
      timings: 'Tempi di avvio',
      stage: 'Fase',
      samples: 'Campioni',
      median: 'Mediana',
      preparation: 'Origine selezionata',
      firstByte: 'Primo byte multimediale inviato',
      report: 'Prima segnalazione dell’app',
      explanation:
        'Ogni fase di preparazione mostra la propria durata. La selezione include l’analisi. L’attesa del contenuto inizia alla richiesta del file o del segmento. Gli altri tempi partono da PlaybackInfo. Contano solo le fasi osservate. Il primo byte può precedere la prima immagine. P95 copre il 95% dei campioni.',
      changes: {
        title: 'Cambiamenti recenti nella riproduzione',
        compare: 'Confronta richieste',
        hide: 'Nascondi confronto',
        latest: 'Ultime richieste',
        previous: 'Richieste precedenti',
        failures: (now: number, before: number, n: number) =>
          `Sono fallite ${now} delle ultime ${n} richieste, rispetto a ${before} delle ${n} precedenti.`,
        timing: (now: string, before: string, n: number) =>
          `La mediana delle ultime ${n} richieste è salita a ${now} ms, rispetto a ${before} ms delle ${n} precedenti.`,
        mixed: 'Apri le richieste non riuscite per vedere ogni errore e il controllo suggerito.',
        preparation: 'Confronta le versioni provate e la durata di ogni fase di preparazione.',
        lookupMs:
          'La verifica del titolo e dei permessi richiede più tempo. Controlla il carico del server e i tempi di risposta del database.',
        sourcesMs:
          'La ricerca delle origini richiede più tempo. Verifica quanto impiegano la libreria o le estensioni a restituire le versioni.',
        selectionMs:
          'La selezione richiede più tempo. Confronta il numero di versioni provate e il tempo di analisi.',
        mediaWaitMs:
          'Verifica il tempo di risposta dell’origine e, in caso di conversione, il carico del transcodificatore.',
      },
      recent: 'Richieste recenti',
      all: 'Tutte',
      noFailures: 'Nessun errore per questa selezione.',
      lookup: 'Titolo e autorizzazioni',
      sources: 'Ricerca delle origini',
      selection: 'Selezione con analisi',
      analysis: 'Di cui analisi dell’ultima versione',
      mediaWait: 'Dalla richiesta del contenuto al primo byte',
      stop: 'Fine sessione',
      tries: 'Versioni provate',
      switched: 'Origine cambiata',
      unknown: 'Titolo sconosciuto',
      states: {
        prepared: 'Preparata',
        served: 'Dati inviati',
        reported: 'Segnalata',
        stopped: 'Interrotta',
        failed: 'Errore',
        cancelled: 'Annullata',
      },
      helpFor: {
        app_error:
          'L’app ha segnalato un errore di riproduzione. Prova un’altra app o una traccia diversa per questo titolo.',
        no_compatible_stream:
          'Nessun flusso compatibile. Controlla le versioni del titolo e i permessi di conversione dell’utente.',
        limit:
          'Limite di riproduzione o del fornitore raggiunto. Verifica i flussi attivi prima di riprovare.',
        stream_error: 'Flusso interrotto. Verifica l’origine e il transcodificatore in Stato.',
        unreleased: 'Questo titolo attende l’uscita digitale. Controlla la data.',
        timeout:
          'Tempo limite dell’app scaduto. Prova un’altra versione o controlla il torrent in Stato.',
        request_error:
          'Preparazione non riuscita. Controlla il registro del server all’ora della richiesta.',
      },
    },
    title: 'Statistiche',
    description:
      'Come viene usato il server: ore guardate e ascoltate, titoli, brani, applicazioni e dispositivi, e come i video arrivano alle applicazioni. Gli audiolibri non vengono conteggiati.',
    shown: 'Mostra',
    shownNames: { video: 'Video', music: 'Musica' },
    period: 'Periodo',
    periods: { '7d': '7 giorni', '30d': '30 giorni', year: 'Anno', all: 'Tutto' },
    user: 'Utente',
    allUsers: 'Tutti gli utenti',
    exportCsv: 'Esporta CSV',
    historyOff: {
      server:
        'La cronologia di riproduzione è disattivata: le nuove riproduzioni non vengono conteggiate.',
      own: 'La cronologia di riproduzione è disattivata su questo server: le nuove riproduzioni non vengono conteggiate.',
    },
    openSettings: 'Apri Impostazioni › Riproduzione',
    empty: {
      video: 'Nessuna riproduzione in questo periodo',
      music: 'Nessun ascolto in questo periodo',
    },
    emptyHint: {
      video:
        'I video riprodotti per almeno 10 secondi in un’applicazione Jellyfin compaiono qui una volta interrotti.',
      music:
        'Un brano conta dopo essere stato riprodotto per metà della sua durata o per 4 minuti, come per gli scrobble. I brani ascoltati compaiono qui una volta interrotti.',
    },
    figures: {
      played: 'Ore guardate',
      plays: 'Riproduzioni',
      users: 'Utenti',
      sent: 'Dati inviati',
      received: 'Dati ricevuti',
    },
    receivedHelp:
      'I dati ricevuti sono ciò che l’intero server ha letto dalle sue fonti nei giorni del periodo. Le letture servite dalla cache delle origini non sono contate.',
    perDay: 'Ore guardate al giorno',
    perMonth: 'Ore guardate al mese',
    perUser: 'Ore guardate per utente',
    movies: 'Film più riprodotti',
    series: 'Serie TV più riprodotte',
    channels: 'Canali più riprodotti',
    apps: 'Applicazioni',
    devices: 'Dispositivi',
    methods: 'Come vengono riprodotti i video',
    methodNames: {
      direct_play: 'Riproduzione diretta',
      direct_stream: 'Remux',
      conversion: 'Conversione',
      video_conversion: 'Conversione video',
      audio_conversion: 'Conversione audio',
      '': 'Sconosciuto',
    },
    hours: 'Orari di maggiore attività',
    hoursHelp: 'Ore guardate in ogni ora della settimana, nel tuo fuso orario.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}: ${time}`,
    plays: (count: number) => (count === 1 ? '1 riproduzione' : `${count} riproduzioni`),
    users: (count: number) => (count === 1 ? '1 utente' : `${count} utenti`),
    share: (percent: string) => `${percent} delle riproduzioni`,
    none: 'Nessuno in questo periodo.',
    unknownApp: 'Applicazione sconosciuta',
    unknownDevice: 'Dispositivo sconosciuto',
    bar: (label: string, time: string) => `${label}: ${time}`,
    history: 'Riproduzioni recenti',
    historyEmpty: 'Nessuna riproduzione in questo periodo.',
    columns: {
      played: 'Durata riprodotta',
      sent: 'Dati inviati',
    },
    appOn: (app: string, device: string) => (app && device ? `${app} su ${device}` : app || device),
    shared: 'Condiviso',
    sharedHelp: 'Riprodotto da un ospite tramite un link di condivisione',
    sharedLink: 'Link condiviso',
    webBrowser: 'Browser web',
    showMore: 'Mostra altro',
    loadingMore: 'Caricamento…',
    music: {
      figures: { played: 'Ore ascoltate', listens: 'Ascolti' },
      perDay: 'Ore ascoltate al giorno',
      perMonth: 'Ore ascoltate al mese',
      perUser: 'Ore ascoltate per utente',
      artists: 'Artisti più ascoltati',
      albums: 'Album più ascoltati',
      songs: 'Brani più ascoltati',
      hours: 'Quando suona la musica',
      hoursHelp:
        'Ore ascoltate in ogni ora della settimana, nel tuo fuso orario. Ogni brano conta nell’ora in cui è iniziato.',
      listens: (count: number) => (count === 1 ? '1 ascolto' : `${count} ascolti`),
      history: 'Ascolti recenti',
      historyEmpty: 'Nessun ascolto in questo periodo.',
      columns: { played: 'Ascoltato' },
    },
  },
}

export default statistics
