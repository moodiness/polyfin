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
      'Connectez une application TV ou mobile sans saisir votre mot de passe\u202f: choisissez Quick Connect dans une application Jellyfin, ou ouvrez l’application de Silo sur une TV, puis saisissez le code qu’elle affiche.',
    code: 'Code Quick Connect',
    codeHint: 'Les codes expirent au bout de 10 minutes.',
    lookingUp: 'Recherche de l’appareil…',
    requestTitle: 'Appareil en attente d’autorisation',
    device: 'Appareil',
    app: 'Application',
    requested: 'Demande',
    address: 'Adresse',
    network: {
      own: 'Votre adresse',
      local: 'Votre réseau local',
      other: 'Un autre réseau',
    },
    claims:
      'L’appareil donne lui-même son nom et son application. L’adresse est celle d’où Polyfin a reçu sa demande.',
    otherNetwork:
      'Cet appareil fait sa demande depuis un autre réseau que le vôtre. Ne l’autorisez que si vous avez lancé cette connexion vous-même, sur un appareil que vous avez sous les yeux.',
    site: 'Page web',
    hiddenSite: 'Une page qui cache son adresse',
    fromWebPage:
      'Une page web a demandé cette connexion, pas une application sur un appareil. Le script de navigateur de Polyfin ne la demande jamais depuis une page web\u202f: si vous vous connectez depuis son menu, ce n’est pas son code. Ne l’autorisez pas, sauf si vous savez avec certitude qui l’a demandée.',
    linked:
      'Vous arrivez ici par un lien ou un code QR. Pour autoriser cet appareil, saisissez le code affiché sur son écran.',
    linkedHint:
      'Saisissez le code que l’appareil affiche. Les codes expirent au bout de 10 minutes.',
    identity:
      'Votre compte utilise la connexion en deux étapes, et cet appareil se connectera sans elle. Confirmez que c’est bien vous.',
    approve: 'Autoriser et connecter cet appareil',
    approving: 'Autorisation…',
    approved: (device: string, user: string) =>
      `${device} est maintenant connecté avec le compte ${user}.`,
    another: 'Autoriser un autre appareil',
    steps: [
      'Sur l’appareil, choisissez Quick Connect dans une application Jellyfin, ou ouvrez l’application de Silo sur une TV.',
      'Saisissez ici le code qu’elle affiche\u202f: 6 chiffres pour Jellyfin, 8 pour Silo.',
      'Vérifiez l’appareil, puis autorisez-le.',
    ],
    stepsLabel: 'Comment ça marche',
  },
  notFound: {
    title: 'Page introuvable',
    description: 'Cette page n’existe pas.',
    home: 'Retour à l’accueil',
  },
  dashboard: {
    whatsNew: {
      title: 'Nouveautés',
      new: 'À lire',
      installed: 'Version installée',
      all: 'Toutes les versions',
      highlights: {
        '0.195.0':
          'Après la lecture, les applis TV ont plus de temps pour retrouver les versions manquantes. Dans Versions, vous pouvez ouvrir la fiche exacte demandée par la TV. Polyfin actualise plus vite les distributions inchangées. Une liste Xtream invalide ne remplace plus vos chaînes.',
        '0.194.0':
          'Le même catalogue se recharge plus vite sur plusieurs appareils à la fois. Android TV reçoit la liste des versions dès l’ouverture. Si le lecteur passe de l’identifiant de l’épisode à celui du fichier, les sous-titres restent activés pour la suite de la série.',
        '0.193.0':
          'Les épisodes vus ou en pause s’affichent plus vite à l’ouverture d’une série ou d’une saison. Quand une appli demande seulement les films dans «\u202fContinuer de regarder\u202f», Polyfin écarte les épisodes déjà identifiés. Les serveurs 32 bits gèrent les très grandes pages.',
        '0.192.0':
          'Les filtres de «\u202fContinuer de regarder\u202f» sont plus rapides sur les longs historiques. Les séries masquées ne provoquent plus de doublons entre les pages. Les chaînes TV se partagent mieux l’espace de retour en arrière.',
        '0.191.0':
          'Si votre historique est long, la liste des épisodes vus d’une série ou d’une saison s’affiche plus vite. C’est aussi le cas de «\u202fContinuer de regarder\u202f» quand une application demande les titres d’une seule bibliothèque.',
        '0.190.0':
          'Le filtrage des épisodes par classification demande moins de requêtes. Le diagnostic TV compare les versions envoyées sur la fiche et à la lecture. Les chaînes peuvent être associées même si un autre guide est indisponible.',
        '0.189.0':
          'Les applications qui ont besoin de sous-titres incrustés peuvent désormais afficher les pistes ASS et SSA. Si les copies Xtream sont activées, un film enregistré avec son identifiant IMDb peut retrouver sa version via TMDB et n’apparaître qu’une fois dans la recherche.',
        '0.188.0':
          'Après une panne temporaire d’une extension, Polyfin réessaie de récupérer les épisodes au bout de dix minutes pour «\u202fÀ suivre\u202f» et «\u202fÀ venir\u202f». La vérification des chaînes qui ont plusieurs guides TV est plus rapide.',
        '0.187.0':
          'La version choisie démarre pendant que les autres extensions poursuivent leur recherche. Les fiches demandent moins de lectures en base. Si vous reprogrammez un enregistrement annulé, vos nouveaux réglages sont pris en compte.',
        '0.186.0':
          'La recherche, les catalogues regroupés et les listes intelligentes réunissent les fiches du même film ou de la même série. Quand un catalogue relie IMDb à TMDB, les versions associées aux deux identifiants sont accessibles sur la même fiche.',
        '0.185.0':
          'Le tri par date d’ajout reste fiable pendant le chargement du catalogue. Les lecteurs DLNA chargent les fiches par lots. Après la fusion des rangées, le dossier «\u202fÀ suivre\u202f» mémorisé par le lecteur ne répète plus les épisodes.',
        '0.184.0':
          'Le guide TV se met à jour plus vite pour les chaînes avec replay. Les pages déjà chargées restent disponibles pendant le défilement et le total est correct même si la dernière page est pleine.',
        '0.183.0':
          'Polyfin conserve le guide TV et réessaie de récupérer les chaînes indisponibles. Le comptage des épisodes par saison et le suivi de lecture sont plus rapides. PostgreSQL 19 est pris en charge sur un serveur externe.',
        '0.182.0':
          'Dans «\u202fContinuer de regarder\u202f», si vous avez fini un épisode hier, le suivant apparaît avant un film mis en pause le mois dernier.',
        '0.181.0':
          'Dans Mon compte › À suivre, vous pouvez désormais regrouper «\u202fContinuer de regarder\u202f» et «\u202fÀ suivre\u202f» dans toutes vos applications. L’administrateur peut choisir le réglage par défaut dans Paramètres › Général.',
        '0.180.0':
          'Si votre application ne peut pas afficher les sous-titres, Polyfin conserve votre choix pour le prochain épisode. Pour une série déjà touchée, sélectionnez à nouveau la piste dans une application compatible.',
        '0.179.0':
          'Dans Versions, comparez la liste envoyée par Polyfin avec ce que la TV affiche et lit. Une liste Xtream mal fermée ne supprime plus de chaînes. Activer un autre catalogue préserve les nouvelles tentatives prévues.',
        '0.178.0':
          'Dans Mon compte › À suivre, vous pouvez regrouper les films et épisodes en cours et les prochains épisodes de vos autres séries sur une seule ligne. Par défaut, le lecteur web conserve les deux lignes.',
        '0.177.0':
          'Un rapport de lecture reçu en retard depuis un autre appareil ne remplace plus votre dernier choix de version. Les grilles TV courtes se mettent à jour plus tôt après un changement de guide. Les grands catalogues utilisent moins de mémoire. Vous pouvez rouvrir les étapes de configuration depuis l’accueil.',
        '0.176.0':
          'Quand une saison figure aussi au catalogue comme série à part entière, «\u202fÀ suivre\u202f» ignore les épisodes déjà vus sur l’autre fiche. Votre historique et vos points de reprise restent inchangés.',
        '0.175.0':
          'Le guide TV suit les changements de nom des chaînes et affiche aussi les programmes des autres sections. Après une panne, les applis TV peuvent retrouver les versions qui tardaient à arriver. Ouvrir un aperçu sans le regarder conserve votre choix sur les autres appareils.',
        '0.174.0':
          'Polyfin lit plus vite les noms des artistes dans les catalogues et réutilise l’ordre des versions quand il est encore valable. La recherche dans les guides TV s’arrête dès que chaque chaîne a une correspondance exacte. Le filtrage des longues listes est aussi plus rapide.',
        '0.173.0':
          'Sur téléphone, les boutons d’enregistrement et d’annulation restent au-dessus du clavier. Vous pouvez filtrer les longues listes et garder le résultat sélectionné en vue en tournant le téléphone. Si le serveur refuse une valeur, le formulaire revient au champ à corriger.',
        '0.172.0':
          'Dans Santé, les requêtes en échec restent visibles même si l’addon répond au test de connexion. Si une page du catalogue est vide, Polyfin respecte le délai demandé par la source. Quand Silo enregistre la progression sur l’appareil, la reprise dans la bibliothèque reste intacte.',
        '0.171.0':
          'Les listes d’épisodes et les catalogues triés se chargent plus vite. Si vous choisissez un fichier, la lecture peut démarrer dès que sa source le confirme, même si d’autres sources tardent à répondre.',
        '0.170.0':
          'Si GitHub ne trouve aucun Mac disponible pour compiler Polyfin Desktop, la compilation est relancée automatiquement. Tous les contrôles des installateurs sont maintenus.',
        '0.169.0':
          'Quand une rubrique de l’extension TV redevient disponible, Polyfin vérifie ses chaînes dans le guide enregistré. Le rapport indique combien de chaînes votre profil peut voir et combien ont un programme en cours.',
        '0.168.0':
          'Ouvrir un titre dans Moonfin ne raccourcit plus le délai de rafraîchissement sur Android TV. Dans Versions, vérifiez si le choix mémorisé a été envoyé à l’application TV et à quelle place.',
        '0.167.0':
          'Sur téléphone, les menus s’ouvrent sur la page en cours. Effacez la recherche dans les paramètres pour retrouver vos modifications. La TV en direct peut réutiliser le guide enregistré dès que la liste des chaînes revient.',
        '0.166.0':
          'Sur téléphone, ouvrez Sections à côté du champ de recherche pour accéder à tous les réglages. La recherche dans les paramètres accepte les mots dans n’importe quel ordre.',
        '0.165.0':
          'Quand une extension TV change les identifiants de ses chaînes, Polyfin les associe aux programmes déjà enregistrés. Après une panne, les recherches simultanées partagent la première réponse.',
        '0.164.0':
          'Le rapport du guide IPTV indique combien de chaînes votre profil peut voir et combien ont un programme en cours. L’accueil peut utiliser un second guide même si les chaînes tardent à charger.',
        '0.163.0':
          'Sur TV, les versions qui arrivent tard peuvent désormais apparaître dès l’ouverture, y compris votre choix mémorisé. Le guide s’actualise plus tôt. Repérez les chaînes sans programme dans Correspondance des guides.',
        '0.162.0':
          'La disponibilité du catalogue signale les pannes et conserve les titres des autres sources. Si une panne laisse la page vide, Polyfin réessaie une fois après cinq secondes.',
        '0.161.0':
          'Le catalogue peut vérifier un film ou une série déjà connue pendant le chargement des autres listes d’épisodes. Si une source atteint sa limite de requêtes, vous pouvez actualiser les résultats quelques secondes plus tard.',
        '0.160.0':
          'Vous pouvez prévisualiser et copier un rapport anonyme sur les créneaux vides du guide TV, les chaînes IPTV, les versions manquantes et les extensions lentes.',
        '0.159.0':
          'Si le guide TV est incomplet, l’accueil et la grille peuvent afficher l’émission en cours depuis un autre guide de la même chaîne. L’émission suivante garde son horaire.',
        '0.158.0':
          'Android TV et Moonfin peuvent lire des portions de vidéos HTTPS directement depuis une source compatible pour économiser la bande passante du serveur. Activez cette option dans les réglages de lecture.',
        '0.157.0':
          'Les listes intelligentes affichent les genres, les années et les étiquettes des titres visibles sur votre profil. Combinez ces filtres pour retrouver un film dans plusieurs bibliothèques.',
        '0.156.0':
          'Le catalogue vous indique quand relancer une vérification. Après un redémarrage du serveur, un arrêt sans position ne supprime plus le point de reprise enregistré.',
        '0.155.0':
          'Dans le catalogue, la première version compatible s’affiche pendant que les autres sources répondent. En cas de panne temporaire, actualiser la page évite de solliciter à nouveau la même source pour ce titre.',
        '0.154.0':
          'Polyfin retient la version lue même si le lecteur redemande la fiche. Les guides TV courts sont actualisés plus tôt. Moonfin peut attendre les versions manquantes à la réouverture d’un titre.',
        '0.153.0':
          'Retrouvez les dernières mises à jour depuis l’accueil. Chaque administrateur peut voir les versions qu’il a déjà consultées dans ce navigateur.',
        '0.152.0':
          'Si une source est occupée, Polyfin peut réessayer de convertir les sous-titres image à la première lecture après le délai d’attente. Les autres fichiers restent accessibles.',
        '0.151.0':
          'La version choisie démarre sans attendre les extensions les plus lentes. Polyfin détecte aussi les fichiers copiés dans un nouveau dossier sur un partage SMB.',
        '0.150.0':
          'Dans les recherches et les saisons, Polyfin vérifie en priorité les titres dont les liens sont récents. Vous pouvez aussi parcourir les chaînes TV par catégorie.',
        '0.149.0':
          'Les menus qui proposent de nombreuses versions s’ouvrent plus vite. Une extension occupée ne bloque plus l’actualisation des sources sur les autres serveurs.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Bonsoir' : 'Bonjour'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'Rien en lecture' : playing === 1 ? 'Une lecture en cours' : `${playing} lectures en cours`}${
          problems === 0
            ? ' et rien à regarder. Tout tourne normalement.'
            : problems === 1
              ? ', et un point à regarder.'
              : `, et ${problems} points à regarder.`
        }`,
      description: 'Ce qui est en lecture sur le serveur, et ce qui s’est passé récemment.',
      conversions: 'Conversions vidéo',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} sur ${limit}` : `${count} en cours · sans limite`,
      bandwidth: 'Bande passante',
      sentToApps: 'envoyés aux applis',
      receivedFromSources: 'reçus des sources',
      notCounted: (plays: number) =>
        plays === 1
          ? 'Une appli lit sa source elle-même, ses données ne sont pas comptées.'
          : `${plays} applis lisent leur source elles-mêmes, leurs données ne sont pas comptées.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Période',
        /** The choices of the period, short, as buttons; `periods` names them in full. */
        ranges: {
          '15m': '15 min',
          '1h': '1 h',
          '6h': '6 h',
          '24h': '24 h',
        } as Record<string, string>,
        periods: {
          '15m': '15 dernières minutes',
          '1h': 'Dernière heure',
          '6h': '6 dernières heures',
          '24h': '24 dernières heures',
        } as Record<string, string>,
        chart: 'Bande passante sur la période',
        /** Read by screen readers with the chart. */
        chartHelp: 'Les flèches gauche et droite lisent chaque moment.',
        sentTotal: 'Envoyés aux applis sur la période\u202f:',
        receivedTotal: 'Reçus des sources sur la période\u202f:',
        /** Shown before the period's totals. */
        periodTotal: 'Total sur la période',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Non enregistré',
      },
      uptime: 'En marche depuis',
      problems: 'À regarder',
      problemsEmpty: 'Rien à regarder',
      problemsEmptyHelp:
        'Polyfin surveille ses disques, sources, guides, sauvegardes et tâches. Ce qui demande votre attention apparaît ici.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'Nouvelle version',
      update: (version: string, running: string) =>
        `Polyfin ${version} est disponible. Ce serveur est en version ${running}.`,
      releaseNotes: 'Notes de version',
      open: 'Ouvrir',
      openHealth: 'Ouvrir Santé',
      serverTitle: 'État du serveur',
      version: 'Version',
      database: 'Base de données',
      databaseSize: (size: string) => `${size} sur le disque`,
      cache: 'Cache',
      cacheOf: (limit: string) => `sur ${limit}`,
      cacheNoLimit: 'sans limite',
      cacheOff: 'Désactivé',
      cacheUnit: 'Cache utilisé',
      graphics: 'Carte graphique',
      graphicsNone: 'Aucune',
      graphicsCpu: 'Les conversions passent par le processeur',
      hdrSupported: 'HDR pris en charge',
    },
    getStarted: {
      title: 'Bien démarrer',
      progress: (done: number, total: number) =>
        `${done} étape${done > 1 ? 's' : ''} sur ${total} faite${done > 1 ? 's' : ''}`,
      next: 'Ensuite',
      showSteps: (count: number) => `Les ${count} étapes`,
      hideSteps: 'Masquer les étapes',
      reopen: 'Afficher les étapes de configuration',
      skip: 'Passer cette étape',
      restore: 'Rétablir les étapes ignorées',
      dismiss: 'Masquer',
      done: 'Fait',
      todo: 'À faire',
      steps: {
        metadata: {
          title: 'Ajouter un addon de métadonnées',
          help: 'Il donne aux titres leurs affiches, leurs résumés et leurs épisodes.',
        },
        library: {
          title: 'Choisir vos bibliothèques',
          help: 'Les catalogues de vos sources que les applis montrent comme bibliothèques.',
        },
        users: {
          title: 'Créer des utilisateurs ou un lien d’invitation',
          help: 'Un compte pour chaque personne avec qui vous partagez Polyfin.',
        },
        backups: {
          title: 'Sauvegarder la base de données chaque jour',
          help: 'Une copie des comptes, des réglages et de ce que chacun a regardé.',
        },
        secretKey: {
          title: 'Définir POLYFIN_SECRET_KEY',
          help: 'Elle chiffre les clés et mots de passe que Polyfin garde. Définissez-la, puis redémarrez.',
        },
        address: {
          title: 'Servir HTTPS ou indiquer une adresse publique',
          help: 'Les applis hors de chez vous se connectent en sécurité, et les notifications mènent à Polyfin.',
        },
        discovery: {
          title: 'Laisser les applis de votre réseau trouver Polyfin',
          help: 'Répondre à la découverte sur le réseau local avec l’adresse que les applis joignent.',
        },
      },
    },
    server: {
      restart: 'Redémarrer',
      updateNow: 'Mettre à jour maintenant',
      install: (version: string) => `Installer Polyfin ${version}`,
      downloading: (percent: number) => `Téléchargement\u202f: ${percent} %`,
      confirmWith: 'Confirmer avec',
      withPassword: 'Mot de passe',
      withCode: 'Code en deux étapes',
      password: 'Votre mot de passe',
      code: 'Code de votre appli, ou un code de secours',
      identityHelp: 'Chacune de ces actions le redemande.',
      restartTitle: 'Redémarrer Polyfin',
      restartText:
        'Polyfin arrête ce qu’il fait, lectures et enregistrements compris, et se termine. Les applis se reconnectent dès qu’il répond.',
      restartBy: {
        desktop: 'Polyfin Desktop le relance de lui-même.',
        confirmed:
          'La politique de redémarrage de son conteneur, ou son gestionnaire de services, le relance, comme confirmé dans Paramètres › Général.',
      },
      unknownTitle: 'Polyfin pourrait ne pas revenir',
      unknown: {
        container:
          'Polyfin ne voit pas la politique de redémarrage de son conteneur. Sans une politique qui le relance, comme unless-stopped ou always, Polyfin reste arrêté jusqu’à ce qu’on le démarre sur l’hôte.',
        other:
          'Polyfin ne sait pas si un gestionnaire de services le relance. Sans lui, Polyfin reste arrêté jusqu’à ce qu’on le démarre sur l’hôte.',
      },
      unknownHelp:
        'Une fois que c’est en place, activez «\u202fPolyfin est redémarré quand il s’arrête\u202f» dans Paramètres › Général, et cet avertissement disparaît.',
      restartConfirm: 'Redémarrer',
      restartAnyway: 'Redémarrer quand même',
      stopsPlaybacks: (count: number) =>
        count === 1 ? 'Cette lecture s’arrête\u202f:' : `Ces ${count} lectures s’arrêtent\u202f:`,
      restarting: 'Redémarrage…',
      waitingTitle: 'Polyfin redémarre',
      waiting: 'En attente de la réponse de Polyfin…',
      waitingLong: (seconds: number) =>
        `Polyfin ne répond plus depuis ${seconds} secondes. Si rien ne le relance, démarrez-le sur l’hôte.`,
      secretTitle: 'Créer un nouveau secret de signature',
      secretText:
        'Polyfin crée un nouveau secret de signature, puis redémarre\u202f: il arrête ce qu’il fait, lectures et enregistrements compris, et se termine. Toutes les adresses de lecture, les liens de direct, les adresses d’images et les liens «\u202fConfigurer\u202f» qu’il a donnés auparavant cessent de fonctionner. Les applis restent connectées, et redemandent ce qu’elles lisent dès qu’il répond.',
      secretConfirm: 'Créer et redémarrer',
      secretAnyway: 'Créer et redémarrer quand même',
      installTitle: (version: string) => `Installer Polyfin ${version}`,
      installText:
        'Polyfin Desktop télécharge la nouvelle version et la vérifie, puis arrête Polyfin, l’installe et la démarre, comme «\u202fInstaller Polyfin\u202f» dans son menu. Les lectures et les enregistrements s’arrêtent pendant ce temps.',
      installConfirm: 'Installer',
      installing: 'Demande en cours…',
      installWaitingTitle: (version: string) => `Installation de Polyfin ${version}`,
      installStopping:
        'Polyfin s’arrête pour installer la nouvelle version. En attente de sa réponse…',
      installFailed:
        'Polyfin Desktop n’a pas pu installer la mise à jour\u202f: le dossier des journaux dit pourquoi. Polyfin continue comme avant.',
      updateTitle: 'Mettre à jour maintenant',
      updateText:
        'Polyfin demande à l’outil de mise à jour réglé dans Paramètres › Général de mettre à jour maintenant. La suite dépend de l’outil\u202f: s’il remplace le conteneur de Polyfin, Polyfin s’arrête un moment.',
      updateConfirm: 'Envoyer la demande',
      sending: 'Envoi…',
      answer: (status: number) => `L’outil de mise à jour a répondu HTTP ${status}.`,
      answerEmpty: 'Sa réponse ne contient pas de texte.',
      watching:
        'Si l’outil remplace le conteneur de Polyfin, cette page se recharge dès que Polyfin répond de nouveau.',
      gone: 'Polyfin s’est arrêté avant la réponse de l’outil\u202f: l’outil est sans doute en train de le remplacer. En attente de la réponse de Polyfin…',
      tooSoon: 'Cette action a été demandée il y a moins d’une minute. Réessayez dans un instant.',
      close: 'Fermer',
    },
    live: {
      title: 'Lecture en cours',
      empty: 'Rien n’est en lecture pour le moment.',
      emptyHelp: 'Les lectures depuis les applis Jellyfin apparaissent ici en quelques secondes.',
      autoRefresh: 'Mise à jour toutes les 3 secondes.',
      paused: 'En pause',
      unknownTitle: 'Titre introuvable',
      movie: (year: number) => (year > 0 ? `Film, ${year}` : 'Film'),
      liveChannel: 'Direct',
      progress: (title: string) => `Position de lecture de ${title}`,
      remaining: (time: string) => `reste ${time}`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `sur ${time}`,
      startedAt: (time: string) => `Commencé ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} sur ${device}` : device),
      sharedLink: 'Lien partagé',
      /** A converted download, in place of the app and device. */
      downloadOn: (app: string, device: string) =>
        app ? `Téléchargement, ${app} sur ${device}` : 'Téléchargement',
      downloading: 'Téléchargement',
      downloadProgress: (title: string) => `Avancement du téléchargement de ${title}`,
      downloadNotControllable:
        'Un téléchargement converti pour être vu hors ligne. Il s’arrête si l’appli l’interrompt.',
      howItPlays: 'Comment c’est lu',
      details: 'Détails',
      delivery: {
        directPlay: 'Lecture directe',
        remux: 'Remux',
        conversion: 'Conversion',
        videoConversion: 'Conversion vidéo',
        audioConversion: 'Conversion audio',
        trackConversion: 'Conversion audio',
        stream: 'Diffusion',
      },
      deliveryHelp: {
        directPlay: 'L’appli lit le fichier tel quel.',
        remux: 'Polyfin réemballe le fichier pour l’appli, sans le réencoder.',
        conversion: 'Polyfin réencode ce que l’appli ne sait pas lire.',
        videoConversion: 'Polyfin convertit la vidéo, et aussi l’audio si l’appli en a besoin.',
        audioConversion: 'Polyfin convertit seulement l’audio. La vidéo est envoyée telle quelle.',
        trackConversion: 'Polyfin convertit le morceau dans un format ou un débit que l’appli lit.',
        stream:
          'Polyfin diffuse le fichier à l’appli. Le détail revient dès que l’appli demande la suite.',
      },
      why: 'Pourquoi',
      source: 'Source',
      sent: 'Envoyé',
      encoder: 'Encodeur',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'Processeur',
      copied: 'Copié',
      toneMapped: 'HDR vers SDR',
      burned: 'Sous-titres incrustés',
      qualityGroup: 'Groupe de qualité',
      original: 'Originale',
      sizeLimit: 'Plus petit que la source',
      /** Shown when the app may switch between several qualities of converted video. */
      qualityPlayed: 'Qualité lue',
      switchedVersion: 'Version de relais',
      bandwidth: {
        sent: (rate: string) => `${rate} vers l’appli`,
        received: (rate: string) => `${rate} depuis la source`,
        redirected: 'L’appli lit la source elle-même',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'Adresse de l’appli',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'réseau local' : 'internet'}`,
        path: 'Chemin',
        throughPolyfin: 'Par Polyfin',
        sourceHost: 'Hôte de la source',
        sourceSees: 'La source voit',
        polyfinNetwork: 'Le réseau de Polyfin',
        appNetwork: 'Le réseau de l’appli',
        routes: {
          interface: (name: string) => `Interface réseau ${name}`,
          proxy: (address: string) => `Proxy SOCKS5 ${address}`,
          wireguard: (server: string) => `Serveur WireGuard ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Addon',
        torrent: 'Torrent',
        localFolder: 'Dossier local',
        networkShare: 'Partage réseau',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 pair' : `${count} pairs`),
      qualityAmong: (played: string, offered: string) => `${played}, parmi ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `L’appli est passée sous ${height}`,
        gpu: (height: string) => `${height} au plus\u202f: converti par la carte graphique`,
        processor: (height: string) => `${height} au plus\u202f: converti par le processeur`,
        toneMapping: (height: string) => `${height} au plus\u202f: HDR converti par le processeur`,
        gpuToneMapping: (height: string) =>
          `${height} au plus\u202f: la carte graphique ne convertit le HDR à temps que jusque-là`,
        qualityGroup: (height: string) => `Groupe de qualité\u202f: ${height}`,
        serverMax: (height: string) => `Qualité max des vidéos converties\u202f: ${height}`,
        app: (height: string) => `Qualité permise par l’appli\u202f: ${height}`,
        appBitrate: (rate: string) => `Débit permis par l’appli\u202f: ${rate}`,
        userBitrate: (rate: string) => `Qualité maximale de l’utilisateur\u202f: ${rate}`,
      },
      unknown: 'Inconnu',
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits} bits`,
      stop: 'Arrêter',
      stopFor: (user: string) => `Arrêter la lecture de ${user}`,
      stopTitle: 'Arrêter cette lecture\u202f?',
      stopConfirm: (user: string, title: string) =>
        `Arrêter «\u202f${title}\u202f» sur l’appareil de ${user}\u202f? La lecture s’arrête tout de suite.`,
      stopped: 'L’appli a reçu l’ordre d’arrêter.',
      message: 'Envoyer un message',
      messageTo: (user: string) => `Envoyer un message à ${user}`,
      messageLabel: (device: string) => `Message à afficher sur ${device}`,
      messageHint: 'Affiché 10 secondes sur l’appareil. 500 caractères au plus.',
      send: 'Envoyer',
      messageSent: 'Message envoyé.',
      notControllable: 'Cette appli n’accepte pas le contrôle à distance.',
      sharedNotControllable:
        'Un invité qui regarde grâce à un lien de partage. Révoquer le lien, sur la page de l’utilisateur, l’arrête.',
    },
    reasons: {
      ContainerNotSupported: 'Format de fichier non pris en charge',
      VideoCodecNotSupported: 'Codec vidéo non pris en charge',
      AudioCodecNotSupported: 'Codec audio non pris en charge',
      SubtitleCodecNotSupported: 'Format de sous-titres non pris en charge',
      AudioIsExternal: 'Audio dans un fichier à part',
      SecondaryAudioNotSupported: 'Deuxième piste audio non prise en charge',
      VideoProfileNotSupported: 'Profil vidéo non pris en charge',
      VideoLevelNotSupported: 'Niveau vidéo non pris en charge',
      VideoResolutionNotSupported: 'Résolution trop élevée',
      VideoBitDepthNotSupported: 'Profondeur de couleur non prise en charge',
      VideoFramerateNotSupported: 'Fréquence d’images non prise en charge',
      RefFramesNotSupported: 'Trop d’images de référence',
      AnamorphicVideoNotSupported: 'Vidéo anamorphique non prise en charge',
      InterlacedVideoNotSupported: 'Vidéo entrelacée non prise en charge',
      VideoCodecTagNotSupported: 'Étiquette de codec vidéo non prise en charge',
      VideoBitrateNotSupported: 'Débit vidéo trop élevé',
      AudioChannelsNotSupported: 'Trop de canaux audio',
      AudioProfileNotSupported: 'Profil audio non pris en charge',
      AudioSampleRateNotSupported: 'Fréquence audio non prise en charge',
      AudioBitDepthNotSupported: 'Résolution audio non prise en charge',
      AudioBitrateNotSupported: 'Débit audio trop élevé',
      ContainerBitrateExceedsLimit: 'Au-dessus de la limite de débit',
      UnknownVideoStreamInfo: 'Vidéo non décrite',
      UnknownAudioStreamInfo: 'Audio non décrit',
      DirectPlayError: 'Échec de la lecture directe',
      VideoRangeTypeNotSupported: 'HDR non pris en charge',
      StreamCountExceedsLimit: 'Trop de pistes',
    },
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'Vous',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `Vous regardez ${title} sur ${device}.`,
      lede: 'Approuvez un appareil avec Quick Connect, choisissez vos sources et réglez votre compte.',
      sourceCount: (count: number) =>
        count === 0 ? 'Aucune pour l’instant' : count === 1 ? '1 source' : `${count} sources`,
    },
    activity: {
      title: 'Activité récente',
      openLog: 'Ouvrir le journal',
      empty: 'Aucune activité pour l’instant.',
      emptyHelp:
        'Les connexions, les lectures et les changements sur le serveur apparaissent ici au fil de l’eau.',
      warning: 'Avertissement',
      error: 'Erreur',
      filter: 'Afficher',
      filters: {
        all: 'Tout',
        problems: 'Problèmes',
        signIns: 'Connexions',
        backOnline: 'Retours en ligne',
        playback: 'Lectures',
        users: 'Utilisateurs',
        server: 'Serveur et addons',
        recordings: 'Enregistrements',
      },
      search: 'Chercher dans toute l’activité',
      user: 'Utilisateur',
      allUsers: 'Tous les utilisateurs',
      more: 'Plus',
      moreFilters: 'Plus de filtres',
      listLabel: 'Derniers événements',
      noMatch: 'Aucun événement ne correspond.',
      noMatchHelp: 'Choisissez un autre filtre ou videz la recherche.',
      count: (shown: number, total: number) =>
        `${shown} ${shown < 2 ? 'événement' : 'événements'} sur ${total}.`,
      autoRefresh: 'Mise à jour toutes les 15 secondes.',
    },
  },
}

export default home
