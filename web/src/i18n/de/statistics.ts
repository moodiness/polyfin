import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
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
