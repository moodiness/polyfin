import type en from '../en/iptv'

const iptv: typeof en = {
  iptv: {
    address: 'Indirizzo',
    lastFetch: 'Ultimo download riuscito',
    nextFetch: 'Prossimo tentativo',
    failures: 'Errori consecutivi',
    never: 'Mai',
    errors: {
      unreachable:
        'L’ultimo download non è riuscito: impossibile raggiungere il server. I canali precedenti vengono mantenuti.',
      private_network:
        'L’ultimo download non è riuscito: questo indirizzo si trova su una rete locale. Solo gli amministratori possono usare indirizzi di questo tipo.',
      too_large:
        'L’ultimo download non è riuscito: l’elenco è troppo grande. I canali precedenti vengono mantenuti.',
      malformed:
        'L’ultimo download non è riuscito: il server non ha restituito un elenco canali oppure ha rifiutato l’accesso. I canali precedenti vengono mantenuti.',
      rate_limited:
        'Il fornitore ha chiesto di attendere prima di scaricare di nuovo la lista. I canali precedenti vengono mantenuti.',
      file_unreadable:
        'L’ultimo download non è riuscito: il file non c’è più, o Polyfin non può più leggerlo. I canali precedenti vengono mantenuti.',
      file_refused:
        'L’ultimo download non è riuscito: solo gli amministratori possono usare un file del server. I canali precedenti vengono mantenuti.',
    } as Record<string, string>,
  },
  lineup: {
    open: 'Apri l’origine',
    description:
      'Cosa importa questa origine e come lo mostrano le applicazioni Jellyfin: i suoi canali di Diretta TV, con ordine, nomi e guide dei programmi, e i suoi film e serie TV.',
    backMine: 'Torna alle mie origini',
    notFoundTitle: 'Origine non trovata',
    reset: 'Ripristina',
    unmappedNotice: (count: string) => `${count} canali non hanno una guida.`,
    openMapping: 'Apri l’abbinamento',
    archivedNotice: (count: number, formatted: string) =>
      count === 1
        ? 'Un canale conserva i programmi passati: le applicazioni Jellyfin li riproducono da Replay.'
        : `${formatted} canali conservano i programmi passati: le applicazioni Jellyfin li riproducono da Replay.`,
    openArchived: 'Visualizzali',
    channelsEmpty: 'Ancora nessun canale',
    channelsEmptyHelp:
      'L’elenco non è stato scaricato, oppure non viene importato nulla. Scaricalo di nuovo dall’intestazione, oppure cambia cosa importare.',
    guidesNoneHelp: 'Aggiungi qui sotto l’indirizzo di una guida XMLTV, poi salva.',
    dragHandle: (name: string) => `Trascina ${name}`,
    guideErrors: {
      unreachable:
        'L’ultimo recupero non è riuscito: impossibile scaricare la guida. Controlla l’indirizzo e riprova.',
      private_network:
        'L’ultimo recupero non è riuscito: questa guida si trova a un indirizzo della rete locale. Solo gli amministratori possono usare indirizzi di questo tipo.',
      too_large: 'L’ultimo recupero non è riuscito: la guida supera i 300 MB.',
      malformed: 'L’ultimo recupero non è riuscito: questo file non è una guida XMLTV.',
      channels_unreachable:
        'Polyfin ha salvato la guida, ma l’elenco dei canali non era disponibile. Quando sarà di nuovo disponibile, potrai associare i canali alla guida salvata.',
      rate_limited: 'Il fornitore ha chiesto di attendere prima di scaricare di nuovo la guida.',
      file_unreadable:
        'L’ultimo recupero non è riuscito: il file non c’è più, o Polyfin non può più leggerlo.',
      file_refused:
        'L’ultimo recupero non è riuscito: solo gli amministratori possono usare un file del server.',
      empty:
        'La nuova guida non contiene programmi utilizzabili. Polyfin ha conservato la guida precedente e riproverà più tardi.',
    } as Record<string, string>,
    sectionsLabel: 'Sezioni',
    sections: {
      summary: 'Riepilogo',
      options: 'Opzioni di importazione',
      categories: 'Categorie',
      channels: 'Canali',
      guides: 'Guide',
      mapping: 'Abbinamento delle guide',
    },
    close: 'Chiudi',
    pager: {
      label: 'Pagine',
      labelEnd: 'Pagine, sotto l’elenco',
      range: (from: string, to: string, total: string) => `${from}–${to} di ${total}`,
      previous: 'Precedente',
      next: 'Successiva',
    },
    summary: {
      categories: 'Categorie attive',
      shown: 'Canali mostrati',
      mappedOf: (mapped: string, total: string) => `${mapped} di ${total} con una guida`,
      shownOf: (shown: string, total: string) => `${shown} mostrati di ${total}`,
      mapped: 'Con una guida',
      entries: 'Voci in diretta',
      listTitle: 'Elenchi',
      refreshHelp:
        'Scarica di nuovo gli elenchi (l’elenco in diretta e, se importati, quelli di film e serie TV), poi aggiorna l’elenco dei canali, l’abbinamento delle guide e le librerie. Le tue modifiche vengono mantenute per ogni canale ancora presente nell’elenco.',
      refresh: 'Scarica di nuovo',
      refreshing: 'Download in corso…',
      refreshed: 'Gli elenchi sono stati scaricati di nuovo e l’origine è stata aggiornata.',
      vodTitle: 'Film e serie TV',
      movies: 'Film importati',
      series: 'Serie TV importate',
      episodes: 'Episodi noti',
      vodShort: (movies: string, series: string) => `${movies} film e ${series} serie TV importati`,
      lastAttempt: 'Ultimo tentativo',
      allChannels: (count: string) => `Tutti i ${count} canali`,
      hidden: 'Nascosto',
      noGuide: 'Senza guida',
    },
    descriptions: {
      title: 'Descrizioni dai metadati',
      counts: (described: string, titles: string, notFound: string, noId: string) =>
        `${described} titoli descritti su ${titles} con id TMDB o IMDb, ${notFound} non trovati dagli add-on dei metadati, ${noId} senza id`,
      failing: (count: number, figure: string) =>
        count === 1
          ? '1 titolo non è riuscito: verrà riprovato in una descrizione successiva, trascorsa la sua attesa.'
          : `${figure} titoli non sono riusciti: verranno riprovati in una descrizione successiva, trascorsa la loro attesa.`,
      start: 'Descrivi i titoli ora',
      stop: 'Interrompi le descrizioni',
      started: 'I titoli vengono descritti in background.',
      ended: 'La descrizione dei titoli è terminata.',
      memberHelp:
        'I titoli vengono descritti dagli add-on dei metadati quando vengono aperti. Solo gli amministratori descrivono i titoli in background.',
      help: 'Descrive in background, con gli add-on dei metadati, i titoli di cui l’elenco del provider dà l’id TMDB o IMDb e che non sono ancora descritti, come farebbe aprirli. Un titolo che gli add-on non trovano mantiene il nome del provider.',
      nothingWaiting:
        'Ogni titolo con id TMDB o IMDb è descritto, o attende prima di essere riprovato.',
      enrichmentOff:
        'I titoli non sono descritti dagli add-on dei metadati: attivalo in Opzioni di importazione.',
      confirmTitle: (count: number, figure: string) =>
        count === 1
          ? 'Descrivere 1 titolo con gli add-on dei metadati?'
          : `Descrivere ${figure} titoli con gli add-on dei metadati?`,
      confirmBody: (pace: string, span: string, named: boolean) =>
        `Un titolo ogni ${pace} secondi: circa ${span} a questo ritmo.` +
        (named ? ' I titoli trovati prendono il nome dell’add-on in ogni app.' : ''),
      queued: 'In attesa di descrivere i titoli',
      running: (done: string, titles: string) => `Descrizione dei titoli: ${done} su ${titles}`,
      progress: 'Avanzamento delle descrizioni',
      stopped: (done: string, titles: string) => `Interrotto a ${done} su ${titles}`,
      failed: 'Non è stato possibile descrivere i titoli',
    },
    tuner: {
      title: 'Tuner',
      help: 'Il tuner riproduce tanti canali contemporaneamente quanti sono i suoi tuner. Più spettatori dello stesso canale condividono un tuner; una registrazione prende il tuner di un canale che è solo guardato.',
      model: 'Modello',
      device: 'ID dispositivo',
      tuners: 'Tuner',
      tunersHelp: 'Canali riprodotti contemporaneamente',
      favoritesSaved: (on: boolean): string =>
        on
          ? 'Vengono mantenuti solo i canali preferiti del tuner.'
          : 'Vengono mantenuti tutti i canali del tuner.',
      scan: 'Cerca canali',
      scanHelp:
        'Il tuner cerca di nuovo i canali sulle sue frequenze: richiede alcuni minuti e tiene occupati i suoi tuner. Al termine della scansione i suoi canali vengono riletti.',
      scanning: 'Scansione…',
      scanStarted: 'Il tuner ha avviato la ricerca dei canali.',
      scanDone: 'Scansione terminata. I canali del tuner sono stati riletti.',
      scanProgress: 'Avanzamento della scansione',
      scanFound: (progress: string, found: string) =>
        `${progress}% scansionato, ${found} canali trovati`,
      unreachable: 'Il tuner non ha risposto all’apertura di un canale.',
      failed: 'Il tuner non è riuscito a riprodurre un canale.',
    },
    options: {
      title: 'Opzioni di importazione',
      help: 'Salvando, l’elenco dei canali e le librerie vengono ricostruiti dalle liste già scaricate; viene scaricato solo un tipo di titolo appena attivato. Nomi, ordine, spostamenti, numeri, canali abilitati e associazioni della guida vengono mantenuti per ogni canale ancora presente.',
      categoriesMode: 'Categorie',
      categoriesModeHelp:
        'I gruppi del provider, oppure una categoria per ogni paese trovato nei nomi.',
      categoriesOriginal: 'Come li raggruppa il provider',
      categoriesCountry: 'Una per paese',
      channelsMode: 'Canali',
      channelsModeHelp:
        'L’unione trasforma le voci con lo stesso nome in una categoria (come FHD, HD e SD) in un unico canale con più stream, il migliore per primo.',
      channelsOriginal: 'Uno per voce',
      channelsMerged: 'Unisci le varianti di qualità',
      numbering: 'Numerazione',
      numberingHelp: 'Un canale con un numero fisso lo mantiene.',
      numberingProvider: 'I numeri del provider',
      numberingSequential: 'Nell’ordine dell’elenco dei canali',
      newChannels: 'Attiva i nuovi canali',
      newChannelsHelp:
        'I canali che compaiono quando la lista viene scaricata di nuovo arrivano attivi. Se disattivato, arrivano disattivati perché tu possa controllarli.',
      newChannelGroups: 'Solo in questi gruppi',
      newChannelGroupsHelp:
        'Un gruppo del fornitore per riga, fino a 100. I nuovi canali, e le nuove categorie, arrivano attivi solo se il loro gruppo corrisponde a uno di questi. Maiuscole e accenti non contano, e * sta per qualsiasi testo, come in sport* o *news*. Se vuoto, tutti i nuovi canali arrivano attivi.',
      newChannelGroupsTooMany: 'Al massimo 100 gruppi.',
      save: 'Salva e ricostruisci',
      saving: 'Ricostruzione…',
      saved: 'Opzioni salvate. L’origine è stata ricostruita.',
    },
    content: {
      title: 'Cosa importare',
      help: 'Scegli cosa porta questa origine nelle applicazioni Jellyfin. Puoi cambiarlo in seguito dalla pagina dell’origine.',
      liveTv: 'Canali Diretta TV',
      liveTvHelp: 'I canali in diretta, con le loro categorie, i numeri e le guide dei programmi.',
      movies: 'Film',
      moviesHelp: 'I film on demand del provider, in librerie di film.',
      series: 'Serie TV',
      seriesHelp: 'Le serie TV on demand del provider, con stagioni ed episodi.',
      none: 'Scegli almeno un’opzione.',
      liveTitle: 'Diretta TV',
      vodTitle: 'Film e serie TV',
      liveOffWarning:
        'Disattivare la Diretta TV rimuove la sua libreria e le sue guide (dovrai aggiungere di nuovo le guide). Le categorie, i canali e le tue modifiche vengono mantenuti per quando la riattiverai.',
      liveOff: 'I canali Diretta TV non vengono importati da questa origine.',
      liveOffAction: 'Modificalo in Opzioni di importazione',
      notImported: 'Non importato',
    },
    vod: {
      libraries: 'Librerie',
      librariesHelp:
        'Una libreria Film e una libreria Serie TV, con la categoria di ogni titolo che diventa il suo genere; oppure una libreria per ogni categoria del provider. Con molte categorie si ottengono molte librerie: scegli tu quali mostrano le applicazioni Jellyfin in Librerie.',
      librariesType: 'Una per tipo: Film, Serie TV',
      librariesCategory: 'Una per categoria del provider',
      enrichment: 'Descrivi i titoli con gli add-on dei metadati',
      enrichmentHelp:
        'Quando un film o una serie TV ha un ID TMDB o IMDb, aprirlo chiede all’add-on dei metadati del server descrizione, immagini e classificazione: una richiesta per titolo, la prima volta che viene aperto, poi conservata. Se disattivato, i titoli mostrano solo ciò che fornisce il provider, senza classificazione, quindi gli utenti che bloccano i titoli non classificati non li vedono.',
      metadataNames: 'Usa per i titoli i nomi degli add-on dei metadati',
      metadataNamesHelp:
        'Una volta aperto, un film o una serie TV descritti dall’add-on dei metadati ne prendono il nome, e gli episodi i titoli; la ricerca li trova con entrambi i nomi. I titoli non ancora aperti mantengono il nome del provider, quindi gli elenchi mescolano i due finché non vengono aperti. Un nome impostato con Modifica metadati ha sempre la precedenza. Se disattivato, tornano i nomi del provider, e i nomi appresi restano per quando viene riattivato. Funziona solo mentre i titoli sono descritti con gli add-on dei metadati.',
      describeAfterDownload: 'Descrivi i nuovi titoli dopo ogni download',
      describeAfterDownloadHelp:
        'Dopo ogni download, i titoli nuovi, o il cui id TMDB o IMDb è cambiato, vengono descritti in background dagli add-on dei metadati, uno ogni 2 secondi, e ne prendono il nome finché Usa per i titoli i nomi degli add-on dei metadati è attivo. La prima volta sono tutti i titoli non ancora descritti, il che richiede ore per un elenco grande. I titoli senza id nell’elenco del provider restano come sono. Funziona solo mentre i titoli sono descritti dagli add-on dei metadati.',
      titleVersions: 'Raggruppa le copie di un titolo come versioni',
      titleVersionsHelp:
        'Un film o una serie TV che il provider elenca più volte con lo stesso ID TMDB diventa un solo titolo, le cui versioni sono il file di ciascuna copia, indicate per qualità e categoria. Gli episodi di una serie sono abbinati per numero di stagione ed episodio; un episodio che ha una sola copia viene mantenuto. Aprire un titolo così chiede al provider i dettagli di ciascuna copia, circa una richiesta al secondo. Ciò che gli utenti hanno fatto con ciascuna copia (visto, punto di ripresa, preferito, valutazione) passa al titolo. Se disattivato, le copie tornano titoli a sé, ognuna con i propri dati, e quelli del gruppo restano al titolo della prima copia. Una copia abbinata a un ID TMDB sbagliato può essere tenuta separata in Contenuti › Versioni.',
      libraryVersions: 'Offri le copie come versioni dei titoli delle altre librerie',
      libraryVersionsHelp:
        'Un film o un episodio che questo account elenca diventa una versione in più dello stesso titolo, da qualunque parte venga il titolo: catalogo di un add-on, altra sorgente, cartella locale. È abbinato tramite l’ID TMDB o IMDb che gli dà l’elenco, altrimenti tramite nome e anno, confermati dai suoi dettagli; se questi non danno alcun ID, o un altro, non viene offerto. Ogni copia è indicata per qualità, categoria e lingua dell’audio, una per lingua e qualità, e le copie registrate al cinema (CAM, TS) sono escluse. Ricevono queste versioni solo gli utenti di questa sorgente. I dettagli sono chiesti in background, al massimo una richiesta al secondo, la prima volta che un titolo viene aperto: una copia trovata così compare dalla volta successiva. Attivarlo scarica di nuovo film e serie TV.',
    },
    vodExclusions: {
      title: 'Categorie da importare',
      help: 'Le categorie non selezionate non vengono importate. Una categoria aggiunta in seguito dal provider viene importata.',
      by: 'Mostra',
      byMovie: 'Film',
      bySeries: 'Serie TV',
      search: 'Cerca nelle categorie',
      includeAll: 'Includi tutte',
      excludeAll: 'Escludi tutte',
      includeListed: 'Includi quelle elencate',
      excludeListed: 'Escludi quelle elencate',
      keptInView: (kept: string, total: string) =>
        `In questa vista, ${kept} titoli su ${total} importati`,
      excludedKeys: (movies: number, series: number) =>
        [
          movies > 0 ? (movies === 1 ? '1 categoria di film' : `${movies} categorie di film`) : '',
          series > 0
            ? series === 1
              ? '1 categoria di serie TV'
              : `${series} categorie di serie TV`
            : '',
        ]
          .filter(Boolean)
          .join(' e ') + (movies + series === 1 ? ' esclusa' : ' escluse'),
      titleCount: (count: number) => (count === 1 ? '1 titolo' : `${count} titoli`),
      noCategory: 'Nessuna categoria',
      noMatch: 'Nessuna categoria corrispondente.',
      tooMany: 'Si possono escludere al massimo 5.000 categorie.',
    },
    exclusions: {
      title: 'Categorie da importare',
      help: 'Le categorie non selezionate non vengono importate. Si possono deselezionare sia gruppi sia paesi: una voce presente in uno dei due viene esclusa.',
      by: 'Mostra',
      byGroup: 'Per gruppo',
      byCountry: 'Per paese',
      search: 'Cerca nelle categorie',
      includeAll: 'Includi tutte',
      excludeAll: 'Escludi tutte',
      includeListed: 'Includi quelle elencate',
      excludeListed: 'Escludi quelle elencate',
      keptInView: (kept: string, total: string) =>
        `In questa vista, ${kept} voci su ${total} importate`,
      excludedKeys: (groups: number, countries: number) =>
        [
          groups > 0 ? (groups === 1 ? '1 gruppo' : `${groups} gruppi`) : '',
          countries > 0 ? (countries === 1 ? '1 paese' : `${countries} paesi`) : '',
        ]
          .filter(Boolean)
          .join(' e ') + (groups + countries === 1 ? ' escluso' : ' esclusi'),
      channelCount: (count: number) => (count === 1 ? '1 canale' : `${count} canali`),
      noGroup: 'Nessun gruppo',
      otherCountries: 'Altri paesi',
      noMatch: 'Nessuna categoria corrispondente.',
      tooMany: 'Si possono escludere al massimo 5.000 categorie.',
    },
    categories: {
      title: 'Categorie',
      help: 'Mostrate in quest’ordine nelle applicazioni Jellyfin. Trascina una categoria, o usa le sue frecce, per spostarla.',
      reorderOff: 'Cancella la ricerca per modificare l’ordine.',
      search: 'Cerca nelle categorie',
      enableAll: 'Attiva tutte',
      disableAll: 'Disattiva tutte',
      enableListed: 'Attiva quelle elencate',
      disableListed: 'Disattiva quelle elencate',
      bulkDone: (count: number) =>
        count === 1 ? '1 categoria modificata.' : `${count} categorie modificate.`,
      empty: 'Ancora nessuna categoria: l’elenco non è stato scaricato.',
      noMatch: 'Nessuna categoria corrispondente.',
      createTitle: 'Nuova categoria',
      createHelp: 'Una categoria tutta tua, per raccogliere canali da qualsiasi categoria.',
      createLabel: 'Nome',
      create: 'Crea',
      created: (name: string) => `${name} è stata creata, in fondo all’elenco.`,
      enabledLabel: (name: string) => `Mostra ${name}`,
      custom: 'Tua',
      providerName: (name: string) => `Nome del provider: ${name}`,
      channelCounts: (enabled: string, total: string) => `${enabled} canali attivi su ${total}`,
      channels: 'Canali',
      channelsLabel: (name: string) => `Canali di ${name}`,
      renameLabel: (name: string) => `Rinomina ${name}`,
      delete: 'Elimina',
      deleteLabel: (name: string) => `Elimina ${name}`,
      resetNameLabel: (name: string) => `Usa il nome del provider per ${name}`,
      deleteConfirm: (name: string) =>
        `Eliminare ${name}? I suoi canali tornano nella categoria del loro provider.`,
    },
    channels: {
      title: 'Canali',
      help: 'Scegli una categoria, senza altri filtri, per cambiare l’ordine dei suoi canali.',
      reorderHelp:
        'Trascina un canale, o usa le sue frecce, per spostarlo all’interno della sua categoria.',
      search: 'Cerca per nome o ID della guida',
      category: 'Categoria',
      allCategories: 'Tutte le categorie',
      enabledFilter: 'Attivo o disattivato',
      shownFilter: 'Nelle applicazioni',
      mappedFilter: 'Guida',
      archiveFilter: 'Archivio',
      any: 'Tutti',
      on: 'Attivi',
      off: 'Disattivati',
      shown: 'Visibili',
      hidden: 'Non visibile',
      hiddenHelp: 'Attivo, ma la sua categoria è disattivata o nessuno dei suoi stream è attivo.',
      needsDrm: 'Richiede un DRM',
      needsDrmHelp:
        'Ognuno dei suoi stream attivi richiede un DRM che Polyfin non supporta, come Widevine.',
      mapped: 'Con guida',
      unmapped: 'Senza guida',
      archived: 'Con archivio',
      notArchived: 'Senza archivio',
      archiveDays: (days: number) => (days === 1 ? 'Replay, 1 giorno' : `Replay, ${days} giorni`),
      archiveHelp:
        'Il provider conserva i programmi passati di questo canale per questo periodo: le applicazioni Jellyfin li riproducono da Replay.',
      manual: 'Guida impostata manualmente',
      streamCount: (count: number) => `${count} stream`,
      linked: (position: number, size: number) => `Origine ${position} di ${size}`,
      linkedHelp:
        'Collegato a mano a canali di altre origini: le applicazioni mostrano il primo e riproducono i successivi quando non funziona.',
      linkedAutomatic:
        'Collegato tramite il suo ID della guida a canali di altre origini: le applicazioni mostrano il primo e riproducono i successivi quando non funziona.',
      selectPage: 'Seleziona questa pagina',
      select: (name: string) => `Seleziona ${name}`,
      selected: (count: number) => (count === 1 ? '1 selezionato' : `${count} selezionati`),
      turnOn: 'Attiva',
      turnOff: 'Disattiva',
      clearSelection: 'Cancella la selezione',
      showInApps: 'Mostra nelle applicazioni',
      hideFromApps: 'Nascondi nelle applicazioni',
      notInApps: 'Nascosto nelle applicazioni',
      notInAppsHelp:
        'Mostra nelle applicazioni è disattivato: le applicazioni, le playlist, le guide e le ricerche lo escludono, ma continua a registrare.',
      noGroup: 'Senza gruppo',
      noGroupHelp:
        'Nessun gruppo di canali lo contiene, e i canali senza gruppo sono nascosti nelle applicazioni (TV in diretta, Gruppi di canali).',
      inGroups: (names: string) => `in ${names}`,
      bulkDone: (count: number) =>
        count === 1 ? '1 canale modificato.' : `${count} canali modificati.`,
      noMatch: 'Nessun canale corrisponde a questi filtri.',
      enabledLabel: (name: string) => `Attiva ${name}`,
      edit: 'Modifica',
      editLabel: (name: string) => `Modifica ${name}`,
    },
    keyword: {
      title: 'Modifica per parola chiave',
      help: 'Conta i canali il cui nome, nome del provider o ID della guida contiene la parola chiave. Poi puoi attivarli o disattivarli, mostrarli o nasconderli nelle applicazioni.',
      label: 'Parola chiave',
      hint: 'Almeno 2 caratteri, ad esempio «4K» o «Sport».',
      inCategory: 'Solo nella categoria selezionata',
      count: 'Conta',
      counting: 'Conteggio…',
      matched: (count: number, formatted: string) =>
        count === 1 ? '1 canale corrisponde.' : `${formatted} canali corrispondono.`,
      turnOn: (count: string) => `Attiva ${count}`,
      turnOff: (count: string) => `Disattiva ${count}`,
      showInApps: (count: string) => `Mostra ${count} nelle applicazioni`,
      hideFromApps: (count: string) => `Nascondi ${count} nelle applicazioni`,
      done: (count: number) =>
        count === 1 ? '1 canale modificato.' : `${count} canali modificati.`,
    },
    editor: {
      title: (name: string) => `Modifica ${name}`,
      shownInApps: 'Visibile nelle applicazioni Jellyfin',
      notShownInApps: 'Non visibile nelle applicazioni Jellyfin',
      needsDrm: 'I suoi stream attivi richiedono un DRM che Polyfin non supporta.',
      numberNow: (number: string) => `numero ${number}`,
      name: 'Nome',
      providerValue: (value: string) => `Del provider: ${value}`,
      resetName: 'Usa il nome del provider',
      logo: 'Indirizzo del logo',
      logoHint: 'Un indirizzo di immagine https://.',
      resetLogo: 'Usa il logo del provider',
      description: 'Descrizione',
      category: 'Categoria',
      providerCategory: '(del provider)',
      movedHint: 'Spostato dalla categoria del provider.',
      number: 'Numero fisso',
      numberHint: 'Da 1 a 99.999. Vuoto: si applica la numerazione dell’elenco dei canali.',
      numberInvalid: 'Inserisci un numero intero da 1 a 99.999, o lascia vuoto.',
      saved: 'Canale salvato.',
      showInApps: 'Mostra nelle applicazioni',
      showInAppsHelp:
        'Disattivato: le applicazioni, le playlist, le guide e le ricerche escludono il canale, ma continua a registrare.',
      groups: (names: string) => `Nei gruppi di canali ${names}.`,
      inNoGroup:
        'Nessun gruppo di canali lo contiene: le applicazioni lo nascondono con i canali senza gruppo.',
      guideTitle: 'Guida dei programmi',
      providerGuideId: 'ID della guida del provider',
      mappedTo: 'Prende la guida da',
    },
    streams: {
      title: 'Stream',
      help: 'Le app riproducono il primo stream attivo; se non funziona, vengono provati i successivi.',
      provider: 'Dal provider',
      custom: 'Tuoi',
      unnamed: 'Stream',
      save: 'Salva gli stream',
      saveFirst: 'Salva prima l’ordine.',
      removeLabel: (label: string) => `Rimuovi lo stream ${label}`,
      addTitle: 'Aggiungi uno stream',
      url: 'Indirizzo dello stream',
      urlHint:
        'Un indirizzo http(s), o l’indirizzo rtsp:// di un sintonizzatore della rete locale. Un indirizzo http(s) può contenere credenziali di accesso: non viene mai mostrato per intero.',
      label: 'Etichetta',
      labelHint: 'Fino a 32 caratteri.',
      defaultLabel: 'Personalizzato',
      add: 'Aggiungi lo stream',
      adding: 'Aggiunta…',
      drm: (name: string) => `Richiede ${name}, che Polyfin non supporta`,
      failures: {
        dead: 'Nessuno stream attivo',
        refused: 'Rifiutato dal provider',
        timeout: 'Nessuna risposta',
        drm: 'Richiede un DRM che Polyfin non supporta',
        keys: 'Le chiavi della lista non lo decifrano',
      },
      leftOutUntil: 'escluso fino a',
      retry: 'Riprova tutti gli stream',
      retried: 'Tutti gli stream verranno provati al prossimo avvio.',
    },
    links: {
      title: 'Origini collegate',
      help: 'Lo stesso canale da altre origini IPTV. Le applicazioni mostrano il primo; un avvio li prova in ordine, e una riproduzione prosegue dal successivo quando il suo stream non funziona. Un’origine che non funziona resta in attesa 5 minuti, poi di più, fino a un’ora.',
      automatic: 'Automatico',
      manual: 'A mano',
      thisChannel: 'questo canale',
      none: 'Nessun’altra origine trasmette questo canale.',
      working: 'Funziona',
      heldBack: 'In attesa',
      until: 'fino a',
      noTuner: 'Nessun sintonizzatore libero',
      off: 'Disattivato',
      test: 'Prova',
      testPlayed: 'Ha risposto uno stream in diretta.',
      removeLabel: (name: string) => `Rimuovi ${name} dal collegamento`,
      add: 'Collega un canale',
      addLabel: (name: string, source: string) => `Collega ${name} di ${source}`,
      full: 'Un collegamento riunisce al massimo 10 canali.',
      reset: 'Collega di nuovo automaticamente',
      resetDone: 'Il canale è di nuovo collegato automaticamente.',
      saved: 'Origini collegate salvate.',
      search: 'Cerca nelle altre origini',
      searchHint: 'Per nome o ID della guida. Vuoto, i canali dello stesso ID della guida.',
      noMatch: 'Nessun canale di un’altra origine corrisponde.',
    },
    guides: {
      title: 'Guide',
      help: 'Guide XMLTV, in ordine: un canale prende i programmi dalla prima guida che lo contiene. Gli indirizzi possono contenere credenziali di accesso: non vengono mai mostrati per intero.',
      channels: 'Canali',
      mapped: 'Con una guida',
      unmapped: 'Senza guida',
      manual: 'Impostati manualmente',
      none: 'Ancora nessuna guida.',
      address: 'Indirizzo della guida',
      addressHint: 'File XMLTV semplice o compresso (.gz). Al massimo 10 guide.',
      addressOrFile: 'Indirizzo o file della guida',
      addressOrFileHint:
        'File XMLTV semplice o compresso (.gz), dal suo indirizzo o dal suo percorso sul server. Al massimo 10 guide.',
      keptHint:
        'Una guida salvata mantiene il suo indirizzo: per cambiarlo, aggiungi il nuovo indirizzo, poi rimuovi la vecchia guida. I canali associati manualmente alla vecchia guida tornano all’associazione automatica.',
      tooMany: 'Questo catalogo ha 10 guide: rimuovine una per aggiungerne un’altra.',
      add: 'Aggiungi',
      remove: 'Rimuovi',
      removeLabel: (url: string) => `Rimuovi la guida ${url}`,
      notSaved: 'Verrà scaricata dopo il salvataggio.',
      save: 'Salva e scarica',
      saving: 'Download in corso…',
      saved: 'Guide salvate e scaricate.',
      saveFirst: 'Salva prima l’elenco.',
      refresh: 'Scarica le guide',
      refreshing: 'Download delle guide in corso…',
      refreshed: 'Guide scaricate di nuovo e canali associati.',
      ok: 'Scaricata',
      failing: 'Non riuscito',
      notYet: 'Non ancora scaricata',
      fetched: 'Ultimo download riuscito',
      contents: (channels: string, programmes: string) =>
        `${channels} canali, ${programmes} programmi`,
      next: 'Prossimo tentativo',
    },
    automap: {
      title: 'Associazione automatica',
      help: 'Associa i canali ai canali delle guide in base all’ID della guida, poi in base al nome, scorrendo le guide in ordine. Le associazioni impostate manualmente vengono mantenute, a meno che tu non riassoci tutti i canali.',
      unmapped: 'Associa i canali senza guida',
      remap: 'Riassocia tutti i canali',
      remapConfirm:
        'Riassociare tutti i canali? Le associazioni impostate manualmente, «nessuna guida» compresa, verranno eliminate.',
      running: 'Associazione…',
      done: (changed: string, mapped: string, channels: string) =>
        `${changed} modificati. ${mapped} canali su ${channels} hanno una guida.`,
    },
    mapping: {
      title: 'Associazione della guida',
      help: 'Il canale della guida da cui ogni canale prende i programmi. Impostalo manualmente quando l’associazione automatica è errata o assente.',
      show: 'Mostra',
      missingHelp:
        'Questi canali hanno una guida, ma manca il programma in onda. Seleziona Cambia per confrontare gli ID XMLTV e le trasmissioni in corso. Controlla la regione prima di scegliere.',
      states: {
        all: 'Tutti',
        mapped: 'Con guida',
        unmapped: 'Senza guida',
        manual: 'Impostati manualmente',
        missing: 'Nessun programma in onda',
      },
      search: 'Cerca nei canali',
      empty: 'Nessun canale corrispondente.',
      emptyHow:
        'I suoi canali compariranno qui una volta elencati, ciascuno con il canale della guida associato.',
      none: 'Nessuna guida',
      manualNone: 'Impostato manualmente',
      manual: 'Impostato manualmente',
      automatic: 'Automatico',
      change: 'Cambia',
      changeLabel: (name: string) => `Cambia il canale della guida di ${name}`,
      noGuide: 'Nessuna guida',
      noGuideLabel: (name: string) => `Nessuna guida per ${name}`,
      backToAutomatic: 'Torna all’automatico',
      automaticLabel: (name: string) => `Associa di nuovo ${name} automaticamente`,
      changed: (name: string, guide: string) => `${name}: ${guide}.`,
    },
    picker: {
      title: (name: string) => `Canale della guida per ${name}`,
      search: 'Cerca nelle guide per nome o ID',
      guide: 'Guida',
      allGuides: 'Tutte le guide',
      guideN: (position: number) => `Guida ${position}`,
      alsoNamed: (names: string) => `Anche: ${names}`,
      now: (title: string, start: string, end: string) => `Ora: ${title} (${start}–${end})`,
      nothingNow: 'Nulla in onda ora',
      choose: 'Scegli',
      chooseLabel: (name: string) => `Scegli ${name}`,
      empty: 'Nessun canale della guida corrispondente.',
      noGuides: 'Questo catalogo non ha ancora una guida: aggiungine una in Guide.',
    },
    catalog: {
      titleLoading: 'Guide',
    },
    library: {
      guides: (count: number) => (count === 1 ? '1 guida' : `${count} guide`),
      mapped: (mapped: string, channels: string) => `${mapped} canali su ${channels} con una guida`,
    },
  },
}

export default iptv
