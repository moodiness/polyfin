import type en from '../en/versions'

const versions: typeof en = {
  versions: {
    versionCodecs: {
      av1: 'AV1',
      hevc: 'HEVC (H.265)',
      vp9: 'VP9',
      h264: 'H.264 (AVC)',
      vc1: 'VC-1',
      mpeg4: 'MPEG-4 partie 2 (Xvid, DivX)',
      mpeg2video: 'MPEG-2',
    },
    releaseKinds: {
      cam: 'Copies caméra (CAM, HDCAM)',
      telesync: 'Telesyncs (TS, HDTS, TELESYNC)',
      telecine: 'Télécinés (TC, TELECINE)',
      screener: 'Screeners (SCR, DVDSCR)',
      early: 'Copies anticipées (R5, WORKPRINT)',
    },
    title: 'Versions',
    description:
      'Voyez ce que devient chaque flux que les addons listent pour un film ou un épisode, tel qu’un utilisateur se le voit proposer, et épinglez ou bloquez des versions.',
    asUser: 'En tant que',
    asUserHelp:
      'Les versions dépendent de l’utilisateur\u202f: ses propres addons, les torrents, son groupe de qualité, ses filtres de versions et sa langue audio.',
    you: (name: string) => `${name} (vous)`,
    recentTV: 'Fiches récentes sur la TV',
    noRecentTV:
      'Aucune réponse TV récente pour ce compte. Ouvrez un film ou un épisode dans Moonfin ou Jellyfin pour Android TV, puis vérifiez à nouveau.',
    find: 'Trouver un titre',
    search: 'Film ou série',
    searchHelp:
      'Cherche dans les bibliothèques que voit cet utilisateur. Une série liste ses épisodes.',
    searchPlaceholder: 'Un film ou une série',
    searchButton: 'Chercher',
    searching: 'Recherche…',
    noTitles: 'Aucun film ni série trouvé.',
    titlesFound: (term: string) => `Titres trouvés pour «\u202f${term}\u202f»`,
    episodesOf: (name: string) => `Épisodes de ${name}`,
    noEpisodes: 'Aucun épisode.',
    back: 'Retour',
    everywhere: 'Bloqués pour tous les titres',
    everywhereHelp:
      'Aucune version de ces fichiers n’est listée, pour aucun titre. Le blocage d’un seul titre figure sur sa page.',
    noBlocks: 'Aucun fichier n’est bloqué pour tous les titres.',
    backToSearch: 'Versions',
    askAgain: 'Redemander aux addons',
    askedAgain: 'Les addons sont redemandés.',
    askedLately: 'Les addons viennent d’être demandés\u202f: réessayez dans quelques secondes.',
    pending: (count: number) =>
      count === 1 ? '1 addon est encore demandé…' : `${count} addons sont encore demandés…`,
    pendingStopped: (count: number) =>
      count === 1
        ? 'Rien n’a changé depuis une minute, la page ne se met donc plus à jour\u202f: 1 addon est encore demandé.'
        : `Rien n’a changé depuis une minute, la page ne se met donc plus à jour\u202f: ${count} addons sont encore demandés.`,
    checkAgain: 'Vérifier à nouveau',
    order: 'Ordre des versions',
    orderNone: 'L’ordre des addons\u202f: «\u202fTrier les versions par\u202f» n’a aucun critère.',
    orderBy: (criteria: string) => `Trier les versions par\u202f: ${criteria}.`,
    group: (height: number) => `Groupe de qualité\u202f: ${height}p.`,
    keptAll: 'Les règles de masquage cacheraient toutes les versions\u202f: aucune n’est cachée.',
    filtersKeptAll:
      'Les filtres de versions de l’utilisateur cacheraient toutes les versions que laissent les règles de masquage\u202f: ils n’en cachent aucune.',
    closest:
      'Aucune version ne tient dans le groupe de qualité\u202f: les hauteurs les plus proches viennent d’abord.',
    pin: 'Version épinglée',
    noPin:
      'Aucune version n’est épinglée. Une version épinglée vient en premier pour tous les utilisateurs, sur les pages des titres et en lecture, tant qu’un addon la liste\u202f; une version choisie dans le menu des versions est toujours lue.',
    pinnedBy: (name: string) => (name === '' ? 'Épinglée' : `Épinglée par ${name}`),
    pinMissing: 'Aucun addon ne liste ce fichier maintenant\u202f: l’ordre habituel s’applique.',
    unpin: 'Désépingler',
    pinAction: 'Épingler',
    pinned: 'Épinglée',
    pinDone: 'Version épinglée.',
    unpinDone: 'Version désépinglée.',
    sources: 'Flux par source',
    menus: 'Dernières réponses aux applications TV',
    menusHelp:
      'Les cinq dernières fiches de ce compte, de la plus récente à la plus ancienne. Le temps indiqué correspond à la préparation des versions. Si la même TV demande la liste pour la lecture dans les deux minutes, vous pouvez comparer les deux réponses. L’application peut filtrer ces listes.',
    menuPlayback: 'Réponse de lecture',
    menuPending: 'Sources en attente',
    menuIncomplete: 'Échec de la requête à une source',
    menuCounts: (total: number, tracks: number) =>
      `${total} version${total > 1 ? 's' : ''} · ${tracks} avec pistes`,
    menuPrevious: (count: number) => `Liste complète précédente · ${count}`,
    menuRemembered: {
      first: 'Choix mémorisé en tête',
      later: 'Choix mémorisé plus bas',
      missing: 'Choix mémorisé absent',
    },
    tvReport: {
      app: 'Application TV (facultatif)',
      omit: 'Ne pas inclure les observations sur la TV',
      unknown: 'Non vérifié',
      sent: (count: number) =>
        `Dernière liste envoyée par Polyfin à cette application · ${count} version${count > 1 ? 's' : ''}`,
      noResponse:
        'Aucune réponse récente pour cette application et ce titre. Dans Versions, sélectionnez le compte, puis ouvrez la bonne fiche dans Fiches récentes sur la TV.',
      counter: 'Compteur de versions sur la TV',
      visible: 'Versions visibles dans le menu TV',
      remembered: 'Choix mémorisé dans le menu TV',
      play: 'Avec le bouton Lecture sur la TV',
      played: {
        saved: 'La version mémorisée démarre',
        other: 'Une autre version démarre',
        none: 'La lecture ne démarre pas',
      },
    },
    lastLookup: (ms: string) => `Dernière recherche en ${ms} ms`,
    sourceStates: {
      known: 'A répondu',
      stale: 'Expirée, redemandée',
      failed: 'En échec récemment',
      asked: 'En cours de demande',
    },
    embedded: 'Dans la description du titre',
    embeddedSource: (source: string) => `${source}, dans la description du titre`,
    repeatedSource: (name: string, place: number) => `${name} (${place})`,
    noStreams: 'N’a listé aucun flux.',
    silentSources: (count: number, formatted: string) =>
      count === 1 ? '1 source n’a listé aucun flux' : `${formatted} sources n’ont listé aucun flux`,
    silentFailed: (count: number, formatted: string) =>
      count === 1 ? '1 en échec récemment' : `${formatted} en échec récemment`,
    noSources: 'Aucun addon ne liste de flux pour ce titre.',
    steps: {
      offered: (place: number) => `Version ${place}`,
      nothing: 'Rien à lire',
      torrents: 'Torrents désactivés pour cet utilisateur',
      blocked: 'Bloqué',
      duplicate: 'Même fichier listé avant',
      mirror: 'Miroir',
      failed: 'En échec récemment',
      hidden: 'Caché par une règle',
      filtered: 'Caché par un filtre',
      group: 'Au-dessus du groupe de qualité',
    },
    stepHelp: {
      nothing: 'Une page web, une vidéo d’un autre site ou un avis\u202f: rien que Polyfin lise.',
      torrents:
        'Lire les flux torrent est désactivé, ou l’utilisateur ne peut pas lire de flux torrent (Paramètres › Torrents).',
      duplicate: 'Le même nom de fichier et la même taille, listés avant\u202f: une seule version.',
      mirror:
        'Le même fichier d’un autre addon, gardé comme miroir caché\u202f: une lecture reprend dessus quand la source de la version échoue.',
      group:
        'Le groupe de qualité de l’utilisateur écarte les versions plus hautes tant qu’une version y tient.',
    },
    filters: {
      group: (group: string, what: string) => `Caché par le groupe ${group}\u202f: ${what}`,
      user: (what: string) => `Caché par les filtres de cet utilisateur\u202f: ${what}`,
      larger: (gigabytes: string) => `plus de ${gigabytes} Go`,
      codec: (codec: string) => `codec vidéo ${codec}`,
      release: (kind: string) => `sortie de mauvaise qualité, ${kind}`,
      words: (word: string) => `libellé contenant «\u202f${word}\u202f»`,
      language: (languages: string) => `audio seulement en ${languages}, hors des langues gardées`,
    },
    rules: {
      elsewhere: (marker: string) => `Nomme un autre titre (${marker})`,
      larger: (gigabytes: string) => `Masquer les versions de plus de ${gigabytes} Go`,
      codec: (codec: string) => `Masquer ces codecs vidéo\u202f: ${codec}`,
      release: (kind: string) => `Masquer les sorties de mauvaise qualité\u202f: ${kind}`,
      words: (word: string) =>
        `Masquer les versions dont les libellés contiennent «\u202f${word}\u202f»`,
      label: (text: string) =>
        `Règles de libellés\u202f: masquer les versions reconnues par «\u202f${text}\u202f»`,
      other: (rule: string, detail: string) => (detail === '' ? rule : `${rule}\u202f: ${detail}`),
      none: 'Caché par une règle modifiée depuis',
    },
    unstarted:
      'N’a pas démarré récemment\u202f: les lectures qui ne choisissent pas de version la passent',
    labelsAsRead: 'Libellés\u202f:',
    facts: 'Ce que savent les règles\u202f:',
    analyzed: 'Analysée',
    multi: 'MULTI',
    tiers: { disc: 'Copie de disque', bluray: 'Blu-ray', web: 'Web', dvd: 'DVD', tv: 'TV' },
    lossless: 'Sans perte',
    objectAudio: 'Atmos ou DTS:X',
    reliability: {
      neutral: 'Tendance incertaine',
      reliable: 'Source fiable',
      failures: 'Problèmes de lecture fréquents',
      device: 'Erreurs répétées du lecteur',
      slow: 'Démarrage lent',
      bitrate: 'Débit observé inférieur au débit requis',
      observations: (count: number) => `Tentatives ${count}`,
      failed: (count: number) => `Échecs au démarrage ${count}`,
      interrupted: (count: number) => `Interruptions ${count}`,
      stalled: (count: number) => `Analyses bloquées ${count}`,
      mean: (value: string) => `Démarrage moyen ${value} ms`,
      peak: (value: string) => `Débit de pointe ${value} Mbit/s`,
    },
    perMinute: (megabytes: number) => `${megabytes} Mo/min`,
    labelRules: (rules: string[], score: number) =>
      `Règles de libellés reconnues\u202f: ${rules.map((rule) => `«\u202f${rule}\u202f»`).join(', ')}\u202f; score ${score > 0 ? '+' : ''}${score}`,
    block: 'Bloquer',
    blockTitle: 'Bloquer ce fichier',
    blockScope: 'Le bloquer pour',
    scopeTitle: 'Ce titre',
    scopeEverywhere: 'Tous les titres',
    scopeHelp:
      'Tous les titres bloque ce nom de fichier et cette taille partout où un addon les liste. Aucune version d’un fichier bloqué n’est listée ni lue\u202f; les règles de masquage ne cachent jamais toutes les versions, un blocage si.',
    reason: 'Raison',
    reasonHelp: (max: number) =>
      `Pourquoi, pour l’administrateur suivant. ${max} caractères au plus.`,
    blocked: 'Bloqué',
    blockedBy: (name: string, reason: string) =>
      [name === '' ? 'Bloqué' : `Bloqué par ${name}`, reason].filter(Boolean).join('\u202f: '),
    blockedEverywhere: 'Pour tous les titres',
    unblock: 'Débloquer',
    blockDone: 'Fichier bloqué.',
    unblockDone: 'Fichier débloqué.',
    titleBlocks: 'Bloqués pour ce titre',
    noTitleBlocks: 'Aucun fichier n’est bloqué pour ce titre.',
    analyze: 'Analyser maintenant',
    analyzeDone: 'Version analysée.',
    analysisFailed: (why: string) => `Elle n’a pas pu être analysée\u202f: ${why}`,
    thumbnails: 'Vignettes',
    thumbnailStates: {
      none: 'Aucune pour l’instant',
      waiting: 'En attente',
      working: 'En cours de création',
      made: (count: number) => `${count} ${count > 1 ? 'créées' : 'créée'}`,
      failed: 'Échec, nouvel essai à la prochaine lecture',
    },
    thumbnailsCannot: {
      no_index: 'Impossible à créer\u202f: le fichier n’a pas d’index',
      unreadable: 'Impossible à créer\u202f: le fichier ne peut pas être lu',
      no_video: 'Impossible à créer\u202f: aucune vidéo',
    },
    makeAgain: 'Refaire',
    makeAgainDone: 'Ses vignettes vont être refaites.',
    decisions: 'Dernières lectures',
    decisionsHelp:
      'Ce qu’ont essayé les dernières lectures de ce titre, pour tout utilisateur. Gardées jusqu’au redémarrage.',
    noDecisions: 'Aucune lecture depuis le démarrage du serveur.',
    decisionBy: (user: string, device: string, app: string) =>
      [user, device, app].filter(Boolean).join(' · '),
    picked: 'Choisie dans le menu des versions',
    noneChosen: 'Aucune version lue',
    deliveries: {
      directPlay: 'lecture directe',
      directStream: 'flux direct',
      converted: 'convertie',
    },
    outcomes: {
      plays: 'se lit',
      unreadable: 'n’a pas pu être lue',
      unstarted: 'le torrent n’a pas démarré',
      torrentCap: 'autant de torrents tournaient que permis',
      conversionCap: 'autant de conversions tournaient que permis',
      unplayable: 'demande une conversion que l’utilisateur n’a pas, ou dépasse ses limites',
      notAnalyzed: 'pas analysée avant, donc pas essayée',
      passed: 'encore en lecture quand la lecture a continué',
    },
    entries: 'Entrées du fournisseur',
    entriesHelp:
      'Les entrées du fournisseur IPTV qui partagent l’identifiant TMDB de ce titre, ses versions d’abord. L’identifiant TMDB d’un fournisseur peut être faux\u202f: une entrée tenue à part devient un titre à part entière, et ce que les utilisateurs ont fait du groupe reste au groupe. Quand la première entrée est tenue à part, elle garde ce titre et ce que les utilisateurs en ont fait, et les autres deviennent un nouveau titre.',
    firstEntry: 'Première entrée',
    keptApart: 'Tenue à part',
    notListed: 'Plus listée',
    keepApart: 'Tenir à part',
    groupAgain: 'Regrouper',
    keepApartTitle: (name: string) => `Tenir «\u202f${name}\u202f» à part\u202f?`,
    keepApartOther:
      'Cette entrée devient un titre à part entière, avec ses propres identifiants. Ce que les utilisateurs ont fait du groupe reste au groupe.',
    keepApartFirst:
      'C’est la première entrée\u202f: elle garde ce titre, ses identifiants et ce que les utilisateurs en ont fait. Les autres entrées deviennent un nouveau titre, auquel passe ce que leurs utilisateurs en ont fait.',
    keptApartDone: 'L’entrée est tenue à part.',
    groupedAgainDone: 'L’entrée est regroupée.',
    notFound: 'Ce titre est introuvable pour cet utilisateur.',
  },
}

export default versions
