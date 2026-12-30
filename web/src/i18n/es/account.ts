import type en from '../en/account'

const account: typeof en = {
  account: {
    catalog: {
      title: 'Disponibilidad del catálogo',
      help: 'Consulta los archivos y complementos disponibles para tu perfil. En las series, Polyfin comprueba hasta tres episodios estrenados. Abre una temporada para ver el resto.',
      source: 'Buscar o elegir una biblioteca',
      browse: 'Explorar biblioteca',
      back: 'Volver a los resultados',
      specials: 'Especiales',
      only: 'Mostrar solo los títulos disponibles en esta página',
      noneAvailable:
        'No hay disponibilidad confirmada en esta página. Desactiva el filtro para ver todos los resultados.',
      empty: 'No se encontraron títulos en esta página.',
      sourcesUnavailable:
        'Una fuente no pudo proporcionar sus títulos. Si la página sigue vacía, pulsa Actualizar para volver a intentarlo.',
      partialResults:
        'Pueden faltar títulos porque una fuente no respondió. Pulsa Actualizar para volver a intentarlo.',
      alternative: 'Otra ficha del catálogo',
      page: 'Página',
      evidence:
        'Que una versión figure en la lista no garantiza su reproducción. El análisis confirma que el servidor leyó el archivo. La reproducción reciente solo usa el progreso de tu perfil si el historial está activado.',
      available: 'Disponible',
      unknown: 'Sin verificar',
      missing: 'Sin versión compatible',
      upcoming: 'Próximamente',
      limited:
        'Se han aplazado algunas comprobaciones para respetar el límite de solicitudes de una fuente. Pulsa Actualizar en unos segundos para volver a intentarlo.',
      incomplete: 'Algunas fuentes aún no han confirmado sus versiones.',
      numbering: 'El año o la numeración no coinciden. Comprueba el título antes de reproducirlo.',
      versions: 'Versiones',
      local: 'Archivo local',
      remote: 'Transmisión',
      listed: 'Anunciada',
      analyzed: 'Analizada',
      played: 'Reproducida hace poco',
      checked: 'Última comprobación',
      episodes: 'Ver episodios',
    },
    requests: {
      search: 'Buscar en el catálogo',
      searchHelp:
        'Elige un título para seguir su disponibilidad. Para otros títulos o requisitos puedes enviar una solicitud manual.',
      noMatches: 'Sin resultados. Puedes introducir tu solicitud manualmente.',
      manual: 'Introducir manualmente',
      changeTitle: 'Cambiar título',
      audioLanguage: 'Idioma del audio',
      subtitleLanguage: 'Idioma de los subtítulos',
      originalAudio: 'Audio original',
      audioIn: (name: string) => `Audio en ${name}`,
      subtitlesIn: (name: string) => `Subtítulos en ${name}`,
      quality: 'Resolución mínima',
      any: 'Sin preferencia',
      hdr: 'Exigir HDR',
      season: 'Temporada',
      firstEpisode: 'Primer episodio',
      lastEpisode: 'Último episodio',
      rangeHelp:
        'Para un solo episodio, escribe su número dos veces. Hasta 32 episodios consecutivos por solicitud.',
      checkHelp:
        'Polyfin comprueba tus archivos y extensiones. Si ya hay una versión que cumple los requisitos, la solicitud se cierra de inmediato. En caso contrario, permanece abierta.',
      checkSubmit: 'Comprobar y enviar',
      alreadyAvailable: 'Ya disponible en tus fuentes',
      available: 'Versión compatible encontrada',
      missing: 'Ninguna versión cumple los requisitos',
      unknown: 'Comprobación incompleta',
      waitingEpisodes: 'Episodios pendientes',
      title: 'Mis solicitudes',
      help: 'Pide una película o una serie. Solo tú y los administradores podéis ver la solicitud y la respuesta.',
      newRequest: 'Solicitar un título',
      fromWaiting: 'Elegir un título en espera',
      noWaiting: 'No hay títulos en espera en tu lista.',
      kind: 'Tipo',
      movie: 'Película',
      series: 'Serie',
      name: 'Título',
      year: 'Año',
      details: 'Detalles',
      detailsHelp: 'Opcional. Indica episodios, idioma del audio, subtítulos o calidad.',
      send: 'Enviar solicitud',
      sent: 'Solicitud enviada',
      filter: 'Estado de la solicitud',
      open: 'Abiertas',
      closed: 'Cerradas',
      refresh: 'Actualizar',
      noOpen: 'No hay solicitudes abiertas.',
      noClosed: 'No hay solicitudes cerradas.',
      previous: 'Anterior',
      next: 'Siguiente',
      pending: 'Pendiente',
      approved: 'Aprobada',
      fulfilled: 'Disponible',
      declined: 'Rechazada',
      cancelled: 'Cancelada',
      review: 'Revisar',
      withdraw: 'Retirar',
      reply: 'Respuesta del administrador',
      approve: 'Aprobar',
      fulfil: 'Marcar como disponible',
      decline: 'Rechazar',
      confirmWithdraw: 'Confirmar retirada',
      adminHelp:
        'Revisa las solicitudes de todas las cuentas. La aprobación registra tu decisión. Marca el título como disponible cuando quien lo pidió pueda verlo.',
      queue: 'Solicitudes de contenido',
      auto: 'Aprobación automática',
      autoHelp:
        'Aprueba automáticamente las nuevas solicitudes de los grupos seleccionados. Las existentes conservan su estado.',
    },
    family: {
      title: '¿Qué vemos juntos?',
      help: 'Crea un grupo de hasta seis personas o usa un código para unirte. Durante dos horas, Polyfin combina vuestros gustos y sugiere títulos que todos podéis ver y nadie ha visto. Tu nombre, perfil e historial son privados.',
      create: 'Crear grupo',
      code: 'Código de invitación',
      join: 'Unirse',
      copied: 'Código copiado',
      copyHelp: 'Selecciona el código y cópialo manualmente.',
      members: 'Participantes',
      expires: 'Caduca',
      end: 'Cerrar para todos',
      leave: 'Salir',
      copy: 'Copiar',
      waiting:
        'Comparte el código con quien quieras. Las sugerencias aparecen cuando haya dos personas.',
      show: 'Ver sugerencias',
      empty:
        'Aún no hay sugerencias comunes. Abre una biblioteca compartida o prueba con otro grupo.',
    },
    title: 'Mi cuenta',
    signedInAs: 'Sesión iniciada como ',
    roles: { administrator: 'Administrador', member: 'Miembro' },
    exportData: 'Exportar mis datos',
    sectionsLabel: 'Secciones de la cuenta',
    /** The link to Content › Sources, for an administrator told to change something there. */
    openSources: 'Abrir Fuentes',
    /** The words above each group of sections, in the list of sections. */
    groups: {
      account: 'Cuenta',
      watching: 'Lo que veo',
      languageSound: 'Idiomas y sonido',
      services: 'Servicios',
      import: 'Importar',
    },
    sections: {
      statistics: 'Estadísticas',
      tracking: 'Seguimiento',
      resume: 'Seguir viendo',
      nextUp: 'A continuación',
      hidden: 'Títulos ocultos',
      homeRows: 'Filas de inicio',
      trackChoices: 'Pistas y versiones',
      taste: 'Perfil de gustos',
      metadataLanguage: 'Idioma de los metadatos',
      webTheme: 'Tema del reproductor web',
      appearance: 'Apariencia',
      languages: 'Idiomas',
      moonfin: 'Moonfin',
      browserScript: 'Script del navegador',
      sound: 'Sonido',
      sharedLinks: 'Enlaces compartidos',
      iptvLinks: 'Aplicaciones IPTV',
      stremioLinks: 'Aplicaciones Stremio',
      musicApps: 'Aplicaciones de música',
      reminders: 'Recordatorios',
      liveTv: 'Televisión en vivo',
      prerolls: 'Pre-rolls',
      import: 'Importar desde otro servidor',
      appImport: 'Importar desde una aplicación',
      playlists: 'Playlists',
      notifications: 'Notificaciones',
      devices: 'Dispositivos',
      password: 'Contraseña',
      twoStep: 'Inicio de sesión en dos pasos',
      provider: 'Proveedor de identidad',
    },
    metadataLanguage: {
      help: 'El idioma de los nombres, las sinopsis y las imágenes de los títulos en sus aplicaciones, cuando alguna de las extensiones del servidor los describe en ese idioma; los títulos que ninguna extensión describe en él conservan la descripción del servidor. Los géneros, las clasificaciones y las personas son iguales para todos. Los nombres que crea el propio Polyfin, como las temporadas, lo siguen cuando Polyfin lo habla: inglés, francés, alemán, español, italiano o portugués.',
      label: 'Idioma de los metadatos',
      server: 'El del servidor',
      noLanguage:
        'Ninguna extensión del servidor tiene idioma todavía, así que los títulos se describen en el del servidor. Un administrador asigna un idioma a las extensiones en Contenido › Fuentes.',
      /** The same, to an administrator, who gives addons a language themselves. */
      noLanguageAdministrator:
        'Ninguna extensión del servidor tiene idioma todavía, así que los títulos se describen en el del servidor. Asigne un idioma a una en su página, en Contenido › Fuentes.',
      saved: 'Idioma de los metadatos guardado.',
    },
    webTheme: {
      help: 'El aspecto del reproductor web en cada navegador en el que inicie sesión. El aspecto propio de jellyfin-web es más ligero, para televisores y teléfonos antiguos; los navegadores demasiado antiguos para LumaaGlaass lo reciben por sí mismos. Un navegador muestra un cambio cuando se vuelve a abrir en él el reproductor web, o en cuanto inicia sesión en él.',
      label: 'Tema del reproductor web',
      server: (theme: string) => `El del servidor (${theme})`,
      choices: {
        lumaaglaass: 'LumaaGlaass',
        none: 'Aspecto propio de jellyfin-web',
        custom: 'Personalizado',
      },
      saved: 'Tema del reproductor web guardado.',
    },
    moonfin: {
      sectionHelp:
        'Las aplicaciones de Moonfin encuentran el compañero de Polyfin: sus ajustes sincronizados entre sus dispositivos, las valoraciones de MDBList y los extras de TMDB. Las demás aplicaciones no notan ningún cambio.',
      label: 'Compañero de Moonfin',
      help: 'Desactivado, las aplicaciones de Moonfin funcionan como con cualquier servidor: sus ajustes se quedan en cada dispositivo.',
      server: (state: string) => `Valor del servidor (${state})`,
      saved: 'Compañero de Moonfin guardado.',
      sync: 'Ajustes sincronizados',
      notSynced: 'Aún sin sincronizar',
      settings: (count: number) => (count === 1 ? '1 ajuste' : `${count} ajustes`),
      settingsIn: (count: string, profiles: string) => `${count} en ${profiles}`,
      lastSaved: (when: string) => `Guardados ${when}`,
      lastSavedBy: (when: string, app: string) => `Guardados ${when} por ${app}`,
      profiles: { global: 'Global', tv: 'TV', desktop: 'Escritorio', mobile: 'Móvil' },
      reset: 'Restablecer mis ajustes sincronizados',
      resetTitle: '¿Restablecer sus ajustes sincronizados?',
      resetConfirm:
        'Polyfin olvida los ajustes que las aplicaciones de Moonfin sincronizaron para usted. Sus dispositivos vuelven a partir de los valores predeterminados del servidor.',
      resetUser: 'Restablecer',
      resetDone: 'Ajustes sincronizados restablecidos.',
      pin: {
        title: 'PIN de inicio de sesión',
        none: 'Ninguno. Un PIN definido en una aplicación de Moonfin llega aquí la próxima vez que se escribe.',
        ownSet:
          'Las aplicaciones de Moonfin lo piden antes de abrir su perfil, en cada dispositivo.',
        userSet:
          'Las aplicaciones de Moonfin lo piden antes de abrir este perfil, en cada dispositivo.',
        waiting: (time: string) =>
          `Demasiados intentos erróneos: ninguno se comprueba antes de las ${time}.`,
        wrong: (count: number) =>
          count === 1
            ? '1 intento erróneo desde el último PIN correcto.'
            : `${count} intentos erróneos desde el último PIN correcto.`,
        add: 'Definir un PIN',
        change: 'Cambiar el PIN',
        remove: 'Quitar el PIN',
        addTitle: 'Definir un PIN de inicio de sesión',
        changeTitle: 'Cambiar el PIN de inicio de sesión',
        ownText:
          'Las aplicaciones de Moonfin lo piden en su selector de usuario antes de abrir su perfil, en cada dispositivo. Las demás aplicaciones y el inicio de sesión de Polyfin nunca lo piden.',
        userText: (name: string) =>
          `Las aplicaciones de Moonfin lo piden en su selector de usuario antes de abrir el perfil de ${name}. Un PIN nuevo reemplaza al anterior sin pedirlo, que es como se restablece un PIN olvidado, y pone fin a cualquier espera tras intentos erróneos.`,
        current: 'PIN actual',
        forgot: '¿Lo olvidó? Un administrador puede definir uno nuevo.',
        new: 'PIN nuevo',
        digits: 'Cuatro dígitos.',
        save: 'Guardar el PIN',
        removeTitle: '¿Quitar su PIN de inicio de sesión?',
        removeText: 'Las aplicaciones de Moonfin abren entonces su perfil sin pedir un PIN.',
        userRemoveTitle: (name: string) => `¿Quitar el PIN de inicio de sesión de ${name}?`,
        userRemoveText: 'Las aplicaciones de Moonfin abren entonces su perfil sin pedir un PIN.',
        saved: 'PIN guardado.',
        removed: 'PIN quitado.',
      },
    },
    browserScript: {
      sectionHelp:
        'Un botón de Polyfin en las páginas de títulos de IMDb, TMDB, Trakt, Letterboxd y TheTVDB. Encuentra el título en este servidor, lo reproduce en uno de sus dispositivos, lo prepara o lo añade a sus favoritos, a «Para ver» o a sus listas de reproducción. Solo se comunica con este servidor.',
      managers:
        'Funciona en un gestor de scripts de usuario, que se instala una vez en cada navegador:',
      browsers: {
        chromium: {
          name: 'Chrome, Edge y Brave',
          how: 'Violentmonkey. Después, en la página de extensiones del navegador, abra los detalles del gestor y active la opción que permite los scripts de usuario. Tampermonkey ejecuta el script dentro de la página, donde queda desactivado.',
        },
        firefox: {
          name: 'Firefox',
          how: 'Violentmonkey. Tampermonkey ejecuta el script dentro de la página, donde queda desactivado.',
        },
        safari: {
          name: 'Safari en Mac, iPhone y iPad',
          how: 'La aplicación Userscripts, de la App Store. Actívela en las extensiones de Safari y permítala en los cinco sitios y, para instalar el script, en la dirección de este servidor. Con un servidor en http://, no actualiza el script: vuelva a instalarlo después de actualizar Polyfin, o use HTTPS con un certificado en el que confíen sus dispositivos.',
        },
      },
      install: 'Instalar el script del navegador',
      installHelp:
        'Su gestor muestra el script y le pide que lo confirme. Después lo mantiene al día con este servidor; en Safari, solo por HTTPS.',
      signIn:
        'Después abra la página de un título en uno de los cinco sitios e inicie sesión desde el botón de Polyfin con Quick Connect: su contraseña nunca se escribe allí.',
      docs: 'Cómo funciona',
    },
    audioRegion: {
      help: 'El doblaje que prefiere cuando un idioma se dobla aparte para una región: el francés de Francia o de Quebec, el español de España o de Latinoamérica, el portugués de Brasil o de Portugal. Se aplica al idioma de audio que eligió en sus aplicaciones, o si no al del servidor, cuando es el idioma de la región, y lo elige cuando no hay ninguno. En ese idioma, las pistas de audio de la región se reproducen primero, y sus versiones van primero cuando el servidor ordena las versiones por idioma.',
      label: 'Región de audio',
      none: 'Ninguna',
      saved: 'Región de audio guardada.',
      regions: {
        'fr-FR': 'Francés (Francia)',
        'fr-CA': 'Francés (Quebec)',
        'es-ES': 'Español (España)',
        'es-419': 'Español (Latinoamérica)',
        'pt-BR': 'Portugués (Brasil)',
        'pt-PT': 'Portugués (Portugal)',
      },
    },
    interfaceSize: {
      help: 'El tamaño de los textos y controles de esta aplicación de administración en cada navegador en el que inicie sesión. Compacto muestra más de una página en un ordenador; Grande se lee mejor en un televisor, una tableta o desde lejos. Un teléfono muestra ambos igual. Sin sesión, un navegador conserva el último tamaño que mostró.',
      label: 'Tamaño de la interfaz',
      compact: 'Compacto',
      large: 'Grande',
      saved: 'Tamaño de la interfaz guardado.',
    },
    sound: {
      help: 'Dos formas de que sus vídeos suenen más fuerte y más parejos de lo que los reproducen sus aplicaciones, cada una con su coste. Se aplican desde su próxima reproducción.',
      boostVolume: 'Subir el volumen en el reproductor web',
      boostVolumeHelp:
        'Hace que los vídeos suenen más fuerte en el reproductor web, en un navegador y en las aplicaciones de Jellyfin para Android e iOS: unos 8 dB en los pasajes tranquilos y 5 dB en los fuertes, con un compresor que contiene los picos, y el volumen del reproductor sigue funcionando. El trabajo lo hace su navegador, pero para que llegue a las emisiones de las extensiones, el servidor envía él mismo esas emisiones a su reproductor web en lugar de mandarlo a su fuente, lo que consume ancho de banda del servidor. No llega a los reproductores propios de las aplicaciones, ni a las emisiones que un iPhone o un iPad reproduce como HLS. El menú de ajustes del reproductor también lo activa y lo desactiva.',
      convertSound: 'Convertir el sonido para igualarlo',
      convertSoundHelp:
        'El servidor convierte el audio de sus vídeos y canales y lo iguala a -16 LUFS, con la imagen copiada, para que todas las aplicaciones lo reproduzcan más fuerte y parejo. El coste: nada se reproduce directamente, cada reproducción usa un poco del procesador del servidor, y el sonido envolvente llega a un receptor convertido en lugar de como la pista original.',
      saved: 'Sonido guardado.',
      group: 'Su grupo los define: un administrador los cambia en la página del grupo.',
    },
    prerolls: {
      help: 'Los vídeos cortos que el servidor reproduce antes de las películas y los episodios, en las aplicaciones Jellyfin que los piden.',
      play: 'Reproducir los pre-rolls',
      playHelp: 'Si está desactivado, tus películas y episodios empiezan enseguida.',
      on: 'Los pre-rolls se reproducen antes de tus películas y episodios.',
      off: 'Tus películas y episodios empiezan enseguida.',
    },
    onNow: {
      help: 'Lo que muestra la fila «Transmitiendo ahora», en la pantalla de inicio y la página de Televisión en vivo del reproductor web y de las aplicaciones de Jellyfin. Sus canales favoritos van primero.',
      favoritesOnly: 'Solo canales favoritos',
      favoritesOnlyHelp:
        '«Transmitiendo ahora» muestra solo sus canales favoritos. Cuando ninguno de ellos emite nada, muestra todos los canales.',
      on: '«Transmitiendo ahora» muestra ahora solo sus canales favoritos.',
      off: '«Transmitiendo ahora» muestra todos los canales, sus favoritos primero.',
    },
    taste: {
      help: 'Lo que Polyfin ha aprendido de sus gustos a partir de las películas y series que terminó, volvió a ver, dejó pronto, le gustaron, no le gustaron, marcó como favoritas y ocultó, contando más las más recientes. Cuando lo conoce lo suficiente, ordena Recomendados para usted, los títulos similares y las sugerencias. Se queda en el servidor: solo usted lo ve.',
      notBuilt: 'Aún no creado',
      notBuiltHelp: 'Polyfin crea su perfil en segundo plano, cada hora.',
      certainty: 'Cuánto lo conoce',
      builtFrom: (titles: number) =>
        `Creado a partir de ${titles === 1 ? '1 título' : `${titles} títulos`},`,
      home: 'Selección para usted',
      homeHelp:
        'Los favoritos y los títulos mejor valorados aparecen primero. Marque «No me gusta» para retirar una sugerencia. Cuando su perfil esté listo, tendrán prioridad los géneros que suele ver a esta hora.',
      atThisHour: (genres: string) => 'Ahora se da prioridad a ' + genres,
      belowGate:
        'Termine de ver algunos títulos más o márquelos con «Me gusta» para personalizar las sugerencias. Sus favoritos y valoraciones ya influyen en la selección.',
      facets: {
        genre: 'Géneros',
        director: 'Dirección',
        cast: 'Reparto',
        decade: 'Décadas',
        language: 'Idiomas',
      },
      liked: 'Le gusta',
      disliked: 'Le gusta menos',
      vetoed: 'excluido de Recomendados',
      taglines: 'Decirme por qué un título es para mí',
      taglinesHelp:
        'La página de un título empieza por «87 % para usted · porque le gusta …», cuando su perfil lo conoce lo suficiente.',
      taglinesOn: 'Los títulos ahora dicen por qué son para usted.',
      taglinesOff: 'Los títulos ya no dicen por qué son para usted.',
    },
    homeRows: {
      help: 'Las filas que el administrador añade para usted a la página de inicio del reproductor web. Desactive una para quitarla de su página de inicio, y de sus bibliotecas en otras aplicaciones cuando también sea una allí. Las secciones propias del reproductor web siguen en sus Ajustes › Inicio.',
      empty: 'Ninguna fila de inicio',
      emptyHelp:
        'El administrador no ha añadido ninguna fila para usted a la página de inicio del reproductor web.',
      watchlistKind: 'Su lista Para ver',
      playlistsKind: 'Una fila por cada lista que marcó con ♥',
      on: (name: string) => `${name} vuelve a estar en su página de inicio.`,
      off: (name: string) => `${name} se ha quitado de su página de inicio.`,
    },
    trackChoices: {
      versions: 'Recordar la última versión elegida',
      versionsHelp:
        'Cuando eliges y reproduces una versión de una película o un episodio, aparece primero en todos tus dispositivos mientras esté disponible. La versión fijada por el administrador tiene prioridad.',
      seriesGroups: 'Preferir el mismo grupo de publicación en otros episodios',
      seriesGroupsHelp:
        'En los episodios sin una elección guardada, mostrar primero una versión del grupo que más eliges para esta serie. Su nombre debe aparecer en los nombres de archivo de al menos dos episodios que hayas elegido y visto.',
      forgetGroups: '¿Olvidar tus grupos de publicación preferidos?',
      forgetGroupsHelp:
        'Se borran las preferencias de grupo de todas las series. Se conservan las versiones elegidas para cada película y episodio.',
      forgetVersions: '¿Olvidar las versiones elegidas?',
      forgetVersionsHelp:
        'Al desactivar esta opción se borran todas las versiones guardadas y las preferencias de grupo. Se conservan tus pistas de audio y subtítulos.',
      help: 'Cuando eliges otra pista de audio u otros subtítulos distintos de los que una serie o una película reproduce de forma predeterminada, sus siguientes reproducciones mantienen ese idioma, en cada episodio y en cualquier versión, en todas las aplicaciones. Esto sigue «Establecer pista de audio basándose en el elemento anterior» y «Seleccionar la pista de subtítulos basado en el anterior ítem» en los ajustes de reproducción del reproductor web, activados salvo que los hayas desactivado.',
      none: 'No se guarda ninguna elección de pistas.',
      kept: (count: number) =>
        count === 1
          ? 'Se guardan elecciones de pistas para 1 serie o película.'
          : `Se guardan elecciones de pistas para ${count} series y películas.`,
      forget: 'Olvidar mis elecciones de pistas',
      title: '¿Olvidar tus elecciones de pistas?',
      confirmHelp:
        'Cada serie y película vuelve a reproducir las pistas que eligen tus preferencias de idioma.',
      confirm: 'Olvidar',
      forgetting: 'Olvidando…',
      done: 'Se han olvidado tus elecciones de pistas.',
    },
    watching: {
      resumeHelp:
        'Los títulos en curso de su lista «Seguir viendo», para las aplicaciones que no permiten quitar uno. «Eliminar» quita un título sin cambiar si está reproducido o no. Una importación desde un servicio de seguimiento o una aplicación solo lo recupera con un punto de reanudación más reciente.',
      hiddenHelp:
        'Los títulos que ha ocultado de sus bibliotecas, filas de inicio, búsquedas y títulos similares. Siguen abriéndose desde un enlace. En el reproductor web, el menú ⋮ de un título lo oculta.',
      remove: 'Eliminar',
      removeLabel: (name: string) => `Eliminar ${name} de «Seguir viendo»`,
      removed: (name: string) => `${name} se ha eliminado de «Seguir viendo».`,
      resumeEmpty: 'Nada en curso',
      resumeEmptyHelp:
        'Las películas y los episodios que empiece se muestran aquí hasta que los termine.',
      progress: (position: string, runtime: string) => `${position} de ${runtime}`,
      showAgain: 'Volver a mostrar',
      showLabel: (name: string) => `Volver a mostrar ${name}`,
      shown: (name: string) => `${name} vuelve a estar en sus listas.`,
      hiddenEmpty: 'Ningún título oculto',
      hiddenEmptyHelp: 'Oculte un título desde su menú ⋮ en el reproductor web.',
      hiddenOn: 'Oculto',
      nextUpHelp:
        'El siguiente episodio de cada serie que está viendo, como sus aplicaciones muestran «A continuación». «Eliminar» quita una serie de «A continuación» sin cambiar lo que ha visto, hasta que reproduzca uno de sus episodios o salga uno nuevo; su página sigue abriéndose en su siguiente episodio. En el reproductor web, el menú ⋮ de una tarjeta de «A continuación» hace lo mismo.',
      nextUpRemoveLabel: (name: string) => `Eliminar ${name} de «A continuación»`,
      nextUpRemoved: (name: string) => `${name} se ha eliminado de «A continuación».`,
      nextUpEmpty: 'Nada a continuación',
      nextUpEmptyHelp: 'Las series que está viendo se muestran aquí con su siguiente episodio.',
      nextUpMore: (count: number) =>
        count === 1
          ? 'Y 1 episodio más, en sus aplicaciones.'
          : `Y ${count} episodios más, en sus aplicaciones.`,
      nextUpRemovedList: 'Series eliminadas de «A continuación»',
      nextUpRemovedOn: 'Eliminada',
      nextUpDroppedList: 'Abandonadas en un servicio de seguimiento',
      nextUpDroppedHelp:
        'Vuelven a «A continuación», «Próximamente» y «Seguir viendo» en cuanto el servicio deje de marcarlas como abandonadas o reproduzcas uno de sus episodios.',
      nextUpDroppedOn: (service: string) => `Abandonada en ${service}`,
      nextUpShowLabel: (name: string) => `Volver a mostrar ${name} en «A continuación»`,
      nextUpShown: (name: string) => `${name} vuelve a estar en «A continuación».`,
      watchingApps: 'Combinar «Seguir viendo» y «A continuación» en todas las aplicaciones',
      watchingAppsHelp:
        'Mantén «Seguir viendo» en el inicio. La fila muestra primero lo que viste más recientemente. Para el siguiente episodio cuenta la fecha en que viste el anterior. Algunas aplicaciones pueden seguir mostrando el título «A continuación» sin contenido.',
      appsDefault: (state: string) => `Ajuste del servidor (${state})`,
      appsSaved: 'Preferencia guardada. Actualiza el inicio de tus aplicaciones.',
      combineContinueWatching: 'Combinar las dos filas solo en el reproductor web',
      combineHelp:
        'Mantén ambas secciones activas en Ajustes › Inicio del reproductor web. Las demás aplicaciones reciben las listas por separado. La fila combinada muestra primero lo que viste más recientemente.',
      combineOn:
        'Las dos listas se mostrarán en una fila cuando vuelvas al inicio del reproductor web.',
      combineOff: 'Las dos listas volverán a mostrarse por separado.',
      withResume: 'Eliminar de «Seguir viendo» también quita la serie de «A continuación»',
      withResumeHelp:
        'Quitar un episodio de «Seguir viendo» quita entonces también su serie de «A continuación», de la misma manera, hasta que reproduzca uno de sus episodios o salga uno nuevo.',
      withResumeOn: 'Eliminar de «Seguir viendo» ahora también quita la serie de «A continuación».',
      withResumeOff: 'Eliminar de «Seguir viendo» ya no quita la serie de «A continuación».',
      kinds: {
        movie: 'Película',
        series: 'Serie',
        episode: 'Episodio',
        video: 'Vídeo casero',
        replay: 'Replay',
      } as Record<string, string>,
    },
    reminders: {
      help: 'Los programas de Televisión en vivo de los que pidió un recordatorio desde su página en el reproductor web. Cada recordatorio llega a sus destinos que eligieron «Inicio de un programa», con la antelación configurada en Notificaciones.',
      empty: 'Ningún recordatorio',
      emptyHelp:
        'En la página de un próximo programa en el reproductor web, «Recordármelo» crea uno.',
      everyAiring: (time: string) => `Cada emisión hacia las ${time}`,
      next: 'Próxima ',
      noAiring: 'Ninguna emisión en la guía',
      delete: 'Borrar',
      deleteLabel: (name: string) => `Borrar el recordatorio de ${name}`,
      deleted: (name: string) => `Se ha borrado el recordatorio de ${name}.`,
      settingsTitle: 'Recordatorios',
      before: 'Recordarme con antelación de',
      beforeHelp: 'Cuánto tiempo antes del inicio de un programa llega su recordatorio.',
      minutes: (minutes: number) =>
        minutes === 1 ? '1 minuto' : minutes === 60 ? '1 hora' : `${minutes} minutos`,
      onApps: 'Mostrar también los recordatorios en mis aplicaciones',
      onAppsHelp:
        'Cada recordatorio también se muestra en sus aplicaciones de Jellyfin que aceptan mensajes, como el reproductor web mientras está abierto, igual que «Enviar un mensaje».',
      noTarget:
        'Ninguno de sus destinos eligió «Inicio de un programa» y sus aplicaciones están desactivadas: sus recordatorios no le llegarían a ningún sitio.',
      saved: 'Configuración de recordatorios guardada.',
    },
    importEvery: (minutes: number) =>
      minutes < 60
        ? `cada ${minutes} minutos`
        : minutes === 60
          ? 'cada hora'
          : `cada ${minutes / 60} horas`,
    serverImport: {
      description:
        'Traiga sus películas y episodios vistos, puntos de reanudación y favoritos desde un servidor Jellyfin, Emby o Plex que usaba antes, o sus películas desde su exportación de Letterboxd. Se añaden solo a su cuenta, y solo completan lo que Polyfin ya tiene. No se escribe nada en el otro servidor.',
      serverKind: 'Servidor',
      address: 'Dirección del servidor',
      addressHelp:
        'La dirección con la que se abre el servidor en un navegador, por ejemplo https://jellyfin.example.com: una dirección pública, o de la red local cuando importa un administrador.',
      privateNetwork:
        'Este servidor está en una dirección de red local. Solo los administradores pueden importar desde este tipo de servidor: pida a uno de ellos que inicie la importación.',
      name: 'Su nombre de usuario en ese servidor',
      password: 'Su contraseña en ese servidor',
      passwordHelp:
        'Se usa solo para esta importación y nunca se guarda. Polyfin inicia sesión con su cuenta, como hacen las aplicaciones del servidor, y después cierra sesión. Déjela vacía si su cuenta no tiene contraseña.',
      start: 'Importar mi historial de reproducción',
      starting: 'Iniciando…',
      started: 'La importación ha comenzado. Puede salir de esta página: continuará.',
      lastTitle: 'Su última importación',
      from: (server: string) => `Desde ${server}`,
    },
    plexImport: {
      help: 'Inicie sesión en Plex en la página de Plex y elija después el servidor. Polyfin lee allí, en su nombre, las películas y episodios que reprodujo, marcó como vistos o sincronizó, sus puntos de reanudación y sus valoraciones, y su Watchlist de Plex. Polyfin nunca ve su contraseña de Plex: lo que Plex le da se usa solo para esta importación y después se cierra su sesión.',
      signIn: 'Iniciar sesión con Plex',
      signingIn: 'Consultando a Plex…',
      approve:
        'Inicie sesión en Plex en su página, que se abre en una pestaña nueva, y vuelva después aquí.',
      open: 'Abrir la página de inicio de sesión de Plex',
      waiting: 'Esperando a que inicie sesión en Plex…',
      signedInAs: (name: string) => `Sesión iniciada en Plex como ${name}.`,
      profile: 'Perfil de Plex Home',
      profileHelp:
        'El perfil cuyos datos de visualización se importan. Un perfil administrado no tiene inicio de sesión propio: elíjalo aquí.',
      managed: (name: string) => `${name} (administrado)`,
      pin: 'PIN del perfil',
      pinHelp: 'El PIN que este perfil pide en Plex.',
      useProfile: 'Usar este perfil',
      switching: 'Cambiando…',
      server: 'Servidor',
      serverHelp:
        'Los servidores Plex a los que accede este perfil. Polyfin llega al elegido por las direcciones que Plex da para él: las públicas, y las de la red local cuando importa un administrador.',
      privateNetwork:
        'Este servidor no respondió en ninguna dirección pública, y sus otras direcciones están en una red local. Solo los administradores pueden importar desde este tipo de servidor: pida a uno de ellos que inicie la importación.',
      owned: (name: string) => `${name} (suyo)`,
      noServers: 'Este perfil no accede a ningún servidor Plex.',
      watchlist: 'Watchlist a mi lista de reproducción «Para ver»',
      watchlistHelp:
        'Las películas y series de su Watchlist de Plex van a su lista de reproducción «Para ver» de Polyfin, una serie como sus episodios emitidos. Solo se añade lo que aún no ha visto.',
      cancel: 'Cancelar',
    },
    letterboxd: {
      option: 'Letterboxd (archivo de exportación)',
      help: 'En Letterboxd, abra Settings › Import & Export y elija Export your data: Letterboxd le da un archivo ZIP. Selecciónelo aquí tal cual. Polyfin lo lee en memoria y nunca lo guarda.',
      watchedHelp:
        'Las películas que ha visto se marcan como vistas, en la fecha más reciente que indica su diario, tantas veces como las registre. Cada película se busca por su nombre y año en las extensiones de metadatos del servidor, y se conserva cuando estas conocen exactamente una película con ese nombre y año.',
      noSearch:
        'Ninguna extensión de metadatos de este servidor busca películas: no se puede encontrar ninguna película de la exportación. Pida a un administrador que añada una.',
      /** The same, to an administrator, who adds addons themselves. */
      noSearchAdministrator:
        'Ninguna extensión de metadatos de este servidor busca películas: no se puede encontrar ninguna película de la exportación. Añada una en Contenido › Fuentes.',
      file: 'Archivo de exportación',
      fileHelp: 'El archivo ZIP que da Letterboxd, de 20 MB como máximo.',
      choose: 'Elegir el archivo',
      chooseAnother: 'Elegir otro archivo',
      tooLarge: 'Este archivo supera los 20 MB: elija el archivo ZIP que da Letterboxd.',
      watchlist: 'Watchlist a mi lista de reproducción «Para ver»',
      watchlistHelp:
        'Las películas de su watchlist de Letterboxd se añaden a su lista de reproducción «Para ver» en las aplicaciones de Jellyfin. Solo se añaden las que aún no ha empezado.',
      ratings: 'Valoraciones',
      ratingsHelp:
        'Sus estrellas se convierten en su valoración sobre 10: 3,5 estrellas son un 7. Las valoraciones que ya tenga en Polyfin se mantienen.',
      likes: 'Películas que le gustan como favoritos',
      likesHelp: 'Las películas que le gustaron en Letterboxd pasan a ser sus favoritos.',
      forUser: {
        watchedHelp:
          'Las películas que ha visto el usuario se marcan como vistas, en la fecha más reciente que indica su diario, tantas veces como las registre. Cada película se busca por su nombre y año en las extensiones de metadatos del servidor, y se conserva cuando estas conocen exactamente una película con ese nombre y año.',
        watchlist: 'Watchlist a su lista de reproducción «Para ver»',
        watchlistHelp:
          'Las películas de su watchlist de Letterboxd se añaden a su lista de reproducción «Para ver» en las aplicaciones de Jellyfin. Solo se añaden las que aún no ha empezado.',
        ratingsHelp:
          'Sus estrellas se convierten en su valoración sobre 10: 3,5 estrellas son un 7. Las valoraciones que el usuario ya tenga en Polyfin se mantienen.',
        likesHelp: 'Las películas que le gustaron en Letterboxd pasan a ser sus favoritos.',
      },
      start: 'Importar desde Letterboxd',
      starting: 'Enviando…',
      started: 'La importación ha comenzado. Puede salir de esta página: continuará.',
      currentTitle: 'Importación en curso',
      lastTitle: 'Última importación',
      ownLastTitle: 'Su última importación',
      from: 'Desde una exportación de Letterboxd',
      startedLabel: 'Iniciada',
      endedLabel: 'Finalizada',
      startedBy: (name: string) => `Iniciada por ${name}`,
      states: { running: 'En curso', done: 'Completada', failed: 'Fallida' },
      problem:
        'Polyfin encontró un error durante la importación: el registro del servidor ofrece más detalles. Lo que se importó se conserva.',
      searching: (searched: number, movies: number) =>
        `Buscando las películas: ${searched} de ${movies}.`,
      searchingLabel: 'Películas buscadas',
      summary: (movies: number, added: string) =>
        `${movies === 1 ? '1 película' : `${movies} películas`}: ${added}.`,
      played: (count: number) =>
        count === 1 ? '1 marcada como vista' : `${count} marcadas como vistas`,
      addedToWatchlist: (count: number) =>
        count === 1 ? '1 añadida a «Para ver»' : `${count} añadidas a «Para ver»`,
      rated: (count: number) => (count === 1 ? '1 valorada' : `${count} valoradas`),
      favorites: (count: number) =>
        count === 1 ? '1 añadida a favoritos' : `${count} añadidas a favoritos`,
      unmatchedHelp:
        'Estas películas no se importaron. Cada una se busca por su nombre y año, y solo se conserva cuando las extensiones de metadatos del servidor conocen exactamente una película con ese nombre y año.',
      reasons: {
        not_found: 'No encontrada',
        ambiguous: 'Varias películas con ese nombre y año',
        search_failed: 'Error en la búsqueda',
      },
    },
    appImport: {
      description:
        'Traiga lo que vio en una aplicación basada en extensiones: las películas y episodios reproducidos con sus fechas, sus puntos de reanudación y la biblioteca de la aplicación, que pasa a su lista de reproducción «Para ver» en las aplicaciones de Jellyfin, identificados por IMDb, TMDB o Kitsu. Solo se añaden a lo que Polyfin ya tiene, y no se escribe nada en la aplicación.',
      app: 'Aplicación',
      apps: { nuvio: 'Nuvio', stremio: 'Stremio' },
      backend: 'Servidor de Nuvio',
      backendHelp:
        'Déjelo vacío para usar el de Nuvio. También funciona un servidor autoalojado, en su dirección, pública, o en la red local cuando inicia sesión un administrador.',
      backendPrivateNetwork:
        'Este servidor está en una dirección de red local. Solo los administradores pueden iniciar sesión en este tipo de servidor.',
      email: 'Correo electrónico',
      password: 'Contraseña',
      passwordHelp:
        'Solo se usa para leer la cuenta y nunca se guarda. Polyfin inicia sesión como lo hacen las aplicaciones de Nuvio, lee la cuenta y después cierra la sesión, salvo que permanezca conectado.',
      signIn: 'Iniciar sesión en Nuvio',
      signingIn: 'Iniciando sesión…',
      chooseTitle: 'Elegir qué importar',
      chooseHelp: {
        nuvio:
          'Nuvio guarda un historial por perfil: elija el que desea importar. Polyfin conserva lo que ha leído solo unos minutos.',
        stremio:
          'Stremio guarda un historial por perfil, o uno solo para toda la cuenta sin perfiles: elija el que desea importar. Polyfin conserva lo que ha leído solo unos minutos.',
      },
      stayConnected: 'Permanecer conectado',
      stayConnectedHelp: {
        nuvio: (every: string) =>
          `Polyfin conserva la sesión, nunca su contraseña, y vuelve a importar el perfil elegido ${every}. La sesión se cifra si el servidor tiene una POLYFIN_SECRET_KEY, y se guarda tal cual si no. Solo lee la cuenta. Puede desconectarse en cualquier momento.`,
        stremio: (every: string) =>
          `Polyfin conserva la clave de autenticación, y para un perfil con PIN la sesión de ese perfil, nunca el PIN, y vuelve a importar el perfil elegido ${every}. Se cifran si el servidor tiene una POLYFIN_SECRET_KEY, y se guardan tal cual si no. Solo lee la cuenta. Puede desconectarse en cualquier momento. Las condiciones de Stremio prohíben extraer sus datos por medios automatizados: leer su cuenta ${every} acentúa esa zona gris más que una importación puntual.`,
      },
      unencrypted:
        'Este servidor no tiene clave secreta: un inicio de sesión guardado para permanecer conectado se almacenaría sin cifrar.',
      unencryptedAdministrator:
        'Este servidor no tiene POLYFIN_SECRET_KEY: un inicio de sesión guardado para permanecer conectado se almacenaría sin cifrar. Defina la clave y reinicie Polyfin para cifrarlo.',
      unencryptedDocs: 'Claves y tokens guardados',
      staysConnected: (every: string) =>
        `Permanece conectado: este perfil se vuelve a importar ${every}, de la misma forma. Las extensiones solo se instalan ahora.`,
      wholeAccount: 'Toda la cuenta',
      profile: 'Perfil',
      profileNumber: (id: string) => `Perfil ${id}`,
      profileCounts: (played: number, resumes: number, library: number) =>
        `${played} vistos, ${resumes === 1 ? '1 punto de reanudación' : `${resumes} puntos de reanudación`}, ${library} en la biblioteca.`,
      lockedProfile: (name: string) => `${name} (PIN)`,
      pin: 'PIN',
      pinHelp:
        'Este perfil pide su PIN. Polyfin solo lo envía a Stremio, para abrir el perfil, y nunca lo conserva.',
      unlock: 'Abrir este perfil',
      unlocking: 'Abriendo…',
      addons: 'Extensiones',
      addonsHelp:
        'Cada extensión marcada pasa a ser una extensión propia de la cuenta, en «Mis fuentes». Su dirección puede contener ajustes y claves: Polyfin nunca la muestra completa.',
      addonsOff:
        'Las extensiones propias están desactivadas para esta cuenta: no se ofrecen las extensiones de la aplicación.',
      addonsParental:
        'El control parental se aplica a esta cuenta: sus extensiones propias se conservan, pero no se usan, así que no se ofrecen las extensiones de la aplicación.',
      noAddons: 'Este perfil no tiene ninguna extensión.',
      back: 'Volver a iniciar sesión',
      start: 'Importar este perfil',
      starting: 'Iniciando…',
      started: 'La importación ha comenzado. Puede salir de esta página: continuará.',
      currentTitle: 'Importación en curso',
      lastTitle: 'Última importación',
      ownLastTitle: 'Su última importación',
      from: (app: string, profile: string) =>
        profile === '' ? `Desde ${app}` : `Desde ${app}, perfil ${profile}`,
      startedLabel: 'Iniciada',
      endedLabel: 'Finalizada',
      startedBy: (name: string) => `Iniciada por ${name}`,
      states: { running: 'En curso', done: 'Completada', failed: 'Fallida' },
      problem:
        'Polyfin ha encontrado un error durante la importación: el registro del servidor ofrece más detalles. Lo importado se conserva.',
      read: (count: number) => (count === 1 ? '1 título leído.' : `${count} títulos leídos.`),
      counts: (read: number, played: number, resumed: number, watchlist: number) =>
        `${read === 1 ? '1 título leído' : `${read} títulos leídos`}: ${played === 1 ? '1 marcado como reproducido' : `${played} marcados como reproducidos`}, ${resumed === 1 ? '1 punto de reanudación' : `${resumed} puntos de reanudación`}, ${watchlist === 1 ? '1 añadido' : `${watchlist} añadidos`} a la lista de reproducción «Para ver».`,
      unmatchedHelp:
        'Estos títulos no se han importado: la aplicación los identifica con un identificador que Polyfin no reconoce, o ningún título de Polyfin lo tiene. En el caso de una serie, la aplicación también puede indicar los episodios vistos por su posición en una lista de episodios que las extensiones de Polyfin ordenan de otra forma.',
      reasons: {
        other_identifier: 'No es un identificador de IMDb, TMDB, Kitsu o MyAnimeList',
        not_found: 'No está en Polyfin',
        episode_list:
          'Sus episodios no coinciden con la lista de Polyfin: no se ha marcado ninguno como reproducido',
      },
      addonInstalled: 'añadida',
      addonWaiting: 'en espera',
      addonProblems: {
        not_allowed: 'no añadida: las extensiones propias estaban desactivadas',
        exists: 'ya instalada',
        invalid_address: 'no añadida: no es la dirección de una extensión',
        private_network:
          'no añadida: está en una red local, a la que solo llega la importación de un administrador',
        unreachable: 'no añadida: la extensión no respondió',
        invalid_manifest: 'no añadida: no es una extensión',
        internal: 'no añadida: Polyfin ha encontrado un error',
      },
      stremio: {
        way: 'Iniciar sesión con',
        ways: {
          link: 'Un código de vinculación',
          password: 'Correo electrónico y contraseña',
          key: 'Una clave de autenticación',
        },
        linkHelp:
          'Polyfin pide un código a Stremio, como hacen las aplicaciones de TV de Stremio. Usted lo aprueba en un navegador con la sesión de Stremio iniciada: funciona sea cual sea la forma en que inicia sesión su cuenta, incluidas Facebook y Apple, y Polyfin nunca ve su contraseña.',
        getCode: 'Obtener un código de vinculación',
        gettingCode: 'Solicitando a Stremio…',
        codeLabel: 'Código de vinculación',
        approve:
          'Abra el enlace en un navegador con la sesión de Stremio iniciada, compruebe que muestra este código y apruébelo.',
        openLink: 'Abrir el enlace',
        waiting:
          'Esperando su aprobación. El código dura 5 minutos; una vez aprobado, Polyfin lee la cuenta y después cierra la sesión, salvo que permanezca conectado.',
        cancel: 'Cancelar',
        email: 'Correo electrónico',
        password: 'Contraseña',
        passwordHelp:
          'Solo se usa para leer la cuenta y nunca se guarda. Polyfin inicia sesión como lo hacen las aplicaciones de Stremio, lee la cuenta y después cierra la sesión, salvo que permanezca conectado. Una cuenta creada con Facebook o Apple no tiene contraseña: use un código de vinculación.',
        signIn: 'Iniciar sesión en Stremio',
        signingIn: 'Iniciando sesión…',
        key: 'Clave de autenticación',
        keyHelp:
          'La clave que guarda la aplicación web de Stremio al iniciar sesión: en la consola de su navegador, en esa aplicación, JSON.parse(localStorage.getItem("profile")).auth.key la devuelve. Se usa para leer la cuenta y solo se guarda si permanece conectado. Polyfin nunca cierra su sesión, ya que eso cerraría la sesión de su navegador.',
        readKey: 'Leer la cuenta',
        reading: 'Leyendo…',
      },
      connections: {
        title: 'Aplicaciones conectadas',
        help: (every: string) =>
          `Se importan ${every}, igual que en la primera importación: el mismo perfil, sin sus extensiones. Polyfin solo las lee.`,
        connectedAs: 'Conectado como ',
        connected: 'Conectado',
        connectedOn: (date: string) => ` desde el ${date}`,
        connectedBy: (name: string) => ` por ${name}`,
        status: {
          connected: 'Conectado',
          importing: 'Importando',
          paused: 'En pausa',
          stopped: 'Volver a iniciar sesión',
        },
        never: 'Aún no se ha importado.',
        lastImport: 'Última importación ',
        colon: ': ',
        nextImport: 'Próxima importación ',
        paused:
          'El servidor ya no permite a los usuarios importar su historial de reproducción: esta conexión está en pausa hasta que vuelva a permitirlo.',
        stopped: (app: string) =>
          `${app} rechazó la sesión que Polyfin guardaba: no se importará nada hasta que vuelva a iniciar sesión más abajo, con «Permanecer conectado» marcado. Al desconectar, se olvida.`,
        problems: {
          unreachable: (app: string) =>
            `${app} no respondió en la última importación. La próxima lo volverá a intentar.`,
          rate_limited: (app: string) =>
            `${app} pidió a Polyfin que esperase en la última importación. La próxima lo volverá a intentar.`,
          unexpected: (app: string) =>
            `${app} respondió a la última importación de una forma que esta versión de Polyfin no sabe leer. La próxima lo volverá a intentar.`,
          profile_missing: (app: string) =>
            `El perfil importado ya no está en la cuenta de ${app}. Vuelva a iniciar sesión para elegir otro.`,
          profile_locked: (app: string) =>
            `El perfil importado ahora pide un PIN, u otro distinto, en ${app}. Vuelva a iniciar sesión para elegirlo con su PIN.`,
          sign_in_refused: (app: string) => `${app} rechazó la sesión que Polyfin guardaba.`,
          internal: () =>
            'Polyfin encontró un error durante la última importación: el registro del servidor ofrece más detalles. La próxima lo volverá a intentar.',
        },
        importNow: 'Importar ahora',
        importing: 'Importando…',
        disconnect: 'Desconectar',
        disconnectTitle: (app: string) => `¿Desconectar ${app}?`,
        disconnectBody: (app: string) =>
          `Polyfin dejará de importar esta cuenta de ${app} y olvidará lo que guardaba para leerla, tras cerrar la sesión que abrió. Si pegó una clave de autenticación, solo se olvidará. Lo que ya se importó se conserva.`,
        disconnected: (app: string) => `${app} desconectado.`,
      },
    },
    sharedLinksHelp:
      'Comparta una película o un episodio con alguien que no tiene cuenta: lo ve en su navegador mediante un enlace que caduca, y cuenta entre sus reproducciones simultáneas.',
    statisticsHelp:
      'Lo que ha visto y escuchado en este servidor: horas, títulos, canciones, aplicaciones y dispositivos, y sus reproducciones y escuchas recientes.',
    notificationsHelp:
      'Dónde Polyfin le avisa de los nuevos episodios de las series que sigue, de sus grabaciones y reproducciones, de sus conexiones que se interrumpen, de los bloqueos de su cuenta y de sus inicios de sesión en dispositivos nuevos, le recuerda los programas que eligió, y le envía su resumen semanal y su resumen del mes y del año.',
    devicesHelp:
      'Las aplicaciones con sesión iniciada en su cuenta. Un dispositivo cuya sesión cierre le pedirá la contraseña la próxima vez que se abra.',
    passwordHelp: 'Cambiar la contraseña cierra la sesión en todos sus dispositivos Jellyfin.',
    currentPassword: 'Contraseña actual',
    ownerPassword:
      'Esta sesión viene del inicio de sesión del reproductor web: introduzca su contraseña para hacer este cambio.',
    newPassword: 'Nueva contraseña',
    confirmPassword: 'Confirmar nueva contraseña',
    changePassword: 'Cambiar contraseña',
    changingPassword: 'Cambiando…',
    passwordChanged: 'Se ha cambiado la contraseña.',
    provider: {
      help: (name: string) =>
        `Cuando su cuenta esté vinculada a su cuenta de ${name}, «Iniciar sesión con ${name}» la abre, en esta aplicación de administración y en el reproductor web.`,
      linked: 'Vinculada',
      notLinked: 'Sin vincular',
      link: (name: string) => `Vincular con ${name}`,
      otherAddress:
        'Un vínculo empieza en la dirección pública del servidor. Abra esta página allí:',
      taken:
        'No se ha creado el vínculo: su cuenta del proveedor está vinculada a otra cuenta de aquí, o esta cuenta está vinculada a otra persona.',
    },
    twoStep: {
      help: 'Después de la contraseña, esta aplicación de administración pide un código de una aplicación de autenticación de su teléfono. Las aplicaciones de Jellyfin no pueden pedirlo: una vez activado, inician sesión con Quick Connect, que usted aprueba aquí, y su contraseña por sí sola ya no les permite iniciar sesión. Las aplicaciones y navegadores que ya tienen la sesión iniciada la mantienen.',
      off: 'Desactivado',
      on: 'Activado',
      offText: 'Inicia sesión solo con su contraseña.',
      onText:
        'Inicia sesión con su contraseña y, después, con un código de su aplicación de autenticación.',
      required:
        'Los administradores deben usar el inicio de sesión en dos pasos en este servidor. Actívelo ahora, o se le pedirá en su próximo inicio de sesión.',
      requiredOn:
        'Los administradores deben usar el inicio de sesión en dos pasos en este servidor: permanece activado.',
      unreadable:
        'POLYFIN_SECRET_KEY ya no puede leer la clave de su aplicación de autenticación, como ocurre tras una restauración con otra clave: solo sus códigos de recuperación le permiten iniciar sesión. Desactive el inicio de sesión en dos pasos con su contraseña y vuelva a activarlo.',
      turnOn: 'Activar',
      starting: 'Preparando…',
      scan: 'Escanee este código QR con su aplicación de autenticación, o introduzca la clave a mano. Polyfin ha generado el código por sí mismo: la clave no se envía a ningún otro sitio.',
      qrLabel: 'Código QR de la clave, para su aplicación de autenticación',
      key: 'Clave',
      openInApp: 'Abrir en una aplicación de autenticación de este dispositivo',
      code: 'Código de la aplicación',
      codeHelp:
        'El código de 6 dígitos que la aplicación muestra para Polyfin. Cambia cada 30 segundos.',
      confirm: 'Activar',
      confirming: 'Comprobando…',
      turnedOn: 'El inicio de sesión en dos pasos está activado.',
      recoveryTitle: 'Sus códigos de recuperación',
      recoveryHelp:
        'Cada código le permite iniciar sesión una vez, en lugar de un código de su aplicación, por si pierde el teléfono. Guárdelos en un lugar seguro, como un gestor de contraseñas: solo se muestran ahora.',
      copy: 'Copiar los códigos',
      copied: 'Códigos copiados.',
      copyFailed: 'No se pudieron copiar los códigos: selecciónelos y cópielos a mano.',
      saved: 'Ya los he guardado',
      codesLeft: (n: number) =>
        n === 1 ? 'Queda 1 código de recuperación' : `Quedan ${n} códigos de recuperación`,
      newCodes: 'Nuevos códigos de recuperación',
      newCodesTitle: '¿Generar nuevos códigos de recuperación?',
      newCodesText: 'Los nuevos códigos anulan los anteriores.',
      making: 'Generando…',
      turnOff: 'Desactivar',
      turnOffTitle: '¿Desactivar el inicio de sesión en dos pasos?',
      turnOffText:
        'Entonces iniciará sesión solo con su contraseña, aquí y en las aplicaciones de Jellyfin.',
      turningOff: 'Desactivando…',
      turnedOff: 'El inicio de sesión en dos pasos está desactivado.',
      confirmWith: 'Confirmar con',
      withCode: 'Un código',
      withPassword: 'Mi contraseña',
      codeOrRecovery: 'Código de la aplicación o código de recuperación',
      password: 'Contraseña',
    },
    tracking: {
      title: 'Seguimiento',
      description:
        'Conecte los servicios que registran lo que ve y escucha. Polyfin informa a cada servicio conectado de las películas y los episodios que ve, o de las canciones que reproduce, en sus aplicaciones de Jellyfin.',
      loading: 'Cargando servicios de seguimiento…',
      status: {
        connected: 'Conectado',
        notConnected: 'No conectado',
        waiting: 'Esperando el código',
        waitingSignIn: 'Esperando su autorización',
        reconnect: 'Hay que volver a conectar',
        unreachable: 'Reintentando',
        appRefused: 'Aplicación rechazada',
      },
      /** To an administrator: the services the server has no app for, which members do not see. */
      notSetUp: (names: string, count: number) =>
        count === 1
          ? `${names} aún no está configurado en este servidor: añada su aplicación en los ajustes para conectarlo aquí.`
          : `${names} aún no están configurados en este servidor: añada sus aplicaciones en los ajustes para conectarlos aquí.`,
      openSettings: 'Abrir Ajustes › Seguimiento',
      setUpApp: (name: string) => `Configurar la aplicación de ${name}`,
      codeIntro: (name: string) =>
        `Conecte su cuenta de ${name}: Polyfin le da un código que debe introducir en el sitio de ${name}.`,
      keyIntro: (name: string) => `Conecte su cuenta de ${name} con su clave API de ${name}.`,
      signInIntro: (name: string) =>
        `Conecte su cuenta de ${name}: inicie sesión en el sitio de ${name} y permita que Polyfin registre (scrobble) las canciones que reproduce.`,
      tokenIntro: (name: string) =>
        `Conecte su cuenta de ${name} con su token de usuario de ${name} para que se registren las canciones que reproduce.`,
      keyLabel: (name: string) => `Clave API de ${name}`,
      tokenLabel: (name: string) => `Token de usuario de ${name}`,
      savedKeyHelp:
        'Solo usted puede mostrarla. Para usar otra clave, desconecte y vuelva a conectar.',
      keyHelp: {
        mdblist: 'La encontrará en mdblist.com, en Preferences, en el apartado API key.',
        publicmetadb: 'La encontrará en su cuenta de PublicMetaDB.',
        listenbrainz:
          'Lo encontrará en listenbrainz.org, en sus ajustes, en el apartado User token.',
      },
      connect: 'Conectar',
      connecting: 'Conectando…',
      checking: 'Comprobando la clave…',
      reconnect: 'Volver a conectar',
      newCode: 'Obtener un código nuevo',
      signInAgain: 'Volver a empezar',
      enterCode: (site: string) => `Vaya a ${site}, inicie sesión e introduzca este código:`,
      codeLabel: 'Código que debe introducir',
      openSite: (site: string) => `Abrir ${site}`,
      waiting: 'Esta página se actualiza sola en cuanto lo haya introducido.',
      expires: (when: string) => `El código caduca ${when}.`,
      codeEnded:
        'El código caducó o se rechazó antes de introducirlo. Obtenga un código nuevo para volver a intentarlo.',
      signInStep: (site: string) =>
        `Vaya a ${site}, inicie sesión si se le solicita y permita que Polyfin use su cuenta.`,
      signInWaiting: 'Esta página se actualiza sola en cuanto lo haya permitido.',
      signInExpires: (when: string) => `Esta solicitud caduca ${when}.`,
      signInEnded:
        'Polyfin no se autorizó a tiempo o se rechazó. Vuelva a empezar para intentarlo de nuevo.',
      pinIntro: (name: string) =>
        `Conecte sus listas de ${name}: autorice a Polyfin en el sitio de ${name} y, después, pegue aquí el código que le muestre.`,
      redirectIntro: (name: string) =>
        `Conecte su lista de ${name}: autorice a Polyfin en el sitio de ${name}, que le devolverá aquí.`,
      pinStep: (site: string) =>
        `Vaya a ${site}, inicie sesión si se le solicita, autorice a Polyfin y, después, copie aquí el código que le muestre.`,
      redirectStep: (site: string) =>
        `Vaya a ${site}, inicie sesión si se le solicita y autorice a Polyfin: volverá aquí al terminar.`,
      codeField: (name: string) => `Código de ${name}`,
      codeFieldHelp: (name: string) => `El código que muestra ${name} cuando autoriza a Polyfin.`,
      addressField: 'Dirección o código',
      addressFieldHelp: (name: string) =>
        `Si su navegador no pudo abrir la página a la que le envió ${name}, copie aquí la dirección de esa página desde la barra de direcciones.`,
      pasteEnded:
        'Esta solicitud caducó antes de autorizar a Polyfin. Vuelva a empezar para intentarlo de nuevo.',
      invalidCode: (name: string) =>
        `${name} no aceptó este código, o corresponde a una solicitud anterior. Vuelva a empezar para obtener uno nuevo.`,
      tokenExpires: (date: string) => `, hasta el ${date}`,
      returning: (name: string) => `Conectando su cuenta de ${name}…`,
      connectedAs: 'Conectado como ',
      connectedWithKey: 'Conectado con su clave API',
      connected: 'Conectado',
      connectedOn: (date: string) => ` el ${date}`,
      lastSent: ', último envío ',
      nothingSent: ', aún no se ha enviado nada',
      connectedToast: (name: string) => `${name} conectado.`,
      disconnectedToast: (name: string) => `${name} desconectado.`,
      problemReconnect: (name: string) =>
        `${name} ya no acepta esta conexión, así que no se le envía nada. Vuelva a conectar para empezar a enviar lo que ve.`,
      problemUnreachable: (name: string) =>
        `No se ha podido contactar con ${name} últimamente. Polyfin sigue intentándolo y enviará lo que ha visto en cuanto responda.`,
      disconnect: 'Desconectar',
      disconnectTitle: (name: string) => `¿Desconectar ${name}?`,
      disconnectBody: (name: string) =>
        `Polyfin dejará de informarle de lo que ve. Lo que ya tiene se conserva en ${name}.`,
      invalidKey: (name: string) =>
        `${name} no aceptó esta clave. Vuelva a copiarla desde su cuenta de ${name}.`,
      invalidToken: (name: string) =>
        `${name} no aceptó este token. Vuelva a copiarlo desde sus ajustes de ${name}.`,
      serviceUnreachable: (name: string) =>
        `No se pudo contactar con ${name}. Inténtelo de nuevo en unos minutos.`,
      notAvailable: (name: string) =>
        `${name} no está configurado en este servidor: un administrador debe añadir primero la aplicación de ${name}.`,
      appRefused: (name: string) =>
        `${name} ha rechazado la aplicación de este servidor. Un administrador debe comprobar sus credenciales en Ajustes › Seguimiento.`,
      traktCodeEnded:
        'El código caducó, o Trakt lo rechazó. Si Trakt rechazó su inicio de sesión, compruebe dos cosas: que un administrador haya añadido su nombre de usuario de Trakt a la aplicación de Trakt de este servidor, en Members; y, con una cuenta gratuita de Trakt, que no haya otra aplicación conectada, ya que Trakt solo permite una (desconéctela en Trakt, en Settings › Connected apps, o use Trakt VIP). Luego obtenga un código nuevo.',
      traktAppRefused:
        'Trakt ha rechazado este inicio de sesión. Compruebe que un administrador haya añadido su nombre de usuario de Trakt a la aplicación de Trakt de este servidor, en Members, y que su cuenta gratuita de Trakt no tenga otra aplicación conectada, ya que Trakt solo permite una. Si no es el caso, un administrador debe comprobar las credenciales de la aplicación en Ajustes › Seguimiento.',
      history: {
        toggle: (name: string) => `Importar mi historial de ${name}`,
        toggleHelp: (name: string, every: string) =>
          `Marca como visto en Polyfin lo que ha visto en ${name} y continúa donde lo dejó, para que «Seguir viendo» y «A continuación» coincidan. Se importa ${every}; no se envía nada a ${name}.`,
        listsToggle: (name: string) => `Importar mis listas de ${name}`,
        listsToggleHelp: (name: string, every: string) =>
          `Marca como vistos en Polyfin los episodios que sus listas de ${name} cuentan como vistos: hasta el progreso de cada entrada para Watching, On hold y Dropped, y todos para Completed. Se importa ${every}; solo añade.`,
        listCounts: (played: number, unmapped: number) =>
          `${played === 1 ? '1 título marcado como visto' : `${played} títulos marcados como vistos`}, ${unmapped === 1 ? '1 título no encontrado' : `${unmapped} títulos no encontrados`} en Polyfin.`,
        importNow: 'Importar ahora',
        importing: 'Importando…',
        importingStatus: 'Importando su historial…',
        never: 'Aún no se ha importado.',
        lastImport: 'Última importación',
        colon: ': ',
        nextImport: 'Próxima importación',
        counts: (played: number, resumed: number, unmapped: number) =>
          `${played === 1 ? '1 título marcado como visto' : `${played} títulos marcados como vistos`}, ${resumed === 1 ? '1 punto de reanudación' : `${resumed} puntos de reanudación`}, ${unmapped === 1 ? '1 título no encontrado' : `${unmapped} títulos no encontrados`} en Polyfin.`,
        problem: {
          reconnect: (name: string) =>
            `${name} rechazó la conexión durante la última importación. Vuelva a conectarse para importar su historial.`,
          unreachable: (name: string) =>
            `No se pudo leer ${name} por completo durante la última importación. Se importó lo que se pudo leer; la próxima importación lo volverá a intentar.`,
          rate_limited: (name: string) =>
            `${name} pidió a Polyfin que esperase durante la última importación. Se importó lo que se pudo leer; la próxima importación lo volverá a intentar.`,
        },
        watchlist: {
          lists: {
            trakt: 'watchlist',
            mdblist: 'watchlist',
            simkl: 'lista Plan to Watch',
            anilist: 'lista Plan to Watch',
            myanimelist: 'lista Plan to Watch',
            publicmetadb: 'watchlist',
          },
          toggle: (name: string, list: string) => `Importar mi ${list} de ${name}`,
          toggleHelp: (name: string, list: string) =>
            `Coloca las películas y series de su ${list} de ${name} en la lista de reproducción «Para ver» de sus aplicaciones de Jellyfin, en cada importación, una serie como sus episodios emitidos. Solo se añade lo que aún no ha visto. Lo que empezó se queda. Un título que ${name} deja de incluir sale de ella, salvo si lo empezó o lo añadió usted. No se envía nada a ${name}.`,
          syncToggle: (name: string, list: string) => `Sincronizar mi ${list} de ${name}`,
          syncHelp: (name: string, list: string) =>
            `Coloca las películas y series de su ${list} de ${name} en la lista de reproducción «Para ver» de sus aplicaciones de Jellyfin, en cada importación, una serie como sus episodios emitidos. Desde que activa esto, las películas y series que usted añade a «Para ver» o quita de ella se le envían. Una serie solo sale cuando ya no queda ninguno de sus episodios. Mover entradas, ver un título o eliminar la lista no cambia nada allí.`,
          simklNote:
            'Un título que Simkl lista como viendo, completado, en pausa o abandonado se queda como está.',
          full: (name: string) =>
            `${name} rechazó el último título enviado: su watchlist de ${name} está llena. Haga sitio allí; este aviso desaparece cuando un cambio se envía.`,
          counts: (added: number, unmapped: number) =>
            `${added === 1 ? '1 añadido' : `${added} añadidos`} a «Para ver», ${unmapped === 1 ? '1 título no encontrado' : `${unmapped} títulos no encontrados`} en Polyfin.`,
          added: (added: number) =>
            `${added === 1 ? '1 añadido' : `${added} añadidos`} a «Para ver».`,
        },
        ratings: {
          toggle: 'Sincronizar mis valoraciones',
          toggleHelp: (name: string) =>
            `Envía a ${name} como puntuaciones las valoraciones que da a películas y series, y asigna sus puntuaciones de ${name} a los títulos que no ha valorado, en cada importación. Se omite una serie que ${name} divide en varias entradas.`,
          counts: (rated: number, skipped: number) =>
            `${rated === 1 ? '1 título valorado' : `${rated} títulos valorados`}, ${skipped === 1 ? '1 valoración omitida' : `${skipped} valoraciones omitidas`}.`,
        },
      },
    },
  },
  iptvLinks: {
    help: 'Enlaces y accesos que dan a una aplicación IPTV sus canales de TV en directo: un enlace de lista da una lista y su guía, un acceso Xtream los canales con las películas y series de sus bibliotecas. La aplicación reproduce todo a través de Polyfin, como una de sus reproducciones simultáneas.',
    off: 'No puede crear enlaces para aplicaciones IPTV ahora: un administrador los ha desactivado para este servidor o para su cuenta. Sus enlaces no funcionan mientras tanto.',
    userEmpty: 'Este usuario no tiene enlaces para aplicaciones IPTV.',
    empty: 'Ningún enlace para una aplicación IPTV',
    emptyHelp: 'Cree un enlace de lista o un acceso Xtream y luego introdúzcalo en la aplicación.',
    create: 'Crear un enlace',
    nameLabel: 'Dispositivo',
    nameHelp: 'La TV o el dispositivo en el que funciona la aplicación, para distinguir su enlace.',
    submit: 'Crear enlace',
    creating: 'Creando…',
    createdTitle: 'Enlace creado',
    createdNotice:
      'Dé estas direcciones a la aplicación. Quien las tenga puede ver sus canales hasta que revoque el enlace. Cópielas ahora: solo se muestran esta vez.',
    playlist: 'Lista (M3U)',
    guide: 'Guía (XMLTV)',
    kindLabel: 'Tipo',
    kinds: { iptv: 'Enlace de lista', xtream: 'Acceso Xtream' },
    kindHelp: {
      iptv: 'Una lista (M3U) de sus canales de TV en directo y su guía (XMLTV), para las aplicaciones que leen listas.',
      xtream:
        'Un servidor, un nombre de usuario y una contraseña para las aplicaciones que usan la API Xtream: sus canales y su guía, con las películas y series de sus bibliotecas.',
    },
    kindFull: (max: number) => `Tiene ${max}, el máximo permitido: revoque uno para crear otro.`,
    xtreamCreatedTitle: 'Acceso Xtream creado',
    xtreamCreatedNotice:
      'Introduzca estos datos en la aplicación. Quien los tenga puede ver sus canales, películas y series hasta que revoque el acceso. Copie la contraseña ahora: solo se muestra esta vez.',
    server: 'Servidor',
    userName: 'Nombre de usuario',
    password: 'Contraseña',
    copyServer: 'Copiar la dirección del servidor',
    copyUserName: 'Copiar el nombre de usuario',
    copyPassword: 'Copiar la contraseña',
    copyPlaylist: 'Copiar la dirección de la lista',
    copyGuide: 'Copiar la dirección de la guía',
    copied: 'Copiado.',
    copyFailed: 'No se ha podido copiar. Seleccione el texto y cópielo a mano.',
    done: 'Listo',
    made: 'Creado',
    lastUsed: 'último uso',
    neverUsed: 'nunca usado',
    revoke: 'Revocar',
    revokeLabel: (name: string) => `Revocar el enlace de ${name}`,
    revokeTitle: '¿Revocar este enlace?',
    revokeConfirm:
      'La aplicación ya no puede leer la lista ni la guía, y lo que reproduce se detiene.',
    revokeXtreamConfirm: 'La aplicación ya no puede iniciar sesión, y lo que reproduce se detiene.',
    revoking: 'Revocando…',
    revoked: 'El enlace se ha revocado.',
    full: (max: number) =>
      `Tiene ${max} enlaces de lista y ${max} accesos Xtream, el máximo permitido: revoque uno para crear otro.`,
  },
  stremioLinks: {
    help: 'Enlaces que dan a una aplicación Stremio o Nuvio una extensión de las películas, series, grabaciones y canales que tiene en este servidor. La aplicación los reproduce a través de Polyfin, como una de sus reproducciones simultáneas.',
    off: 'No puede crear enlaces para aplicaciones Stremio ahora: un administrador los ha desactivado para este servidor o para su cuenta. Sus enlaces no funcionan mientras tanto.',
    userEmpty: 'Este usuario no tiene enlaces para aplicaciones Stremio.',
    empty: 'Ningún enlace para una aplicación Stremio',
    emptyHelp: 'Cree un enlace y luego instale su extensión en la aplicación.',
    create: 'Crear un enlace',
    nameLabel: 'Dispositivo',
    nameHelp:
      'El teléfono, la TV o el ordenador en el que funciona la aplicación, para distinguir su enlace.',
    submit: 'Crear enlace',
    creating: 'Creando…',
    createdTitle: 'Enlace creado',
    createdNotice:
      'Instale esta extensión en la aplicación. Quien tenga su dirección puede explorar y reproducir sus títulos hasta que revoque el enlace. Cópiela ahora: solo se muestra esta vez.',
    address: 'Dirección de la extensión para las aplicaciones Stremio',
    copy: 'Copiar la dirección',
    install: 'Instalar en Stremio',
    nuvioAddress: 'Dirección de la extensión para las aplicaciones Nuvio',
    nuvioHelp:
      'Las aplicaciones Nuvio instalan esta dirección: la misma extensión, sin los catálogos de colecciones que no pueden abrir.',
    nuvioInstall: 'Instalar en Nuvio',
    collectionsAddress: 'Colecciones para las aplicaciones Nuvio',
    collectionsHelp:
      'Las aplicaciones Nuvio muestran las colecciones que importan como filas de carpetas. Nuvio TV importa esta dirección; en Nuvio Mobile, ábrala en un navegador y pegue lo que muestra, lo que reemplaza las colecciones de la aplicación.',
    https:
      'Las aplicaciones Stremio solo instalan una extensión desde una dirección https://, salvo si funcionan en el propio equipo de este servidor. Pida a un administrador una dirección pública https://, o, en una aplicación del equipo de este servidor, use esta dirección con 127.0.0.1 como host.',
    copied: 'Dirección copiada.',
    copyFailed: 'No se ha podido copiar la dirección. Selecciónela y cópiela a mano.',
    done: 'Listo',
    made: 'Creado',
    lastUsed: 'último uso',
    neverUsed: 'nunca usado',
    revoke: 'Revocar',
    revokeLabel: (name: string) => `Revocar el enlace de ${name}`,
    revokeTitle: '¿Revocar este enlace?',
    revokeConfirm:
      'La aplicación ya no puede mostrar ni reproducir sus títulos, y lo que reproduce se detiene.',
    revoking: 'Revocando…',
    revoked: 'El enlace se ha revocado.',
    full: (max: number) =>
      `Tiene ${max} enlaces, el máximo permitido: revoque uno para crear otro.`,
  },
  appPasswords: {
    help: 'Las contraseñas de aplicación permiten que las aplicaciones de música de la API de Subsonic reproduzcan su música a través de Polyfin. Cada aplicación inicia sesión con su nombre de usuario y una contraseña propia, nunca la de su cuenta. Lo que reproduce cuenta como una de sus reproducciones simultáneas.',
    off: 'No puede crear contraseñas de aplicación ahora: un administrador ha desactivado las aplicaciones de música para este servidor o para su cuenta. Sus contraseñas de aplicación no funcionan mientras tanto.',
    userEmpty: 'Este usuario no tiene contraseñas de aplicación.',
    empty: 'Ninguna contraseña de aplicación',
    emptyHelp:
      'Cree una contraseña y luego inicie sesión en la aplicación con la dirección del servidor, su nombre de usuario y la contraseña.',
    create: 'Crear una contraseña',
    nameLabel: 'Dispositivo',
    nameHelp:
      'El teléfono o el dispositivo en el que funciona la aplicación, para distinguir su contraseña.',
    submit: 'Crear contraseña',
    creating: 'Creando…',
    createdTitle: 'Contraseña creada',
    createdNotice:
      'Inicie sesión en la aplicación con estos datos. Quien tenga la contraseña y su nombre de usuario puede reproducir su música hasta que la revoque. Copie la contraseña ahora: solo se muestra esta vez.',
    server: 'Dirección del servidor',
    userName: 'Nombre de usuario',
    password: 'Contraseña',
    passwordHint: 'Escríbala con o sin los espacios, en mayúsculas o en minúsculas.',
    copyServer: 'Copiar la dirección del servidor',
    copyUserName: 'Copiar el nombre de usuario',
    copyPassword: 'Copiar la contraseña',
    copied: 'Copiado.',
    copyFailed: 'No se ha podido copiar. Selecciónelo y cópielo a mano.',
    done: 'Listo',
    made: 'Creada',
    lastUsed: 'último uso',
    neverUsed: 'nunca usada',
    revoke: 'Revocar',
    revokeLabel: (name: string) => `Revocar la contraseña de aplicación de ${name}`,
    revokeTitle: '¿Revocar esta contraseña de aplicación?',
    revokeConfirm:
      'La aplicación ya no puede iniciar sesión, y Polyfin deja de enviar lo que reproduce en 15 segundos.',
    revoking: 'Revocando…',
    revoked: 'La contraseña de aplicación se ha revocado.',
    full: (max: number) =>
      `Tiene ${max} contraseñas de aplicación, el máximo permitido: revoque una para crear otra.`,
  },
  shareLinks: {
    share: 'Compartir un título',
    off: 'No puede crear enlaces para compartir en este momento: un administrador los ha desactivado para este servidor o para su cuenta. Mientras tanto, los enlaces aún activos no se reproducen.',
    empty: 'No hay enlaces compartidos',
    emptyHelp:
      '«Compartir un título» ofrece una película o un episodio mediante un enlace. En el reproductor web, la página de una película o de un episodio también incluye «Compartir».',
    userEmpty: 'Este usuario no tiene enlaces compartidos.',
    expiresLabel: 'Caduca',
    expiredLabel: 'Caducado',
    revokedLabel: 'Revocado',
    plays: (count: number) => (count === 1 ? '1 reproducción' : `${count} reproducciones`),
    viewers: (count: number) =>
      count === 1 ? '1 espectador a la vez' : `${count} espectadores a la vez`,
    states: { active: 'Activo', expired: 'Caducado', revoked: 'Revocado' },
    revoke: 'Revocar',
    revokeLabel: (title: string) => `Revocar el enlace a ${title}`,
    revokeTitle: '¿Revocar este enlace compartido?',
    revokeConfirm:
      'El enlace deja de funcionar de inmediato, y quien esté viendo a través de él se detendrá en unos segundos.',
    revoking: 'Revocando…',
    revoked: 'Se ha revocado el enlace compartido.',
    search: 'Buscar en sus bibliotecas',
    searchHelp: 'Una película, o una serie para elegir uno de sus episodios.',
    searchButton: 'Buscar',
    searching: 'Buscando…',
    noTitles: 'No se ha encontrado ninguna película ni serie.',
    titlesFound: (term: string) => `Títulos encontrados para ${term}`,
    pickTitle: (name: string, details: string) => `Compartir ${name}, ${details}`,
    episodesOf: (series: string) => `Episodios de ${series}`,
    noEpisodes: 'Esta serie no tiene ningún episodio que pueda compartir.',
    back: 'Volver a los resultados',
    chosen: 'Título',
    change: 'Cambiar',
    expires: 'Caduca después de',
    expiresHelp: 'Después, nadie podrá abrir el enlace. Puede revocarlo antes.',
    after: (hours: number) =>
      hours === 1 ? '1 hora' : hours === 24 ? '1 día' : `${hours / 24} días`,
    viewersLabel: 'Espectadores a la vez',
    viewersHelp:
      'Cuántas personas pueden ver a través del enlace al mismo tiempo. Cada una cuenta como una de sus reproducciones simultáneas.',
    submit: 'Crear enlace',
    creating: 'Creando…',
    createdTitle: 'Enlace creado',
    createdNotice: (title: string) =>
      `Cualquier persona con este enlace puede ver ${title} en un navegador, sin cuenta, hasta que caduque. Cópielo ahora: solo se muestra esta vez.`,
    copy: 'Copiar el enlace',
    copied: 'Enlace copiado.',
    copyFailed: 'No se pudo copiar el enlace. Selecciónelo y cópielo manualmente.',
    done: 'Hecho',
  },
  resetPreferences: {
    button: 'Restablecer mis preferencias',
    title: '¿Restablecer tus preferencias?',
    help: 'Lo que elegiste tú mismo vuelve a los valores predeterminados del servidor:',
    metadataLanguage: 'Idioma de los metadatos: El del servidor',
    webTheme: 'Tema del reproductor web: El del servidor, salvo si tu administrador eligió el tuyo',
    audioRegion: 'Región de audio: Ninguna',
    homeRows: 'Filas de inicio: todas las filas vuelven a mostrarse',
    separateWatchingRows:
      'Usar el ajuste del servidor para ambas filas y restablecer la opción del reproductor web',
    nextUpWithResume: 'Eliminar de «Seguir viendo»: deja «A continuación» como está',
    onNowFavoritesOnly:
      'Solo canales favoritos: desactivado, «Transmitiendo ahora» muestra todos los canales, sus favoritos primero',
    trackChoices: 'Olvidar todas las pistas y versiones elegidas y dejar de recordar las versiones',
    appPreferences:
      'Las preferencias que las aplicaciones de Jellyfin guardaron en tu cuenta: idiomas y modo del audio y los subtítulos, preferencias de la pantalla de inicio y de visualización',
    browserSettings:
      'Los ajustes del reproductor web guardados en cada navegador, como su tema de visualización, su CSS personalizado, su salvapantallas y sus fondos: olvidados la próxima vez que el reproductor web se cargue en él',
    kept: 'Lo que has visto, tus favoritos, tus puntos de reanudación, tus conexiones e importaciones se mantienen.',
    confirm: 'Restablecer',
    resetting: 'Restableciendo…',
    done: 'Se han restablecido tus preferencias.',
  },
  importTitles: {
    notFound: (count: number) =>
      count === 1 ? '1 título no encontrado' : `${count} títulos no encontrados`,
    linkedCount: (count: number) =>
      count === 1 ? '1 título vinculado' : `${count} títulos vinculados`,
    title: (source: string) => `Títulos no encontrados: ${source}`,
    help: 'Vincule uno a su título en IMDb o TMDB: lo que importaría se añade al momento, y de nuevo en cada importación posterior.',
    none: 'No queda ningún título en esta lista.',
    trackerReasons: {
      not_found: 'No está en Polyfin',
      not_mapped: 'Polyfin no lo identificó',
    },
    morePlaces: (count: number) => `y ${count} más`,
    fieldLabel: (title: string) => `Vincular ${title} con`,
    fieldHint: 'Un id de IMDb o TMDB, o la dirección del título en IMDb o TMDB',
    placeholder: 'tt1234567, tmdb:123…',
    link: 'Vincular',
    linkedTo: (title: string, by: string | null) =>
      by === null ? `Vinculado a ${title}.` : `Vinculado a ${title} por ${by}.`,
    marksStay:
      'Quitar el vínculo lo detiene en las importaciones posteriores. Las marcas ya puestas se quedan.',
    unlink: 'Quitar el vínculo',
    linked: (title: string, target: string) => `${title} está vinculado a ${target}.`,
    unlinked: (title: string) =>
      `Se quitó el vínculo de ${title}. Las marcas ya puestas se quedan.`,
    errors: {
      invalid_target:
        'Introduzca un id de IMDb (tt…), un id de TMDB o la dirección de un título en IMDb o TMDB.',
      kind_mismatch:
        'Este título es de otro tipo: vincule una película a una película, y una serie o un episodio a una serie.',
      target_not_found: 'Ningún título tiene este id de TMDB.',
    },
    sectionTitle: 'Títulos no encontrados',
    sectionHelp:
      'Los títulos que las importaciones de este usuario no encontraron, por importación. Vincule uno a su título en IMDb o TMDB: se aplica al momento, y de nuevo en las importaciones posteriores.',
    sectionNone: 'Sus importaciones encontraron todos los títulos.',
  },
  playlistImports: {
    help: 'Importe una playlist desde un archivo, ListenBrainz, Last.fm o Spotify. Polyfin busca cada canción en las carpetas de música de este servidor y luego en sus addons de música: solo se añaden las canciones que encuentra allí. Usted revisa lo que encontró antes de guardar la playlist, y una playlist de un servicio puede seguirlo, cada día o cada semana.',
    newTitle: 'Importar una playlist',
    source: 'Desde',
    sources: {
      file: 'Un archivo',
      listenbrainz: 'ListenBrainz',
      lastfm: 'Last.fm',
      spotify: 'Spotify',
    },
    forUser: 'Playlist de',
    forUserHelp:
      'Como administrador, puede importar una playlist para otro usuario: pasa a ser suya.',
    myself: (name: string) => `${name} (usted)`,
    file: 'Archivo CSV o XSPF',
    fileHelp: (size: string) =>
      `Un archivo CSV con una columna de título y otra de artista, y opcionalmente álbum, duración e ISRC, o una playlist XSPF; ${size} como máximo.`,
    choose: 'Elegir un archivo',
    chooseAnother: 'Elegir otro archivo',
    tooLarge: (size: string) => `Este archivo supera ${size}.`,
    import: 'Importar',
    importing: 'Importando…',
    started: 'Importación iniciada. Polyfin busca sus canciones.',
    listenBrainzUser: 'Nombre de usuario de ListenBrainz o enlace de una playlist',
    listenBrainzHelp:
      'Un nombre de usuario lista sus playlists públicas y las que ListenBrainz hizo para él. El enlace de una playlist la importa enseguida. Las playlists privadas no se pueden leer.',
    findPlaylists: 'Buscar playlists',
    noPlaylists: 'No se encontró ninguna playlist pública.',
    lastFmUser: 'Nombre de usuario de Last.fm',
    lastFmWhat: 'Canciones',
    lastFmLoved: 'Temas favoritos',
    lastFmTop: 'Temas más escuchados',
    lastFmPeriod: 'Periodo',
    lastFmPeriods: {
      overall: 'Desde siempre',
      '7day': 'Últimos 7 días',
      '1month': 'Último mes',
      '3month': 'Últimos 3 meses',
      '6month': 'Últimos 6 meses',
      '12month': 'Últimos 12 meses',
    } as Record<string, string>,
    lastFmCount: 'Cuántas',
    lastFmHelp:
      'Polyfin consulta Last.fm con la clave de API de este servidor, una petición por segundo. Una playlist de mil canciones se lee en unos segundos.',
    lastFmOff:
      'Last.fm no está configurado en este servidor: un administrador guarda su clave de API en Ajustes › Seguimiento.',
    spotifyOff:
      'Spotify no está configurado en este servidor: un administrador registra una aplicación de Spotify y guarda su Client ID en Ajustes › Seguimiento.',
    spotifyHelp:
      'Conecte su cuenta de Spotify para importar sus propias playlists, aquellas en las que colabora y sus Canciones que te gustan. Spotify no da las canciones de las playlists que solo sigue.',
    connectSpotify: 'Conectar Spotify',
    connecting: 'Abriendo Spotify…',
    connectedAs: (account: string) => `Conectado a Spotify como ${account}.`,
    disconnect: 'Desconectar',
    disconnected: 'Spotify está desconectado.',
    spotifyProblem: 'Spotify rechazó la última petición: vuelva a conectarse.',
    likedSongs: 'Canciones que te gustan',
    kinds: {
      own: 'Suya',
      collaborative: 'Colaborativa',
      made_for: 'Hecha para este usuario',
      liked: 'Sus canciones guardadas',
    },
    songs: (count: number) => (count === 1 ? '1 canción' : `${count} canciones`),
    by: (owner: string) => `de ${owner}`,
    listTitle: 'Playlists importadas',
    none: 'Todavía no se ha importado ninguna playlist.',
    states: {
      reading: 'Leyendo',
      matching: 'Buscando canciones',
      ready: 'Por revisar',
      saved: 'Guardada',
      failed: 'Fallida',
    },
    forName: (name: string) => `para ${name}`,
    progress: (done: number, total: number) => `${done} de ${total} canciones buscadas`,
    progressLabel: 'Canciones buscadas',
    counts: (matched: number, likely: number, notFound: number) =>
      `${matched} ${matched === 1 ? 'encontrada' : 'encontradas'}, ${likely} ${likely === 1 ? 'probable' : 'probables'}, ${notFound} ${notFound === 1 ? 'no encontrada' : 'no encontradas'}`,
    preview: 'Revisar y guardar',
    discard: 'Descartar',
    discarded: 'La importación se descartó.',
    forget: 'Olvidar la fuente',
    forgotten: 'La playlist ya no sigue su fuente.',
    follow: 'Seguir la fuente',
    follows: {
      '': 'Sin seguir',
      daily: 'Cada día',
      weekly: 'Cada semana',
    },
    followHelp:
      'Polyfin vuelve a leer la fuente: las canciones nuevas se añaden al final y las que ya no están se quitan. Las canciones que usted añadió, quitó o eligió quedan como las dejó.',
    onlyImporter: (name: string | null) =>
      name !== null
        ? `Solo ${name} puede hacer que esta playlist siga a Spotify o sincronizarla: se importó con la cuenta de Spotify de ${name}.`
        : 'Esta playlist ya no puede seguir a Spotify ni sincronizarse: la cuenta que la importó ya no existe.',
    syncNow: 'Sincronizar ahora',
    syncStarted: 'Sincronización iniciada.',
    syncing: 'Sincronizando…',
    stopFollowing: 'Dejar de seguir',
    stopped: 'La playlist ya no sigue su fuente.',
    followSaved: 'Guardado.',
    lastSync: 'Última sincronización',
    neverSynced: 'Aún no sincronizada.',
    syncResult: (added: number, removed: number, unmatched: number) =>
      `${added} ${added === 1 ? 'añadida' : 'añadidas'}, ${removed} ${removed === 1 ? 'quitada' : 'quitadas'}, ${unmatched} ${unmatched === 1 ? 'no encontrada' : 'no encontradas'}`,
    nextSync: 'Próxima sincronización',
    syncFailed: 'La última sincronización falló',
    previewTitle: (name: string) => `Revisar ${name}`,
    previewHelp:
      'Las canciones encontradas son seguras: el mismo ISRC, o el mismo título y artista y una duración con 3 segundos de diferencia como mucho. Las probables se acercan: revíselas, elija otra canción o déjelas fuera. Las canciones no encontradas quedan fuera de la playlist, salvo que las encuentre con Buscar la canción.',
    filters: {
      all: 'Todas',
      matched: 'Encontradas',
      likely: 'Probables',
      not_found: 'No encontradas',
      left_out: 'Dejadas fuera',
    },
    filtersLabel: 'Entradas mostradas',
    noEntries: 'No hay ninguna entrada aquí.',
    statuses: {
      matched: 'Encontrada',
      likely: 'Probable',
      not_found: 'No encontrada',
    },
    leftOutPill: 'Dejada fuera',
    pickedPill: 'Su elección',
    song: 'Canción',
    musicFolder: 'Carpeta de música',
    addon: 'Addon de música',
    leaveOut: 'Dejar fuera',
    putBack: 'Volver a incluir',
    takeBack: 'Recuperar la canción encontrada',
    findSong: 'Buscar la canción',
    findSongOf: (title: string) => `Buscar la canción de ${title}`,
    searchSong: 'Canción que buscar',
    search: 'Buscar',
    searchingSongs: 'Buscando en las carpetas de música y los addons de música…',
    noSongFound: 'No se encontró ninguna canción. Pruebe con otras palabras.',
    songsFound: (count: number) =>
      count === 1 ? '1 canción encontrada' : `${count} canciones encontradas`,
    currentSong: 'Elegida',
    pickSong: 'Elegir',
    pickSongNamed: (title: string) => `Elegir ${title}`,
    name: 'Nombre de la playlist',
    save: 'Guardar la playlist',
    saving: 'Guardando…',
    saved: (name: string) => `${name} está guardada.`,
    savedFor: (name: string) => `Se guarda como playlist de ${name}.`,
    close: 'Cerrar',
    ownTitle: 'Sus playlists',
    ownHelp:
      'Las playlists que son suyas, creadas en sus aplicaciones o importadas aquí. Eliminar una la elimina en todas las aplicaciones, también para los usuarios con quienes está compartida.',
    noOwn: 'Todavía no tiene ninguna playlist.',
    importedFrom: {
      file: 'Importada de un archivo',
      listenbrainz: 'Importada de ListenBrainz',
      lastfm: 'Importada de Last.fm',
      spotify: 'Importada de Spotify',
    },
    emptyPlaylist: 'Vacía',
    created: 'Creada',
    deletePlaylist: 'Eliminar',
    deletePlaylistNamed: (name: string) => `Eliminar ${name}`,
    deleting: 'Eliminando…',
    deleteTitle: (name: string) => `¿Eliminar la playlist ${name}?`,
    deleteBody:
      'Se elimina en todas las aplicaciones, también para los usuarios con quienes está compartida. No se puede deshacer.',
    deleteImportedBody:
      'Se elimina en todas las aplicaciones, también para los usuarios con quienes está compartida, y su importación se olvida: ya no sigue su fuente. No se puede deshacer.',
    playlistDeleted: (name: string) => `${name} está eliminada.`,
    problems: {
      not_found: 'La fuente no tiene esa playlist o ese usuario.',
      private: 'Esta playlist es privada: solo se pueden leer las públicas.',
      unreachable: 'No se pudo contactar con el servicio. Inténtelo más tarde.',
      no_key: 'Last.fm no está configurado en este servidor.',
      invalid_key: 'Last.fm rechazó la clave de API de este servidor.',
      not_connected: 'Spotify no está conectado o rechazó la conexión: vuelva a conectarse.',
      empty: 'Esta playlist no tiene canciones.',
      too_many_entries: 'Esta playlist tiene demasiadas canciones.',
      too_many_playlists:
        'Este usuario tiene tantas playlists como Polyfin permite (200): elimine una y luego guarde.',
      playlist_gone: 'La playlist desapareció de su fuente.',
      internal: 'Polyfin encontró un error. Consulte el registro del servidor.',
    } as Record<string, string>,
    errors: {
      too_many_imports: 'Tiene 20 importaciones sin guardar: guarde o descarte algunas primero.',
      unreadable_file: 'Este archivo no se pudo leer como una playlist CSV o XSPF.',
      too_many_entries: 'Este archivo tiene demasiadas canciones.',
      file_too_large: 'Este archivo es demasiado grande.',
      spotify_unavailable: 'Spotify no está configurado en este servidor.',
      invalid_redirect:
        'Spotify solo devuelve los navegadores a una dirección https, o a 127.0.0.1: la dirección pública de este servidor en Ajustes › Notificaciones, o sin ella la dirección en la que abrió Polyfin, debe ser una de ellas.',
      invalid_code: 'La respuesta de Spotify ya no es válida: vuelva a conectarse.',
      invalid_state: 'La importación cambió mientras tanto. Recargue la página.',
    } as Record<string, string>,
    returning: 'Conectando Spotify…',
    connected: 'Spotify está conectado.',
    refused: 'Spotify no fue permitido: no se conectó nada.',
  },
}

export default account
