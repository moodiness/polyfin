import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
    diagnostics: {
      title: 'Diagnostic',
      help: (limit: number) =>
        `Jusqu’à ${limit} requêtes PlaybackInfo sur 24 h, effacées au redémarrage. Une appli peut interroger un titre sans le lire.`,
      refresh: 'Actualiser',
      allApps: 'Toutes les applis',
      empty: 'Aucune requête',
      emptyHint: 'Ouvrez un titre dans une appli Jellyfin, puis actualisez cette page.',
      requests: 'Requêtes',
      errors: 'Échecs',
      confirmed: 'Lectures signalées par l’appli',
      switches: 'Changements de source',
      timings: 'Temps de démarrage',
      stage: 'Étape',
      samples: 'Mesures',
      median: 'Médiane',
      preparation: 'Source sélectionnée',
      firstByte: 'Premier octet média envoyé',
      report: 'Premier signal de l’appli',
      explanation:
        'Chaque étape de préparation indique sa propre durée. La sélection inclut l’analyse. L’attente du média commence à la demande du fichier ou du segment. Les autres délais partent de PlaybackInfo. Seules les étapes observées comptent. Le premier octet peut précéder la première image. Le P95 couvre 95 % des mesures.',
      changes: {
        title: 'Évolution récente des lectures',
        compare: 'Comparer les requêtes',
        hide: 'Masquer la comparaison',
        latest: 'Dernières requêtes',
        previous: 'Requêtes précédentes',
        failures: (now: number, before: number, n: number) =>
          `Sur les ${n} dernières requêtes, ${now} ont échoué, contre ${before} sur les ${n} précédentes.`,
        timing: (now: string, before: string, n: number) =>
          `La médiane atteint ${now} ms sur les ${n} dernières requêtes, contre ${before} ms sur les ${n} précédentes.`,
        mixed: 'Ouvrez les requêtes en échec pour voir chaque erreur et la vérification proposée.',
        preparation: 'Comparez les versions essayées et la durée de chaque étape de préparation.',
        lookupMs:
          'La vérification du titre et des droits prend plus de temps. Vérifiez la charge du serveur et les temps de réponse de la base de données.',
        sourcesMs:
          'La recherche des sources prend plus de temps. Vérifiez le délai de réponse de la médiathèque ou des extensions.',
        selectionMs:
          'La sélection prend plus de temps. Comparez le nombre de versions essayées et leur temps d’analyse.',
        mediaWaitMs:
          'Vérifiez le temps de réponse de la source et, en cas de conversion, la charge du transcodeur.',
      },
      recent: 'Requêtes récentes',
      all: 'Toutes',
      noFailures: 'Aucun échec pour cette sélection.',
      lookup: 'Titre et droits d’accès',
      sources: 'Recherche des sources',
      selection: 'Sélection, analyse comprise',
      analysis: 'Dont analyse de la dernière version',
      mediaWait: 'De la demande du média au premier octet',
      stop: 'Fin de session',
      tries: 'Versions essayées',
      switched: 'Source modifiée',
      unknown: 'Titre inconnu',
      states: {
        prepared: 'Préparée',
        served: 'Données envoyées',
        reported: 'Signalée',
        stopped: 'Arrêtée',
        failed: 'Échec',
        cancelled: 'Annulée',
      },
      helpFor: {
        app_error:
          'L’appli a signalé un échec. Essayez le même titre dans une autre appli ou avec une autre piste.',
        no_compatible_stream:
          'Aucun flux compatible. Vérifiez les versions du titre et les droits de conversion de l’utilisateur.',
        limit:
          'Limite de lecture ou du fournisseur atteinte. Vérifiez les flux actifs avant de réessayer.',
        stream_error: 'Flux interrompu. Vérifiez la source et le transcodeur dans Santé.',
        unreleased: 'Ce titre attend sa sortie numérique. Vérifiez sa date de sortie.',
        timeout:
          'Le délai de l’appli est écoulé. Essayez une autre version ou vérifiez le torrent dans Santé.',
        request_error:
          'La préparation a échoué. Consultez le journal du serveur à l’heure de cette requête.',
      },
    },
    title: 'Statistiques',
    description:
      'Comment le serveur est utilisé\u202f: heures regardées et écoutées, titres, morceaux, applis et appareils, et comment les vidéos arrivent aux applis. Les livres audio ne sont pas comptés.',
    shown: 'Afficher',
    shownNames: { video: 'Vidéos', music: 'Musique' },
    period: 'Période',
    periods: { '7d': '7 jours', '30d': '30 jours', year: 'Année', all: 'Tout' },
    user: 'Utilisateur',
    allUsers: 'Tous les utilisateurs',
    exportCsv: 'Exporter en CSV',
    historyOff: {
      server:
        'L’historique de lecture est désactivé\u202f: les nouvelles lectures ne sont pas comptées.',
      own: 'L’historique de lecture est désactivé sur ce serveur\u202f: les nouvelles lectures ne sont pas comptées.',
    },
    openSettings: 'Ouvrir Paramètres › Lecture',
    empty: { video: 'Aucune lecture sur cette période', music: 'Aucune écoute sur cette période' },
    emptyHint: {
      video:
        'Les vidéos lues au moins 10 secondes dans une appli Jellyfin apparaissent ici une fois arrêtées.',
      music:
        'Un morceau compte une fois lu la moitié de sa durée ou 4 minutes, comme pour les scrobbles. Les morceaux écoutés apparaissent ici une fois arrêtés.',
    },
    figures: {
      played: 'Heures regardées',
      plays: 'Lectures',
      users: 'Utilisateurs',
      sent: 'Données envoyées',
      received: 'Données reçues',
    },
    receivedHelp:
      'Les données reçues sont ce que tout le serveur a lu depuis ses sources sur les jours de la période. Ce que le cache des sources avait déjà ne compte pas.',
    perDay: 'Heures regardées par jour',
    perMonth: 'Heures regardées par mois',
    perUser: 'Heures regardées par utilisateur',
    movies: 'Films les plus regardés',
    series: 'Séries les plus regardées',
    channels: 'Chaînes les plus regardées',
    apps: 'Applis',
    devices: 'Appareils',
    methods: 'Comment les vidéos sont lues',
    methodNames: {
      direct_play: 'Lecture directe',
      direct_stream: 'Remux',
      conversion: 'Conversion',
      video_conversion: 'Conversion vidéo',
      audio_conversion: 'Conversion audio',
      '': 'Inconnu',
    },
    hours: 'Heures les plus chargées',
    hoursHelp: 'Heures regardées à chaque heure de la semaine, dans votre fuseau horaire.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}\u202f: ${time}`,
    plays: (count: number) => (count <= 1 ? `${count} lecture` : `${count} lectures`),
    users: (count: number) => (count <= 1 ? `${count} utilisateur` : `${count} utilisateurs`),
    share: (percent: string) => `${percent} des lectures`,
    none: 'Aucun sur cette période.',
    unknownApp: 'Appli inconnue',
    unknownDevice: 'Appareil inconnu',
    bar: (label: string, time: string) => `${label}\u202f: ${time}`,
    history: 'Lectures récentes',
    historyEmpty: 'Aucune lecture sur cette période.',
    columns: {
      played: 'Durée regardée',
      sent: 'Données envoyées',
    },
    appOn: (app: string, device: string) =>
      app && device ? `${app} sur ${device}` : app || device,
    shared: 'Partagé',
    sharedHelp: 'Lu par un invité grâce à un lien de partage',
    sharedLink: 'Lien partagé',
    webBrowser: 'navigateur web',
    showMore: 'Afficher plus',
    loadingMore: 'Chargement…',
    music: {
      figures: { played: 'Heures écoutées', listens: 'Écoutes' },
      perDay: 'Heures écoutées par jour',
      perMonth: 'Heures écoutées par mois',
      perUser: 'Heures écoutées par utilisateur',
      artists: 'Artistes les plus écoutés',
      albums: 'Albums les plus écoutés',
      songs: 'Morceaux les plus écoutés',
      hours: 'Quand la musique joue',
      hoursHelp:
        'Heures écoutées à chaque heure de la semaine, dans votre fuseau horaire. Chaque morceau compte dans l’heure où il a commencé.',
      listens: (count: number) => (count <= 1 ? `${count} écoute` : `${count} écoutes`),
      history: 'Écoutes récentes',
      historyEmpty: 'Aucune écoute sur cette période.',
      columns: { played: 'Durée écoutée' },
    },
  },
}

export default statistics
