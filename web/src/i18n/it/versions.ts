import type en from '../en/versions'

const versions: typeof en = {
  versions: {
    versionCodecs: {
      av1: 'AV1',
      hevc: 'HEVC (H.265)',
      vp9: 'VP9',
      h264: 'H.264 (AVC)',
      vc1: 'VC-1',
      mpeg4: 'MPEG-4 Parte 2 (Xvid, DivX)',
      mpeg2video: 'MPEG-2',
    },
    releaseKinds: {
      cam: 'Copie da videocamera (CAM, HDCAM)',
      telesync: 'Telesync (TS, HDTS, TELESYNC)',
      telecine: 'Telecine (TC, TELECINE)',
      screener: 'Screener (SCR, DVDSCR)',
      early: 'Copie anticipate (R5, WORKPRINT)',
    },
    title: 'Versioni',
    description:
      'Guarda che cosa diventa ogni stream che gli add-on elencano per un film o un episodio, come vengono offerti a un utente, e fissa o blocca le versioni.',
    asUser: 'Come utente',
    asUserHelp:
      'Le versioni dipendono dall’utente: i suoi add-on, i torrent, il suo gruppo di qualità, i suoi filtri delle versioni e la sua lingua audio.',
    you: (name: string) => `${name} (tu)`,
    recentTV: 'Titoli recenti sulla TV',
    noRecentTV:
      'Nessuna risposta TV recente per questo account. Apri un film o un episodio in Moonfin o Jellyfin per Android TV e controlla di nuovo.',
    find: 'Trova un titolo',
    search: 'Film o serie',
    searchHelp: 'Cerca nelle librerie che vede questo utente. Una serie elenca i suoi episodi.',
    searchPlaceholder: 'Un film o una serie',
    searchButton: 'Cerca',
    searching: 'Ricerca…',
    noTitles: 'Nessun film o serie trovato.',
    titlesFound: (term: string) => `Titoli trovati per «${term}»`,
    episodesOf: (name: string) => `Episodi di ${name}`,
    noEpisodes: 'Nessun episodio.',
    back: 'Indietro',
    everywhere: 'Bloccati per tutti i titoli',
    everywhereHelp:
      'Nessuna versione di questi file viene elencata per nessun titolo. Il blocco di un solo titolo compare nella sua pagina.',
    noBlocks: 'Nessun file è bloccato per tutti i titoli.',
    backToSearch: 'Versioni',
    askAgain: 'Richiedi agli add-on',
    askedAgain: 'Gli add-on vengono interpellati di nuovo.',
    askedLately: 'Gli add-on sono stati interpellati da poco: riprova tra qualche secondo.',
    pending: (count: number) =>
      count === 1 ? '1 add-on è ancora interpellato…' : `${count} add-on sono ancora interpellati…`,
    pendingStopped: (count: number) =>
      count === 1
        ? 'Nulla è cambiato da un minuto, quindi la pagina non si aggiorna più: 1 add-on è ancora interpellato.'
        : `Nulla è cambiato da un minuto, quindi la pagina non si aggiorna più: ${count} add-on sono ancora interpellati.`,
    checkAgain: 'Controlla di nuovo',
    order: 'Come sono ordinate le versioni',
    orderNone: 'L’ordine degli add-on: «Ordina le versioni per» non ha alcun criterio.',
    orderBy: (criteria: string) => `Ordina le versioni per: ${criteria}.`,
    group: (height: number) => `Gruppo di qualità: ${height}p.`,
    keptAll:
      'Le regole di occultamento nasconderebbero ogni versione, quindi non ne nascondono nessuna.',
    filtersKeptAll:
      'I filtri delle versioni dell’utente nasconderebbero ogni versione lasciata dalle regole di occultamento, quindi non ne nascondono nessuna.',
    closest: 'Nessuna versione rientra nel gruppo di qualità: le altezze più vicine vengono prima.',
    pin: 'Versione fissata',
    noPin:
      'Nessuna versione è fissata. Una versione fissata viene prima per ogni utente, nelle pagine dei titoli e in riproduzione, finché un add-on la elenca; una versione scelta nel menu delle versioni viene comunque riprodotta.',
    pinnedBy: (name: string) => (name === '' ? 'Fissata' : `Fissata da ${name}`),
    pinMissing: 'Nessun add-on elenca questo file ora: vale l’ordine abituale.',
    unpin: 'Rimuovi fissaggio',
    pinAction: 'Fissa',
    pinned: 'Fissata',
    pinDone: 'Versione fissata.',
    unpinDone: 'Versione non più fissata.',
    sources: 'Stream per fonte',
    menus: 'Ultime risposte alle app TV',
    menusHelp:
      'Le ultime cinque schede di questo account, dalla più recente. Il tempo indica la preparazione della lista delle versioni. Se lo stesso televisore richiede una lista per la riproduzione entro due minuti, puoi confrontare le due risposte. L’app può filtrare le liste.',
    menuPlayback: 'Risposta per la riproduzione',
    menuPending: 'Fonti in attesa',
    menuIncomplete: 'Richiesta a una fonte non riuscita',
    menuCounts: (total: number, tracks: number) =>
      `${total} ${total === 1 ? 'versione' : 'versioni'} · ${tracks} con tracce`,
    menuPrevious: (count: number) => `Elenco completo precedente · ${count}`,
    menuRemembered: {
      first: 'Scelta salvata al primo posto',
      later: 'Scelta salvata più in basso',
      missing: 'Scelta salvata assente',
    },
    tvReport: {
      app: 'App TV (facoltativa)',
      omit: 'Ometti le osservazioni sulla TV',
      unknown: 'Non verificato',
      sent: (count: number) =>
        `Ultimo elenco inviato da Polyfin a questa app · ${count} ${count === 1 ? 'versione' : 'versioni'}`,
      noResponse:
        'Nessuna risposta recente per questa app e questo titolo. In Versioni, seleziona l’account e apri la scheda corretta in Titoli recenti sulla TV.',
      counter: 'Contatore delle versioni sulla TV',
      visible: 'Versioni visibili nel menu della TV',
      remembered: 'Scelta salvata nel menu della TV',
      play: 'Premendo Riproduci sulla TV',
      played: {
        saved: 'Si avvia la versione salvata',
        other: 'Si avvia un’altra versione',
        none: 'La riproduzione non si avvia',
      },
    },
    lastLookup: (ms: string) => `Ultima ricerca in ${ms} ms`,
    sourceStates: {
      known: 'Ha risposto',
      stale: 'Scaduta, richiesta di nuovo',
      failed: 'Fallita di recente',
      asked: 'In richiesta',
    },
    embedded: 'Nella descrizione del titolo',
    embeddedSource: (source: string) => `${source}, nella descrizione del titolo`,
    repeatedSource: (name: string, place: number) => `${name} (${place})`,
    noStreams: 'Non ha elencato alcuno stream.',
    silentSources: (count: number, formatted: string) =>
      count === 1
        ? '1 fonte non ha elencato alcuno stream'
        : `${formatted} fonti non hanno elencato alcuno stream`,
    silentFailed: (count: number, formatted: string) =>
      count === 1 ? '1 fallita di recente' : `${formatted} fallite di recente`,
    noSources: 'Nessun add-on elenca stream per questo titolo.',
    steps: {
      offered: (place: number) => `Versione ${place}`,
      nothing: 'Niente da riprodurre',
      torrents: 'Torrent disattivati per questo utente',
      blocked: 'Bloccato',
      duplicate: 'Stesso file elencato prima',
      mirror: 'Mirror',
      failed: 'Fallita di recente',
      hidden: 'Nascosta da una regola',
      filtered: 'Nascosta da un filtro',
      group: 'Sopra il gruppo di qualità',
    },
    stepHelp: {
      nothing:
        'Una pagina web, un video di un altro sito o un avviso: niente che Polyfin riproduca.',
      torrents:
        'Riproduci stream torrent è disattivato, oppure l’utente non può riprodurre stream torrent (Impostazioni › Torrent).',
      duplicate:
        'Lo stesso nome di file e la stessa dimensione, elencati prima: una sola versione.',
      mirror:
        'Lo stesso file di un altro add-on, tenuto come mirror nascosto: una riproduzione prosegue da lì quando la fonte della versione fallisce.',
      group: 'Il gruppo di qualità dell’utente esclude le versioni più alte finché una rientra.',
    },
    filters: {
      group: (group: string, what: string) => `Nascosta dal gruppo ${group}: ${what}`,
      user: (what: string) => `Nascosta dai filtri di questo utente: ${what}`,
      larger: (gigabytes: string) => `più grande di ${gigabytes} GB`,
      codec: (codec: string) => `codec video ${codec}`,
      release: (kind: string) => `release di bassa qualità, ${kind}`,
      words: (word: string) => `etichetta che contiene «${word}»`,
      language: (languages: string) => `audio solo in ${languages}, fuori dalle lingue mantenute`,
    },
    rules: {
      elsewhere: (marker: string) => `Nomina un altro titolo (${marker})`,
      larger: (gigabytes: string) => `Nascondi le versioni più grandi di ${gigabytes} GB`,
      codec: (codec: string) => `Nascondi questi codec video: ${codec}`,
      release: (kind: string) => `Nascondi le release di bassa qualità: ${kind}`,
      words: (word: string) => `Nascondi le versioni le cui etichette contengono «${word}»`,
      label: (text: string) =>
        `Regole sulle etichette: nascondi le versioni riconosciute da «${text}»`,
      other: (rule: string, detail: string) => (detail === '' ? rule : `${rule}: ${detail}`),
      none: 'Nascosta da una regola cambiata nel frattempo',
    },
    unstarted: 'Non è partita di recente: le riproduzioni che non scelgono una versione la saltano',
    labelsAsRead: 'Etichette:',
    facts: 'Che cosa sanno le regole:',
    analyzed: 'Analizzata',
    multi: 'MULTI',
    tiers: { disc: 'Copia del disco', bluray: 'Blu-ray', web: 'Web', dvd: 'DVD', tv: 'TV' },
    lossless: 'Lossless',
    objectAudio: 'Atmos o DTS:X',
    reliability: {
      neutral: 'Nessuna tendenza chiara',
      reliable: 'Fonte affidabile',
      failures: 'Problemi di riproduzione frequenti',
      device: 'Errori ripetuti del lettore',
      slow: 'Avvio lento',
      bitrate: 'Velocità osservata inferiore a quella richiesta',
      observations: (count: number) => `Tentativi ${count}`,
      failed: (count: number) => `Avvii non riusciti ${count}`,
      interrupted: (count: number) => `Interruzioni ${count}`,
      stalled: (count: number) => `Analisi bloccate ${count}`,
      mean: (value: string) => `Avvio medio ${value} ms`,
      peak: (value: string) => `Velocità di picco ${value} Mbit/s`,
    },
    perMinute: (megabytes: number) => `${megabytes} MB/min`,
    labelRules: (rules: string[], score: number) =>
      `Regole sulle etichette che corrispondono: ${rules.map((rule) => `«${rule}»`).join(', ')}; punteggio ${score > 0 ? '+' : ''}${score}`,
    block: 'Blocca',
    blockTitle: 'Blocca questo file',
    blockScope: 'Bloccalo per',
    scopeTitle: 'Questo titolo',
    scopeEverywhere: 'Tutti i titoli',
    scopeHelp:
      'Tutti i titoli blocca questo nome di file e questa dimensione ovunque un add-on li elenchi. Nessuna versione di un file bloccato viene elencata o riprodotta; le regole di occultamento non nascondono mai tutte le versioni, un blocco sì.',
    reason: 'Motivo',
    reasonHelp: (max: number) => `Perché, per il prossimo amministratore. Fino a ${max} caratteri.`,
    blocked: 'Bloccato',
    blockedBy: (name: string, reason: string) =>
      [name === '' ? 'Bloccato' : `Bloccato da ${name}`, reason].filter(Boolean).join(': '),
    blockedEverywhere: 'Per tutti i titoli',
    unblock: 'Sblocca',
    blockDone: 'File bloccato.',
    unblockDone: 'File sbloccato.',
    titleBlocks: 'Bloccati per questo titolo',
    noTitleBlocks: 'Nessun file è bloccato per questo titolo.',
    analyze: 'Analizza ora',
    analyzeDone: 'Versione analizzata.',
    analysisFailed: (why: string) => `Non è stato possibile analizzarla: ${why}`,
    thumbnails: 'Miniature',
    thumbnailStates: {
      none: 'Nessuna per ora',
      waiting: 'In attesa',
      working: 'In creazione',
      made: (count: number) => `${count} ${count === 1 ? 'creata' : 'create'}`,
      failed: 'Non riuscita, si riprova alla prossima riproduzione',
    },
    thumbnailsCannot: {
      no_index: 'Impossibile crearle: il file non ha un indice',
      unreadable: 'Impossibile crearle: il file non si può leggere',
      no_video: 'Impossibile crearle: nessun video',
    },
    makeAgain: 'Crea di nuovo',
    makeAgainDone: 'Le sue miniature verranno create di nuovo.',
    decisions: 'Ultime riproduzioni',
    decisionsHelp:
      'Che cosa hanno provato le ultime riproduzioni di questo titolo, per qualsiasi utente. Conservate fino al riavvio.',
    noDecisions: 'Nessuna riproduzione dall’avvio del server.',
    decisionBy: (user: string, device: string, app: string) =>
      [user, device, app].filter(Boolean).join(' · '),
    picked: 'Scelta nel menu delle versioni',
    noneChosen: 'Nessuna versione riprodotta',
    deliveries: {
      directPlay: 'riproduzione diretta',
      directStream: 'stream diretto',
      converted: 'convertita',
    },
    outcomes: {
      plays: 'si riproduce',
      unreadable: 'non è stato possibile leggerla',
      unstarted: 'il torrent non è partito',
      torrentCap: 'giravano tanti torrent quanti consentiti',
      conversionCap: 'giravano tante conversioni quante consentite',
      unplayable: 'richiede una conversione che l’utente non ha, o supera i suoi limiti',
      notAnalyzed: 'non analizzata prima, quindi non provata',
      passed: 'ancora in lettura quando la riproduzione è andata avanti',
    },
    entries: 'Voci del provider',
    entriesHelp:
      'Le voci del provider IPTV che condividono l’ID TMDB di questo titolo, prima le sue versioni. L’ID TMDB di un provider può essere sbagliato: una voce tenuta separata diventa un titolo a sé, e ciò che gli utenti hanno fatto con il gruppo resta al gruppo. Quando la prima voce è tenuta separata, conserva questo titolo e ciò che gli utenti ne hanno fatto, e le altre diventano un nuovo titolo.',
    firstEntry: 'Prima voce',
    keptApart: 'Tenuta separata',
    notListed: 'Non più elencata',
    keepApart: 'Tieni separata',
    groupAgain: 'Raggruppa di nuovo',
    keepApartTitle: (name: string) => `Tenere separata «${name}»?`,
    keepApartOther:
      'Questa voce diventa un titolo a sé, con i propri identificativi. Ciò che gli utenti hanno fatto con il gruppo resta al gruppo.',
    keepApartFirst:
      'Questa è la prima voce: conserva questo titolo, i suoi identificativi e ciò che gli utenti ne hanno fatto. Le altre voci diventano un nuovo titolo, a cui passa ciò che i loro utenti ne hanno fatto.',
    keptApartDone: 'La voce è tenuta separata.',
    groupedAgainDone: 'La voce è di nuovo raggruppata.',
    notFound: 'Questo titolo non si trova per questo utente.',
  },
}

export default versions
