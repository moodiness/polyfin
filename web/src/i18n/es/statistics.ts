import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
    diagnostics: {
      title: 'Diagnóstico',
      help: (limit: number) =>
        `Hasta ${limit} solicitudes PlaybackInfo de las últimas 24 horas, borradas al reiniciar. Las aplicaciones pueden consultar un título sin reproducirlo.`,
      refresh: 'Actualizar',
      allApps: 'Todas las aplicaciones',
      empty: 'Sin solicitudes',
      emptyHint: 'Abre un título en una aplicación Jellyfin y actualiza esta vista.',
      requests: 'Solicitudes',
      errors: 'Fallos',
      confirmed: 'Reproducciones notificadas',
      switches: 'Cambios de fuente',
      timings: 'Tiempos de inicio',
      stage: 'Etapa',
      samples: 'Muestras',
      median: 'Mediana',
      preparation: 'Fuente seleccionada',
      firstByte: 'Primer byte de contenido enviado',
      report: 'Primer informe de la aplicación',
      explanation:
        'Cada paso de preparación muestra su propia duración. La selección incluye el análisis. La espera del contenido comienza al solicitar el archivo o segmento. Los demás tiempos empiezan con PlaybackInfo. Solo cuentan las etapas observadas. El primer byte puede preceder a la primera imagen. P95 abarca el 95 % de las muestras.',
      changes: {
        title: 'Cambios recientes en la reproducción',
        compare: 'Comparar solicitudes',
        hide: 'Ocultar comparación',
        latest: 'Últimas solicitudes',
        previous: 'Solicitudes anteriores',
        failures: (now: number, before: number, n: number) =>
          `Fallaron ${now} de las últimas ${n} solicitudes, frente a ${before} de las ${n} anteriores.`,
        timing: (now: string, before: string, n: number) =>
          `La mediana de las últimas ${n} solicitudes subió a ${now} ms, frente a ${before} ms en las ${n} anteriores.`,
        mixed: 'Abre las solicitudes fallidas para ver cada error y la comprobación sugerida.',
        preparation: 'Compara las versiones probadas y la duración de cada etapa de preparación.',
        lookupMs:
          'La comprobación del título y de los permisos tarda más. Revisa la carga del servidor y los tiempos de respuesta de la base de datos.',
        sourcesMs:
          'La búsqueda de fuentes tarda más. Comprueba cuánto tardan la biblioteca o los complementos en devolver las versiones.',
        selectionMs:
          'La selección tarda más. Compara el número de versiones probadas y el tiempo de análisis.',
        mediaWaitMs:
          'Comprueba el tiempo de respuesta de la fuente y, si hay conversión, la carga del transcodificador.',
      },
      recent: 'Solicitudes recientes',
      all: 'Todas',
      noFailures: 'Ningún fallo en esta selección.',
      lookup: 'Título y permisos',
      sources: 'Búsqueda de fuentes',
      selection: 'Selección con análisis',
      analysis: 'Análisis de la última versión incluido',
      mediaWait: 'De la solicitud del contenido al primer byte',
      stop: 'Fin de sesión',
      tries: 'Versiones probadas',
      switched: 'Cambio de fuente',
      unknown: 'Título desconocido',
      states: {
        prepared: 'Preparada',
        served: 'Datos enviados',
        reported: 'Notificada',
        stopped: 'Detenida',
        failed: 'Fallida',
        cancelled: 'Cancelada',
      },
      helpFor: {
        app_error:
          'La aplicación indicó un error de reproducción. Prueba otra aplicación u otra pista para este título.',
        no_compatible_stream:
          'No hay un flujo compatible. Comprueba las versiones del título y los permisos de conversión del usuario.',
        limit:
          'Se alcanzó un límite de reproducción o del proveedor. Comprueba los flujos activos antes de volver a intentarlo.',
        stream_error: 'Flujo interrumpido. Comprueba la fuente y el transcodificador en Salud.',
        unreleased: 'El título espera su estreno digital. Comprueba la fecha.',
        timeout:
          'Se agotó el tiempo de la aplicación. Prueba otra versión o consulta el torrent en Salud.',
        request_error:
          'Falló la preparación. Consulta el registro del servidor a la hora de la solicitud.',
      },
    },
    title: 'Estadísticas',
    description:
      'Cómo se usa el servidor: horas vistas y escuchadas, los títulos, canciones, aplicaciones y dispositivos, y cómo llegan los vídeos a las aplicaciones. No se cuentan los audiolibros.',
    shown: 'Mostrar',
    shownNames: { video: 'Vídeos', music: 'Música' },
    period: 'Periodo',
    periods: { '7d': '7 días', '30d': '30 días', year: 'Año', all: 'Todo' },
    user: 'Usuario',
    allUsers: 'Todos los usuarios',
    exportCsv: 'Exportar CSV',
    historyOff: {
      server:
        'El historial de reproducción está desactivado: no se cuentan las nuevas reproducciones.',
      own: 'El historial de reproducción está desactivado en este servidor: no se cuentan las nuevas reproducciones.',
    },
    openSettings: 'Abrir Ajustes › Reproducción',
    empty: {
      video: 'No hay reproducciones en este periodo',
      music: 'No hay escuchas en este periodo',
    },
    emptyHint: {
      video:
        'Los vídeos reproducidos durante al menos 10 segundos en una aplicación de Jellyfin aparecen aquí cuando se detienen.',
      music:
        'Una canción cuenta una vez reproducida la mitad de su duración o 4 minutos, como para los scrobbles. Las canciones escuchadas aparecen aquí cuando se detienen.',
    },
    figures: {
      played: 'Horas vistas',
      plays: 'Reproducciones',
      users: 'Usuarios',
      sent: 'Datos enviados',
      received: 'Datos recibidos',
    },
    receivedHelp:
      'Los datos recibidos son lo que todo el servidor leyó de sus fuentes en los días del periodo. No cuentan las lecturas que respondió la caché de fuentes.',
    perDay: 'Horas vistas por día',
    perMonth: 'Horas vistas por mes',
    perUser: 'Horas vistas por usuario',
    movies: 'Películas más reproducidas',
    series: 'Series más reproducidas',
    channels: 'Canales más reproducidos',
    apps: 'Aplicaciones',
    devices: 'Dispositivos',
    methods: 'Cómo se reproducen los vídeos',
    methodNames: {
      direct_play: 'Reproducción directa',
      direct_stream: 'Remux',
      conversion: 'Conversión',
      video_conversion: 'Conversión de vídeo',
      audio_conversion: 'Conversión de audio',
      '': 'Desconocido',
    },
    hours: 'Horas de más actividad',
    hoursHelp: 'Horas vistas en cada hora de la semana, en su zona horaria.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}: ${time}`,
    plays: (count: number) => (count === 1 ? '1 reproducción' : `${count} reproducciones`),
    users: (count: number) => (count === 1 ? '1 usuario' : `${count} usuarios`),
    share: (percent: string) => `${percent} de las reproducciones`,
    none: 'Ninguno en este periodo.',
    unknownApp: 'Aplicación desconocida',
    unknownDevice: 'Dispositivo desconocido',
    bar: (label: string, time: string) => `${label}: ${time}`,
    history: 'Reproducciones recientes',
    historyEmpty: 'No hay reproducciones en este periodo.',
    columns: {
      played: 'Tiempo visto',
      sent: 'Datos enviados',
    },
    appOn: (app: string, device: string) => (app && device ? `${app} en ${device}` : app || device),
    shared: 'Compartido',
    sharedHelp: 'Reproducido por un invitado mediante un enlace para compartir',
    sharedLink: 'Enlace compartido',
    webBrowser: 'Navegador web',
    showMore: 'Mostrar más',
    loadingMore: 'Cargando…',
    music: {
      figures: { played: 'Horas escuchadas', listens: 'Escuchas' },
      perDay: 'Horas escuchadas por día',
      perMonth: 'Horas escuchadas por mes',
      perUser: 'Horas escuchadas por usuario',
      artists: 'Artistas más escuchados',
      albums: 'Álbumes más escuchados',
      songs: 'Canciones más escuchadas',
      hours: 'Cuándo suena la música',
      hoursHelp:
        'Horas escuchadas en cada hora de la semana, en su zona horaria. Cada canción cuenta en la hora en que empezó.',
      listens: (count: number) => (count === 1 ? '1 escucha' : `${count} escuchas`),
      history: 'Escuchas recientes',
      historyEmpty: 'No hay escuchas en este periodo.',
      columns: { played: 'Escuchado' },
    },
  },
}

export default statistics
