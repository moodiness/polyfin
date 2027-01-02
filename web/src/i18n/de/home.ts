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
      'Melde eine TV- oder Smartphone-App an, ohne dein Passwort einzugeben: Wähle in einer Jellyfin-App Quick Connect oder öffne die Silo-App auf einem Fernseher und gib dann den Code ein, den sie anzeigt.',
    code: 'Quick-Connect-Code',
    codeHint: 'Codes laufen nach 10 Minuten ab.',
    lookingUp: 'Gerät wird gesucht…',
    requestTitle: 'Gerät wartet auf Freigabe',
    device: 'Gerät',
    app: 'App',
    requested: 'Angefragt',
    address: 'Adresse',
    network: {
      own: 'Deine Adresse',
      local: 'Dein lokales Netzwerk',
      other: 'Ein anderes Netzwerk',
    },
    claims:
      'Seinen Namen und seine App gibt das Gerät selbst an. Die Adresse ist die, von der Polyfin die Anfrage erhalten hat.',
    otherNetwork:
      'Dieses Gerät fragt aus einem anderen Netzwerk an als deinem. Gib es nur frei, wenn du diese Anmeldung selbst gestartet hast, auf einem Gerät, das du vor dir hast.',
    site: 'Webseite',
    hiddenSite: 'Eine Seite, die ihre Adresse verbirgt',
    fromWebPage:
      'Eine Webseite hat diese Anmeldung angefragt, keine App auf einem Gerät. Das Browser-Skript von Polyfin fragt nie von einer Webseite aus: Wenn du dich über sein Menü anmeldest, ist das nicht sein Code. Gib sie nicht frei, außer du weißt sicher, wer gefragt hat.',
    linked:
      'Du bist über einen Link oder einen QR-Code hierhergekommen. Um dieses Gerät freizugeben, gib den Code ein, den sein Bildschirm anzeigt.',
    linkedHint: 'Gib den Code ein, den das Gerät anzeigt. Codes laufen nach 10 Minuten ab.',
    identity:
      'Dein Konto nutzt die zweistufige Anmeldung, und dieses Gerät meldet sich ohne sie an. Bestätige, dass du es bist.',
    approve: 'Freigeben und dieses Gerät anmelden',
    approving: 'Wird freigegeben…',
    approved: (device: string, user: string) => `${device} ist jetzt als ${user} angemeldet.`,
    another: 'Weiteres Gerät freigeben',
    steps: [
      'Wähle auf dem Gerät Quick Connect in einer Jellyfin-App oder öffne die Silo-App auf einem Fernseher.',
      'Gib hier den Code ein, den sie anzeigt: 6 Ziffern bei Jellyfin, 8 bei Silo.',
      'Prüfe das Gerät und gib es dann frei.',
    ],
    stepsLabel: 'So funktioniert’s',
  },
  notFound: {
    title: 'Seite nicht gefunden',
    description: 'Diese Seite existiert nicht.',
    home: 'Zurück zur Startseite',
  },
  dashboard: {
    whatsNew: {
      title: 'Neuigkeiten',
      new: 'Ungelesen',
      installed: 'Installiert',
      all: 'Alle Versionen',
      highlights: {
        '0.195.0':
          'TV-Apps haben nach der Wiedergabe mehr Zeit, fehlende Versionen zu laden. Unter Versionen kannst du genau den Eintrag öffnen, den der Fernseher angefordert hat. Unveränderte Besetzungslisten werden schneller aktualisiert. Eine ungültige Xtream-Liste ersetzt deine Sender nicht mehr.',
        '0.194.0':
          'Der gleichzeitige Abruf desselben Katalogs auf mehreren Geräten ist schneller. Android TV erhält die Versionsliste schon beim ersten Öffnen. Wechselt der Player von der Folgen-ID zur Datei-ID, bleiben die Untertitel für die nächsten Folgen aktiviert.',
        '0.193.0':
          'Beim Öffnen einer Serie oder Staffel laden gesehene und pausierte Folgen schneller. Bei der Suche nach Filmen in „Weiterschauen“ werden bekannte Folgen übersprungen. Sehr große Seiten funktionieren jetzt auch auf 32-Bit-Servern.',
        '0.192.0':
          'Die Filter für „Weiterschauen“ sind bei langem Verlauf schneller. Ausgeblendete Serien führen nicht mehr zu doppelten Folgen auf der nächsten Seite. Live-TV-Sender teilen sich den Speicherplatz zum Zurückspulen gerechter.',
        '0.191.0':
          'Bei einem langen Wiedergabeverlauf lädt die Liste der gesehenen Folgen einer Serie oder Staffel schneller. Das gilt auch für „Weiterschauen“, wenn eine App die Titel einer einzelnen Bibliothek abruft.',
        '0.190.0':
          'Der Altersfilter für Folgen benötigt weniger Datenbankabfragen. Die TV-Diagnose vergleicht die Versionen auf der Detailseite mit denen zur Wiedergabe. Die Senderzuordnung kann fortgesetzt werden, wenn ein anderer Programmführer ausfällt.',
        '0.189.0':
          'Apps, die ins Bild eingebrannte Untertitel benötigen, können jetzt ASS- und SSA-Spuren anzeigen. Sind Xtream-Kopien aktiviert, kann Polyfin für einen Film mit IMDb-ID die passende Version über TMDB finden und den Film in der Suche nur einmal anzeigen.',
        '0.188.0':
          'Wenn ein Addon vorübergehend ausfällt, versucht Polyfin nach zehn Minuten erneut, die Folgen für „Als Nächstes“ und „Demnächst“ zu laden. Die Prüfung von Sendern mit mehreren Programmführern geht schneller.',
        '0.187.0':
          'Die gewählte Version startet, während andere Add-ons noch suchen. Titelseiten benötigen weniger Datenbankabfragen. Wenn du eine abgebrochene Aufnahme erneut planst, gelten deine neuen Einstellungen.',
        '0.186.0':
          'Die Suche, zusammengeführte Kataloge und intelligente Listen fassen gleiche Filme und Serien zusammen. Verknüpft ein Katalog IMDb und TMDB, findest du die Versionen beider Kennungen beim selben Titel.',
        '0.185.0':
          'Die Sortierung nach Hinzufügedatum bleibt beim Laden stabil. DLNA-Player laden Videodetails gebündelt. Nach dem Zusammenlegen der Reihen zeigt ein gespeicherter Ordner „Als Nächstes“ die Folgen nicht mehr doppelt an.',
        '0.184.0':
          'Der TV-Guide wird für Sender mit Replay schneller aktualisiert. Beim Scrollen bleiben bereits geladene Seiten verfügbar. Auch bei einer vollen letzten Seite stimmt die Gesamtzahl der Titel.',
        '0.183.0':
          'Live-TV ruft fehlende Senderlisten automatisch erneut ab und behält das Fernsehprogramm. Episoden pro Staffel werden schneller gezählt und der Wiedergabefortschritt schneller gespeichert. Externe Server mit PostgreSQL 19 werden unterstützt.',
        '0.182.0':
          'Wenn du gestern eine Folge zu Ende geschaut hast, steht die nächste unter „Weiterschauen“ vor einem Film, den du letzten Monat pausiert hast.',
        '0.181.0':
          'Unter Mein Konto › Als Nächstes kannst du „Weiterschauen“ und „Als Nächstes“ jetzt in allen Apps zusammenfassen. Die Servervorgabe findest du unter Einstellungen › Allgemein.',
        '0.180.0':
          'Kann deine App eine Untertitelspur nicht anzeigen, behält Polyfin deine Auswahl für die nächste Folge bei. Ist eine Serie bereits betroffen, wähle die Spur einmal in einer kompatiblen App aus.',
        '0.179.0':
          'Unter Versionen kannst du vergleichen, was Polyfin gesendet hat und was der Fernseher anzeigt und abspielt. Eine fehlerhaft geschlossene Xtream-Liste löscht keine Sender mehr. Geplante Wiederholungsversuche bleiben beim Aktivieren eines weiteren Katalogs erhalten.',
        '0.178.0':
          'Unter Mein Konto › Als Nächstes kannst du angefangene Filme und Folgen sowie die nächsten Folgen anderer Serien in einer Reihe anzeigen. Standardmäßig zeigt der Webplayer zwei Reihen.',
        '0.177.0':
          'Verspätete Meldungen anderer Geräte überschreiben deine letzte Versionswahl nicht mehr. Kurze TV-Programme werden nach einem Wechsel der Programmquelle früher aktualisiert. Große Kataloge brauchen weniger Speicher. Die Einrichtung lässt sich auf der Startseite erneut öffnen.',
        '0.176.0':
          'Wenn eine Staffel auch als eigene Serie auftaucht, überspringt „Als Nächstes“ die Folgen, die du im anderen Eintrag schon gesehen hast. Dein Verlauf und deine Wiedergabepositionen bleiben erhalten.',
        '0.175.0':
          'Der TV-Guide erkennt umbenannte Sender und zeigt auch das Programm weiterer Rubriken. Nach einem Addon-Ausfall können TV-Apps verspätete Versionen wieder anzeigen. Wenn du eine Vorschau nur öffnest, bleibt deine Auswahl auf anderen Geräten erhalten.',
        '0.174.0':
          'Polyfin liest die Besetzung aus Katalogen schneller und übernimmt die Reihenfolge der Versionen, wenn sie noch passt. Sobald alle Sender eindeutig über ihre Kennung zugeordnet sind, entfällt die Suche in weiteren Programmführern. Lange Listen lassen sich schneller filtern.',
        '0.173.0':
          'Auf dem Smartphone bleiben Speichern und Änderungen verwerfen über der Tastatur. Lange Listen lassen sich filtern und der ausgewählte Treffer bleibt beim Drehen sichtbar. Lehnt der Server einen Wert ab, springt das Formular zum betroffenen Feld.',
        '0.172.0':
          'Der Systemzustand zeigt auch nach erfolgreicher Verbindungsprüfung, welche Add-on-Anfragen fehlgeschlagen sind. Bei leeren Katalogseiten berücksichtigt Polyfin die Wartezeit der Quelle. Speichert Silo den Fortschritt auf dem Gerät, bleibt der Fortschritt in der Mediathek erhalten.',
        '0.171.0':
          'Episodenlisten und sortierte Kataloge laden schneller. Wenn Sie eine Datei auswählen, kann die Wiedergabe beginnen, sobald die Quelle sie bestätigt, auch wenn andere Quellen noch nicht geantwortet haben.',
        '0.170.0':
          'Wenn GitHub keinen Mac für den Build von Polyfin Desktop bereitstellen kann, startet automatisch ein neuer Versuch. Alle Prüfungen der Installationspakete bleiben bestehen.',
        '0.169.0':
          'Sobald ein Bereich eines TV-Add-ons wieder verfügbar ist, gleicht Polyfin die Sender mit dem gespeicherten Programmführer ab. Im Bericht siehst du, wie viele Sender für dein Profil sichtbar sind und wie viele eine laufende Sendung anzeigen.',
        '0.168.0':
          'Das Öffnen eines Titels in Moonfin verkürzt nicht mehr die Wartezeit beim Aktualisieren auf Android TV. Unter „Versionen“ siehst du, ob und an welcher Stelle deine gespeicherte Wahl an die TV-App gesendet wurde.',
        '0.167.0':
          'Auf dem Smartphone öffnen sich die Menüs bei der aktuellen Seite. Leere die Suche in den Einstellungen, um zu deinen Änderungen zurückzukehren. Sobald die Senderliste wieder da ist, kann Live-TV das gespeicherte Programm zuordnen.',
        '0.166.0':
          'Auf dem Smartphone öffnet „Bereiche“ neben dem Suchfeld alle Einstellungsbereiche. Die Reihenfolge der Suchbegriffe spielt in den Einstellungen keine Rolle mehr.',
        '0.165.0':
          'Ändert ein TV-Addon seine Sender-IDs, ordnet Polyfin die neuen Sender den gespeicherten Programmdaten zu. Gleichzeitige Suchen nutzen nach einem Ausfall die erste Antwort gemeinsam.',
        '0.164.0':
          'Der Bericht zum IPTV-Programmführer zeigt, wie viele Sender dein Profil sehen kann und auf wie vielen gerade eine Sendung läuft. Auch bei langsamer Senderliste kann die Startseite einen zweiten Programmführer nutzen.',
        '0.163.0':
          'TV-Apps können verspätete Versionen und deine gespeicherte Auswahl gleich beim Öffnen anzeigen. Der Programmführer wird bei kurzen Sendeplänen früher aktualisiert. Ein neuer Filter zeigt Sender ohne aktuelle Sendung.',
        '0.162.0':
          'Die Katalogverfügbarkeit weist auf ausgefallene Quellen hin. Ergebnisse anderer Quellen bleiben sichtbar. Bleibt die Seite wegen eines Fehlers leer, prüft Polyfin sie nach fünf Sekunden noch einmal.',
        '0.161.0':
          'Der Katalog kann einen Film oder eine bereits bekannte Serie prüfen, während er weitere Episodenlisten lädt. Erreicht eine Quelle ihr Anfragelimit, kannst du die Ergebnisse nach einigen Sekunden aktualisieren.',
        '0.160.0':
          'Du kannst jetzt anonyme Berichte zu Lücken im TV-Programm, IPTV-Sendern, fehlenden Versionen und langsamen Add-ons prüfen und kopieren.',
        '0.159.0':
          'Bei einer Lücke im TV-Programm können die Startseite und die Programmübersicht die laufende Sendung aus einem anderen Programmführer für denselben Sender anzeigen. Die nächste Sendung behält ihre Startzeit.',
        '0.158.0':
          'Android TV und Moonfin können Teile von HTTPS-Videos direkt von geeigneten Quellen laden und so die Bandbreite des Servers schonen. Die Option finden Sie in den Wiedergabeeinstellungen.',
        '0.157.0':
          'Intelligente Listen zeigen jetzt die Genres, Jahre und Tags der für Sie sichtbaren Titel. Kombinieren Sie diese Filter, um einen Film in mehreren Bibliotheken zu finden.',
        '0.156.0':
          'Der Katalog zeigt an, wann Sie die Prüfung wiederholen können. Wenn nach einem Serverneustart beim Stoppen die Position fehlt, bleibt der gespeicherte Wiedergabestand erhalten.',
        '0.155.0':
          'Der Katalog zeigt die erste passende Version an, während andere Quellen noch antworten. Fällt eine Quelle kurzzeitig aus, fragt Polyfin sie beim Aktualisieren nicht sofort wieder nach demselben Titel.',
        '0.154.0':
          'Polyfin merkt sich die abgespielte Version auch bei einem erneuten Abruf der Details. Kurze TV-Programmübersichten werden früher aktualisiert. Moonfin kann beim erneuten Öffnen eines Titels auf fehlende Versionen warten.',
        '0.153.0':
          'Auf der Startseite finden Sie die letzten Änderungen. Dieser Browser merkt sich für jedes Administratorkonto, welche Versionen Sie bereits gelesen haben.',
        '0.152.0':
          'Ist eine Quelle ausgelastet, kann Polyfin Bilduntertitel bei der nächsten Wiedergabe nach der Wartezeit erneut umwandeln. Andere Dateien bleiben verfügbar.',
        '0.151.0':
          'Die gewählte Version startet, während langsamere Erweiterungen noch antworten. Polyfin erkennt auch Dateien, die Sie in neue Ordner auf SMB-Freigaben kopieren.',
        '0.150.0':
          'Bei der Suche und beim Öffnen einer Staffel prüft Polyfin zuerst Titel mit aktuellen Streamlisten. Live-TV-Sender lassen sich auch nach Kategorie durchsuchen.',
        '0.149.0':
          'Menüs mit vielen Versionen öffnen sich schneller. Bei einer ausgelasteten Erweiterung kann Polyfin Quellen auf anderen Servern weiter aktualisieren.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Guten Abend' : hour >= 12 ? 'Guten Tag' : 'Guten Morgen'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'Es läuft nichts' : playing === 1 ? 'Eine Wiedergabe läuft' : `${playing} Wiedergaben laufen`}${
          problems === 0
            ? ' und es gibt nichts zu prüfen. Alles läuft normal.'
            : problems === 1
              ? ', und eine Sache solltest du dir ansehen.'
              : `, und ${problems} Dinge solltest du dir ansehen.`
        }`,
      description: 'Was gerade auf dem Server läuft und was zuletzt passiert ist.',
      conversions: 'Videokonvertierungen',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} von ${limit}` : `${count} laufend · ohne Limit`,
      bandwidth: 'Bandbreite',
      sentToApps: 'an Apps gesendet',
      receivedFromSources: 'von Quellen empfangen',
      notCounted: (plays: number) =>
        plays === 1
          ? 'Eine App liest ihre Quelle selbst: Deren Daten werden nicht gezählt.'
          : `${plays} Apps lesen ihre Quelle selbst: Deren Daten werden nicht gezählt.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Zeitraum',
        /** The choices of the period, short, as buttons; `periods` names them in full. */
        ranges: {
          '15m': '15 Min.',
          '1h': '1 Std.',
          '6h': '6 Std.',
          '24h': '24 Std.',
        } as Record<string, string>,
        periods: {
          '15m': 'Letzte 15 Minuten',
          '1h': 'Letzte Stunde',
          '6h': 'Letzte 6 Stunden',
          '24h': 'Letzte 24 Stunden',
        } as Record<string, string>,
        chart: 'Bandbreite im Zeitraum',
        /** Read by screen readers with the chart. */
        chartHelp: 'Die Pfeiltasten links und rechts lesen jeden Moment vor.',
        sentTotal: 'An Apps gesendet im Zeitraum:',
        receivedTotal: 'Von Quellen empfangen im Zeitraum:',
        /** Shown before the period's totals. */
        periodTotal: 'Summe im Zeitraum',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Nicht aufgezeichnet',
      },
      uptime: 'Läuft seit',
      problems: 'Zu prüfen',
      problemsEmpty: 'Nichts zu prüfen',
      problemsEmptyHelp:
        'Polyfin überwacht seine Datenträger, Quellen, Fernsehprogramme, Backups und Aufgaben. Alles, was deine Aufmerksamkeit braucht, erscheint hier.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'Neue Version',
      update: (version: string, running: string) =>
        `Polyfin ${version} ist verfügbar. Auf diesem Server läuft Version ${running}.`,
      releaseNotes: 'Versionshinweise',
      open: 'Öffnen',
      openHealth: 'Systemzustand öffnen',
      serverTitle: 'Serverstatus',
      version: 'Version',
      database: 'Datenbank',
      databaseSize: (size: string) => `${size} auf dem Datenträger`,
      cache: 'Cache',
      cacheOf: (limit: string) => `von ${limit}`,
      cacheNoLimit: 'ohne Limit',
      cacheOff: 'Aus',
      cacheUnit: 'Belegter Cache',
      graphics: 'Grafikkarte',
      graphicsNone: 'Keine',
      graphicsCpu: 'Konvertierungen laufen über den Prozessor',
      hdrSupported: 'HDR unterstützt',
    },
    getStarted: {
      title: 'Erste Schritte',
      progress: (done: number, total: number) => `${done} von ${total} Schritten erledigt`,
      next: 'Als Nächstes',
      showSteps: (count: number) => `Alle ${count} Schritte`,
      hideSteps: 'Schritte ausblenden',
      reopen: 'Einrichtungsschritte anzeigen',
      skip: 'Diesen Schritt überspringen',
      restore: 'Übersprungene Schritte wiederherstellen',
      dismiss: 'Ausblenden',
      done: 'Erledigt',
      todo: 'Offen',
      steps: {
        metadata: {
          title: 'Ein Metadaten-Addon hinzufügen',
          help: 'Es liefert Titeln ihre Poster, Zusammenfassungen und Episoden.',
        },
        library: {
          title: 'Deine Bibliotheken wählen',
          help: 'Die Kataloge deiner Quellen, die Apps als Bibliotheken zeigen.',
        },
        users: {
          title: 'Benutzer oder einen Einladungslink anlegen',
          help: 'Ein Konto für jede Person, mit der du Polyfin teilst.',
        },
        backups: {
          title: 'Datenbank täglich sichern',
          help: 'Eine Kopie der Konten, der Einstellungen und dessen, was alle angesehen haben.',
        },
        secretKey: {
          title: 'POLYFIN_SECRET_KEY setzen',
          help: 'Er verschlüsselt die Schlüssel und Passwörter, die Polyfin speichert. Setze ihn und starte neu.',
        },
        address: {
          title: 'HTTPS bereitstellen oder eine öffentliche Adresse angeben',
          help: 'Apps unterwegs verbinden sich sicher, und Benachrichtigungen verlinken auf Polyfin.',
        },
        discovery: {
          title: 'Apps in deinem Netzwerk Polyfin finden lassen',
          help: 'Auf Suche im lokalen Netzwerk mit der Adresse antworten, die Apps erreichen.',
        },
      },
    },
    server: {
      restart: 'Neu starten',
      updateNow: 'Jetzt aktualisieren',
      install: (version: string) => `Polyfin ${version} installieren`,
      downloading: (percent: number) => `Download: ${percent} %`,
      confirmWith: 'Bestätigen mit',
      withPassword: 'Passwort',
      withCode: 'Zwei-Schritt-Code',
      password: 'Dein Passwort',
      code: 'Code deiner App oder ein Wiederherstellungscode',
      identityHelp: 'Jede dieser Aktionen fragt erneut danach.',
      restartTitle: 'Polyfin neu starten',
      restartText:
        'Polyfin beendet, was es gerade tut, Wiedergaben und Aufnahmen eingeschlossen, und beendet sich. Apps verbinden sich wieder, sobald es antwortet.',
      restartBy: {
        desktop: 'Polyfin Desktop startet es von selbst wieder.',
        confirmed:
          'Die Neustart-Richtlinie seines Containers oder sein Dienstverwalter startet es wieder, wie in den allgemeinen Einstellungen bestätigt.',
      },
      unknownTitle: 'Polyfin kommt vielleicht nicht zurück',
      unknown: {
        container:
          'Polyfin sieht die Neustart-Richtlinie seines Containers nicht. Ohne eine Richtlinie, die es wieder startet, etwa unless-stopped oder always, bleibt Polyfin gestoppt, bis es auf dem Host gestartet wird.',
        other:
          'Polyfin weiß nicht, ob ein Dienstverwalter es wieder startet. Ohne einen bleibt Polyfin gestoppt, bis es auf dem Host gestartet wird.',
      },
      unknownHelp:
        'Sobald das eingerichtet ist, schalte in den allgemeinen Einstellungen „Polyfin wird nach dem Beenden neu gestartet“ ein, und diese Warnung verschwindet.',
      restartConfirm: 'Neu starten',
      restartAnyway: 'Trotzdem neu starten',
      stopsPlaybacks: (count: number) =>
        count === 1 ? 'Diese Wiedergabe endet:' : `Diese ${count} Wiedergaben enden:`,
      restarting: 'Wird neu gestartet…',
      waitingTitle: 'Polyfin startet neu',
      waiting: 'Warte, bis Polyfin wieder antwortet…',
      waitingLong: (seconds: number) =>
        `Polyfin antwortet seit ${seconds} Sekunden nicht. Wenn nichts es wieder startet, starte es auf dem Host.`,
      secretTitle: 'Neues Signaturgeheimnis erstellen',
      secretText:
        'Polyfin erstellt ein neues Signaturgeheimnis und startet dann neu: Es beendet, was es gerade tut, Wiedergaben und Aufnahmen eingeschlossen, und beendet sich. Alle Wiedergabeadressen, Live-Stream-Links, Bildadressen und Konfigurieren-Links, die es zuvor vergeben hat, funktionieren nicht mehr. Apps bleiben angemeldet und fragen erneut an, was sie abspielen, sobald es antwortet.',
      secretConfirm: 'Erstellen und neu starten',
      secretAnyway: 'Trotzdem erstellen und neu starten',
      installTitle: (version: string) => `Polyfin ${version} installieren`,
      installText:
        'Polyfin Desktop lädt die neue Version herunter und prüft sie, stoppt dann Polyfin, installiert sie und startet sie, wie Polyfin installieren in seinem Menü. Wiedergaben und Aufnahmen enden in der Zeit.',
      installConfirm: 'Installieren',
      installing: 'Wird angefragt…',
      installWaitingTitle: (version: string) => `Polyfin ${version} wird installiert`,
      installStopping:
        'Polyfin stoppt, um die neue Version zu installieren. Warte, bis es wieder antwortet…',
      installFailed:
        'Polyfin Desktop konnte das Update nicht installieren: Der Protokollordner sagt warum. Polyfin läuft weiter wie zuvor.',
      updateTitle: 'Jetzt aktualisieren',
      updateText:
        'Polyfin bittet das in den allgemeinen Einstellungen eingetragene Update-Werkzeug, jetzt zu aktualisieren. Was es dann tut, liegt bei ihm: Ersetzt es den Container von Polyfin, stoppt Polyfin kurz.',
      updateConfirm: 'Anfrage senden',
      sending: 'Wird gesendet…',
      answer: (status: number) => `Das Update-Werkzeug hat HTTP ${status} geantwortet.`,
      answerEmpty: 'Seine Antwort enthält keinen Text.',
      watching:
        'Ersetzt das Werkzeug den Container von Polyfin, lädt diese Seite neu, sobald Polyfin wieder antwortet.',
      gone: 'Polyfin hat gestoppt, bevor das Werkzeug geantwortet hat: Das Werkzeug ersetzt es wohl gerade. Warte, bis Polyfin wieder antwortet…',
      tooSoon: 'Das wurde vor weniger als einer Minute angefragt. Versuche es gleich noch einmal.',
      close: 'Schließen',
    },
    live: {
      title: 'Aktuelle Wiedergabe',
      empty: 'Derzeit wird nichts abgespielt.',
      emptyHelp: 'Wiedergaben aus Jellyfin-Apps erscheinen hier innerhalb weniger Sekunden.',
      autoRefresh: 'Wird alle 3 Sekunden aktualisiert.',
      paused: 'Pausiert',
      unknownTitle: 'Titel nicht gefunden',
      movie: (year: number) => (year > 0 ? `Film, ${year}` : 'Film'),
      liveChannel: 'Live',
      progress: (title: string) => `Wiedergabeposition von ${title}`,
      remaining: (time: string) => `noch ${time}`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `von ${time}`,
      startedAt: (time: string) => `Gestartet ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} auf ${device}` : device),
      sharedLink: 'Freigabelink',
      downloadOn: (app: string, device: string) =>
        app ? `Download, ${app} auf ${device}` : 'Download',
      downloading: 'Wird heruntergeladen',
      downloadProgress: (title: string) => `Download-Fortschritt von ${title}`,
      downloadNotControllable:
        'Ein für die Offline-Wiedergabe konvertierter Download. Er endet, wenn die App ihn abbricht.',
      howItPlays: 'Art der Wiedergabe',
      details: 'Details',
      delivery: {
        directPlay: 'Direktes Abspielen',
        remux: 'Remux',
        conversion: 'Konvertierung',
        videoConversion: 'Videokonvertierung',
        audioConversion: 'Audiokonvertierung',
        trackConversion: 'Audiokonvertierung',
        stream: 'Streaming',
      } as Record<string, string>,
      deliveryHelp: {
        directPlay: 'Die App liest die Datei unverändert.',
        remux: 'Polyfin verpackt die Datei für die App neu, ohne sie neu zu kodieren.',
        conversion: 'Polyfin kodiert neu, was die App nicht abspielen kann.',
        videoConversion:
          'Polyfin konvertiert das Video und, wenn die App es braucht, auch den Ton.',
        audioConversion: 'Polyfin konvertiert nur den Ton. Das Video wird unverändert gesendet.',
        trackConversion:
          'Polyfin konvertiert den Titel in ein Format oder eine Bitrate, die die App abspielt.',
        stream:
          'Polyfin streamt die Datei an die App. Details werden wieder angezeigt, sobald die App mehr anfordert.',
      } as Record<string, string>,
      why: 'Grund',
      source: 'Quelle',
      sent: 'Gesendet',
      encoder: 'Encoder',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'CPU',
      copied: 'Kopiert',
      toneMapped: 'HDR zu SDR',
      burned: 'Untertitel eingebrannt',
      qualityGroup: 'Qualitätsgruppe',
      original: 'Original',
      sizeLimit: 'Kleiner als die Quelle',
      qualityPlayed: 'Abgespielte Qualität',
      switchedVersion: 'Gewechselte Version',
      bandwidth: {
        sent: (rate: string) => `${rate} an die App`,
        received: (rate: string) => `${rate} von der Quelle`,
        redirected: 'Die App liest die Quelle selbst',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'Adresse der App',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'lokales Netzwerk' : 'Internet'}`,
        path: 'Weg',
        throughPolyfin: 'Über Polyfin',
        sourceHost: 'Host der Quelle',
        sourceSees: 'Die Quelle sieht',
        polyfinNetwork: 'Das Netzwerk von Polyfin',
        appNetwork: 'Das Netzwerk der App',
        routes: {
          interface: (name: string) => `Netzwerkschnittstelle ${name}`,
          proxy: (address: string) => `SOCKS5-Proxy ${address}`,
          wireguard: (server: string) => `WireGuard-Server ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Add-on',
        torrent: 'Torrent',
        localFolder: 'Lokaler Ordner',
        networkShare: 'Netzwerkfreigabe',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 Peer' : `${count} Peers`),
      qualityAmong: (played: string, offered: string) => `${played}, von ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `Die App ist unter ${height} gewechselt`,
        gpu: (height: string) => `Höchstens ${height}: von der Grafikkarte konvertiert`,
        processor: (height: string) => `Höchstens ${height}: vom Prozessor konvertiert`,
        toneMapping: (height: string) => `Höchstens ${height}: HDR vom Prozessor konvertiert`,
        gpuToneMapping: (height: string) =>
          `Höchstens ${height}: Nur bis dahin konvertiert die Grafikkarte HDR rechtzeitig`,
        qualityGroup: (height: string) => `Qualitätsgruppe: ${height}`,
        serverMax: (height: string) => `Maximale Qualität konvertierter Videos: ${height}`,
        app: (height: string) => `Von der App erlaubte Qualität: ${height}`,
        appBitrate: (rate: string) => `Von der App erlaubte Bitrate: ${rate}`,
        userBitrate: (rate: string) => `Maximale Qualität des Benutzers: ${rate}`,
      },
      unknown: 'Unbekannt',
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits} Bit`,
      stop: 'Stoppen',
      stopFor: (user: string) => `Wiedergabe von ${user} stoppen`,
      stopTitle: 'Diese Wiedergabe stoppen?',
      stopConfirm: (user: string, title: string) =>
        `„${title}“ auf dem Gerät von ${user} stoppen? Die App beendet die Wiedergabe sofort.`,
      stopped: 'Die App wurde zum Stoppen aufgefordert.',
      message: 'Nachricht senden',
      messageTo: (user: string) => `Nachricht an ${user} senden`,
      messageLabel: (device: string) => `Auf ${device} anzuzeigende Nachricht`,
      messageHint: 'Wird 10 Sekunden lang auf dem Gerät angezeigt. Höchstens 500 Zeichen.',
      send: 'Senden',
      messageSent: 'Nachricht gesendet.',
      notControllable: 'Diese App unterstützt keine Fernsteuerung.',
      sharedNotControllable:
        'Ein Gast, der über einen Freigabelink schaut. Wird der Link auf der Seite des Benutzers widerrufen, endet die Wiedergabe.',
    },
    reasons: {
      ContainerNotSupported: 'Dateiformat nicht unterstützt',
      VideoCodecNotSupported: 'Videocodec nicht unterstützt',
      AudioCodecNotSupported: 'Audiocodec nicht unterstützt',
      SubtitleCodecNotSupported: 'Untertitelformat nicht unterstützt',
      AudioIsExternal: 'Audio in separater Datei',
      SecondaryAudioNotSupported: 'Zweite Audiospur nicht unterstützt',
      VideoProfileNotSupported: 'Videoprofil nicht unterstützt',
      VideoLevelNotSupported: 'Video-Level nicht unterstützt',
      VideoResolutionNotSupported: 'Auflösung zu hoch',
      VideoBitDepthNotSupported: 'Video-Bittiefe nicht unterstützt',
      VideoFramerateNotSupported: 'Bildrate nicht unterstützt',
      RefFramesNotSupported: 'Zu viele Referenzbilder',
      AnamorphicVideoNotSupported: 'Anamorphes Video nicht unterstützt',
      InterlacedVideoNotSupported: 'Interlaced-Video nicht unterstützt',
      VideoCodecTagNotSupported: 'Videocodec-Tag nicht unterstützt',
      VideoBitrateNotSupported: 'Video-Bitrate zu hoch',
      AudioChannelsNotSupported: 'Zu viele Audiokanäle',
      AudioProfileNotSupported: 'Audioprofil nicht unterstützt',
      AudioSampleRateNotSupported: 'Audio-Abtastrate nicht unterstützt',
      AudioBitDepthNotSupported: 'Audio-Bittiefe nicht unterstützt',
      AudioBitrateNotSupported: 'Audio-Bitrate zu hoch',
      ContainerBitrateExceedsLimit: 'Über dem Bitratenlimit',
      UnknownVideoStreamInfo: 'Video nicht beschrieben',
      UnknownAudioStreamInfo: 'Audio nicht beschrieben',
      DirectPlayError: 'Direktes Abspielen fehlgeschlagen',
      VideoRangeTypeNotSupported: 'HDR nicht unterstützt',
      StreamCountExceedsLimit: 'Zu viele Spuren',
    } as Record<string, string>,
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'Du',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `Du schaust ${title} auf ${device}.`,
      lede: 'Melde ein Gerät mit Quick Connect an, wähle deine Quellen und richte dein Konto ein.',
      sourceCount: (count: number) =>
        count === 0 ? 'Noch keine' : count === 1 ? '1 Quelle' : `${count} Quellen`,
    },
    activity: {
      title: 'Letzte Aktivitäten',
      openLog: 'Protokoll öffnen',
      empty: 'Noch keine Aktivitäten.',
      emptyHelp:
        'Anmeldungen, Wiedergaben und Änderungen am Server erscheinen hier, sobald sie stattfinden.',
      warning: 'Warnung',
      error: 'Fehler',
      filter: 'Anzeigen',
      filters: {
        all: 'Alle',
        problems: 'Probleme',
        signIns: 'Anmeldungen',
        backOnline: 'Wieder online',
        playback: 'Wiedergabe',
        users: 'Benutzer',
        server: 'Server und Add-ons',
        recordings: 'Aufnahmen',
      },
      search: 'Gesamte Aktivität durchsuchen',
      user: 'Benutzer',
      allUsers: 'Alle Benutzer',
      more: 'Mehr',
      moreFilters: 'Weitere Filter',
      listLabel: 'Neueste Ereignisse',
      noMatch: 'Kein Ereignis gefunden.',
      noMatchHelp: 'Wähle einen anderen Filter oder leere die Suche.',
      count: (shown: number, total: number) =>
        `${shown} von ${total} ${total === 1 ? 'Ereignis' : 'Ereignissen'}.`,
      autoRefresh: 'Wird alle 15 Sekunden aktualisiert.',
    },
  },
}

export default home
