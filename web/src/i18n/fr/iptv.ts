import type en from '../en/iptv'

const iptv: typeof en = {
  iptv: {
    address: 'Adresse',
    lastFetch: 'Dernier téléchargement réussi',
    nextFetch: 'Prochaine tentative',
    failures: 'Échecs consécutifs',
    never: 'Jamais',
    errors: {
      unreachable:
        'Le dernier téléchargement a échoué\u202f: impossible de joindre le serveur. Les chaînes précédentes sont gardées.',
      private_network:
        'Le dernier téléchargement a échoué\u202f: cette adresse est sur un réseau local. Seuls les administrateurs peuvent utiliser ce type d’adresse.',
      too_large:
        'Le dernier téléchargement a échoué\u202f: la liste est trop grande. Les chaînes précédentes sont gardées.',
      malformed:
        'Le dernier téléchargement a échoué\u202f: le serveur n’a pas renvoyé de liste de chaînes, ou a refusé les identifiants. Les chaînes précédentes sont gardées.',
      rate_limited:
        'Le fournisseur demande de patienter avant de télécharger à nouveau la liste. Les chaînes précédentes sont conservées.',
      file_unreadable:
        'Le dernier téléchargement a échoué\u202f: le fichier a disparu, ou Polyfin ne peut plus le lire. Les chaînes précédentes sont gardées.',
      file_refused:
        'Le dernier téléchargement a échoué\u202f: seuls les administrateurs peuvent utiliser un fichier du serveur. Les chaînes précédentes sont gardées.',
    },
  },
  lineup: {
    open: 'Ouvrir la source',
    description:
      'Ce que cette source importe et comment les applis Jellyfin l’affichent\u202f: ses chaînes de TV en direct, avec leur ordre, leurs noms et leurs guides des programmes, et ses films et séries.',
    backMine: 'Retour à mes sources',
    notFoundTitle: 'Source introuvable',
    reset: 'Réinitialiser',
    unmappedNotice: (count: string) => `${count} chaînes n’ont pas de guide.`,
    openMapping: 'Ouvrir la correspondance',
    archivedNotice: (count: number, formatted: string) =>
      count === 1
        ? 'Une chaîne garde ses programmes passés\u202f: les applis Jellyfin les lisent depuis Replay.'
        : `${formatted} chaînes gardent leurs programmes passés\u202f: les applis Jellyfin les lisent depuis Replay.`,
    openArchived: 'Les voir',
    channelsEmpty: 'Aucune chaîne pour l’instant',
    channelsEmptyHelp:
      'La liste n’a pas été téléchargée, ou rien n’est importé. Téléchargez-la à nouveau depuis l’en-tête, ou changez ce qu’il faut importer.',
    guidesNoneHelp: 'Ajoutez l’adresse d’un guide XMLTV ci-dessous, puis enregistrez.',
    dragHandle: (name: string) => `Déplacer ${name}`,
    guideErrors: {
      unreachable:
        'La dernière récupération a échoué\u202f: impossible de télécharger le guide. Vérifiez l’adresse et réessayez.',
      private_network:
        'La dernière récupération a échoué\u202f: ce guide se trouve à une adresse du réseau local. Seuls les administrateurs peuvent utiliser ce type d’adresse.',
      too_large: 'La dernière récupération a échoué\u202f: le guide dépasse 300 Mo.',
      malformed: 'La dernière récupération a échoué\u202f: ce fichier n’est pas un guide XMLTV.',
      channels_unreachable:
        'Polyfin a enregistré le guide, mais la liste des chaînes était indisponible. Dès son retour, vous pouvez associer les chaînes au guide enregistré.',
      rate_limited: 'Le fournisseur demande de patienter avant de télécharger à nouveau le guide.',
      file_unreadable:
        'La dernière récupération a échoué\u202f: le fichier a disparu, ou Polyfin ne peut plus le lire.',
      file_refused:
        'La dernière récupération a échoué\u202f: seuls les administrateurs peuvent utiliser un fichier du serveur.',
      empty:
        'Le nouveau guide ne contient aucun programme utilisable. Polyfin a conservé le guide précédent et réessaiera plus tard.',
    } as Record<string, string>,
    sectionsLabel: 'Sections',
    sections: {
      summary: 'Résumé',
      options: 'Options d’import',
      categories: 'Catégories',
      channels: 'Chaînes',
      guides: 'Guides',
      mapping: 'Correspondance des guides',
    },
    close: 'Fermer',
    pager: {
      label: 'Pages',
      labelEnd: 'Pages, sous la liste',
      range: (from: string, to: string, total: string) => `${from} à ${to} sur ${total}`,
      previous: 'Précédent',
      next: 'Suivant',
    },
    summary: {
      categories: 'Catégories activées',
      shown: 'Chaînes affichées',
      mappedOf: (mapped: string, total: string) => `${mapped} sur ${total} avec un guide`,
      shownOf: (shown: string, total: string) => `${shown} affichées sur ${total}`,
      mapped: 'Avec un guide',
      entries: 'Entrées en direct',
      listTitle: 'Listes',
      refreshHelp:
        'Télécharge les listes à nouveau (la liste en direct, et celles des films et séries quand ils sont importés), puis met à jour la grille, la correspondance des guides et les bibliothèques. Vos modifications sont gardées pour chaque chaîne encore dans la liste.',
      refresh: 'Télécharger à nouveau',
      refreshing: 'Téléchargement…',
      refreshed: 'Les listes ont été téléchargées à nouveau et la source mise à jour.',
      vodTitle: 'Films et séries',
      movies: 'Films importés',
      series: 'Séries importées',
      episodes: 'Épisodes connus',
      vodShort: (movies: string, series: string) => `${movies} films et ${series} séries importés`,
      lastAttempt: 'Dernière tentative',
      allChannels: (count: string) => `Les ${count} chaînes`,
      hidden: 'Masquée',
      noGuide: 'Sans guide',
    },
    descriptions: {
      title: 'Descriptions par les métadonnées',
      counts: (described: string, titles: string, notFound: string, noId: string) =>
        `${described} titres décrits sur ${titles} avec un identifiant TMDB ou IMDb, ${notFound} introuvables par les addons de métadonnées, ${noId} sans identifiant`,
      failing: (count: number, figure: string) =>
        count === 1
          ? '1 titre a échoué\u202f: il est réessayé à une prochaine description, une fois son délai passé.'
          : `${figure} titres ont échoué\u202f: ils sont réessayés à une prochaine description, une fois leur délai passé.`,
      start: 'Décrire les titres maintenant',
      stop: 'Arrêter les descriptions',
      started: 'Les titres sont décrits en arrière-plan.',
      ended: 'La description des titres est terminée.',
      memberHelp:
        'Les titres sont décrits par les addons de métadonnées quand ils sont ouverts. Seuls les administrateurs décrivent les titres en arrière-plan.',
      help: 'Décrit en arrière-plan, avec les addons de métadonnées, les titres dont la liste du fournisseur donne l’identifiant TMDB ou IMDb et qui ne sont pas encore décrits, comme le ferait leur ouverture. Un titre que les addons ne trouvent pas garde le nom du fournisseur.',
      nothingWaiting:
        'Chaque titre avec un identifiant TMDB ou IMDb est décrit, ou attend avant d’être réessayé.',
      enrichmentOff:
        'Les titres ne sont pas décrits par les addons de métadonnées\u202f: activez-le dans Options d’import.',
      confirmTitle: (count: number, figure: string) =>
        count === 1
          ? 'Décrire 1 titre avec les addons de métadonnées\u202f?'
          : `Décrire ${figure} titres avec les addons de métadonnées\u202f?`,
      confirmBody: (pace: string, span: string, named: boolean) =>
        `Un titre toutes les ${pace} secondes\u202f: environ ${span} à ce rythme.` +
        (named
          ? ' Les titres trouvés prennent le nom de l’addon dans toutes les applications.'
          : ''),
      queued: 'En attente de décrire les titres',
      running: (done: string, titles: string) =>
        `Description des titres\u202f: ${done} sur ${titles}`,
      progress: 'Avancement des descriptions',
      stopped: (done: string, titles: string) => `Arrêté à ${done} sur ${titles}`,
      failed: 'Les titres n’ont pas pu être décrits',
    },
    tuner: {
      title: 'Tuner',
      help: 'Le tuner lit autant de chaînes à la fois qu’il a de tuners. Plusieurs spectateurs d’une même chaîne partagent un tuner\u202f; un enregistrement prend le tuner d’une chaîne seulement regardée.',
      model: 'Modèle',
      device: 'Identifiant de l’appareil',
      tuners: 'Tuners',
      tunersHelp: 'Chaînes lues à la fois',
      favoritesSaved: (on: boolean) =>
        on
          ? 'Seules les chaînes favorites du tuner sont gardées.'
          : 'Toutes les chaînes du tuner sont gardées.',
      scan: 'Rechercher les chaînes',
      scanHelp:
        'Le tuner parcourt à nouveau ses fréquences, ce qui prend quelques minutes et occupe ses tuners\u202f; ses chaînes sont relues à la fin de la recherche.',
      scanning: 'Recherche…',
      scanStarted: 'Le tuner a commencé à rechercher les chaînes.',
      scanDone: 'La recherche est finie et les chaînes du tuner ont été relues.',
      scanProgress: 'Avancement de la recherche',
      scanFound: (progress: string, found: string) =>
        `${progress} % parcourus, ${found} chaînes trouvées`,
      unreachable: 'Le tuner n’a pas répondu à l’ouverture d’une chaîne.',
      failed: 'Le tuner n’a pas pu lire une chaîne.',
    },
    options: {
      title: 'Options d’import',
      help: 'Enregistrer reconstruit la grille et les bibliothèques à partir des listes déjà téléchargées\u202f; seul un type de titres tout juste activé est téléchargé. Les noms, l’ordre, les déplacements, les numéros, les chaînes activées et la correspondance des guides sont gardés pour chaque chaîne encore présente.',
      categoriesMode: 'Catégories',
      categoriesModeHelp:
        'Les groupes du fournisseur, ou une catégorie par pays trouvé dans les noms.',
      categoriesOriginal: 'Comme le fournisseur les regroupe',
      categoriesCountry: 'Une par pays',
      channelsMode: 'Chaînes',
      channelsModeHelp:
        'Fusionner fait des entrées du même nom dans une catégorie (par exemple FHD, HD et SD) une seule chaîne avec plusieurs flux, le meilleur en premier.',
      channelsOriginal: 'Une par entrée',
      channelsMerged: 'Fusionner les variantes de qualité',
      numbering: 'Numérotation',
      numberingHelp: 'Une chaîne avec un numéro fixe le garde.',
      numberingProvider: 'Les numéros du fournisseur',
      numberingSequential: 'Dans l’ordre de la grille',
      newChannels: 'Activer les nouvelles chaînes',
      newChannelsHelp:
        'Les chaînes qui apparaissent quand la liste est téléchargée à nouveau arrivent activées. Sinon, elles arrivent désactivées pour que vous les passiez en revue.',
      newChannelGroups: 'Seulement dans ces groupes',
      newChannelGroupsHelp:
        'Un groupe du fournisseur par ligne, 100 au plus. Les nouvelles chaînes, et les nouvelles catégories, n’arrivent activées que si leur groupe correspond à l’un d’eux. La casse et les accents ne comptent pas, et * remplace n’importe quel texte, comme dans sport* ou *info*. Vide, toutes les nouvelles chaînes arrivent activées.',
      newChannelGroupsTooMany: '100 groupes au plus.',
      save: 'Enregistrer et reconstruire',
      saving: 'Reconstruction…',
      saved: 'Options enregistrées. La source a été reconstruite.',
    },
    content: {
      title: 'À importer',
      help: 'Choisissez ce que cette source apporte aux applis Jellyfin. Vous pourrez le changer plus tard depuis la page de la source.',
      liveTv: 'Chaînes de TV en direct',
      liveTvHelp:
        'Les chaînes en direct, avec leurs catégories, leurs numéros et leurs guides des programmes.',
      movies: 'Films',
      moviesHelp: 'Les films à la demande du fournisseur, dans des bibliothèques de films.',
      series: 'Séries',
      seriesHelp: 'Les séries à la demande du fournisseur, avec leurs saisons et leurs épisodes.',
      none: 'Choisissez au moins un élément.',
      liveTitle: 'TV en direct',
      vodTitle: 'Films et séries',
      liveOffWarning:
        'Désactiver la TV en direct retire sa bibliothèque et ses guides (il faudra ajouter les guides à nouveau). Les catégories, les chaînes et vos modifications sont gardées pour le jour où vous la réactivez.',
      liveOff: 'Les chaînes de TV en direct ne sont pas importées de cette source.',
      liveOffAction: 'Le changer dans les options d’import',
      notImported: 'Non importées',
    },
    vod: {
      libraries: 'Bibliothèques',
      librariesHelp:
        'Une bibliothèque Films et une bibliothèque Séries, la catégorie de chaque titre devenant son genre\u202f; ou une bibliothèque par catégorie du fournisseur. Avec beaucoup de catégories, cela fait beaucoup de bibliothèques\u202f: vous choisissez celles que montrent les applis Jellyfin dans Bibliothèques.',
      librariesType: 'Une par type\u202f: Films, Séries',
      librariesCategory: 'Une par catégorie du fournisseur',
      enrichment: 'Décrire les titres avec les addons de métadonnées',
      enrichmentHelp:
        'Quand un film ou une série a un identifiant TMDB ou IMDb, l’ouvrir demande à l’addon de métadonnées du serveur sa description, ses images et sa classification\u202f: une requête par titre, la première fois qu’il est ouvert, puis gardée. Sinon, les titres n’affichent que ce que donne le fournisseur, sans classification\u202f: les utilisateurs qui bloquent les titres non classés ne les voient pas.',
      metadataNames: 'Nommer les titres d’après les addons de métadonnées',
      metadataNamesHelp:
        'Une fois ouvert, un film ou une série que décrit l’addon de métadonnées prend son nom, et ses épisodes leurs titres\u202f; une recherche le trouve par l’un ou l’autre nom. Les titres pas encore ouverts gardent le nom du fournisseur\u202f: les listes mêlent les deux tant qu’ils ne sont pas ouverts. Un nom donné avec Modifier les métadonnées reste prioritaire. Sinon, les noms du fournisseur reviennent, et les noms appris sont gardés pour quand l’option est réactivée. Ne fonctionne que tant que les titres sont décrits avec les addons de métadonnées.',
      describeAfterDownload: 'Décrire les nouveaux titres après chaque téléchargement',
      describeAfterDownloadHelp:
        'Après chaque téléchargement, les titres nouveaux, ou dont l’identifiant TMDB ou IMDb a changé, sont décrits en arrière-plan par les addons de métadonnées, un toutes les 2 secondes, et prennent leur nom tant que Nommer les titres d’après les addons de métadonnées est activé. La première fois, ce sont tous les titres pas encore décrits, ce qui prend des heures pour une grande liste. Les titres sans identifiant dans la liste du fournisseur restent tels quels. Ne fonctionne que si les titres sont décrits par les addons de métadonnées.',
      titleVersions: 'Regrouper les copies d’un titre en versions',
      titleVersionsHelp:
        'Un film ou une série que le fournisseur liste plusieurs fois avec le même identifiant TMDB devient un seul titre, dont les versions sont le fichier de chaque copie, nommées par qualité et catégorie. Les épisodes d’une série sont associés par numéro de saison et d’épisode\u202f; un épisode qu’une seule copie a est gardé. Ouvrir un tel titre demande au fournisseur les détails de chaque copie, environ une requête par seconde. Ce que les utilisateurs ont fait de chaque copie (vu, point de reprise, favori, note) passe au titre. Sinon, les copies redeviennent des titres à part entière, chacun gardant ses données, et celles du groupe restent au titre de la première copie. Une copie associée par un mauvais identifiant TMDB peut être tenue à part dans Contenu › Versions.',
      libraryVersions: 'Proposer les copies comme versions des titres des autres bibliothèques',
      libraryVersionsHelp:
        'Un film ou un épisode que ce compte liste devient une version de plus du même titre, d’où que vienne le titre\u202f: catalogue d’un addon, autre source, dossier local. Il est associé par l’identifiant TMDB ou IMDb que lui donne la liste, sinon par son nom et son année, confirmés par ses détails\u202f; s’ils ne donnent aucun identifiant, ou un autre, il n’est pas proposé. Chaque copie est nommée par qualité, catégorie et langue audio, une par langue et qualité, et les copies caméra et les telesyncs sont écartés. Seuls les utilisateurs de cette source reçoivent ces versions. Les détails sont demandés en arrière-plan, au plus une requête par seconde, la première fois qu’un titre est ouvert\u202f: une copie trouvée ainsi apparaît dès la fois suivante. L’activer télécharge à nouveau les films et les séries.',
    },
    vodExclusions: {
      title: 'Catégories à importer',
      help: 'Les catégories décochées ne sont pas importées. Une catégorie ajoutée plus tard par le fournisseur est importée.',
      by: 'Afficher',
      byMovie: 'Films',
      bySeries: 'Séries',
      search: 'Chercher une catégorie',
      includeAll: 'Tout inclure',
      excludeAll: 'Tout exclure',
      includeListed: 'Inclure celles affichées',
      excludeListed: 'Exclure celles affichées',
      keptInView: (kept: string, total: string) =>
        `Dans cette vue, ${kept} titres importés sur ${total}`,
      excludedKeys: (movies: number, series: number) =>
        [
          movies > 0
            ? movies === 1
              ? '1 catégorie de films'
              : `${movies} catégories de films`
            : '',
          series > 0
            ? series === 1
              ? '1 catégorie de séries'
              : `${series} catégories de séries`
            : '',
        ]
          .filter(Boolean)
          .join(' et ') + ' exclues',
      titleCount: (count: number) => (count === 1 ? '1 titre' : `${count} titres`),
      noCategory: 'Sans catégorie',
      noMatch: 'Aucune catégorie ne correspond.',
      tooMany: 'Au plus 5 000 catégories peuvent être exclues.',
    },
    exclusions: {
      title: 'Catégories à importer',
      help: 'Les catégories décochées ne sont pas importées. Groupes et pays peuvent être décochés tous les deux\u202f: une entrée dans l’un ou l’autre est laissée de côté.',
      by: 'Afficher',
      byGroup: 'Par groupe',
      byCountry: 'Par pays',
      search: 'Chercher une catégorie',
      includeAll: 'Tout inclure',
      excludeAll: 'Tout exclure',
      includeListed: 'Inclure celles affichées',
      excludeListed: 'Exclure celles affichées',
      keptInView: (kept: string, total: string) =>
        `Dans cette vue, ${kept} entrées importées sur ${total}`,
      excludedKeys: (groups: number, countries: number) =>
        [
          groups > 0 ? (groups === 1 ? '1 groupe' : `${groups} groupes`) : '',
          countries > 0 ? (countries === 1 ? '1 pays' : `${countries} pays`) : '',
        ]
          .filter(Boolean)
          .join(' et ') + ' exclus',
      channelCount: (count: number) => (count === 1 ? '1 chaîne' : `${count} chaînes`),
      noGroup: 'Sans groupe',
      otherCountries: 'Autres pays',
      noMatch: 'Aucune catégorie ne correspond.',
      tooMany: 'Au plus 5 000 catégories peuvent être exclues.',
    },
    categories: {
      title: 'Catégories',
      help: 'Affichées dans cet ordre dans les applis Jellyfin. Faites glisser une catégorie, ou utilisez ses flèches, pour la déplacer.',
      reorderOff: 'Videz la recherche pour changer l’ordre.',
      search: 'Chercher une catégorie',
      enableAll: 'Tout activer',
      disableAll: 'Tout désactiver',
      enableListed: 'Activer celles affichées',
      disableListed: 'Désactiver celles affichées',
      bulkDone: (count: number) =>
        count === 1 ? '1 catégorie modifiée.' : `${count} catégories modifiées.`,
      empty: 'Pas encore de catégorie\u202f: la liste n’a pas été téléchargée.',
      noMatch: 'Aucune catégorie ne correspond.',
      createTitle: 'Nouvelle catégorie',
      createHelp: 'Une catégorie à vous, pour regrouper des chaînes de n’importe quelle catégorie.',
      createLabel: 'Nom',
      create: 'Créer',
      created: (name: string) => `${name} a été créée, en fin de liste.`,
      enabledLabel: (name: string) => `Afficher ${name}`,
      custom: 'À vous',
      providerName: (name: string) => `Nom du fournisseur\u202f: ${name}`,
      channelCounts: (enabled: string, total: string) => `${enabled} chaînes activées sur ${total}`,
      channels: 'Chaînes',
      channelsLabel: (name: string) => `Chaînes de ${name}`,
      renameLabel: (name: string) => `Renommer ${name}`,
      delete: 'Supprimer',
      deleteLabel: (name: string) => `Supprimer ${name}`,
      resetNameLabel: (name: string) => `Reprendre le nom du fournisseur pour ${name}`,
      deleteConfirm: (name: string) =>
        `Supprimer ${name}\u202f? Ses chaînes retournent dans leur catégorie d’origine.`,
    },
    channels: {
      title: 'Chaînes',
      help: 'Choisissez une catégorie, sans autre filtre, pour changer l’ordre de ses chaînes.',
      reorderHelp:
        'Faites glisser une chaîne, ou utilisez ses flèches, pour la déplacer dans sa catégorie.',
      search: 'Chercher par nom ou identifiant de guide',
      category: 'Catégorie',
      allCategories: 'Toutes les catégories',
      enabledFilter: 'Activée ou non',
      shownFilter: 'Dans les applis',
      mappedFilter: 'Guide',
      archiveFilter: 'Archive',
      any: 'Toutes',
      on: 'Activées',
      off: 'Désactivées',
      shown: 'Affichées',
      hidden: 'Non affichée',
      hiddenHelp: 'Activée, mais sa catégorie est désactivée ou aucun de ses flux ne l’est.',
      needsDrm: 'Demande un DRM',
      needsDrmHelp:
        'Chacun de ses flux activés demande un DRM que Polyfin ne prend pas en charge, comme Widevine.',
      mapped: 'Avec un guide',
      unmapped: 'Sans guide',
      archived: 'Avec archive',
      notArchived: 'Sans archive',
      archiveDays: (days: number) => (days === 1 ? 'Replay, 1 jour' : `Replay, ${days} jours`),
      archiveHelp:
        'Le fournisseur garde aussi longtemps les programmes passés de cette chaîne\u202f: les applis Jellyfin les lisent depuis Replay.',
      manual: 'Guide choisi à la main',
      streamCount: (count: number) => `${count} flux`,
      linked: (position: number, size: number) => `Source ${position} sur ${size}`,
      linkedHelp:
        'Liée à la main à des chaînes d’autres sources\u202f: les applis affichent la première, et lisent les suivantes quand elle échoue.',
      linkedAutomatic:
        'Liée par son identifiant de guide à des chaînes d’autres sources\u202f: les applis affichent la première, et lisent les suivantes quand elle échoue.',
      selectPage: 'Sélectionner cette page',
      select: (name: string) => `Sélectionner ${name}`,
      selected: (count: number) => (count === 1 ? '1 sélectionnée' : `${count} sélectionnées`),
      turnOn: 'Activer',
      turnOff: 'Désactiver',
      clearSelection: 'Vider la sélection',
      showInApps: 'Afficher dans les applis',
      hideFromApps: 'Masquer dans les applis',
      notInApps: 'Masquée dans les applis',
      notInAppsHelp:
        'Afficher dans les applis est désactivé\u202f: les applis, les playlists, les guides et les recherches l’écartent, mais elle s’enregistre toujours.',
      noGroup: 'Sans groupe',
      noGroupHelp:
        'Aucun groupe de chaînes ne la contient, et les chaînes sans groupe sont masquées dans les applis (TV en direct, Groupes de chaînes).',
      inGroups: (names: string) => `dans ${names}`,
      bulkDone: (count: number) =>
        count === 1 ? '1 chaîne modifiée.' : `${count} chaînes modifiées.`,
      noMatch: 'Aucune chaîne ne correspond à ces filtres.',
      enabledLabel: (name: string) => `Activer ${name}`,
      edit: 'Modifier',
      editLabel: (name: string) => `Modifier ${name}`,
    },
    keyword: {
      title: 'Modifier par mot-clé',
      help: 'Comptez les chaînes dont le nom, le nom du fournisseur ou l’identifiant de guide contient le mot-clé. Vous pourrez ensuite les activer ou les désactiver, les afficher ou les masquer dans les applis.',
      label: 'Mot-clé',
      hint: 'Au moins 2 caractères, par exemple «\u202f4K\u202f» ou «\u202fSport\u202f».',
      inCategory: 'Uniquement dans la catégorie sélectionnée',
      count: 'Compter',
      counting: 'Comptage…',
      matched: (count: number, formatted: string) =>
        count === 1 ? '1 chaîne correspond.' : `${formatted} chaînes correspondent.`,
      turnOn: (count: string) => `Activer (${count})`,
      turnOff: (count: string) => `Désactiver (${count})`,
      showInApps: (count: string) => `Afficher dans les applis (${count})`,
      hideFromApps: (count: string) => `Masquer dans les applis (${count})`,
      done: (count: number) => (count === 1 ? '1 chaîne modifiée.' : `${count} chaînes modifiées.`),
    },
    editor: {
      title: (name: string) => `Modifier ${name}`,
      shownInApps: 'Affichée dans les applis Jellyfin',
      notShownInApps: 'Non affichée dans les applis Jellyfin',
      needsDrm: 'Ses flux activés demandent un DRM que Polyfin ne prend pas en charge.',
      numberNow: (number: string) => `numéro ${number}`,
      name: 'Nom',
      providerValue: (value: string) => `Fournisseur\u202f: ${value}`,
      resetName: 'Reprendre le nom du fournisseur',
      logo: 'Adresse du logo',
      logoHint: 'Une adresse d’image https://.',
      resetLogo: 'Reprendre le logo du fournisseur',
      description: 'Description',
      category: 'Catégorie',
      providerCategory: '(du fournisseur)',
      movedHint: 'Déplacée depuis la catégorie du fournisseur.',
      number: 'Numéro fixe',
      numberHint: 'De 1 à 99 999. Vide\u202f: la numérotation de la grille s’applique.',
      numberInvalid: 'Saisissez un nombre entier de 1 à 99 999, ou laissez vide.',
      saved: 'Chaîne enregistrée.',
      showInApps: 'Afficher dans les applis',
      showInAppsHelp:
        'Désactivé\u202f: les applis, les playlists, les guides et les recherches écartent la chaîne, mais elle s’enregistre toujours.',
      groups: (names: string) => `Dans les groupes de chaînes ${names}.`,
      inNoGroup:
        'Aucun groupe de chaînes ne la contient\u202f: les applis la masquent avec les chaînes sans groupe.',
      guideTitle: 'Guide des programmes',
      providerGuideId: 'Identifiant de guide du fournisseur',
      mappedTo: 'Prend son guide de',
    },
    streams: {
      title: 'Flux',
      help: 'Les applis lisent le premier flux activé\u202f; les suivants sont essayés s’il échoue.',
      provider: 'Du fournisseur',
      custom: 'À vous',
      unnamed: 'Flux',
      save: 'Enregistrer les flux',
      saveFirst: 'Enregistrez d’abord l’ordre.',
      removeLabel: (label: string) => `Retirer le flux ${label}`,
      addTitle: 'Ajouter un flux',
      url: 'Adresse du flux',
      urlHint:
        'Une adresse http(s), ou l’adresse rtsp:// d’un tuner du réseau local. Une adresse http(s) peut contenir un identifiant\u202f: elle n’est jamais affichée en entier.',
      label: 'Libellé',
      labelHint: 'Jusqu’à 32 caractères.',
      defaultLabel: 'Perso',
      add: 'Ajouter le flux',
      adding: 'Ajout…',
      drm: (name: string) => `Demande ${name}, que Polyfin ne prend pas en charge`,
      failures: {
        dead: 'Aucun flux en direct',
        refused: 'Refusé par le fournisseur',
        timeout: 'Rien n’est venu',
        drm: 'Demande un DRM que Polyfin ne prend pas en charge',
        keys: 'Les clés de la liste ne le déchiffrent pas',
      },
      leftOutUntil: 'écarté jusqu’à',
      retry: 'Réessayer tous les flux',
      retried: 'Tous les flux sont essayés au prochain démarrage.',
    },
    links: {
      title: 'Sources liées',
      help: 'La même chaîne venant d’autres sources IPTV. Les applis affichent la première\u202f; un démarrage les essaie dans l’ordre, et une lecture continue sur la suivante quand son flux échoue. Une source qui échoue est mise de côté 5 minutes, puis plus longtemps, jusqu’à une heure.',
      automatic: 'Automatique',
      manual: 'À la main',
      thisChannel: 'cette chaîne',
      none: 'Aucune autre source ne diffuse cette chaîne.',
      working: 'Fonctionne',
      heldBack: 'Mise de côté',
      until: 'jusqu’à',
      noTuner: 'Aucun tuner libre',
      off: 'Désactivée',
      test: 'Tester',
      testPlayed: 'Un flux en direct a répondu.',
      removeLabel: (name: string) => `Retirer ${name} du lien`,
      add: 'Lier une chaîne',
      addLabel: (name: string, source: string) => `Lier ${name} de ${source}`,
      full: 'Un lien réunit 10 chaînes au plus.',
      reset: 'Lier de nouveau automatiquement',
      resetDone: 'La chaîne est de nouveau liée automatiquement.',
      saved: 'Sources liées enregistrées.',
      search: 'Chercher dans les autres sources',
      searchHint:
        'Par nom ou identifiant de guide. Vide, les chaînes du même identifiant de guide.',
      noMatch: 'Aucune chaîne d’une autre source ne correspond.',
    },
    guides: {
      title: 'Guides',
      help: 'Guides XMLTV, dans l’ordre\u202f: une chaîne prend ses programmes du premier guide qui l’a. Les adresses peuvent contenir un identifiant\u202f: elles ne sont jamais affichées en entier.',
      channels: 'Chaînes',
      mapped: 'Avec un guide',
      unmapped: 'Sans guide',
      manual: 'Choisies à la main',
      none: 'Pas encore de guide.',
      address: 'Adresse du guide',
      addressHint: 'Fichier XMLTV, compressé (.gz) ou non. 10 guides au plus.',
      addressOrFile: 'Adresse ou fichier du guide',
      addressOrFileHint:
        'Fichier XMLTV, compressé (.gz) ou non, par son adresse ou son chemin sur le serveur. 10 guides au plus.',
      keptHint:
        'Un guide enregistré garde son adresse\u202f: pour la changer, ajoutez la nouvelle adresse, puis retirez l’ancien guide. Les chaînes associées à la main à l’ancien guide reviennent à la correspondance automatique.',
      tooMany: 'Ce catalogue a 10 guides\u202f: retirez-en un pour en ajouter un autre.',
      add: 'Ajouter',
      remove: 'Retirer',
      removeLabel: (url: string) => `Retirer le guide ${url}`,
      notSaved: 'Téléchargé une fois enregistré.',
      save: 'Enregistrer et télécharger',
      saving: 'Téléchargement…',
      saved: 'Guides enregistrés et téléchargés.',
      saveFirst: 'Enregistrez d’abord la liste.',
      refresh: 'Télécharger les guides',
      refreshing: 'Téléchargement des guides…',
      refreshed: 'Guides téléchargés à nouveau et chaînes mises en correspondance.',
      ok: 'Téléchargé',
      failing: 'En échec',
      notYet: 'Pas encore téléchargé',
      fetched: 'Dernier téléchargement réussi',
      contents: (channels: string, programmes: string) =>
        `${channels} chaînes, ${programmes} programmes`,
      next: 'Prochaine tentative',
    },
    automap: {
      title: 'Correspondance automatique',
      help: 'Associe les chaînes aux chaînes des guides par identifiant, puis par nom, en parcourant les guides dans l’ordre. Les correspondances choisies à la main sont gardées, sauf si vous refaites toutes les chaînes.',
      unmapped: 'Associer les chaînes sans guide',
      remap: 'Refaire toutes les chaînes',
      remapConfirm:
        'Refaire la correspondance de toutes les chaînes\u202f? Celles choisies à la main, «\u202fsans guide\u202f» compris, sont perdues.',
      running: 'Association…',
      done: (changed: string, mapped: string, channels: string) =>
        `${changed} modifiées. ${mapped} chaînes sur ${channels} ont un guide.`,
    },
    mapping: {
      title: 'Correspondance des guides',
      help: 'La chaîne de guide dont chaque chaîne prend ses programmes. Choisissez-la à la main quand l’association automatique se trompe ou ne trouve rien.',
      show: 'Afficher',
      missingHelp:
        'Ces chaînes ont un guide, mais aucun programme en cours. Sélectionnez Changer pour comparer les identifiants XMLTV et les émissions proposées à cette heure. Vérifiez la région avant de choisir.',
      states: {
        all: 'Toutes',
        mapped: 'Avec un guide',
        unmapped: 'Sans guide',
        manual: 'Choisies à la main',
        missing: 'Sans programme en cours',
      },
      search: 'Chercher une chaîne',
      empty: 'Aucune chaîne ne correspond.',
      emptyHow: 'Ses chaînes s’afficheront ici une fois listées, chacune avec sa chaîne de guide.',
      none: 'Sans guide',
      manualNone: 'Choisi à la main',
      manual: 'À la main',
      automatic: 'Automatique',
      change: 'Changer',
      changeLabel: (name: string) => `Changer la chaîne de guide de ${name}`,
      noGuide: 'Sans guide',
      noGuideLabel: (name: string) => `Pas de guide pour ${name}`,
      backToAutomatic: 'Revenir à l’automatique',
      automaticLabel: (name: string) => `Associer ${name} automatiquement à nouveau`,
      changed: (name: string, guide: string) => `${name}\u202f: ${guide}.`,
    },
    picker: {
      title: (name: string) => `Chaîne de guide pour ${name}`,
      search: 'Chercher dans les guides par nom ou identifiant',
      guide: 'Guide',
      allGuides: 'Tous les guides',
      guideN: (position: number) => `Guide ${position}`,
      alsoNamed: (names: string) => `Aussi\u202f: ${names}`,
      now: (title: string, start: string, end: string) =>
        `En ce moment\u202f: ${title} (${start}–${end})`,
      nothingNow: 'Rien en ce moment',
      choose: 'Choisir',
      chooseLabel: (name: string) => `Choisir ${name}`,
      empty: 'Aucune chaîne de guide ne correspond.',
      noGuides: 'Ce catalogue n’a pas encore de guide\u202f: ajoutez-en un dans Guides.',
    },
    catalog: {
      titleLoading: 'Guides',
    },
    library: {
      guides: (count: number) => (count === 1 ? '1 guide' : `${count} guides`),
      mapped: (mapped: string, channels: string) =>
        `${mapped} chaînes sur ${channels} avec un guide`,
    },
  },
}

export default iptv
