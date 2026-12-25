import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
    diagnostics: {
      title: 'Diagnose',
      help: (limit: number) =>
        `Bis zu ${limit} PlaybackInfo-Anfragen der letzten 24 Stunden, beim Neustart gelöscht. Apps können Titel abfragen, ohne sie abzuspielen.`,
      refresh: 'Aktualisieren',
      allApps: 'Alle Apps',
      empty: 'Noch keine Anfragen',
      emptyHint:
        'Öffnen Sie einen Titel in einer Jellyfin-App und aktualisieren Sie diese Ansicht.',
      requests: 'Anfragen',
      errors: 'Fehler',
      confirmed: 'Von der App gemeldet',
      switches: 'Quellenwechsel',
      timings: 'Startzeiten',
      stage: 'Schritt',
      samples: 'Messwerte',
      median: 'Median',
      preparation: 'Quelle ausgewählt',
      firstByte: 'Erstes Medienbyte gesendet',
      report: 'Erste App-Meldung',
      explanation:
        'Jeder Vorbereitungsschritt zeigt seine eigene Dauer. Die Auswahl umfasst die Analyse. Die Wartezeit auf Medien beginnt mit der Anfrage nach der Datei oder dem Segment. Die übrigen Zeiten beginnen mit PlaybackInfo. Nur beobachtete Schritte zählen. Das erste Byte kann vor dem ersten Bild eintreffen. P95 umfasst 95 % der Werte.',
      changes: {
        title: 'Änderungen bei der Wiedergabe',
        compare: 'Anfragen vergleichen',
        hide: 'Vergleich ausblenden',
        latest: 'Neueste Anfragen',
        previous: 'Vorherige Anfragen',
        failures: (now: number, before: number, n: number) =>
          `Von den letzten ${n} Anfragen schlugen ${now} fehl, bei den ${n} davor waren es ${before}.`,
        timing: (now: string, before: string, n: number) =>
          `Der Median der letzten ${n} Anfragen stieg auf ${now} ms. Bei den ${n} davor lag er bei ${before} ms.`,
        mixed:
          'Öffnen Sie die fehlgeschlagenen Anfragen, um die Fehler und die empfohlenen Schritte zu sehen.',
        preparation:
          'Vergleichen Sie die geprüften Versionen und die Dauer der einzelnen Vorbereitungsschritte.',
        lookupMs:
          'Die Prüfung von Titel und Zugriff dauert länger. Prüfen Sie die Serverauslastung und die Antwortzeiten der Datenbank.',
        sourcesMs:
          'Die Quellensuche dauert länger. Prüfen Sie, wie schnell die Bibliothek oder die Erweiterungen Versionen liefern.',
        selectionMs:
          'Die Auswahl dauert länger. Vergleichen Sie die Anzahl der geprüften Versionen und deren Analysezeiten.',
        mediaWaitMs:
          'Prüfen Sie die Antwortzeit der Quelle und bei einer Konvertierung die Auslastung des Transcoders.',
      },
      recent: 'Letzte Anfragen',
      all: 'Alle',
      noFailures: 'Keine Fehler für diese Auswahl.',
      lookup: 'Titel und Zugriff',
      sources: 'Quellensuche',
      selection: 'Auswahl inklusive Analyse',
      analysis: 'Davon Analyse der letzten Version',
      mediaWait: 'Medienanfrage bis zum ersten Byte',
      stop: 'Sitzungsende',
      tries: 'Geprüfte Versionen',
      switched: 'Quelle gewechselt',
      unknown: 'Unbekannter Titel',
      states: {
        prepared: 'Vorbereitet',
        served: 'Daten gesendet',
        reported: 'Gemeldet',
        stopped: 'Gestoppt',
        failed: 'Fehler',
        cancelled: 'Abgebrochen',
      },
      helpFor: {
        app_error:
          'Die App meldet einen Wiedergabefehler. Versuchen Sie eine andere App oder eine andere Spur für diesen Titel.',
        no_compatible_stream:
          'Kein kompatibler Stream. Prüfen Sie die Versionen des Titels und die Konvertierungsrechte des Benutzers.',
        limit:
          'Wiedergabe- oder Anbieterlimit erreicht. Prüfen Sie vor dem nächsten Versuch die aktiven Streams.',
        stream_error: 'Stream unterbrochen. Prüfen Sie Quelle und Transcoder im Systemzustand.',
        unreleased: 'Der Titel wartet auf die digitale Veröffentlichung. Prüfen Sie das Datum.',
        timeout:
          'Zeitlimit der App erreicht. Versuchen Sie eine andere Version oder prüfen Sie den Torrent im Systemzustand.',
        request_error:
          'Vorbereitung fehlgeschlagen. Prüfen Sie das Serverprotokoll zum Zeitpunkt der Anfrage.',
      },
    },
    title: 'Statistiken',
    description:
      'Wie der Server genutzt wird: angesehene und gehörte Stunden, Titel, Songs, Apps und Geräte sowie die Art, wie Videos zu den Apps gelangen. Hörbücher werden nicht gezählt.',
    shown: 'Anzeigen',
    shownNames: { video: 'Videos', music: 'Musik' },
    period: 'Zeitraum',
    periods: { '7d': '7 Tage', '30d': '30 Tage', year: 'Jahr', all: 'Gesamt' },
    user: 'Benutzer',
    allUsers: 'Alle Benutzer',
    exportCsv: 'Als CSV exportieren',
    historyOff: {
      server: 'Der Wiedergabeverlauf ist deaktiviert: Neue Wiedergaben werden nicht gezählt.',
      own: 'Der Wiedergabeverlauf ist auf diesem Server deaktiviert: Neue Wiedergaben werden nicht gezählt.',
    },
    openSettings: 'Einstellungen › Wiedergabe öffnen',
    empty: {
      video: 'Keine Wiedergabe in diesem Zeitraum',
      music: 'Nichts gehört in diesem Zeitraum',
    },
    emptyHint: {
      video:
        'Videos, die mindestens 10 Sekunden lang in einer Jellyfin-App abgespielt wurden, erscheinen hier, sobald sie beendet werden.',
      music:
        'Ein Song zählt, sobald er die Hälfte seiner Länge oder 4 Minuten lang lief, wie beim Scrobbeln. Gehörte Songs erscheinen hier, sobald sie beendet werden.',
    },
    figures: {
      played: 'Angesehene Stunden',
      plays: 'Wiedergaben',
      users: 'Benutzer',
      sent: 'Gesendete Daten',
      received: 'Empfangene Daten',
    },
    receivedHelp:
      'Empfangene Daten sind, was der gesamte Server an den Tagen des Zeitraums aus seinen Quellen gelesen hat. Lesevorgänge, die der Quellen-Cache beantwortet hat, zählen nicht.',
    perDay: 'Angesehene Stunden pro Tag',
    perMonth: 'Angesehene Stunden pro Monat',
    perUser: 'Angesehene Stunden pro Benutzer',
    movies: 'Meistgesehene Filme',
    series: 'Meistgesehene Serien',
    channels: 'Meistgesehene Kanäle',
    apps: 'Apps',
    devices: 'Geräte',
    methods: 'Wie Videos abgespielt werden',
    methodNames: {
      direct_play: 'Direktes Abspielen',
      direct_stream: 'Remux',
      conversion: 'Konvertierung',
      video_conversion: 'Videokonvertierung',
      audio_conversion: 'Audiokonvertierung',
      '': 'Unbekannt',
    },
    hours: 'Stoßzeiten',
    hoursHelp: 'Angesehene Stunden zu jeder Stunde der Woche, in deiner Zeitzone.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}: ${time}`,
    plays: (count: number) => (count === 1 ? '1 Wiedergabe' : `${count} Wiedergaben`),
    users: (count: number) => (count === 1 ? '1 Benutzer' : `${count} Benutzer`),
    share: (percent: string) => `${percent} der Wiedergaben`,
    none: 'Keine in diesem Zeitraum.',
    unknownApp: 'Unbekannte App',
    unknownDevice: 'Unbekanntes Gerät',
    bar: (label: string, time: string) => `${label}: ${time}`,
    history: 'Letzte Wiedergaben',
    historyEmpty: 'Keine Wiedergabe in diesem Zeitraum.',
    columns: {
      played: 'Abgespielt',
      sent: 'Gesendete Daten',
    },
    appOn: (app: string, device: string) =>
      app && device ? `${app} auf ${device}` : app || device,
    shared: 'Geteilt',
    sharedHelp: 'Von einem Gast über einen Freigabelink abgespielt',
    sharedLink: 'Freigabelink',
    webBrowser: 'Webbrowser',
    showMore: 'Mehr anzeigen',
    loadingMore: 'Wird geladen…',
    music: {
      figures: { played: 'Gehörte Stunden', listens: 'Gehörte Songs' },
      perDay: 'Gehörte Stunden pro Tag',
      perMonth: 'Gehörte Stunden pro Monat',
      perUser: 'Gehörte Stunden pro Benutzer',
      artists: 'Meistgehörte Künstler',
      albums: 'Meistgehörte Alben',
      songs: 'Meistgehörte Songs',
      hours: 'Wann Musik läuft',
      hoursHelp:
        'Gehörte Stunden zu jeder Stunde der Woche, in deiner Zeitzone. Jeder Song zählt in der Stunde, in der er begann.',
      listens: (count: number) => `${count} Mal gehört`,
      history: 'Zuletzt gehört',
      historyEmpty: 'Nichts gehört in diesem Zeitraum.',
      columns: { played: 'Gehört' },
    },
  },
}

export default statistics
