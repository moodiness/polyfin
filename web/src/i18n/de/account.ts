import type en from '../en/account'

const account: typeof en = {
  account: {
    catalog: {
      title: 'Verfügbarkeit im Katalog',
      help: 'Prüfe die Dateien und Add-ons für dein Profil. Bei Serien prüft Polyfin bis zu drei veröffentlichte Folgen. Öffne eine Staffel, um die anderen Folgen zu sehen.',
      source: 'Suchen oder Bibliothek wählen',
      browse: 'Bibliothek ansehen',
      back: 'Zurück zu den Ergebnissen',
      specials: 'Extras',
      only: 'Auf dieser Seite nur verfügbare Titel anzeigen',
      noneAvailable:
        'Auf dieser Seite ist keine Verfügbarkeit bestätigt. Deaktiviere den Filter, um alle Ergebnisse zu sehen.',
      empty: 'Keine Titel auf dieser Seite gefunden.',
      sourcesUnavailable:
        'Eine Quelle konnte ihre Titel nicht liefern. Wenn die Seite leer bleibt, wählen Sie „Aktualisieren“.',
      partialResults:
        'Einige Titel fehlen möglicherweise, weil eine Quelle nicht geantwortet hat. Wählen Sie „Aktualisieren“, um es erneut zu versuchen.',
      alternative: 'Weiterer Katalogeintrag',
      page: 'Seite',
      evidence:
        'Ein Eintrag garantiert keine Wiedergabe. Bei einer Analyse hat der Server die Datei gelesen. Bei aktivem Wiedergabeverlauf zählt nur der gemeldete Fortschritt deines Profils.',
      available: 'Verfügbar',
      unknown: 'Ungeprüft',
      missing: 'Keine passende Version',
      upcoming: 'Noch nicht erschienen',
      limited:
        'Einige Prüfungen wurden wegen des Anfragelimits einer Quelle verschoben. Wählen Sie in einigen Sekunden „Aktualisieren“, um es erneut zu versuchen.',
      incomplete: 'Einige Quellen haben ihre Versionen noch nicht bestätigt.',
      numbering: 'Jahr oder Folgennummern widersprechen sich. Prüfe den Titel vor der Wiedergabe.',
      versions: 'Versionen',
      local: 'Lokale Datei',
      remote: 'Stream',
      listed: 'Gelistet',
      analyzed: 'Analysiert',
      played: 'Kürzlich abgespielt',
      checked: 'Zuletzt geprüft',
      episodes: 'Folgen anzeigen',
    },
    requests: {
      search: 'Katalog durchsuchen',
      searchHelp:
        'Wähle einen Titel, um seine Verfügbarkeit zu verfolgen. Für andere Titel oder Anforderungen kannst du die Anfrage manuell eingeben.',
      noMatches: 'Keine Treffer. Du kannst die Anfrage manuell eingeben.',
      manual: 'Manuell eingeben',
      changeTitle: 'Titel ändern',
      audioLanguage: 'Audiosprache',
      subtitleLanguage: 'Untertitelsprache',
      originalAudio: 'Originalton',
      audioIn: (name: string) => `Audio auf ${name}`,
      subtitlesIn: (name: string) => `Untertitel auf ${name}`,
      quality: 'Mindestauflösung',
      any: 'Beliebig',
      hdr: 'HDR erforderlich',
      season: 'Staffel',
      firstEpisode: 'Erste Folge',
      lastEpisode: 'Letzte Folge',
      rangeHelp:
        'Gib für eine einzelne Folge dieselbe Nummer zweimal ein. Bis zu 32 aufeinanderfolgende Folgen pro Anfrage.',
      checkHelp:
        'Polyfin prüft deine Dateien und Add-ons. Ist bereits eine passende Version gelistet, wird die Anfrage direkt geschlossen. Andernfalls bleibt sie offen.',
      checkSubmit: 'Prüfen und senden',
      alreadyAvailable: 'Bereits in deinen Quellen verfügbar',
      available: 'Passende Version gefunden',
      missing: 'Keine passende Version',
      unknown: 'Prüfung unvollständig',
      waitingEpisodes: 'Ausstehende Folgen',
      title: 'Meine Anfragen',
      help: 'Bitte die Administratoren um einen Film oder eine Serie. Nur du und die Administratoren sehen die Anfrage und die Antwort.',
      newRequest: 'Titel anfragen',
      fromWaiting: 'Aus „Noch nicht verfügbar“ wählen',
      noWaiting: 'Auf deiner Merkliste wartet kein Titel auf Verfügbarkeit.',
      kind: 'Art',
      movie: 'Film',
      series: 'Serie',
      name: 'Titel',
      year: 'Jahr',
      details: 'Details',
      detailsHelp: 'Optional. Nenne Folgen, Audiosprache, Untertitel oder gewünschte Qualität.',
      send: 'Anfrage senden',
      sent: 'Anfrage gesendet',
      filter: 'Anfragestatus',
      open: 'Offen',
      closed: 'Abgeschlossen',
      refresh: 'Aktualisieren',
      noOpen: 'Keine offenen Anfragen.',
      noClosed: 'Keine abgeschlossenen Anfragen.',
      previous: 'Zurück',
      next: 'Weiter',
      pending: 'Ausstehend',
      approved: 'Genehmigt',
      fulfilled: 'Verfügbar',
      declined: 'Abgelehnt',
      cancelled: 'Zurückgezogen',
      review: 'Bearbeiten',
      withdraw: 'Zurückziehen',
      reply: 'Antwort der Administration',
      approve: 'Genehmigen',
      fulfil: 'Als verfügbar markieren',
      decline: 'Ablehnen',
      confirmWithdraw: 'Zurückziehen bestätigen',
      adminHelp:
        'Bearbeite die Anfragen aller Konten. Die Genehmigung hält deine Entscheidung fest. Markiere einen Titel als verfügbar, sobald die anfragende Person ihn ansehen kann.',
      queue: 'Angefragte Inhalte',
      auto: 'Automatische Genehmigung',
      autoHelp:
        'Neue Anfragen aus den ausgewählten Gruppen automatisch genehmigen. Bestehende Anfragen behalten ihren Status.',
    },
    family: {
      title: 'Was schauen wir zusammen?',
      help: 'Erstelle eine Gruppe mit bis zu sechs Personen oder tritt mit einem Code bei. Zwei Stunden lang vergleicht Polyfin eure Vorlieben und schlägt ungesehene Titel vor, auf die alle zugreifen können. Dein Name, dein Profil und dein Verlauf bleiben privat.',
      create: 'Gruppe erstellen',
      code: 'Einladungscode',
      join: 'Beitreten',
      copied: 'Code kopiert',
      copyHelp: 'Wähle den Code aus und kopiere ihn manuell.',
      members: 'Teilnehmende',
      expires: 'Läuft ab',
      end: 'Für alle beenden',
      leave: 'Verlassen',
      copy: 'Kopieren',
      waiting:
        'Teile den Code mit den Personen deiner Wahl. Sobald ihr zu zweit seid, gibt es Vorschläge.',
      show: 'Vorschläge anzeigen',
      empty:
        'Noch keine gemeinsamen Vorschläge. Öffne eine gemeinsame Bibliothek oder versuche es mit einer anderen Gruppe.',
    },
    title: 'Mein Konto',
    signedInAs: 'Angemeldet als ',
    roles: { administrator: 'Administrator', member: 'Mitglied' },
    exportData: 'Meine Daten exportieren',
    sectionsLabel: 'Kontobereiche',
    /** The link to Content › Sources, for an administrator told to change something there. */
    openSources: 'Quellen öffnen',
    /** The words above each group of sections, in the list of sections. */
    groups: {
      account: 'Konto',
      watching: 'Was ich schaue',
      languageSound: 'Sprachen und Ton',
      services: 'Dienste',
      import: 'Importieren',
    },
    sections: {
      statistics: 'Statistiken',
      tracking: 'Tracking',
      resume: 'Weiterschauen',
      nextUp: 'Als Nächstes',
      hidden: 'Ausgeblendete Titel',
      homeRows: 'Startseitenzeilen',
      trackChoices: 'Spuren und Versionen',
      taste: 'Geschmacksprofil',
      metadataLanguage: 'Metadatensprache',
      webTheme: 'Theme des Web-Players',
      appearance: 'Darstellung',
      languages: 'Sprachen',
      moonfin: 'Moonfin',
      browserScript: 'Browser-Skript',
      sound: 'Ton',
      sharedLinks: 'Freigabelinks',
      iptvLinks: 'IPTV-Apps',
      stremioLinks: 'Stremio-Apps',
      musicApps: 'Musik-Apps',
      reminders: 'Erinnerungen',
      liveTv: 'Live-TV',
      prerolls: 'Pre-Rolls',
      import: 'Von einem anderen Server importieren',
      appImport: 'Aus einer App importieren',
      playlists: 'Playlists',
      notifications: 'Benachrichtigungen',
      devices: 'Geräte',
      password: 'Passwort',
      twoStep: 'Zweistufige Anmeldung',
      provider: 'Identitätsanbieter',
    },
    metadataLanguage: {
      help: 'Die Sprache der Namen, Beschreibungen und Bilder von Titeln in deinen Apps, sofern eines der Add-ons des Servers sie in dieser Sprache beschreibt. Titel, die kein Add-on darin beschreibt, behalten die Beschreibung des Servers. Genres, Altersfreigaben und Personen bleiben für alle gleich. Namen, die Polyfin selbst erzeugt, etwa für Staffeln, folgen ihr, wenn Polyfin sie spricht: Englisch, Französisch, Deutsch, Spanisch, Italienisch oder Portugiesisch.',
      label: 'Metadatensprache',
      server: 'Die des Servers',
      noLanguage:
        'Noch kein Add-on des Servers hat eine Sprache, daher werden Titel in der Sprache des Servers beschrieben. Ein Administrator weist Add-ons unter Inhalte › Quellen eine Sprache zu.',
      /** The same, to an administrator, who gives addons a language themselves. */
      noLanguageAdministrator:
        'Noch kein Add-on des Servers hat eine Sprache, daher werden Titel in der Sprache des Servers beschrieben. Weise einem auf seiner Seite unter Inhalte › Quellen eine Sprache zu.',
      saved: 'Metadatensprache gespeichert.',
    },
    webTheme: {
      help: 'Das Aussehen des Web-Players in jedem Browser, in dem du dich anmeldest. Das Aussehen von jellyfin-web ist leichter, für Fernseher und ältere Telefone; Browser, die für LumaaGlaass zu alt sind, erhalten es von selbst. Ein Browser zeigt eine Änderung, sobald der Web-Player dort wieder geöffnet wird oder du dich dort anmeldest.',
      label: 'Theme des Web-Players',
      server: (theme: string) => `Das des Servers (${theme})`,
      choices: {
        lumaaglaass: 'LumaaGlaass',
        none: 'Aussehen von jellyfin-web',
        custom: 'Benutzerdefiniert',
      },
      saved: 'Theme des Web-Players gespeichert.',
    },
    moonfin: {
      sectionHelp:
        'Die Apps von Moonfin finden Polyfins Begleiter: deine Einstellungen, über deine Geräte synchronisiert, MDBList-Bewertungen und TMDB-Extras. Andere Apps merken keinen Unterschied.',
      label: 'Moonfins Begleiter',
      help: 'Ausgeschaltet arbeiten die Apps von Moonfin wie mit jedem Server: Deine Einstellungen bleiben auf jedem Gerät.',
      server: (state: string) => `Vorgabe des Servers (${state})`,
      saved: 'Moonfins Begleiter gespeichert.',
      sync: 'Synchronisierte Einstellungen',
      notSynced: 'Noch nicht synchronisiert',
      settings: (count: number) => (count === 1 ? '1 Einstellung' : `${count} Einstellungen`),
      settingsIn: (count: string, profiles: string) => `${count} in ${profiles}`,
      lastSaved: (when: string) => `Zuletzt gespeichert ${when}`,
      lastSavedBy: (when: string, app: string) => `Zuletzt gespeichert ${when} von ${app}`,
      profiles: { global: 'Global', tv: 'TV', desktop: 'Desktop', mobile: 'Mobil' },
      reset: 'Meine synchronisierten Einstellungen zurücksetzen',
      resetTitle: 'Deine synchronisierten Einstellungen zurücksetzen?',
      resetConfirm:
        'Polyfin vergisst die Einstellungen, die die Apps von Moonfin für dich synchronisiert haben. Deine Geräte beginnen dann wieder bei den Standardwerten des Servers.',
      resetUser: 'Zurücksetzen',
      resetDone: 'Synchronisierte Einstellungen zurückgesetzt.',
      pin: {
        title: 'Anmelde-PIN',
        none: 'Keine. Eine in einer App von Moonfin festgelegte PIN kommt hierher, sobald sie das nächste Mal eingegeben wird.',
        ownSet:
          'Die Apps von Moonfin fragen danach, bevor sie dein Profil öffnen, auf jedem Gerät.',
        userSet:
          'Die Apps von Moonfin fragen danach, bevor sie dieses Profil öffnen, auf jedem Gerät.',
        waiting: (time: string) => `Zu viele falsche Versuche: Vor ${time} wird keiner geprüft.`,
        wrong: (count: number) =>
          count === 1
            ? '1 falscher Versuch seit der letzten richtigen PIN.'
            : `${count} falsche Versuche seit der letzten richtigen PIN.`,
        add: 'PIN festlegen',
        change: 'PIN ändern',
        remove: 'PIN entfernen',
        addTitle: 'Anmelde-PIN festlegen',
        changeTitle: 'Anmelde-PIN ändern',
        ownText:
          'Die Apps von Moonfin fragen in ihrer Benutzerauswahl danach, bevor sie dein Profil öffnen, auf jedem Gerät. Andere Apps und die Anmeldung bei Polyfin fragen nie danach.',
        userText: (name: string) =>
          `Die Apps von Moonfin fragen in ihrer Benutzerauswahl danach, bevor sie das Profil von ${name} öffnen. Eine neue PIN ersetzt die alte, ohne nach ihr zu fragen: So wird eine vergessene PIN zurückgesetzt, und jede Wartezeit nach falschen Versuchen endet.`,
        current: 'Aktuelle PIN',
        forgot: 'Vergessen? Ein Administrator kann eine neue festlegen.',
        new: 'Neue PIN',
        digits: 'Vier Ziffern.',
        save: 'PIN speichern',
        removeTitle: 'Deine Anmelde-PIN entfernen?',
        removeText: 'Die Apps von Moonfin öffnen dein Profil dann, ohne nach einer PIN zu fragen.',
        userRemoveTitle: (name: string) => `Die Anmelde-PIN von ${name} entfernen?`,
        userRemoveText:
          'Die Apps von Moonfin öffnen das Profil dann, ohne nach einer PIN zu fragen.',
        saved: 'PIN gespeichert.',
        removed: 'PIN entfernt.',
      },
    },
    browserScript: {
      sectionHelp:
        'Ein Polyfin-Button auf den Titelseiten von IMDb, TMDB, Trakt, Letterboxd und TheTVDB. Er findet den Titel auf diesem Server, spielt ihn auf einem deiner Geräte ab, bereitet ihn vor oder fügt ihn deinen Favoriten, deiner Merkliste oder deinen Playlists hinzu. Er spricht nur mit diesem Server.',
      managers:
        'Es läuft in einem Userscript-Manager, den du einmal in jedem Browser installierst:',
      browsers: {
        chromium: {
          name: 'Chrome, Edge und Brave',
          how: 'Violentmonkey. Öffne dann auf der Erweiterungsseite des Browsers die Details des Managers und schalte die Option ein, die Nutzerskripte erlaubt. Tampermonkey führt das Skript in der Seite aus, wo es abgeschaltet bleibt.',
        },
        firefox: {
          name: 'Firefox',
          how: 'Violentmonkey. Tampermonkey führt das Skript in der Seite aus, wo es abgeschaltet bleibt.',
        },
        safari: {
          name: 'Safari auf Mac, iPhone und iPad',
          how: 'Die App Userscripts aus dem App Store. Schalte sie in den Erweiterungen von Safari ein und erlaube sie auf den fünf Seiten und, um das Skript zu installieren, auf der Adresse dieses Servers. Bei einem Server mit http:// aktualisiert sie das Skript nicht: Installiere es nach einem Update von Polyfin erneut, oder nutze HTTPS mit einem Zertifikat, dem deine Geräte vertrauen.',
        },
      },
      install: 'Browser-Skript installieren',
      installHelp:
        'Dein Manager zeigt das Skript und bittet dich, es zu bestätigen. Danach hält er es mit diesem Server aktuell; in Safari allerdings nur über HTTPS.',
      signIn:
        'Öffne dann eine Titelseite auf einer der fünf Seiten und melde dich über den Polyfin-Button mit Quick Connect an: Dein Passwort wird dort nie eingegeben.',
      docs: 'So funktioniert es',
    },
    audioRegion: {
      help: 'Die Synchronfassung, die du bevorzugst, wenn eine Sprache für eine Region eigens synchronisiert wird: Französisch für Frankreich oder für Québec, Spanisch für Spanien oder für Lateinamerika, Portugiesisch für Brasilien oder für Portugal. Sie gilt für die Audiosprache, die du in deinen Apps gewählt hast, sonst die des Servers, wenn es die Sprache der Region ist, und legt sie fest, wenn keine gewählt ist. In dieser Sprache werden die Audiospuren der Region zuerst abgespielt, und ihre Versionen kommen zuerst, wenn der Server Versionen nach Sprache sortiert.',
      label: 'Audioregion',
      none: 'Keine',
      saved: 'Audioregion gespeichert.',
      regions: {
        'fr-FR': 'Französisch (Frankreich)',
        'fr-CA': 'Französisch (Québec)',
        'es-ES': 'Spanisch (Spanien)',
        'es-419': 'Spanisch (Lateinamerika)',
        'pt-BR': 'Portugiesisch (Brasilien)',
        'pt-PT': 'Portugiesisch (Portugal)',
      },
    },
    interfaceSize: {
      help: 'Die Größe der Texte und Bedienelemente dieser Admin-App in jedem Browser, in dem du dich anmeldest. Kompakt zeigt auf einem Computer mehr von einer Seite, Groß ist auf einem Fernseher, einem Tablet oder aus der Ferne besser lesbar. Auf einem Smartphone sehen beide gleich aus. Abgemeldet behält ein Browser die Größe, die er zuletzt gezeigt hat.',
      label: 'Größe der Oberfläche',
      compact: 'Kompakt',
      large: 'Groß',
      saved: 'Größe der Oberfläche gespeichert.',
    },
    sound: {
      help: 'Zwei Wege, Ihre Videos lauter und gleichmäßiger zu machen, als Ihre Apps sie abspielen, jeder mit seinem Preis. Sie gelten ab Ihrer nächsten Wiedergabe.',
      boostVolume: 'Lautstärke im Web-Player anheben',
      boostVolumeHelp:
        'Macht Videos im Web-Player lauter, im Browser und in den Jellyfin-Apps für Android und iOS: etwa 8 dB bei leisen Stellen und 5 dB bei lauten, ein Kompressor hält die Spitzen, und die Lautstärke des Players funktioniert weiter. Die Arbeit macht Ihr Browser, doch damit sie die Streams der Add-ons erreicht, sendet der Server Ihrem Web-Player diese Streams selbst, statt ihn zu ihrer Quelle zu schicken, was Bandbreite des Servers beansprucht. Die eigenen Player der Apps erreicht es nicht, ebenso wenig Streams, die ein iPhone oder iPad als HLS abspielt. Das Einstellungsmenü des Players schaltet es ebenfalls ein und aus.',
      convertSound: 'Ton konvertieren und angleichen',
      convertSoundHelp:
        'Der Server konvertiert den Ton Ihrer Videos und Sender und gleicht ihn auf -16 LUFS an, das Bild wird kopiert, sodass jede App ihn lauter und gleichmäßig abspielt. Der Preis: Nichts wird direkt abgespielt, jede Wiedergabe beansprucht etwas vom Prozessor des Servers, und Surround-Ton erreicht einen Receiver konvertiert statt als Originalspur.',
      saved: 'Ton gespeichert.',
      group: 'Ihre Gruppe legt diese fest: Ein Administrator ändert sie auf ihrer Seite.',
    },
    prerolls: {
      help: 'Die kurzen Videos, die der Server vor Filmen und Episoden abspielt, in den Jellyfin-Apps, die danach fragen.',
      play: 'Pre-Rolls abspielen',
      playHelp: 'Wenn aus, starten deine Filme und Episoden sofort.',
      on: 'Pre-Rolls laufen vor deinen Filmen und Episoden.',
      off: 'Deine Filme und Episoden starten sofort.',
    },
    onNow: {
      help: 'Was die Reihe „Gerade läuft“ zeigt, auf dem Startbildschirm und der Live-TV-Seite des Web-Players und der Jellyfin-Apps. Ihre Lieblingssender stehen zuerst.',
      favoritesOnly: 'Nur Lieblingssender',
      favoritesOnlyHelp:
        '„Gerade läuft“ zeigt nur Ihre Lieblingssender. Wenn keiner von ihnen etwas sendet, zeigt es alle Sender.',
      on: '„Gerade läuft“ zeigt jetzt nur Ihre Lieblingssender.',
      off: '„Gerade läuft“ zeigt jetzt alle Sender, Ihre Lieblingssender zuerst.',
    },
    taste: {
      help: 'Was Polyfin über deinen Geschmack gelernt hat, aus den Filmen und Serien, die du zu Ende gesehen, erneut gesehen, früh abgebrochen, gemocht, nicht gemocht, zu Favoriten gemacht und ausgeblendet hast, die neuesten zählen am meisten. Sobald es dich gut genug kennt, ordnet es Top-Tipps für dich sowie ähnliche Titel und Vorschläge. Es bleibt auf dem Server: Nur du siehst es.',
      notBuilt: 'Noch nicht erstellt',
      notBuiltHelp: 'Polyfin erstellt dein Profil im Hintergrund, jede Stunde.',
      certainty: 'Wie gut es dich kennt',
      builtFrom: (titles: number) =>
        `Erstellt aus ${titles === 1 ? '1 Titel' : `${titles} Titeln`},`,
      home: 'Empfehlungen für dich',
      homeHelp:
        'Favoriten und hoch bewertete Titel erscheinen zuerst. Ein Daumen nach unten entfernt einen Vorschlag. Sobald dein Profil bereit ist, rücken Genres nach vorn, die du zu dieser Tageszeit häufig ansiehst.',
      atThisHour: (genres: string) => 'Momentan bevorzugte Genres sind ' + genres,
      belowGate:
        'Schau noch ein paar Titel zu Ende oder bewerte sie positiv. Deine Favoriten und Bewertungen beeinflussen die Auswahl bereits.',
      facets: {
        genre: 'Genres',
        director: 'Regie',
        cast: 'Besetzung',
        decade: 'Jahrzehnte',
        language: 'Sprachen',
      },
      liked: 'Du magst',
      disliked: 'Du magst weniger',
      vetoed: 'aus Top-Tipps ausgeschlossen',
      taglines: 'Mir sagen, warum ein Titel zu mir passt',
      taglinesHelp:
        'Die Seite eines Titels beginnt mit „87 % für dich · weil du … magst“, sobald dein Profil dich gut genug kennt.',
      taglinesOn: 'Titel sagen jetzt, warum sie zu dir passen.',
      taglinesOff: 'Titel sagen nicht mehr, warum sie zu dir passen.',
    },
    homeRows: {
      help: 'Die Zeilen, die der Administrator für dich zur Startseite des Web-Players hinzufügt. Schalte eine aus, um sie von deiner Startseite zu entfernen, und auch aus deinen Bibliotheken in anderen Apps, wenn sie dort ebenfalls eine ist. Die eigenen Bereiche des Web-Players bleiben in seinen Einstellungen › Startseite.',
      empty: 'Keine Startseitenzeile',
      emptyHelp:
        'Der Administrator hat für dich keine Zeile zur Startseite des Web-Players hinzugefügt.',
      watchlistKind: 'Deine Merkliste',
      playlistsKind: 'Eine Zeile je Liste, die du mit ♥ markiert hast',
      on: (name: string) => `${name} ist wieder auf deiner Startseite.`,
      off: (name: string) => `${name} ist nicht mehr auf deiner Startseite.`,
    },
    trackChoices: {
      versions: 'Meine letzte Versionsauswahl merken',
      versionsHelp:
        'Wenn du eine Version eines Films oder einer Folge auswählst und abspielst, wird sie auf allen deinen Geräten zuerst angezeigt, solange sie verfügbar ist. Vom Administrator angeheftete Versionen haben Vorrang.',
      seriesGroups: 'Dieselbe Release-Gruppe für weitere Folgen bevorzugen',
      seriesGroupsHelp:
        'Bei Folgen ohne gespeicherte Auswahl erscheint eine Version der am häufigsten von dir gewählten Gruppe zuerst. Ihr Name muss in den Dateinamen von mindestens zwei Folgen dieser Serie stehen, die du ausgewählt und angesehen hast.',
      forgetGroups: 'Bevorzugte Release-Gruppen vergessen?',
      forgetGroupsHelp:
        'Die Gruppenpräferenzen für alle Serien werden gelöscht. Deine Versionsauswahl für einzelne Filme und Folgen bleibt erhalten.',
      forgetVersions: 'Deine Versionsauswahl vergessen?',
      forgetVersionsHelp:
        'Beim Ausschalten werden alle gespeicherten Versionsauswahlen und Gruppenpräferenzen gelöscht. Deine Audio- und Untertitelauswahl bleibt erhalten.',
      help: 'Wenn Sie eine andere Tonspur oder andere Untertitel wählen als die, die eine Serie oder ein Film standardmäßig abspielt, behalten die nächsten Wiedergaben diese Sprache bei, in jeder Folge und in jeder Version, in allen Apps. Das folgt „Tonspur auf Basis des letzten Objekt auswählen“ und „Untertitel auf Basis des letzten Objekts auswählen“ in den Wiedergabeeinstellungen des Webplayers, die eingeschaltet sind, sofern Sie sie nicht ausgeschaltet haben.',
      none: 'Keine Spurauswahl gespeichert.',
      kept: (count: number) =>
        count === 1
          ? 'Spurauswahl für 1 Serie oder Film gespeichert.'
          : `Spurauswahl für ${count} Serien und Filme gespeichert.`,
      forget: 'Meine Spurauswahl vergessen',
      title: 'Ihre Spurauswahl vergessen?',
      confirmHelp:
        'Alle Serien und Filme spielen wieder die Spuren, die Ihre Spracheinstellungen wählen.',
      confirm: 'Vergessen',
      forgetting: 'Wird vergessen…',
      done: 'Ihre Spurauswahl wurde vergessen.',
    },
    watching: {
      resumeHelp:
        'Die begonnenen Titel in deinem Weiterschauen, für Apps, die keinen daraus entfernen können. Entfernen nimmt einen Titel heraus, ohne zu ändern, ob er als gesehen gilt. Ein Import aus einem Tracking-Dienst oder einer App bringt ihn nur mit einem neueren Fortsetzungspunkt zurück.',
      hiddenHelp:
        'Die Titel, die du in deinen Bibliotheken, Startseitenzeilen, Suchen und ähnlichen Titeln ausgeblendet hast. Über einen Link lassen sie sich weiterhin öffnen. Im Web-Player blendet das ⋮-Menü eines Titels ihn aus.',
      remove: 'Entfernen',
      removeLabel: (name: string) => `${name} aus Weiterschauen entfernen`,
      removed: (name: string) => `${name} ist nicht mehr in Weiterschauen.`,
      resumeEmpty: 'Nichts begonnen',
      resumeEmptyHelp: 'Filme und Folgen, die du beginnst, erscheinen hier, bis du sie beendest.',
      progress: (position: string, runtime: string) => `${position} von ${runtime}`,
      showAgain: 'Wieder anzeigen',
      showLabel: (name: string) => `${name} wieder anzeigen`,
      shown: (name: string) => `${name} ist wieder in deinen Listen.`,
      hiddenEmpty: 'Kein ausgeblendeter Titel',
      hiddenEmptyHelp: 'Blende einen Titel über sein ⋮-Menü im Web-Player aus.',
      hiddenOn: 'Ausgeblendet',
      nextUpHelp:
        'Die nächste Folge jeder Serie, die du schaust, wie deine Apps „Als Nächstes“ anzeigen. Entfernen nimmt eine Serie aus „Als Nächstes“, ohne zu ändern, was du gesehen hast, bis du eine ihrer Folgen abspielst oder eine neue erscheint; ihre Seite öffnet weiterhin ihre nächste Folge. Im Web-Player tut das ⋮-Menü einer Karte in „Als Nächstes“ dasselbe.',
      nextUpRemoveLabel: (name: string) => `${name} aus „Als Nächstes“ entfernen`,
      nextUpRemoved: (name: string) => `${name} ist nicht mehr in „Als Nächstes“.`,
      nextUpEmpty: 'Nichts als Nächstes',
      nextUpEmptyHelp: 'Die Serien, die du schaust, erscheinen hier mit ihrer nächsten Folge.',
      nextUpMore: (count: number) =>
        count === 1
          ? 'Und 1 weitere Folge, in deinen Apps.'
          : `Und ${count} weitere Folgen, in deinen Apps.`,
      nextUpRemovedList: 'Aus „Als Nächstes“ entfernte Serien',
      nextUpRemovedOn: 'Entfernt',
      nextUpDroppedList: 'Auf einem Tracking-Dienst abgebrochen',
      nextUpDroppedHelp:
        'Sie kehren in „Als Nächstes“, „Demnächst“ und Weiterschauen zurück, sobald der Dienst sie nicht mehr als abgebrochen führt oder du eine ihrer Folgen abspielst.',
      nextUpDroppedOn: (service: string) => `Auf ${service} abgebrochen`,
      nextUpShowLabel: (name: string) => `${name} wieder in „Als Nächstes“ anzeigen`,
      nextUpShown: (name: string) => `${name} ist wieder in „Als Nächstes“.`,
      watchingApps: '„Weiterschauen“ und „Als Nächstes“ in allen Apps zusammenfassen',
      watchingAppsHelp:
        'Lass „Weiterschauen“ auf der Startseite aktiviert. Die zuletzt angesehenen Titel stehen vorn. Für die nächste Folge zählt, wann du die vorherige gesehen hast. Einige Apps zeigen weiterhin eine leere Überschrift „Als Nächstes“.',
      appsDefault: (state: string) => `Servervorgabe (${state})`,
      appsSaved: 'Einstellung gespeichert. Aktualisiere die Startseite deiner Apps.',
      combineContinueWatching: 'Beide Zeilen nur im Webplayer zusammenfassen',
      combineHelp:
        'Lass unter Einstellungen › Startseite im Webplayer beide Bereiche aktiviert. Andere Apps erhalten die Listen getrennt. In der gemeinsamen Reihe stehen die zuletzt angesehenen Titel vorn.',
      combineOn:
        'Beim nächsten Öffnen der Startseite des Webplayers erscheinen beide Listen in einer Reihe.',
      combineOff: 'Beide Listen erscheinen wieder getrennt.',
      withResume: 'Aus Weiterschauen entfernen nimmt die Serie auch aus „Als Nächstes“',
      withResumeHelp:
        'Eine Folge aus Weiterschauen zu entfernen nimmt dann auch ihre Serie aus „Als Nächstes“, auf dieselbe Weise, bis du eine ihrer Folgen abspielst oder eine neue erscheint.',
      withResumeOn: 'Aus Weiterschauen entfernen nimmt die Serie jetzt auch aus „Als Nächstes“.',
      withResumeOff: 'Aus Weiterschauen entfernen nimmt die Serie nicht mehr aus „Als Nächstes“.',
      kinds: {
        movie: 'Film',
        series: 'Serie',
        episode: 'Folge',
        video: 'Heimvideo',
        replay: 'Replay',
      } as Record<string, string>,
    },
    reminders: {
      help: 'Die Live-TV-Sendungen, an die du dich über ihre Seite im Web-Player erinnern lassen wolltest. Jede Erinnerung erscheint auf deinen Zielen, die „Sendungsbeginn“ gewählt haben, so lange vorher, wie du es unter Benachrichtigungen eingestellt hast.',
      empty: 'Keine Erinnerung',
      emptyHelp:
        'Auf der Seite einer kommenden Sendung im Web-Player legt „Erinnere mich“ eine an.',
      everyAiring: (time: string) => `Jede Ausstrahlung gegen ${time}`,
      next: 'Nächste ',
      noAiring: 'Keine Ausstrahlung im Fernsehprogramm',
      delete: 'Löschen',
      deleteLabel: (name: string) => `Erinnerung an ${name} löschen`,
      deleted: (name: string) => `Die Erinnerung an ${name} wurde gelöscht.`,
      settingsTitle: 'Erinnerungen',
      before: 'Erinnere mich vorher',
      beforeHelp: 'Wie lange vor Beginn einer Sendung ihre Erinnerung erscheint.',
      minutes: (minutes: number) =>
        minutes === 1 ? '1 Minute' : minutes === 60 ? '1 Stunde' : `${minutes} Minuten`,
      onApps: 'Erinnerungen auch in meinen Apps anzeigen',
      onAppsHelp:
        'Jede Erinnerung erscheint auch in deinen Jellyfin-Apps, die Nachrichten annehmen, etwa im Web-Player, solange er geöffnet ist, so wie „Nachricht senden“ eine anzeigt.',
      noTarget:
        'Keines deiner Ziele hat „Sendungsbeginn“ gewählt, und deine Apps sind ausgeschaltet: Deine Erinnerungen würden dich nirgends erreichen.',
      saved: 'Erinnerungseinstellungen gespeichert.',
    },
    importEvery: (minutes: number) =>
      minutes < 60
        ? `alle ${minutes} Minuten`
        : minutes === 60
          ? 'stündlich'
          : `alle ${minutes / 60} Stunden`,
    serverImport: {
      description:
        'Übernimm deine gesehenen Filme und Folgen, Fortsetzungspunkte und Favoriten von einem Jellyfin-, Emby- oder Plex-Server, den du früher genutzt hast, oder deine Filme aus deinem Letterboxd-Export. Sie landen nur in deinem Konto und ergänzen nur, was Polyfin bereits hat. Auf den anderen Server wird nichts geschrieben.',
      serverKind: 'Server',
      address: 'Serveradresse',
      addressHelp:
        'Die Adresse, unter der sich der Server im Browser öffnet, z. B. https://jellyfin.example.com: eine öffentliche Adresse, oder eine im lokalen Netzwerk, wenn ein Administrator importiert.',
      privateNetwork:
        'Dieser Server liegt unter einer Adresse im lokalen Netzwerk. Nur Administratoren können von einem solchen Server importieren: Bitte einen von ihnen, den Import zu starten.',
      name: 'Dein Benutzername dort',
      password: 'Dein Passwort dort',
      passwordHelp:
        'Wird nur für diesen Import verwendet und nie gespeichert. Polyfin meldet sich wie die Apps des Servers mit deinem Konto an und danach wieder ab. Lass das Feld leer, wenn dein Konto kein Passwort hat.',
      start: 'Meinen Wiedergabeverlauf importieren',
      starting: 'Wird gestartet…',
      started: 'Der Import wurde gestartet. Du kannst diese Seite verlassen: Er läuft weiter.',
      lastTitle: 'Dein letzter Import',
      from: (server: string) => `Von ${server}`,
    },
    plexImport: {
      help: 'Melde dich auf der Seite von Plex bei Plex an und wähle dann den Server. Polyfin liest dort in deinem Namen die Filme und Folgen, die du abgespielt, als gesehen markiert oder synchronisiert hast, deine Fortsetzungspunkte und Bewertungen sowie deine Plex-Watchlist. Polyfin sieht dein Plex-Passwort nie: Was Plex ihm gibt, wird nur für diesen Import verwendet und danach abgemeldet.',
      signIn: 'Mit Plex anmelden',
      signingIn: 'Plex wird gefragt…',
      approve:
        'Melde dich auf der Seite von Plex an, die sich in einem neuen Tab öffnet, und komm dann hierher zurück.',
      open: 'Anmeldeseite von Plex öffnen',
      waiting: 'Warte auf deine Anmeldung bei Plex…',
      signedInAs: (name: string) => `Bei Plex angemeldet als ${name}.`,
      profile: 'Plex-Home-Profil',
      profileHelp:
        'Das Profil, dessen Wiedergabedaten übernommen werden. Ein verwaltetes Profil hat keine eigene Anmeldung: Wähle es hier.',
      managed: (name: string) => `${name} (verwaltet)`,
      pin: 'PIN des Profils',
      pinHelp: 'Die PIN, die dieses Profil bei Plex verlangt.',
      useProfile: 'Dieses Profil verwenden',
      switching: 'Wird gewechselt…',
      server: 'Server',
      serverHelp:
        'Die Plex-Server, auf die dieses Profil zugreift. Polyfin erreicht den gewählten unter den Adressen, die Plex für ihn angibt: den öffentlichen, und denen im lokalen Netzwerk, wenn ein Administrator importiert.',
      privateNetwork:
        'Dieser Server hat unter keiner öffentlichen Adresse geantwortet, und seine anderen Adressen liegen in einem lokalen Netzwerk. Nur Administratoren können von einem solchen Server importieren: Bitte einen von ihnen, den Import zu starten.',
      owned: (name: string) => `${name} (deiner)`,
      noServers: 'Dieses Profil greift auf keinen Plex-Server zu.',
      watchlist: 'Watchlist in meine Merkliste',
      watchlistHelp:
        'Die Filme und Serien deiner Plex-Watchlist kommen in deine Wiedergabeliste „Merkliste“ in Polyfin, eine Serie als ihre ausgestrahlten Folgen. Nur was du noch nicht gesehen hast, wird hinzugefügt.',
      cancel: 'Abbrechen',
    },
    letterboxd: {
      option: 'Letterboxd (Exportdatei)',
      help: 'Öffne in Letterboxd Settings › Import & Export und wähle Export your data: Letterboxd erstellt eine ZIP-Datei. Wähle sie hier unverändert aus. Polyfin liest sie im Arbeitsspeicher und speichert sie nie.',
      watchedHelp:
        'Die Filme, die du gesehen hast, werden als gesehen markiert, mit dem letzten Datum aus deinem Tagebuch und so oft, wie es sie verzeichnet. Jeder Film wird anhand von Name und Jahr in den Metadaten-Add-ons des Servers gesucht und übernommen, wenn diese genau einen Film mit diesem Namen und Jahr kennen.',
      noSearch:
        'Kein Metadaten-Add-on dieses Servers sucht nach Filmen: Kein Film aus dem Export kann gefunden werden. Bitte einen Administrator, eines hinzuzufügen.',
      /** The same, to an administrator, who adds addons themselves. */
      noSearchAdministrator:
        'Kein Metadaten-Add-on dieses Servers sucht nach Filmen: Kein Film aus dem Export kann gefunden werden. Füge unter Inhalte › Quellen eines hinzu.',
      file: 'Exportdatei',
      fileHelp: 'Die ZIP-Datei von Letterboxd, höchstens 20 MB groß.',
      choose: 'Datei auswählen',
      chooseAnother: 'Andere Datei auswählen',
      tooLarge: 'Diese Datei ist größer als 20 MB: Wähle die ZIP-Datei von Letterboxd aus.',
      watchlist: 'Watchlist in meine Merkliste',
      watchlistHelp:
        'Die Filme deiner Letterboxd-Watchlist kommen in deine Wiedergabeliste „Merkliste“ in den Jellyfin-Apps. Nur die, die du noch nicht begonnen hast, werden hinzugefügt.',
      ratings: 'Bewertungen',
      ratingsHelp:
        'Deine Sterne werden zu deiner Bewertung von 10: 3,5 Sterne ergeben 7. Eine Bewertung, die du in Polyfin bereits hast, bleibt erhalten.',
      likes: 'Gelikte Filme als Favoriten',
      likesHelp: 'Die Filme, die du auf Letterboxd gelikt hast, werden zu deinen Favoriten.',
      forUser: {
        watchedHelp:
          'Die gesehenen Filme werden als gesehen markiert, mit dem letzten Datum aus dem Tagebuch und so oft, wie es sie verzeichnet. Jeder Film wird anhand von Name und Jahr in den Metadaten-Add-ons des Servers gesucht und übernommen, wenn diese genau einen Film mit diesem Namen und Jahr kennen.',
        watchlist: 'Watchlist in die Merkliste des Benutzers',
        watchlistHelp:
          'Die Filme der Letterboxd-Watchlist kommen in die Wiedergabeliste „Merkliste“ des Benutzers in den Jellyfin-Apps. Nur die, die er noch nicht begonnen hat, werden hinzugefügt.',
        ratingsHelp:
          'Die Sterne werden zur Bewertung von 10: 3,5 Sterne ergeben 7. Eine bereits vorhandene Bewertung in Polyfin bleibt erhalten.',
        likesHelp: 'Die auf Letterboxd gelikten Filme werden zu Favoriten des Benutzers.',
      },
      start: 'Von Letterboxd importieren',
      starting: 'Wird gesendet…',
      started: 'Der Import wurde gestartet. Du kannst diese Seite verlassen: Er läuft weiter.',
      currentTitle: 'Import läuft',
      lastTitle: 'Letzter Import',
      ownLastTitle: 'Dein letzter Import',
      from: 'Aus einem Letterboxd-Export',
      startedLabel: 'Gestartet',
      endedLabel: 'Beendet',
      startedBy: (name: string) => `Gestartet von ${name}`,
      states: { running: 'Läuft', done: 'Fertig', failed: 'Fehlgeschlagen' },
      problem:
        'Bei Polyfin ist während des Imports ein Fehler aufgetreten: Details stehen im Serverprotokoll. Bereits Importiertes bleibt erhalten.',
      searching: (searched: number, movies: number) =>
        `Filme werden gesucht: ${searched} von ${movies}.`,
      searchingLabel: 'Gesuchte Filme',
      summary: (movies: number, added: string) =>
        `${movies === 1 ? '1 Film' : `${movies} Filme`}: ${added}.`,
      played: (count: number) => `${count} als gesehen markiert`,
      addedToWatchlist: (count: number) => `${count} zur Merkliste hinzugefügt`,
      rated: (count: number) => `${count} bewertet`,
      favorites: (count: number) => `${count} zu Favoriten gemacht`,
      unmatchedHelp:
        'Diese Filme wurden nicht importiert. Jeder Film wird anhand von Name und Jahr gesucht und nur übernommen, wenn die Metadaten-Add-ons des Servers genau einen Film mit diesem Namen und Jahr kennen.',
      reasons: {
        not_found: 'Nicht gefunden',
        ambiguous: 'Mehrere Filme mit diesem Namen und Jahr',
        search_failed: 'Suche fehlgeschlagen',
      },
    },
    appImport: {
      description:
        'Übernimm, was du in einer App auf Basis von Add-ons geschaut hast: die abgespielten Filme und Folgen mit ihren Daten, deine Fortsetzungspunkte und die Bibliothek der App, die in Jellyfin-Apps in deine Wiedergabeliste „Merkliste“ kommt, zugeordnet über IMDb, TMDB oder Kitsu. Sie ergänzen nur, was Polyfin bereits hat, und in die App wird nichts geschrieben.',
      app: 'App',
      apps: { nuvio: 'Nuvio', stremio: 'Stremio' },
      backend: 'Nuvio-Backend',
      backendHelp:
        'Leer lassen für das eigene Backend von Nuvio. Ein selbst gehostetes Backend funktioniert ebenfalls, unter seiner Adresse, einer öffentlichen, oder im lokalen Netzwerk, wenn sich ein Administrator anmeldet.',
      backendPrivateNetwork:
        'Dieses Backend liegt unter einer Adresse im lokalen Netzwerk. Nur Administratoren können sich bei einem solchen Backend anmelden.',
      email: 'E-Mail',
      password: 'Passwort',
      passwordHelp:
        'Wird nur zum Lesen des Kontos verwendet und nie gespeichert. Polyfin meldet sich wie die Apps von Nuvio an, liest das Konto und meldet sich dann wieder ab, außer du bleibst verbunden.',
      signIn: 'Bei Nuvio anmelden',
      signingIn: 'Wird angemeldet…',
      chooseTitle: 'Auswählen, was importiert wird',
      chooseHelp: {
        nuvio:
          'Nuvio führt für jedes Profil einen eigenen Verlauf: Wähle das Profil aus, das importiert werden soll. Polyfin behält das Gelesene nur wenige Minuten.',
        stremio:
          'Stremio führt für jedes Profil einen eigenen Verlauf, oder einen einzigen für das gesamte Konto ohne Profile: Wähle den, der importiert werden soll. Polyfin behält das Gelesene nur wenige Minuten.',
      },
      stayConnected: 'Verbunden bleiben',
      stayConnectedHelp: {
        nuvio: (every: string) =>
          `Polyfin speichert die Sitzung, niemals dein Passwort, und importiert das gewählte Profil ${every} erneut. Die Sitzung wird verschlüsselt, wenn der Server einen POLYFIN_SECRET_KEY hat, und sonst unverändert gespeichert. Das Konto wird nur gelesen. Du kannst die Verbindung jederzeit trennen.`,
        stremio: (every: string) =>
          `Polyfin speichert den Authentifizierungsschlüssel, bei einem Profil mit PIN auch die Sitzung dieses Profils, niemals die PIN, und importiert das gewählte Profil ${every} erneut. Sie werden verschlüsselt, wenn der Server einen POLYFIN_SECRET_KEY hat, und sonst unverändert gespeichert. Das Konto wird nur gelesen. Du kannst die Verbindung jederzeit trennen. Die Nutzungsbedingungen von Stremio verbieten das Auslesen der Daten mit automatisierten Mitteln: Dein Konto ${every} auszulesen, macht diese Grauzone deutlicher als ein einmaliger Import.`,
      },
      unencrypted:
        'Dieser Server hat keinen geheimen Schlüssel: Eine Anmeldung, die gespeichert wird, um verbunden zu bleiben, läge dort unverschlüsselt.',
      unencryptedAdministrator:
        'Dieser Server hat keinen POLYFIN_SECRET_KEY: Eine Anmeldung, die gespeichert wird, um verbunden zu bleiben, läge dort unverschlüsselt. Lege den Schlüssel fest und starte Polyfin neu, um sie zu verschlüsseln.',
      unencryptedDocs: 'Gespeicherte Schlüssel und Tokens',
      staysConnected: (every: string) =>
        `Du bleibst verbunden: Dieses Profil wird ${every} auf die gleiche Weise erneut importiert. Add-ons werden nur jetzt installiert.`,
      wholeAccount: 'Das gesamte Konto',
      profile: 'Profil',
      profileNumber: (id: string) => `Profil ${id}`,
      profileCounts: (played: number, resumes: number, library: number) =>
        `${played} gesehen, ${resumes === 1 ? '1 Fortsetzungspunkt' : `${resumes} Fortsetzungspunkte`}, ${library} in der Bibliothek.`,
      lockedProfile: (name: string) => `${name} (PIN)`,
      pin: 'PIN',
      pinHelp:
        'Dieses Profil verlangt seine PIN. Polyfin sendet sie nur an Stremio, um das Profil zu öffnen, und speichert sie nie.',
      unlock: 'Dieses Profil öffnen',
      unlocking: 'Wird geöffnet…',
      addons: 'Add-ons',
      addonsHelp:
        'Jedes angehakte Add-on wird zu einem eigenen Add-on des Kontos, unter „Meine Quellen“. Seine Adresse kann Einstellungen und Schlüssel enthalten: Polyfin zeigt sie nie vollständig an.',
      addonsOff:
        'Eigene Add-ons sind für dieses Konto deaktiviert: Die Add-ons der App werden nicht angeboten.',
      addonsParental:
        'Für dieses Konto gilt die Kindersicherung: Seine eigenen Add-ons bleiben erhalten, werden aber nicht verwendet, daher werden die Add-ons der App nicht angeboten.',
      noAddons: 'Dieses Profil hat keine Add-ons.',
      back: 'Erneut anmelden',
      start: 'Dieses Profil importieren',
      starting: 'Wird gestartet…',
      started: 'Der Import wurde gestartet. Du kannst diese Seite verlassen: Er läuft weiter.',
      currentTitle: 'Import läuft',
      lastTitle: 'Letzter Import',
      ownLastTitle: 'Dein letzter Import',
      from: (app: string, profile: string) =>
        profile === '' ? `Aus ${app}` : `Aus ${app}, Profil ${profile}`,
      startedLabel: 'Gestartet',
      endedLabel: 'Beendet',
      startedBy: (name: string) => `Gestartet von ${name}`,
      states: { running: 'Läuft', done: 'Abgeschlossen', failed: 'Fehlgeschlagen' },
      problem:
        'Beim Import ist in Polyfin ein Fehler aufgetreten: Mehr dazu steht im Serverprotokoll. Was bereits importiert wurde, bleibt erhalten.',
      read: (count: number) => (count === 1 ? '1 Titel gelesen.' : `${count} Titel gelesen.`),
      counts: (read: number, played: number, resumed: number, watchlist: number) =>
        `${read === 1 ? '1 Titel gelesen' : `${read} Titel gelesen`}: ${played} als gesehen markiert, ${resumed === 1 ? '1 Fortsetzungspunkt' : `${resumed} Fortsetzungspunkte`}, ${watchlist} zur Merkliste hinzugefügt.`,
      unmatchedHelp:
        'Diese Titel wurden nicht importiert: Die App bezeichnet sie mit einer Kennung, die Polyfin nicht zuordnet, oder kein Titel in Polyfin hat diese Kennung. Bei einer Serie kann die App die gesehenen Folgen auch über ihre Position in einer Folgenliste angeben, die die Add-ons von Polyfin anders aufführen.',
      reasons: {
        other_identifier: 'Keine IMDb-, TMDB-, Kitsu- oder MyAnimeList-Kennung',
        not_found: 'Nicht in Polyfin',
        episode_list:
          'Die Folgen stimmen nicht mit der Liste von Polyfin überein: Keine wurde als gesehen markiert',
      },
      addonInstalled: 'hinzugefügt',
      addonWaiting: 'wartet',
      addonProblems: {
        not_allowed: 'nicht hinzugefügt: Eigene Add-ons wurden deaktiviert',
        exists: 'bereits installiert',
        invalid_address: 'nicht hinzugefügt: keine Add-on-Adresse',
        private_network:
          'nicht hinzugefügt: in einem lokalen Netzwerk, das nur der Import eines Administrators erreicht',
        unreachable: 'nicht hinzugefügt: Das Add-on hat nicht geantwortet',
        invalid_manifest: 'nicht hinzugefügt: kein Add-on',
        internal: 'nicht hinzugefügt: In Polyfin ist ein Fehler aufgetreten',
      },
      stremio: {
        way: 'Anmelden mit',
        ways: {
          link: 'Einem Verknüpfungscode',
          password: 'E-Mail und Passwort',
          key: 'Einem Auth-Schlüssel',
        },
        linkHelp:
          'Polyfin fragt Stremio nach einem Code, wie es die TV-Apps von Stremio tun. Du bestätigst ihn in einem Browser, in dem du bei Stremio angemeldet bist: Das funktioniert unabhängig davon, wie sich dein Konto anmeldet, auch mit Facebook und Apple, und Polyfin sieht dein Passwort nie.',
        getCode: 'Verknüpfungscode anfordern',
        gettingCode: 'Stremio wird gefragt…',
        codeLabel: 'Verknüpfungscode',
        approve:
          'Öffne den Link in einem Browser, in dem du bei Stremio angemeldet bist, prüfe, ob dort dieser Code angezeigt wird, und bestätige ihn.',
        openLink: 'Link öffnen',
        waiting:
          'Warten auf deine Bestätigung. Der Code ist 5 Minuten gültig. Sobald du ihn bestätigst, liest Polyfin das Konto und meldet sich dann ab, außer du bleibst verbunden.',
        cancel: 'Abbrechen',
        email: 'E-Mail',
        password: 'Passwort',
        passwordHelp:
          'Wird nur zum Lesen des Kontos verwendet und nie gespeichert. Polyfin meldet sich an wie die Apps von Stremio, liest das Konto und meldet sich dann ab, außer du bleibst verbunden. Ein mit Facebook oder Apple erstelltes Konto hat kein Passwort: Verwende einen Verknüpfungscode.',
        signIn: 'Bei Stremio anmelden',
        signingIn: 'Anmeldung läuft…',
        key: 'Auth-Schlüssel',
        keyHelp:
          'Der Schlüssel, den die Web-App von Stremio nach der Anmeldung speichert: In der Konsole deines Browsers liefert ihn dort JSON.parse(localStorage.getItem("profile")).auth.key. Wird zum Lesen des Kontos verwendet und nur gespeichert, wenn du verbunden bleibst. Polyfin meldet ihn nie ab, da dies deinen Browser abmelden würde.',
        readKey: 'Konto lesen',
        reading: 'Wird gelesen…',
      },
      connections: {
        title: 'Verbundene Apps',
        help: (every: string) =>
          `Werden ${every} importiert, so wie beim ersten Import: dasselbe Profil, ohne ihre Add-ons. Polyfin liest sie nur.`,
        connectedAs: 'Verbunden als ',
        connected: 'Verbunden',
        connectedOn: (date: string) => ` seit ${date}`,
        connectedBy: (name: string) => ` von ${name}`,
        status: {
          connected: 'Verbunden',
          importing: 'Import läuft',
          paused: 'Pausiert',
          stopped: 'Erneut anmelden',
        },
        never: 'Noch nicht importiert.',
        lastImport: 'Letzter Import ',
        colon: ': ',
        nextImport: 'Nächster Import ',
        paused:
          'Der Server erlaubt Benutzern nicht mehr, ihren Wiedergabeverlauf zu importieren: Diese Verbindung ist pausiert, bis er es wieder erlaubt.',
        stopped: (app: string) =>
          `${app} hat die von Polyfin gespeicherte Anmeldung abgelehnt: Es wird nichts importiert, bis du dich unten erneut anmeldest, mit aktiviertem „Verbunden bleiben“. Durch Trennen wird sie verworfen.`,
        problems: {
          unreachable: (app: string) =>
            `${app} hat beim letzten Import nicht geantwortet. Der nächste versucht es erneut.`,
          rate_limited: (app: string) =>
            `${app} hat Polyfin beim letzten Import gebeten zu warten. Der nächste versucht es erneut.`,
          unexpected: (app: string) =>
            `${app} hat beim letzten Import auf eine Weise geantwortet, die diese Version von Polyfin nicht lesen kann. Der nächste versucht es erneut.`,
          profile_missing: (app: string) =>
            `Das importierte Profil ist nicht mehr im ${app}-Konto vorhanden. Melde dich erneut an, um ein anderes auszuwählen.`,
          profile_locked: (app: string) =>
            `Das importierte Profil verlangt in ${app} jetzt eine PIN oder eine andere. Melde dich erneut an, um es mit seiner PIN auszuwählen.`,
          sign_in_refused: (app: string) =>
            `${app} hat die von Polyfin gespeicherte Anmeldung abgelehnt.`,
          internal: () =>
            'Bei Polyfin ist während des letzten Imports ein Fehler aufgetreten: Das Serverprotokoll enthält weitere Details. Der nächste versucht es erneut.',
        },
        importNow: 'Jetzt importieren',
        importing: 'Wird importiert…',
        disconnect: 'Trennen',
        disconnectTitle: (app: string) => `${app} trennen?`,
        disconnectBody: (app: string) =>
          `Polyfin beendet den Import aus diesem ${app}-Konto und verwirft die zum Lesen gespeicherten Daten, nachdem die geöffnete Sitzung abgemeldet wurde. Ein eingefügter Auth-Schlüssel wird nur verworfen. Bereits Importiertes bleibt erhalten.`,
        disconnected: (app: string) => `${app} getrennt.`,
      },
    },
    sharedLinksHelp:
      'Teile einen Film oder eine Folge mit jemandem ohne Konto: Die Person schaut über einen Link, der abläuft, im Browser und zählt sofort zu deinen Wiedergaben.',
    statisticsHelp:
      'Was du auf diesem Server geschaut und gehört hast: Stunden, Titel, Songs, Apps und Geräte sowie deine letzten Wiedergaben und gehörten Songs.',
    notificationsHelp:
      'Hier informiert dich Polyfin über neue Folgen der Serien, denen du folgst, über deine Aufnahmen und Wiedergaben, abbrechende Verbindungen, Sperren deines Kontos und Anmeldungen auf neuen Geräten, erinnert dich an die Sendungen, die du ausgewählt hast, und schickt dir deine Wochenzusammenfassung sowie deinen Monats- und Jahresrückblick.',
    devicesHelp:
      'Die Apps, die mit deinem Konto angemeldet sind. Ein Gerät, das du abmeldest, fragt beim nächsten Öffnen nach deinem Passwort.',
    passwordHelp: 'Wenn du dein Passwort änderst, werden alle deine Jellyfin-Geräte abgemeldet.',
    currentPassword: 'Aktuelles Passwort',
    ownerPassword:
      'Diese Sitzung stammt von der Anmeldung im Web-Player: Gib dein Passwort ein, um diese Änderung vorzunehmen.',
    newPassword: 'Neues Passwort',
    confirmPassword: 'Neues Passwort bestätigen',
    changePassword: 'Passwort ändern',
    changingPassword: 'Wird geändert…',
    passwordChanged: 'Dein Passwort wurde geändert.',
    provider: {
      help: (name: string) =>
        `Sobald dein Konto mit deinem Konto bei ${name} verknüpft ist, öffnet „Mit ${name} anmelden“ es, in dieser Admin-App und im Web-Player.`,
      linked: 'Verknüpft',
      notLinked: 'Nicht verknüpft',
      link: (name: string) => `Mit ${name} verknüpfen`,
      otherAddress:
        'Eine Verknüpfung beginnt an der öffentlichen Adresse des Servers. Öffne diese Seite dort:',
      taken:
        'Die Verknüpfung wurde nicht erstellt: Dein Konto beim Anbieter ist hier mit einem anderen Konto verknüpft, oder dieses Konto ist mit jemand anderem verknüpft.',
    },
    twoStep: {
      help: 'Nach deinem Passwort fragt diese Admin-App nach einem Code aus einer Authenticator-App auf deinem Smartphone. Jellyfin-Apps können keinen Code abfragen: Sobald die Funktion aktiv ist, melden sie sich über Quick Connect an, das du hier bestätigst, und dein Passwort allein reicht für sie nicht mehr aus. Bereits angemeldete Apps und Browser bleiben angemeldet.',
      off: 'Aus',
      on: 'Ein',
      offText: 'Du meldest dich nur mit deinem Passwort an.',
      onText:
        'Du meldest dich mit deinem Passwort und danach mit einem Code aus deiner Authenticator-App an.',
      required:
        'Administratoren müssen auf diesem Server die zweistufige Anmeldung verwenden. Aktiviere sie jetzt, sonst wirst du bei deiner nächsten Anmeldung dazu aufgefordert.',
      requiredOn:
        'Administratoren müssen auf diesem Server die zweistufige Anmeldung verwenden: Sie bleibt aktiviert.',
      unreadable:
        'POLYFIN_SECRET_KEY kann den Schlüssel deiner Authenticator-App nicht mehr lesen, etwa nach einer Wiederherstellung mit einem anderen Schlüssel: Du kannst dich nur noch mit deinen Wiederherstellungscodes anmelden. Deaktiviere die zweistufige Anmeldung mit deinem Passwort und aktiviere sie dann erneut.',
      turnOn: 'Aktivieren',
      starting: 'Wird vorbereitet…',
      scan: 'Scanne diesen QR-Code mit deiner Authenticator-App oder gib den Schlüssel manuell ein. Polyfin hat den Code selbst erstellt: Der Schlüssel wird nirgendwohin übertragen.',
      qrLabel: 'QR-Code des Schlüssels für deine Authenticator-App',
      key: 'Schlüssel',
      openInApp: 'In einer Authenticator-App auf diesem Gerät öffnen',
      code: 'Code aus der App',
      codeHelp:
        'Der 6-stellige Code, den die App für Polyfin anzeigt. Er ändert sich alle 30 Sekunden.',
      confirm: 'Aktivieren',
      confirming: 'Wird geprüft…',
      turnedOn: 'Die zweistufige Anmeldung ist aktiviert.',
      recoveryTitle: 'Deine Wiederherstellungscodes',
      recoveryHelp:
        'Mit jedem Code kannst du dich einmal anmelden, statt mit einem Code aus deiner App, falls du dein Smartphone verlierst. Bewahre sie sicher auf, zum Beispiel in einem Passwort-Manager: Sie werden nur jetzt angezeigt.',
      copy: 'Codes kopieren',
      copied: 'Die Codes wurden kopiert.',
      copyFailed: 'Die Codes konnten nicht kopiert werden: Markiere sie und kopiere sie manuell.',
      saved: 'Ich habe sie gespeichert',
      codesLeft: (n: number) =>
        n === 1 ? '1 Wiederherstellungscode übrig' : `${n} Wiederherstellungscodes übrig`,
      newCodes: 'Neue Wiederherstellungscodes',
      newCodesTitle: 'Neue Wiederherstellungscodes erstellen?',
      newCodesText: 'Die neuen Codes machen die bisherigen ungültig.',
      making: 'Wird erstellt…',
      turnOff: 'Deaktivieren',
      turnOffTitle: 'Zweistufige Anmeldung deaktivieren?',
      turnOffText: 'Du meldest dich dann nur mit deinem Passwort an, hier und in Jellyfin-Apps.',
      turningOff: 'Wird deaktiviert…',
      turnedOff: 'Die zweistufige Anmeldung ist deaktiviert.',
      confirmWith: 'Bestätigen mit',
      withCode: 'Einem Code',
      withPassword: 'Meinem Passwort',
      codeOrRecovery: 'Code aus der App oder Wiederherstellungscode',
      password: 'Passwort',
    },
    tracking: {
      title: 'Tracking',
      description:
        'Verbinde die Dienste, die festhalten, was du schaust und hörst. Polyfin teilt jedem verbundenen Dienst die Filme und Folgen mit, die du in deinen Jellyfin-Apps schaust, oder die Songs, die du abspielst.',
      loading: 'Tracking-Dienste werden geladen…',
      status: {
        connected: 'Verbunden',
        notConnected: 'Nicht verbunden',
        waiting: 'Warten auf den Code',
        waitingSignIn: 'Warten auf dich',
        reconnect: 'Erneute Verbindung nötig',
        unreachable: 'Wird erneut versucht',
        appRefused: 'App abgelehnt',
      },
      /** To an administrator: the services the server has no app for, which members do not see. */
      notSetUp: (names: string, count: number) =>
        count === 1
          ? `${names} ist auf diesem Server noch nicht eingerichtet: Füge die App in den Einstellungen hinzu, um den Dienst hier zu verbinden.`
          : `${names} sind auf diesem Server noch nicht eingerichtet: Füge ihre Apps in den Einstellungen hinzu, um sie hier zu verbinden.`,
      openSettings: 'Einstellungen › Tracking öffnen',
      setUpApp: (name: string) => `${name}-App einrichten`,
      codeIntro: (name: string) =>
        `Verbinde dein ${name}-Konto: Polyfin gibt dir einen Code, den du auf der ${name}-Website eingibst.`,
      keyIntro: (name: string) => `Verbinde dein ${name}-Konto mit deinem ${name}-API-Schlüssel.`,
      signInIntro: (name: string) =>
        `Verbinde dein ${name}-Konto: Melde dich auf der ${name}-Website an und erlaube Polyfin, die Songs zu scrobbeln, die du abspielst.`,
      tokenIntro: (name: string) =>
        `Verbinde dein ${name}-Konto mit deinem ${name}-Benutzertoken, damit die Songs, die du abspielst, gescrobbelt werden.`,
      keyLabel: (name: string) => `${name}-API-Schlüssel`,
      tokenLabel: (name: string) => `${name}-Benutzertoken`,
      savedKeyHelp:
        'Nur du kannst ihn anzeigen. Um einen anderen Schlüssel zu verwenden, trenne die Verbindung und verbinde dann erneut.',
      keyHelp: {
        mdblist: 'Du findest ihn auf mdblist.com unter Preferences, im Bereich API key.',
        publicmetadb: 'Du findest ihn in deinem PublicMetaDB-Konto.',
        listenbrainz:
          'Du findest ihn auf listenbrainz.org in deinen Einstellungen, unter User token.',
      },
      connect: 'Verbinden',
      connecting: 'Wird verbunden…',
      checking: 'Schlüssel wird geprüft…',
      reconnect: 'Erneut verbinden',
      newCode: 'Neuen Code anfordern',
      signInAgain: 'Neu starten',
      enterCode: (site: string) => `Öffne ${site}, melde dich an und gib diesen Code ein:`,
      codeLabel: 'Einzugebender Code',
      openSite: (site: string) => `${site} öffnen`,
      waiting: 'Diese Seite aktualisiert sich von selbst, sobald du ihn eingegeben hast.',
      expires: (when: string) => `Der Code läuft ${when} ab.`,
      codeEnded:
        'Der Code ist abgelaufen oder wurde abgelehnt, bevor er eingegeben wurde. Fordere einen neuen Code an, um es erneut zu versuchen.',
      signInStep: (site: string) =>
        `Öffne ${site}, melde dich bei Bedarf an und erlaube Polyfin, dein Konto zu verwenden.`,
      signInWaiting: 'Diese Seite aktualisiert sich von selbst, sobald du es erlaubt hast.',
      signInExpires: (when: string) => `Diese Anfrage läuft ${when} ab.`,
      signInEnded:
        'Polyfin wurde nicht rechtzeitig erlaubt oder wurde abgelehnt. Starte neu, um es noch einmal zu versuchen.',
      pinIntro: (name: string) =>
        `Verbinde deine ${name}-Listen: Erlaube Polyfin auf der ${name}-Website und füge dann hier den Code ein, der dir angezeigt wird.`,
      redirectIntro: (name: string) =>
        `Verbinde deine ${name}-Liste: Erlaube Polyfin auf der ${name}-Website, die dich danach hierher zurückbringt.`,
      pinStep: (site: string) =>
        `Öffne ${site}, melde dich bei Bedarf an, erlaube Polyfin und kopiere dann den angezeigten Code hierher.`,
      redirectStep: (site: string) =>
        `Öffne ${site}, melde dich bei Bedarf an und erlaube Polyfin: Danach wirst du hierher zurückgebracht.`,
      codeField: (name: string) => `${name}-Code`,
      codeFieldHelp: (name: string) =>
        `Der Code, den ${name} anzeigt, sobald du Polyfin erlaubt hast.`,
      addressField: 'Adresse oder Code',
      addressFieldHelp: (name: string) =>
        `Falls dein Browser die Seite, an die ${name} ihn weitergeleitet hat, nicht öffnen konnte, kopiere die Adresse dieser Seite aus der Adressleiste hierher.`,
      pasteEnded:
        'Diese Anfrage ist abgelaufen, bevor Polyfin erlaubt wurde. Starte neu, um es noch einmal zu versuchen.',
      invalidCode: (name: string) =>
        `${name} hat diesen Code nicht akzeptiert, oder er gehört zu einer früheren Anfrage. Starte neu, um einen neuen zu erhalten.`,
      tokenExpires: (date: string) => `, bis ${date}`,
      returning: (name: string) => `Dein ${name}-Konto wird verbunden…`,
      connectedAs: 'Verbunden als ',
      connectedWithKey: 'Mit deinem API-Schlüssel verbunden',
      connected: 'Verbunden',
      connectedOn: (date: string) => ` am ${date}`,
      lastSent: ', zuletzt gesendet ',
      nothingSent: ', noch nichts gesendet',
      connectedToast: (name: string) => `${name} verbunden.`,
      disconnectedToast: (name: string) => `${name} getrennt.`,
      problemReconnect: (name: string) =>
        `${name} akzeptiert diese Verbindung nicht mehr, daher wird nichts mehr gesendet. Verbinde erneut, um wieder zu senden, was du schaust.`,
      problemUnreachable: (name: string) =>
        `${name} war in letzter Zeit nicht erreichbar. Polyfin versucht es weiter und sendet, was du geschaut hast, sobald der Dienst antwortet.`,
      disconnect: 'Trennen',
      disconnectTitle: (name: string) => `${name} trennen?`,
      disconnectBody: (name: string) =>
        `Polyfin teilt dem Dienst nicht mehr mit, was du schaust. Was bereits übertragen wurde, bleibt bei ${name}.`,
      invalidKey: (name: string) =>
        `${name} hat diesen Schlüssel nicht akzeptiert. Kopiere ihn erneut aus deinem ${name}-Konto.`,
      invalidToken: (name: string) =>
        `${name} hat dieses Token nicht akzeptiert. Kopiere es erneut aus deinen ${name}-Einstellungen.`,
      serviceUnreachable: (name: string) =>
        `${name} war nicht erreichbar. Versuche es in ein paar Minuten erneut.`,
      notAvailable: (name: string) =>
        `${name} ist auf diesem Server nicht eingerichtet: Ein Administrator muss zuerst die ${name}-App hinzufügen.`,
      appRefused: (name: string) =>
        `${name} hat die App dieses Servers abgelehnt. Ein Administrator muss ihre Zugangsdaten unter Einstellungen › Tracking prüfen.`,
      traktCodeEnded:
        'Der Code ist abgelaufen, oder Trakt hat ihn abgelehnt. Falls Trakt deine Anmeldung abgelehnt hat, prüfe zweierlei: Ein Administrator hat deinen Trakt-Benutzernamen unter Members zur Trakt-App dieses Servers hinzugefügt; und bei einem kostenlosen Trakt-Konto ist keine andere App verbunden, da Trakt nur eine erlaubt (trenne sie auf Trakt unter Settings › Connected apps oder nutze Trakt VIP). Fordere dann einen neuen Code an.',
      traktAppRefused:
        'Trakt hat diese Anmeldung abgelehnt. Prüfe, ob ein Administrator deinen Trakt-Benutzernamen unter Members zur Trakt-App dieses Servers hinzugefügt hat und ob mit deinem kostenlosen Trakt-Konto keine andere App verbunden ist, da Trakt nur eine erlaubt. Andernfalls muss ein Administrator die Zugangsdaten der App unter Einstellungen › Tracking prüfen.',
      history: {
        toggle: (name: string) => `Meinen ${name}-Verlauf importieren`,
        toggleHelp: (name: string, every: string) =>
          `Markiert in Polyfin als gesehen, was du auf ${name} geschaut hast, und übernimmt, wo du aufgehört hast, damit „Weiterschauen“ und „Als Nächstes“ übereinstimmen. Wird ${every} importiert; nichts wird an ${name} zurückgesendet.`,
        listsToggle: (name: string) => `Meine ${name}-Listen importieren`,
        listsToggleHelp: (name: string, every: string) =>
          `Markiert in Polyfin die Folgen als gesehen, die deine ${name}-Listen als geschaut zählen: bis zum Fortschritt des jeweiligen Eintrags bei Watching, On hold und Dropped, alle bei Completed. Wird ${every} importiert; es wird nur hinzugefügt.`,
        listCounts: (played: number, unmapped: number) =>
          `${played === 1 ? '1 Titel' : `${played} Titel`} als gesehen markiert, ${unmapped === 1 ? '1 Titel' : `${unmapped} Titel`} nicht in Polyfin gefunden.`,
        importNow: 'Jetzt importieren',
        importing: 'Wird importiert…',
        importingStatus: 'Dein Verlauf wird importiert…',
        never: 'Noch nicht importiert.',
        lastImport: 'Letzter Import',
        colon: ': ',
        nextImport: 'Nächster Import',
        counts: (played: number, resumed: number, unmapped: number) =>
          `${played === 1 ? '1 Titel' : `${played} Titel`} als gesehen markiert, ${resumed === 1 ? '1 Fortsetzungspunkt' : `${resumed} Fortsetzungspunkte`}, ${unmapped === 1 ? '1 Titel' : `${unmapped} Titel`} nicht in Polyfin gefunden.`,
        problem: {
          reconnect: (name: string) =>
            `${name} hat die Verbindung beim letzten Import abgelehnt. Verbinde dich erneut, um deinen Verlauf zu importieren.`,
          unreachable: (name: string) =>
            `${name} konnte beim letzten Import nicht vollständig gelesen werden. Was gelesen wurde, wurde importiert; der nächste Import versucht es erneut.`,
          rate_limited: (name: string) =>
            `${name} hat Polyfin beim letzten Import gebeten zu warten. Was gelesen wurde, wurde importiert; der nächste Import versucht es erneut.`,
        },
        watchlist: {
          lists: {
            trakt: 'Watchlist',
            mdblist: 'Watchlist',
            simkl: 'Plan-to-Watch-Liste',
            anilist: 'Plan-to-Watch-Liste',
            myanimelist: 'Plan-to-Watch-Liste',
            publicmetadb: 'Watchlist',
          },
          toggle: (name: string, list: string) => `Meine ${name}-${list} importieren`,
          toggleHelp: (name: string, list: string) =>
            `Übernimmt bei jedem Import die Filme und Serien deiner ${name}-${list} in die Wiedergabeliste „Merkliste“ deiner Jellyfin-Apps, eine Serie als ihre ausgestrahlten Folgen. Nur was du noch nicht gesehen hast, wird hinzugefügt. Was du begonnen hast, bleibt. Ein Titel, den ${name} nicht mehr aufführt, verschwindet daraus, außer du hast ihn begonnen oder selbst hinzugefügt. Nichts wird an ${name} zurückgesendet.`,
          syncToggle: (name: string, list: string) => `Meine ${name}-${list} synchronisieren`,
          syncHelp: (name: string, list: string) =>
            `Übernimmt bei jedem Import die Filme und Serien deiner ${name}-${list} in die Wiedergabeliste „Merkliste“ deiner Jellyfin-Apps, eine Serie als ihre ausgestrahlten Folgen. Ab dem Einschalten werden Filme und Serien, die du selbst zur Merkliste hinzufügst oder daraus entfernst, an sie gesendet. Eine Serie verschwindet dort erst, wenn keine ihrer Folgen mehr übrig ist. Einträge verschieben, einen Titel ansehen oder die Wiedergabeliste löschen ändert dort nichts.`,
          simklNote:
            'Ein Titel, den Simkl als laufend, abgeschlossen, pausiert oder abgebrochen führt, bleibt, wie er ist.',
          full: (name: string) =>
            `${name} hat den zuletzt gesendeten Titel abgelehnt: Deine ${name}-Watchlist ist voll. Schaffe dort Platz; dieser Hinweis verschwindet, sobald eine Änderung durchgeht.`,
          counts: (added: number, unmapped: number) =>
            `${added} zur Merkliste hinzugefügt, ${unmapped === 1 ? '1 Titel' : `${unmapped} Titel`} nicht in Polyfin gefunden.`,
          added: (added: number) => `${added} zur Merkliste hinzugefügt.`,
        },
        ratings: {
          toggle: 'Meine Bewertungen synchronisieren',
          toggleHelp: (name: string) =>
            `Sendet die Bewertungen, die du Filmen und Serien gibst, als deine Bewertungen an ${name} und überträgt bei jedem Import deine ${name}-Bewertungen auf deine unbewerteten Titel. Eine Serie, die ${name} in mehrere Einträge aufteilt, wird übersprungen.`,
          counts: (rated: number, skipped: number) =>
            `${rated === 1 ? '1 Titel' : `${rated} Titel`} bewertet, ${skipped === 1 ? '1 Bewertung' : `${skipped} Bewertungen`} übersprungen.`,
        },
      },
    },
  },
  iptvLinks: {
    help: 'Links und Anmeldungen, die einer IPTV-App deine Live-TV-Sender geben: Ein Playlist-Link gibt eine Playlist und ihren Programmführer, eine Xtream-Anmeldung die Sender mit den Filmen und Serien deiner Bibliotheken. Die App spielt alles über Polyfin ab, als eine deiner gleichzeitigen Wiedergaben.',
    off: 'Du kannst gerade keine Links für IPTV-Apps erstellen: Ein Administrator hat sie für diesen Server oder für dein Konto deaktiviert. Deine Links funktionieren so lange nicht.',
    userEmpty: 'Dieser Benutzer hat keinen Link für eine IPTV-App.',
    empty: 'Kein Link für eine IPTV-App',
    emptyHelp:
      'Erstelle einen Playlist-Link oder eine Xtream-Anmeldung und gib sie dann in der App ein.',
    create: 'Link erstellen',
    nameLabel: 'Gerät',
    nameHelp: 'Der Fernseher oder das Gerät, auf dem die App läuft, um seinen Link zu erkennen.',
    submit: 'Link erstellen',
    creating: 'Wird erstellt…',
    createdTitle: 'Link erstellt',
    createdNotice:
      'Gib diese Adressen der App. Wer sie hat, kann deine Sender schauen, bis du den Link widerrufst. Kopiere sie jetzt: Sie werden nur dieses eine Mal angezeigt.',
    playlist: 'Playlist (M3U)',
    guide: 'Programmführer (XMLTV)',
    kindLabel: 'Art',
    kinds: { iptv: 'Playlist-Link', xtream: 'Xtream-Anmeldung' },
    kindHelp: {
      iptv: 'Eine Playlist (M3U) deiner Live-TV-Sender und ihr Programmführer (XMLTV), für Apps, die Playlists lesen.',
      xtream:
        'Ein Server, ein Benutzername und ein Passwort für Apps, die die Xtream-API sprechen: deine Sender und ihr Programmführer, mit den Filmen und Serien deiner Bibliotheken.',
    },
    kindFull: (max: number) =>
      `Du hast ${max} davon, so viele wie erlaubt: Widerrufe einen Eintrag, um einen neuen zu erstellen.`,
    xtreamCreatedTitle: 'Xtream-Anmeldung erstellt',
    xtreamCreatedNotice:
      'Gib diese Angaben in der App ein. Wer sie hat, kann deine Sender, Filme und Serien schauen, bis du die Anmeldung widerrufst. Kopiere das Passwort jetzt: Es wird nur dieses eine Mal angezeigt.',
    server: 'Server',
    userName: 'Benutzername',
    password: 'Passwort',
    copyServer: 'Serveradresse kopieren',
    copyUserName: 'Benutzernamen kopieren',
    copyPassword: 'Passwort kopieren',
    copyPlaylist: 'Adresse der Playlist kopieren',
    copyGuide: 'Adresse des Programmführers kopieren',
    copied: 'Kopiert.',
    copyFailed: 'Das Kopieren ist fehlgeschlagen. Markiere den Text und kopiere ihn von Hand.',
    done: 'Fertig',
    made: 'Erstellt',
    lastUsed: 'zuletzt verwendet',
    neverUsed: 'nie verwendet',
    revoke: 'Widerrufen',
    revokeLabel: (name: string) => `Link für ${name} widerrufen`,
    revokeTitle: 'Diesen Link widerrufen?',
    revokeConfirm:
      'Die App kann die Playlist und den Programmführer nicht mehr lesen, und was sie abspielt, endet.',
    revokeXtreamConfirm: 'Die App kann sich nicht mehr anmelden, und was sie abspielt, endet.',
    revoking: 'Wird widerrufen…',
    revoked: 'Der Link ist widerrufen.',
    full: (max: number) =>
      `Du hast ${max} Playlist-Links und ${max} Xtream-Anmeldungen, so viele wie erlaubt: Widerrufe einen Eintrag, um einen neuen zu erstellen.`,
  },
  stremioLinks: {
    help: 'Links, die einer Stremio- oder Nuvio-App ein Add-on der Filme, Serien, Aufnahmen und Sender geben, die du auf diesem Server hast. Die App spielt sie über Polyfin ab, als eine deiner gleichzeitigen Wiedergaben.',
    off: 'Du kannst gerade keine Links für Stremio-Apps erstellen: Ein Administrator hat sie für diesen Server oder für dein Konto deaktiviert. Deine Links funktionieren so lange nicht.',
    userEmpty: 'Dieser Benutzer hat keinen Link für eine Stremio-App.',
    empty: 'Kein Link für eine Stremio-App',
    emptyHelp: 'Erstelle einen Link und installiere dann sein Add-on in der App.',
    create: 'Link erstellen',
    nameLabel: 'Gerät',
    nameHelp:
      'Das Telefon, der Fernseher oder der Computer, auf dem die App läuft, um seinen Link zu erkennen.',
    submit: 'Link erstellen',
    creating: 'Wird erstellt…',
    createdTitle: 'Link erstellt',
    createdNotice:
      'Installiere dieses Add-on in der App. Wer seine Adresse hat, kann deine Titel durchsuchen und abspielen, bis du den Link widerrufst. Kopiere sie jetzt: Sie wird nur dieses eine Mal angezeigt.',
    address: 'Adresse des Add-ons für Stremio-Apps',
    copy: 'Adresse kopieren',
    install: 'In Stremio installieren',
    nuvioAddress: 'Adresse des Add-ons für Nuvio-Apps',
    nuvioHelp:
      'Nuvio-Apps installieren diese Adresse: dasselbe Add-on, ohne die Kataloge von Sammlungen, die sie nicht öffnen können.',
    nuvioInstall: 'In Nuvio installieren',
    collectionsAddress: 'Sammlungen für Nuvio-Apps',
    collectionsHelp:
      'Nuvio-Apps zeigen die Sammlungen, die sie importieren, als Reihen von Ordnern. Nuvio TV importiert diese Adresse; in Nuvio Mobile öffnest du sie in einem Browser und fügst ein, was sie zeigt, was die Sammlungen der App ersetzt.',
    https:
      'Stremio-Apps installieren ein Add-on nur von einer https://-Adresse, außer sie laufen auf dem Rechner dieses Servers. Bitte einen Administrator um eine öffentliche https://-Adresse, oder nutze in einer App auf dem Rechner dieses Servers diese Adresse mit 127.0.0.1 als Host.',
    copied: 'Adresse kopiert.',
    copyFailed: 'Die Adresse konnte nicht kopiert werden. Markiere sie und kopiere sie von Hand.',
    done: 'Fertig',
    made: 'Erstellt',
    lastUsed: 'zuletzt verwendet',
    neverUsed: 'nie verwendet',
    revoke: 'Widerrufen',
    revokeLabel: (name: string) => `Link für ${name} widerrufen`,
    revokeTitle: 'Diesen Link widerrufen?',
    revokeConfirm:
      'Die App kann deine Titel nicht mehr auflisten oder abspielen, und was sie abspielt, endet.',
    revoking: 'Wird widerrufen…',
    revoked: 'Der Link ist widerrufen.',
    full: (max: number) =>
      `Du hast ${max} Links, so viele wie erlaubt: Widerrufe einen, um einen neuen zu erstellen.`,
  },
  appPasswords: {
    help: 'Mit App-Passwörtern spielen Musik-Apps der Subsonic-API deine Musik über Polyfin ab. Jede App meldet sich mit deinem Benutzernamen und einem eigenen Passwort an, nie mit dem Passwort deines Kontos. Was sie abspielt, zählt als eine deiner gleichzeitigen Wiedergaben.',
    off: 'Du kannst gerade keine App-Passwörter erstellen: Ein Administrator hat Musik-Apps für diesen Server oder für dein Konto deaktiviert. Deine App-Passwörter funktionieren so lange nicht.',
    userEmpty: 'Dieser Benutzer hat kein App-Passwort.',
    empty: 'Kein App-Passwort',
    emptyHelp:
      'Erstelle ein Passwort und melde die App dann mit der Adresse des Servers, deinem Benutzernamen und dem Passwort an.',
    create: 'Passwort erstellen',
    nameLabel: 'Gerät',
    nameHelp: 'Das Telefon oder Gerät, auf dem die App läuft, um sein Passwort zu erkennen.',
    submit: 'Passwort erstellen',
    creating: 'Wird erstellt…',
    createdTitle: 'Passwort erstellt',
    createdNotice:
      'Melde die App damit an. Wer das Passwort und deinen Benutzernamen hat, kann deine Musik abspielen, bis du es widerrufst. Kopiere das Passwort jetzt: Es wird nur dieses eine Mal angezeigt.',
    server: 'Serveradresse',
    userName: 'Benutzername',
    password: 'Passwort',
    passwordHint: 'Gib es mit oder ohne Leerzeichen ein, in Groß- oder Kleinbuchstaben.',
    copyServer: 'Serveradresse kopieren',
    copyUserName: 'Benutzernamen kopieren',
    copyPassword: 'Passwort kopieren',
    copied: 'Kopiert.',
    copyFailed: 'Das Kopieren ist fehlgeschlagen. Markiere den Text und kopiere ihn von Hand.',
    done: 'Fertig',
    made: 'Erstellt',
    lastUsed: 'zuletzt verwendet',
    neverUsed: 'nie verwendet',
    revoke: 'Widerrufen',
    revokeLabel: (name: string) => `App-Passwort für ${name} widerrufen`,
    revokeTitle: 'Dieses App-Passwort widerrufen?',
    revokeConfirm:
      'Die App kann sich nicht mehr anmelden, und Polyfin sendet innerhalb von 15 Sekunden nicht mehr, was sie abspielt.',
    revoking: 'Wird widerrufen…',
    revoked: 'Das App-Passwort ist widerrufen.',
    full: (max: number) =>
      `Du hast ${max} App-Passwörter, so viele wie erlaubt: Widerrufe eines, um ein neues zu erstellen.`,
  },
  shareLinks: {
    share: 'Titel teilen',
    off: 'Du kannst derzeit keine Freigabelinks erstellen: Ein Administrator hat sie für diesen Server oder für dein Konto deaktiviert. Noch aktive Links werden in der Zwischenzeit nicht abgespielt.',
    empty: 'Kein Freigabelink',
    emptyHelp:
      '„Titel teilen“ gibt einen Film oder eine Folge über einen Link frei. Im Web-Player bietet auch die Seite eines Films oder einer Folge „Teilen“ an.',
    userEmpty: 'Dieser Benutzer hat keinen Freigabelink.',
    expiresLabel: 'Läuft ab',
    expiredLabel: 'Abgelaufen',
    revokedLabel: 'Widerrufen',
    plays: (count: number) => (count === 1 ? '1 Wiedergabe' : `${count} Wiedergaben`),
    viewers: (count: number) =>
      count === 1 ? '1 Zuschauer gleichzeitig' : `${count} Zuschauer gleichzeitig`,
    states: { active: 'Aktiv', expired: 'Abgelaufen', revoked: 'Widerrufen' },
    revoke: 'Widerrufen',
    revokeLabel: (title: string) => `Link zu ${title} widerrufen`,
    revokeTitle: 'Diesen Freigabelink widerrufen?',
    revokeConfirm:
      'Der Link funktioniert sofort nicht mehr, und wer gerade darüber schaut, wird innerhalb von Sekunden gestoppt.',
    revoking: 'Wird widerrufen…',
    revoked: 'Der Freigabelink wurde widerrufen.',
    search: 'Deine Bibliotheken durchsuchen',
    searchHelp: 'Einen Film oder eine Serie, um eine ihrer Folgen auszuwählen.',
    searchButton: 'Suchen',
    searching: 'Wird gesucht…',
    noTitles: 'Kein Film und keine Serie gefunden.',
    titlesFound: (term: string) => `Gefundene Titel für ${term}`,
    pickTitle: (name: string, details: string) => `${name} teilen, ${details}`,
    episodesOf: (series: string) => `Folgen von ${series}`,
    noEpisodes: 'Diese Serie hat keine Folge, die du teilen kannst.',
    back: 'Zurück zu den Ergebnissen',
    chosen: 'Titel',
    change: 'Ändern',
    expires: 'Läuft ab nach',
    expiresHelp: 'Danach kann niemand den Link mehr öffnen. Du kannst ihn auch früher widerrufen.',
    after: (hours: number) =>
      hours === 1 ? '1 Stunde' : hours === 24 ? '1 Tag' : `${hours / 24} Tagen`,
    viewersLabel: 'Gleichzeitige Zuschauer',
    viewersHelp:
      'Wie viele Personen gleichzeitig über den Link schauen dürfen. Jede zählt als eine deiner gleichzeitigen Wiedergaben.',
    submit: 'Link erstellen',
    creating: 'Wird erstellt…',
    createdTitle: 'Link erstellt',
    createdNotice: (title: string) =>
      `Jeder mit diesem Link kann ${title} bis zum Ablauf in einem Browser ansehen, ohne Konto. Kopiere ihn jetzt: Er wird nur dieses eine Mal angezeigt.`,
    copy: 'Link kopieren',
    copied: 'Link kopiert.',
    copyFailed: 'Der Link konnte nicht kopiert werden. Markiere ihn und kopiere ihn manuell.',
    done: 'Fertig',
  },
  resetPreferences: {
    button: 'Meine Einstellungen zurücksetzen',
    title: 'Ihre Einstellungen zurücksetzen?',
    help: 'Was Sie selbst gewählt haben, erhält wieder die Standardwerte des Servers:',
    metadataLanguage: 'Metadatensprache: Die des Servers',
    webTheme: 'Theme des Web-Players: Das des Servers, außer Ihr Administrator hat Ihres gewählt',
    audioRegion: 'Audioregion: Keine',
    homeRows: 'Startseitenzeilen: Alle Zeilen werden wieder angezeigt',
    separateWatchingRows:
      'Servervorgabe für beide Zeilen übernehmen und die eigene Einstellung für den Webplayer zurücksetzen',
    nextUpWithResume: 'Aus Weiterschauen entfernen: lässt „Als Nächstes“ unverändert',
    onNowFavoritesOnly:
      'Nur Lieblingssender: aus, „Gerade läuft“ zeigt alle Sender, Ihre Lieblingssender zuerst',
    trackChoices:
      'Alle gewählten Spuren und Versionen vergessen und das Speichern der Versionsauswahl ausschalten',
    appPreferences:
      'Die Einstellungen, die Jellyfin-Apps in Ihrem Konto gespeichert haben: Audio- und Untertitelsprachen und -modus, Startbildschirm- und Anzeigeeinstellungen',
    browserSettings:
      'Die Einstellungen des Web-Players, die jeder Browser speichert, etwa sein Anzeige-Theme, sein benutzerdefiniertes CSS, sein Bildschirmschoner und seine Hintergründe: vergessen, sobald der Web-Player dort das nächste Mal lädt',
    kept: 'Was Sie angesehen haben, Ihre Favoriten, Fortsetzungspunkte, Verbindungen und Importe bleiben.',
    confirm: 'Zurücksetzen',
    resetting: 'Wird zurückgesetzt…',
    done: 'Ihre Einstellungen wurden zurückgesetzt.',
  },
  importTitles: {
    notFound: (count: number) =>
      count === 1 ? '1 Titel nicht gefunden' : `${count} Titel nicht gefunden`,
    linkedCount: (count: number) =>
      count === 1 ? '1 Titel verknüpft' : `${count} Titel verknüpft`,
    title: (source: string) => `Nicht gefundene Titel: ${source}`,
    help: 'Verknüpfe einen davon mit seinem Titel auf IMDb oder TMDB: Was er importieren würde, wird sofort hinzugefügt, und bei jedem späteren Import erneut.',
    none: 'In dieser Liste ist kein Titel mehr.',
    trackerReasons: {
      not_found: 'Nicht in Polyfin',
      not_mapped: 'Von Polyfin nicht erkannt',
    },
    morePlaces: (count: number) => `und ${count} weitere`,
    fieldLabel: (title: string) => `${title} verknüpfen mit`,
    fieldHint: 'Eine IMDb- oder TMDB-ID, oder die Adresse des Titels auf IMDb oder TMDB',
    placeholder: 'tt1234567, tmdb:123…',
    link: 'Verknüpfen',
    linkedTo: (title: string, by: string | null) =>
      by === null ? `Verknüpft mit ${title}.` : `Von ${by} verknüpft mit ${title}.`,
    marksStay:
      'Das Entfernen der Verknüpfung beendet sie bei späteren Importen. Bereits gesetzte Markierungen bleiben.',
    unlink: 'Verknüpfung entfernen',
    linked: (title: string, target: string) => `${title} ist mit ${target} verknüpft.`,
    unlinked: (title: string) =>
      `Die Verknüpfung von ${title} ist entfernt. Bereits gesetzte Markierungen bleiben.`,
    errors: {
      invalid_target:
        'Gib eine IMDb-ID (tt…), eine TMDB-ID oder die Adresse eines Titels auf IMDb oder TMDB ein.',
      kind_mismatch:
        'Dieser Titel ist von anderer Art: Verknüpfe einen Film mit einem Film und eine Serie oder eine Folge mit einer Serie.',
      target_not_found: 'Kein Titel hat diese TMDB-ID.',
    },
    sectionTitle: 'Nicht gefundene Titel',
    sectionHelp:
      'Die Titel, die die Importe dieses Benutzers nicht gefunden haben, nach Import. Verknüpfe einen mit seinem Titel auf IMDb oder TMDB: Das gilt sofort und bei späteren Importen erneut.',
    sectionNone: 'Die Importe haben jeden Titel gefunden.',
  },
  playlistImports: {
    help: 'Importiere eine Playlist aus einer Datei, von ListenBrainz, Last.fm oder Spotify. Polyfin sucht jeden Song in den Musikordnern dieses Servers, dann in seinen Musik-Addons: Nur Songs, die es dort findet, werden hinzugefügt. Du prüfst, was es gefunden hat, bevor die Playlist gespeichert wird, und eine Playlist von einem Dienst kann ihm folgen, täglich oder wöchentlich.',
    newTitle: 'Playlist importieren',
    source: 'Aus',
    sources: {
      file: 'Einer Datei',
      listenbrainz: 'ListenBrainz',
      lastfm: 'Last.fm',
      spotify: 'Spotify',
    },
    forUser: 'Playlist von',
    forUserHelp:
      'Als Administrator kannst du eine Playlist für einen anderen Benutzer importieren: Sie gehört dann ihm.',
    myself: (name: string) => `${name} (du)`,
    file: 'CSV- oder XSPF-Datei',
    fileHelp: (size: string) =>
      `Eine CSV-Datei mit einer Spalte für Titel und einer für Interpret, optional Album, Dauer und ISRC, oder eine XSPF-Playlist; höchstens ${size}.`,
    choose: 'Datei auswählen',
    chooseAnother: 'Andere Datei auswählen',
    tooLarge: (size: string) => `Diese Datei ist größer als ${size}.`,
    import: 'Importieren',
    importing: 'Wird importiert…',
    started: 'Import gestartet. Polyfin sucht die Songs.',
    listenBrainzUser: 'ListenBrainz-Benutzername oder Link einer Playlist',
    listenBrainzHelp:
      'Ein Benutzername listet die öffentlichen Playlists des Benutzers und die, die ListenBrainz für ihn erstellt hat. Der Link einer Playlist importiert sie sofort. Private Playlists können nicht gelesen werden.',
    findPlaylists: 'Playlists suchen',
    noPlaylists: 'Keine öffentliche Playlist gefunden.',
    lastFmUser: 'Last.fm-Benutzername',
    lastFmWhat: 'Songs',
    lastFmLoved: 'Lieblingssongs',
    lastFmTop: 'Meistgehörte Songs',
    lastFmPeriod: 'Zeitraum',
    lastFmPeriods: {
      overall: 'Gesamte Zeit',
      '7day': 'Letzte 7 Tage',
      '1month': 'Letzter Monat',
      '3month': 'Letzte 3 Monate',
      '6month': 'Letzte 6 Monate',
      '12month': 'Letzte 12 Monate',
    } as Record<string, string>,
    lastFmCount: 'Anzahl',
    lastFmHelp:
      'Polyfin fragt Last.fm mit dem API-Schlüssel dieses Servers, eine Anfrage pro Sekunde. Eine Playlist mit tausend Songs ist in wenigen Sekunden gelesen.',
    lastFmOff:
      'Last.fm ist auf diesem Server nicht eingerichtet: Ein Administrator speichert seinen API-Schlüssel unter Einstellungen › Tracking.',
    spotifyOff:
      'Spotify ist auf diesem Server nicht eingerichtet: Ein Administrator registriert eine Spotify-App und speichert ihre Client-ID unter Einstellungen › Tracking.',
    spotifyHelp:
      'Verbinde dein Spotify-Konto, um deine eigenen Playlists, die, an denen du mitarbeitest, und deine Lieblingssongs zu importieren. Spotify gibt die Songs von Playlists, denen du nur folgst, nicht heraus.',
    connectSpotify: 'Spotify verbinden',
    connecting: 'Spotify wird geöffnet…',
    connectedAs: (account: string) => `Mit Spotify verbunden als ${account}.`,
    disconnect: 'Trennen',
    disconnected: 'Spotify ist getrennt.',
    spotifyProblem: 'Spotify hat die letzte Anfrage abgelehnt: Verbinde dich erneut.',
    likedSongs: 'Lieblingssongs',
    kinds: {
      own: 'Deine',
      collaborative: 'Gemeinsam',
      made_for: 'Für diesen Benutzer erstellt',
      liked: 'Deine gespeicherten Songs',
    },
    songs: (count: number) => (count === 1 ? '1 Song' : `${count} Songs`),
    by: (owner: string) => `von ${owner}`,
    listTitle: 'Importierte Playlists',
    none: 'Noch keine Playlist importiert.',
    states: {
      reading: 'Wird gelesen',
      matching: 'Songs werden gesucht',
      ready: 'Zu prüfen',
      saved: 'Gespeichert',
      failed: 'Fehlgeschlagen',
    },
    forName: (name: string) => `für ${name}`,
    progress: (done: number, total: number) => `${done} von ${total} Songs gesucht`,
    progressLabel: 'Gesuchte Songs',
    counts: (matched: number, likely: number, notFound: number) =>
      `${matched} gefunden, ${likely} wahrscheinlich, ${notFound} nicht gefunden`,
    preview: 'Prüfen und speichern',
    discard: 'Verwerfen',
    discarded: 'Der Import ist verworfen.',
    forget: 'Quelle vergessen',
    forgotten: 'Die Playlist folgt ihrer Quelle nicht mehr.',
    follow: 'Der Quelle folgen',
    follows: {
      '': 'Nicht folgen',
      daily: 'Jeden Tag',
      weekly: 'Jede Woche',
    },
    followHelp:
      'Polyfin liest die Quelle erneut: Neue Songs werden am Ende hinzugefügt, und Songs, die dort fehlen, werden entfernt. Songs, die du selbst hinzugefügt, entfernt oder ausgewählt hast, bleiben, wie du sie gelassen hast.',
    onlyImporter: (name: string | null) =>
      name !== null
        ? `Nur ${name} kann diese Playlist Spotify folgen lassen oder synchronisieren: Sie wurde über das Spotify-Konto von ${name} importiert.`
        : 'Diese Playlist kann Spotify nicht mehr folgen oder synchronisiert werden: Das Konto, das sie importiert hat, gibt es nicht mehr.',
    syncNow: 'Jetzt synchronisieren',
    syncStarted: 'Synchronisierung gestartet.',
    syncing: 'Wird synchronisiert…',
    stopFollowing: 'Nicht mehr folgen',
    stopped: 'Die Playlist folgt ihrer Quelle nicht mehr.',
    followSaved: 'Gespeichert.',
    lastSync: 'Letzte Synchronisierung',
    neverSynced: 'Noch nicht synchronisiert.',
    syncResult: (added: number, removed: number, unmatched: number) =>
      `${added} hinzugefügt, ${removed} entfernt, ${unmatched} nicht gefunden`,
    nextSync: 'Nächste Synchronisierung',
    syncFailed: 'Die letzte Synchronisierung ist fehlgeschlagen',
    previewTitle: (name: string) => `${name} prüfen`,
    previewHelp:
      'Gefundene Songs sind sicher: dieselbe ISRC, oder derselbe Titel und Interpret und eine Länge auf 3 Sekunden genau. Wahrscheinliche liegen nahe: Prüfe sie, wähle einen anderen Song oder lass sie weg. Nicht gefundene Songs bleiben aus der Playlist heraus, außer du findest sie mit Song suchen.',
    filters: {
      all: 'Alle',
      matched: 'Gefunden',
      likely: 'Wahrscheinlich',
      not_found: 'Nicht gefunden',
      left_out: 'Weggelassen',
    },
    filtersLabel: 'Angezeigte Einträge',
    noEntries: 'Hier ist kein Eintrag.',
    statuses: {
      matched: 'Gefunden',
      likely: 'Wahrscheinlich',
      not_found: 'Nicht gefunden',
    },
    leftOutPill: 'Weggelassen',
    pickedPill: 'Deine Wahl',
    song: 'Song',
    musicFolder: 'Musikordner',
    addon: 'Musik-Addon',
    leaveOut: 'Weglassen',
    putBack: 'Wieder aufnehmen',
    takeBack: 'Gefundenen Song zurücknehmen',
    findSong: 'Song suchen',
    findSongOf: (title: string) => `Song für ${title} suchen`,
    searchSong: 'Gesuchter Song',
    search: 'Suchen',
    searchingSongs: 'Suche in den Musikordnern und Musik-Addons…',
    noSongFound: 'Kein Song gefunden. Versuche andere Wörter.',
    songsFound: (count: number) => (count === 1 ? '1 Song gefunden' : `${count} Songs gefunden`),
    currentSong: 'Gewählt',
    pickSong: 'Wählen',
    pickSongNamed: (title: string) => `${title} wählen`,
    name: 'Name der Playlist',
    save: 'Playlist speichern',
    saving: 'Wird gespeichert…',
    saved: (name: string) => `${name} ist gespeichert.`,
    savedFor: (name: string) => `Sie wird als Playlist von ${name} gespeichert.`,
    close: 'Schließen',
    ownTitle: 'Deine Playlists',
    ownHelp:
      'Die Playlists, die dir gehören, in deinen Apps erstellt oder hier importiert. Wenn du eine löschst, wird sie in allen Apps gelöscht, auch für die Benutzer, mit denen sie geteilt ist.',
    noOwn: 'Du hast noch keine Playlist.',
    importedFrom: {
      file: 'Aus einer Datei importiert',
      listenbrainz: 'Von ListenBrainz importiert',
      lastfm: 'Von Last.fm importiert',
      spotify: 'Von Spotify importiert',
    },
    emptyPlaylist: 'Leer',
    created: 'Erstellt',
    deletePlaylist: 'Löschen',
    deletePlaylistNamed: (name: string) => `${name} löschen`,
    deleting: 'Wird gelöscht…',
    deleteTitle: (name: string) => `Die Playlist ${name} löschen?`,
    deleteBody:
      'Sie wird in allen Apps gelöscht, auch für die Benutzer, mit denen sie geteilt ist. Das lässt sich nicht rückgängig machen.',
    deleteImportedBody:
      'Sie wird in allen Apps gelöscht, auch für die Benutzer, mit denen sie geteilt ist, und ihr Import wird vergessen: Sie folgt ihrer Quelle nicht mehr. Das lässt sich nicht rückgängig machen.',
    playlistDeleted: (name: string) => `${name} ist gelöscht.`,
    problems: {
      not_found: 'Die Quelle hat keine solche Playlist und keinen solchen Benutzer.',
      private: 'Diese Playlist ist privat: Nur öffentliche können gelesen werden.',
      unreachable: 'Der Dienst war nicht erreichbar. Versuche es später erneut.',
      no_key: 'Last.fm ist auf diesem Server nicht eingerichtet.',
      invalid_key: 'Last.fm hat den API-Schlüssel dieses Servers abgelehnt.',
      not_connected:
        'Spotify ist nicht verbunden oder hat die Verbindung abgelehnt: Verbinde dich erneut.',
      empty: 'Diese Playlist hat keinen Song.',
      too_many_entries: 'Diese Playlist hat zu viele Songs.',
      too_many_playlists:
        'Dieser Benutzer hat so viele Playlists, wie Polyfin erlaubt (200): Lösche eine und speichere dann.',
      playlist_gone: 'Die Playlist ist aus ihrer Quelle verschwunden.',
      internal: 'Polyfin ist auf einen Fehler gestoßen. Sieh im Serverprotokoll nach.',
    } as Record<string, string>,
    errors: {
      too_many_imports:
        'Du hast 20 nicht gespeicherte Importe: Speichere oder verwirf zuerst einige.',
      unreadable_file: 'Diese Datei konnte nicht als CSV- oder XSPF-Playlist gelesen werden.',
      too_many_entries: 'Diese Datei hat zu viele Songs.',
      file_too_large: 'Diese Datei ist zu groß.',
      spotify_unavailable: 'Spotify ist auf diesem Server nicht eingerichtet.',
      invalid_redirect:
        'Spotify schickt Browser nur an eine https-Adresse oder an 127.0.0.1 zurück: Die öffentliche Adresse dieses Servers unter Einstellungen › Benachrichtigungen, oder ohne sie die Adresse, unter der du Polyfin geöffnet hast, muss eine solche sein.',
      invalid_code: 'Die Antwort von Spotify ist nicht mehr gültig: Verbinde dich erneut.',
      invalid_state: 'Der Import hat sich inzwischen geändert. Lade die Seite neu.',
    } as Record<string, string>,
    returning: 'Spotify wird verbunden…',
    connected: 'Spotify ist verbunden.',
    refused: 'Spotify wurde nicht erlaubt: Nichts ist verbunden.',
  },
}

export default account
