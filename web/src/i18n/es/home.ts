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
      'Inicie sesión en una aplicación de televisión o de móvil sin escribir su contraseña: elija Quick Connect en una aplicación de Jellyfin, o abra la aplicación de Silo en un televisor, y, a continuación, introduzca el código que se muestra.',
    code: 'Código de Quick Connect',
    codeHint: 'Los códigos caducan a los 10 minutos.',
    lookingUp: 'Buscando el dispositivo…',
    requestTitle: 'Dispositivo pendiente de aprobación',
    device: 'Dispositivo',
    app: 'Aplicación',
    requested: 'Solicitado',
    address: 'Dirección',
    network: {
      own: 'Su dirección',
      local: 'Su red local',
      other: 'Otra red',
    },
    claims:
      'El propio dispositivo indica su nombre y su aplicación. La dirección es aquella desde la que Polyfin recibió la solicitud.',
    otherNetwork:
      'Este dispositivo hace la solicitud desde una red distinta de la suya. Apruébelo solo si este inicio de sesión lo ha empezado usted mismo, en un dispositivo que tiene delante.',
    site: 'Página web',
    hiddenSite: 'Una página que oculta su dirección',
    fromWebPage:
      'Una página web ha pedido este inicio de sesión, no una aplicación en un dispositivo. El script del navegador de Polyfin nunca lo pide desde una página web: si está iniciando sesión desde su menú, este no es su código. No lo apruebe a menos que esté seguro de quién lo pidió.',
    linked:
      'Ha llegado aquí desde un enlace o un código QR. Para aprobar este dispositivo, escriba el código que se muestra en su pantalla.',
    linkedHint:
      'Escriba el código que muestra el dispositivo. Los códigos caducan a los 10 minutos.',
    identity:
      'Su cuenta usa el inicio de sesión en dos pasos, y este dispositivo iniciará sesión sin él. Confirme que es usted.',
    approve: 'Aprobar e iniciar sesión en este dispositivo',
    approving: 'Aprobando…',
    approved: (device: string, user: string) => `${device} ha iniciado sesión como ${user}.`,
    another: 'Aprobar otro dispositivo',
    steps: [
      'En el dispositivo, elija Quick Connect en una aplicación de Jellyfin, o abra la aplicación de Silo en un televisor.',
      'Escriba aquí el código que se muestra: 6 dígitos en Jellyfin, 8 en Silo.',
      'Compruebe el dispositivo y, a continuación, apruébelo.',
    ],
    stepsLabel: 'Cómo funciona',
  },
  notFound: {
    title: 'Página no encontrada',
    description: 'Esta página no existe.',
    home: 'Volver a la página de inicio',
  },
  dashboard: {
    whatsNew: {
      title: 'Novedades',
      new: 'Sin leer',
      installed: 'Versión instalada',
      all: 'Todas las versiones',
      highlights: {
        '0.195.0':
          'Las aplicaciones de TV tienen más tiempo para recuperar versiones tras la reproducción. En Versiones puedes abrir la ficha exacta que pidió el televisor. El reparto y el equipo se actualizan más rápido si no hay cambios. Una lista de Xtream no válida ya no sustituye tus canales.',
        '0.194.0':
          'Actualizar el mismo catálogo en varios dispositivos a la vez es más rápido. Android TV recibe la lista de versiones al abrir la ficha por primera vez. Si el reproductor cambia del identificador del episodio al del archivo, los subtítulos siguen activos en los próximos episodios.',
        '0.193.0':
          'Los episodios vistos y en pausa se cargan más rápido al abrir una serie o temporada. Al pedir solo películas en «Seguir viendo», se omiten los episodios conocidos. Los servidores de 32 bits ya admiten páginas muy grandes.',
        '0.192.0':
          'Los filtros de «Seguir viendo» son más rápidos con historiales largos. Las series ocultas ya no hacen que se repitan episodios entre páginas. Los canales de TV en directo se reparten mejor el espacio para retroceder.',
        '0.191.0':
          'Si tienes un historial largo, la lista de episodios vistos de una serie o temporada se carga más rápido. Lo mismo ocurre con «Seguir viendo» cuando una aplicación solicita los títulos de una sola biblioteca.',
        '0.190.0':
          'Filtrar episodios por edad requiere menos consultas. El diagnóstico de TV compara las versiones enviadas en la ficha y al reproducir. Los canales se pueden volver a asociar aunque otra guía no esté disponible.',
        '0.189.0':
          'Las aplicaciones que necesitan subtítulos incrustados en el vídeo ya pueden mostrar pistas ASS y SSA. Con las copias de Xtream activadas, una película guardada con su ID de IMDb puede encontrar su versión mediante TMDB y aparecer una sola vez en la búsqueda.',
        '0.188.0':
          'Si un complemento deja de responder, Polyfin vuelve a intentar cargar los episodios de «A continuación» y «Próximamente» al cabo de diez minutos. La comprobación de los canales con varias guías de TV es más rápida.',
        '0.187.0':
          'Reproduce la versión elegida mientras los demás complementos siguen buscando. Las fichas necesitan menos consultas a la base de datos. Al volver a programar una grabación cancelada se aplican los nuevos ajustes.',
        '0.186.0':
          'La búsqueda, los catálogos combinados y las listas inteligentes agrupan las fichas de una misma película o serie. Cuando un catálogo vincula IMDb y TMDB, puedes ver las versiones de ambos identificadores en la misma ficha.',
        '0.185.0':
          'El orden por fecha de incorporación se mantiene al cargar el catálogo. Los reproductores DLNA cargan las fichas por lotes. Al combinar las filas, la carpeta guardada «A continuación» ya no repite los episodios.',
        '0.184.0':
          'La guía de TV se actualiza más rápido en los canales con Replay. Las páginas ya cargadas siguen disponibles al desplazarte y el total de títulos es correcto aunque la última página esté llena.',
        '0.183.0':
          'Polyfin conserva la guía y vuelve a solicitar las listas de canales que faltan. El recuento de episodios por temporada y el guardado del progreso son más rápidos. Ya puedes usar un servidor externo con PostgreSQL 19.',
        '0.182.0':
          'Si terminaste un episodio ayer, en «Seguir viendo» el siguiente aparece antes que una película que pausaste el mes pasado.',
        '0.181.0':
          'En Mi cuenta › A continuación ya puedes combinar «Seguir viendo» y «A continuación» en todas tus aplicaciones. El administrador puede elegir el valor predeterminado en Ajustes › General.',
        '0.180.0':
          'Si tu aplicación no puede mostrar una pista de subtítulos, Polyfin conserva tu elección para el siguiente episodio. Si ya te ocurrió con una serie, vuelve a elegir la pista en una aplicación compatible.',
        '0.179.0':
          'En Versiones, compara la lista que envió Polyfin con lo que muestra y reproduce el televisor. Una lista de Xtream mal cerrada ya no elimina canales. Activar otro catálogo mantiene los reintentos programados.',
        '0.178.0':
          'En Mi cuenta › A continuación puedes reunir en una fila las películas y los episodios que empezaste y los siguientes episodios de tus otras series. El reproductor web mantiene las dos filas separadas de forma predeterminada.',
        '0.177.0':
          'Un aviso tardío de otro dispositivo ya no sustituye tu última elección de versión. Las guías de TV cortas se actualizan antes al cambiar de guía. Los catálogos grandes usan menos memoria y puedes volver a abrir la configuración desde Inicio.',
        '0.176.0':
          'Si una temporada también aparece como serie independiente, «A continuación» omite los episodios que ya viste en la otra ficha. Se conservan el historial y los puntos de reanudación.',
        '0.175.0':
          'La guía de TV sigue los cambios de nombre de los canales y muestra la programación de las demás secciones. Tras un fallo del complemento, las aplicaciones de TV pueden recuperar las versiones que tardan en llegar. Abrir una vista previa sin verla conserva tu elección en los demás dispositivos.',
        '0.174.0':
          'Polyfin lee más rápido los créditos de los catálogos y conserva el orden de las versiones cuando sigue siendo válido. Si todos los canales coinciden por identificador, deja de buscar en otras guías de TV. Las listas largas se filtran más rápido.',
        '0.173.0':
          'En el teléfono, Guardar y Descartar cambios permanecen encima del teclado. Puedes filtrar listas largas sin perder de vista el resultado seleccionado al girar el teléfono. Si el servidor rechaza un valor, el formulario vuelve al campo que debes corregir.',
        '0.172.0':
          'El estado del sistema muestra qué solicitudes a las extensiones fallaron aunque la conexión vuelva a funcionar. Si la página del catálogo está vacía, Polyfin respeta la espera que pide la fuente. Cuando Silo guarda el progreso en el dispositivo, se conserva el punto de reanudación de la biblioteca.',
        '0.171.0':
          'Las listas de episodios y los catálogos ordenados se cargan más rápido. Si eliges un archivo, la reproducción puede empezar en cuanto su fuente lo confirme, aunque otras fuentes tarden en responder.',
        '0.170.0':
          'Si GitHub no encuentra un Mac disponible para compilar Polyfin Desktop, la compilación se reintenta automáticamente. Se mantienen todas las comprobaciones de los instaladores.',
        '0.169.0':
          'Cuando vuelve a estar disponible una sección del complemento de TV, Polyfin coteja sus canales con la guía guardada. El informe indica cuántos canales puede ver tu perfil y cuántos tienen un programa en emisión.',
        '0.168.0':
          'Abrir un título en Moonfin ya no acorta la espera al actualizar la lista en Android TV. En Versiones, compruebe si se envió la opción guardada a la aplicación de TV y en qué posición.',
        '0.167.0':
          'En el teléfono, los menús se abren en la página actual. Borre la búsqueda en los ajustes para volver a sus cambios. Cuando la lista de canales vuelve a estar disponible, la TV en directo puede reutilizar la guía guardada.',
        '0.166.0':
          'En el teléfono, abra Secciones junto al buscador para ir a cualquier sección de los ajustes. Puede buscar un ajuste con las palabras en cualquier orden.',
        '0.165.0':
          'Si un complemento de TV cambia los identificadores de sus canales, Polyfin los vincula con la guía guardada. Tras una interrupción, las búsquedas simultáneas comparten la primera respuesta.',
        '0.164.0':
          'El informe de la guía IPTV muestra cuántos canales puede ver tu perfil y cuántos tienen un programa en emisión. Inicio puede usar otra guía aunque los canales tarden en cargar.',
        '0.163.0':
          'Las apps de TV pueden mostrar desde el principio las versiones que tardan en llegar, incluida la que guardaste. La guía se actualiza antes y un filtro permite localizar canales sin programa en curso.',
        '0.162.0':
          'La disponibilidad del catálogo avisa cuando falla una fuente y conserva los títulos de las demás. Si un fallo deja la página vacía, Polyfin vuelve a intentarlo una vez al cabo de cinco segundos.',
        '0.161.0':
          'El catálogo puede comprobar una película o una serie que ya conoce mientras carga las demás listas de episodios. Si una fuente alcanza su límite de solicitudes, puedes actualizar los resultados unos segundos después.',
        '0.160.0':
          'Ahora puedes revisar y copiar informes anónimos sobre los huecos en la guía de TV, los canales IPTV, las versiones que faltan y los complementos lentos.',
        '0.159.0':
          'Si hay un hueco en la guía de TV, el inicio y la parrilla pueden mostrar el programa actual de otra guía del mismo canal. El siguiente programa conserva su horario.',
        '0.158.0':
          'Android TV y Moonfin pueden leer partes de vídeos HTTPS directamente desde fuentes compatibles para ahorrar ancho de banda del servidor. Puedes activar esta opción en los ajustes de reproducción.',
        '0.157.0':
          'Las listas inteligentes ahora muestran los géneros, años y etiquetas de los títulos que puedes ver. Combina los filtros para encontrar una película en varias bibliotecas.',
        '0.156.0':
          'El catálogo indica cuándo volver a comprobar la disponibilidad. Tras reiniciar el servidor, si el reproductor se detiene sin enviar la posición, se conserva el punto de reanudación.',
        '0.155.0':
          'El catálogo muestra la primera versión compatible mientras responden las demás fuentes. Si una fuente falla temporalmente, actualizar la página evita repetir la misma consulta de inmediato.',
        '0.154.0':
          'Polyfin recuerda la versión reproducida aunque la aplicación vuelva a consultar la ficha. Las guías de TV cortas se actualizan antes y Moonfin puede esperar las versiones que faltan al volver a abrir un título.',
        '0.153.0':
          'Consulta los últimos cambios desde el inicio. Este navegador recuerda qué versiones ha leído cada administrador.',
        '0.152.0':
          'Si una fuente está ocupada, Polyfin puede volver a convertir los subtítulos de imagen en la siguiente reproducción tras la espera. Los demás archivos siguen disponibles.',
        '0.151.0':
          'La versión elegida se inicia sin esperar a los complementos más lentos. Polyfin también detecta los archivos copiados en carpetas nuevas de un recurso SMB.',
        '0.150.0':
          'Al buscar o abrir una temporada, Polyfin comprueba primero los títulos con enlaces recientes. También puedes explorar los canales de TV en directo por categoría.',
        '0.149.0':
          'Los menús con muchas versiones se abren más rápido. Si un complemento está ocupado, Polyfin sigue actualizando las fuentes de otros servidores.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Buenas noches' : hour >= 12 ? 'Buenas tardes' : 'Buenos días'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'No se está reproduciendo nada' : playing === 1 ? 'Una reproducción en curso' : `${playing} reproducciones en curso`}${
          problems === 0
            ? ' y nada que revisar. Todo funciona con normalidad.'
            : problems === 1
              ? ', y una cosa que revisar.'
              : `, y ${problems} cosas que revisar.`
        }`,
      description:
        'Lo que se está reproduciendo en el servidor y lo que ha ocurrido recientemente.',
      conversions: 'Conversiones de vídeo',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} de ${limit}` : `${count} en curso · sin límite`,
      bandwidth: 'Ancho de banda',
      sentToApps: 'enviados a las aplicaciones',
      receivedFromSources: 'recibidos de las fuentes',
      notCounted: (plays: number) =>
        plays === 1
          ? 'Una aplicación lee su fuente directamente: sus datos no se cuentan.'
          : `${plays} aplicaciones leen su fuente directamente: sus datos no se cuentan.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Periodo',
        /** The choices of the period, short, as buttons; `periods` names them in full. */
        ranges: {
          '15m': '15 min',
          '1h': '1 h',
          '6h': '6 h',
          '24h': '24 h',
        } as Record<string, string>,
        periods: {
          '15m': 'Últimos 15 minutos',
          '1h': 'Última hora',
          '6h': 'Últimas 6 horas',
          '24h': 'Últimas 24 horas',
        } as Record<string, string>,
        chart: 'Ancho de banda en el periodo',
        /** Read by screen readers with the chart. */
        chartHelp: 'Las flechas izquierda y derecha leen cada momento.',
        sentTotal: 'Enviados a las aplicaciones en el periodo:',
        receivedTotal: 'Recibidos de las fuentes en el periodo:',
        /** Shown before the period's totals. */
        periodTotal: 'Total del periodo',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Sin registrar',
      },
      uptime: 'En funcionamiento desde hace',
      problems: 'Para revisar',
      problemsEmpty: 'Nada que revisar',
      problemsEmptyHelp:
        'Polyfin supervisa sus discos, fuentes, guías, copias de seguridad y tareas. Todo lo que requiera su atención aparecerá aquí.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'Nueva versión',
      update: (version: string, running: string) =>
        `Polyfin ${version} está disponible. Este servidor ejecuta la versión ${running}.`,
      releaseNotes: 'Notas de la versión',
      open: 'Abrir',
      openHealth: 'Abrir Estado del sistema',
      serverTitle: 'Estado del servidor',
      version: 'Versión',
      database: 'Base de datos',
      databaseSize: (size: string) => `${size} en disco`,
      cache: 'Caché',
      cacheOf: (limit: string) => `de ${limit}`,
      cacheNoLimit: 'sin límite',
      cacheOff: 'Desactivada',
      cacheUnit: 'Caché en uso',
      graphics: 'Tarjeta gráfica',
      graphicsNone: 'Ninguna',
      graphicsCpu: 'Las conversiones usan el procesador',
      hdrSupported: 'HDR compatible',
    },
    getStarted: {
      title: 'Primeros pasos',
      progress: (done: number, total: number) => `${done} de ${total} pasos hechos`,
      next: 'Siguiente',
      showSteps: (count: number) => `Los ${count} pasos`,
      hideSteps: 'Ocultar los pasos',
      reopen: 'Mostrar los pasos de configuración',
      skip: 'Omitir este paso',
      restore: 'Restaurar los pasos omitidos',
      dismiss: 'Ocultar',
      done: 'Hecho',
      todo: 'Pendiente',
      steps: {
        metadata: {
          title: 'Añadir un addon de metadatos',
          help: 'Da a los títulos sus pósteres, resúmenes y episodios.',
        },
        library: {
          title: 'Elegir sus bibliotecas',
          help: 'Los catálogos de sus fuentes que las aplicaciones muestran como bibliotecas.',
        },
        users: {
          title: 'Crear usuarios o un enlace de invitación',
          help: 'Una cuenta para cada persona con la que comparte Polyfin.',
        },
        backups: {
          title: 'Hacer una copia de seguridad de la base de datos cada día',
          help: 'Una copia de las cuentas, los ajustes y lo que cada uno ha visto.',
        },
        secretKey: {
          title: 'Definir POLYFIN_SECRET_KEY',
          help: 'Cifra las claves y contraseñas que Polyfin guarda. Defínala y reinicie.',
        },
        address: {
          title: 'Servir HTTPS o indicar una dirección pública',
          help: 'Las aplicaciones fuera de casa se conectan de forma segura, y las notificaciones enlazan a Polyfin.',
        },
        discovery: {
          title: 'Dejar que las aplicaciones de su red encuentren Polyfin',
          help: 'Responder a la detección en la red local con la dirección que alcanzan las aplicaciones.',
        },
      },
    },
    server: {
      restart: 'Reiniciar',
      updateNow: 'Actualizar ahora',
      install: (version: string) => `Instalar Polyfin ${version}`,
      downloading: (percent: number) => `Descargando: ${percent} %`,
      confirmWith: 'Confirmar con',
      withPassword: 'Contraseña',
      withCode: 'Código de dos pasos',
      password: 'Su contraseña',
      code: 'Código de su aplicación, o un código de recuperación',
      identityHelp: 'Cada una de estas acciones lo vuelve a pedir.',
      restartTitle: 'Reiniciar Polyfin',
      restartText:
        'Polyfin detiene lo que está haciendo, reproducciones y grabaciones incluidas, y termina. Las aplicaciones se vuelven a conectar en cuanto responde.',
      restartBy: {
        desktop: 'Polyfin Desktop lo vuelve a iniciar por sí mismo.',
        confirmed:
          'La política de reinicio de su contenedor, o su gestor de servicios, lo vuelve a iniciar, como se confirmó en los ajustes generales.',
      },
      unknownTitle: 'Polyfin podría no volver',
      unknown: {
        container:
          'Polyfin no ve la política de reinicio de su contenedor. Sin una que lo vuelva a iniciar, como unless-stopped o always, Polyfin queda detenido hasta que se inicie en el host.',
        other:
          'Polyfin no sabe si un gestor de servicios lo vuelve a iniciar. Sin él, Polyfin queda detenido hasta que se inicie en el host.',
      },
      unknownHelp:
        'Cuando esté configurado, active «Polyfin se vuelve a iniciar cuando se detiene» en los ajustes generales, y este aviso desaparece.',
      restartConfirm: 'Reiniciar',
      restartAnyway: 'Reiniciar de todos modos',
      stopsPlaybacks: (count: number) =>
        count === 1
          ? 'Esta reproducción se detiene:'
          : `Estas ${count} reproducciones se detienen:`,
      restarting: 'Reiniciando…',
      waitingTitle: 'Polyfin se está reiniciando',
      waiting: 'Esperando a que Polyfin vuelva a responder…',
      waitingLong: (seconds: number) =>
        `Polyfin no responde desde hace ${seconds} segundos. Si nada lo vuelve a iniciar, inícielo en el host.`,
      secretTitle: 'Crear un secreto de firma nuevo',
      secretText:
        'Polyfin crea un secreto de firma nuevo y luego se reinicia: detiene lo que está haciendo, reproducciones y grabaciones incluidas, y termina. Todas las direcciones de reproducción, los enlaces de emisiones en directo, las direcciones de imágenes y los enlaces de Configurar que dio antes dejan de funcionar. Las aplicaciones siguen con la sesión iniciada, y vuelven a pedir lo que reproducen en cuanto responde.',
      secretConfirm: 'Crear y reiniciar',
      secretAnyway: 'Crear y reiniciar de todos modos',
      installTitle: (version: string) => `Instalar Polyfin ${version}`,
      installText:
        'Polyfin Desktop descarga la nueva versión y la comprueba, luego detiene Polyfin, la instala y la inicia, como Instalar Polyfin en su menú. Las reproducciones y grabaciones se detienen mientras tanto.',
      installConfirm: 'Instalar',
      installing: 'Pidiendo…',
      installWaitingTitle: (version: string) => `Instalando Polyfin ${version}`,
      installStopping:
        'Polyfin se detiene para instalar la nueva versión. Esperando a que vuelva a responder…',
      installFailed:
        'Polyfin Desktop no pudo instalar la actualización: la carpeta de registros dice por qué. Polyfin sigue como estaba.',
      updateTitle: 'Actualizar ahora',
      updateText:
        'Polyfin pide a la herramienta de actualización de los ajustes generales que actualice ahora. Lo que haga después depende de ella: si reemplaza el contenedor de Polyfin, Polyfin se detiene un momento.',
      updateConfirm: 'Enviar la petición',
      sending: 'Enviando…',
      answer: (status: number) => `La herramienta de actualización respondió HTTP ${status}.`,
      answerEmpty: 'Su respuesta no contiene texto.',
      watching:
        'Si la herramienta reemplaza el contenedor de Polyfin, esta página se recarga en cuanto Polyfin vuelva a responder.',
      gone: 'Polyfin se detuvo antes de que la herramienta respondiera: probablemente lo está reemplazando. Esperando a que Polyfin vuelva a responder…',
      tooSoon: 'Esto se pidió hace menos de un minuto. Inténtelo de nuevo en un momento.',
      close: 'Cerrar',
    },
    live: {
      title: 'Reproduciendo ahora',
      empty: 'No se está reproduciendo nada en este momento.',
      emptyHelp:
        'Las reproducciones desde aplicaciones de Jellyfin aparecen aquí en pocos segundos.',
      autoRefresh: 'Se actualiza cada 3 segundos.',
      paused: 'En pausa',
      unknownTitle: 'Título no encontrado',
      movie: (year: number) => (year > 0 ? `Película, ${year}` : 'Película'),
      liveChannel: 'En vivo',
      progress: (title: string) => `Posición de reproducción de ${title}`,
      remaining: (time: string) => `Quedan ${time}`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `de ${time}`,
      startedAt: (time: string) => `Iniciado ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} en ${device}` : device),
      sharedLink: 'Enlace compartido',
      downloadOn: (app: string, device: string) =>
        app ? `Descarga, ${app} en ${device}` : 'Descarga',
      downloading: 'Descargando',
      downloadProgress: (title: string) => `Progreso de la descarga de ${title}`,
      downloadNotControllable:
        'Una descarga convertida para verla sin conexión. Se detiene cuando la aplicación la cancela.',
      howItPlays: 'Cómo se reproduce',
      details: 'Detalles',
      delivery: {
        directPlay: 'Reproducción directa',
        remux: 'Remux',
        conversion: 'Conversión',
        videoConversion: 'Conversión de vídeo',
        audioConversion: 'Conversión de audio',
        trackConversion: 'Conversión de audio',
        stream: 'Transmisión',
      } as Record<string, string>,
      deliveryHelp: {
        directPlay: 'La aplicación lee el archivo tal cual.',
        remux: 'Polyfin reempaqueta el archivo para la aplicación, sin volver a codificarlo.',
        conversion: 'Polyfin vuelve a codificar lo que la aplicación no puede reproducir.',
        videoConversion:
          'Polyfin convierte el vídeo, y también el audio si la aplicación lo necesita.',
        audioConversion: 'Polyfin convierte solo el audio. El vídeo se envía tal cual.',
        trackConversion:
          'Polyfin convierte la canción a un formato o una tasa de bits que la aplicación admite.',
        stream:
          'Polyfin transmite el archivo a la aplicación. Los detalles vuelven a mostrarse en cuanto la aplicación pide más.',
      } as Record<string, string>,
      why: 'Motivo',
      source: 'Fuente',
      sent: 'Enviado',
      encoder: 'Codificador',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'CPU',
      copied: 'Copiado',
      toneMapped: 'HDR a SDR',
      burned: 'Subtítulos incrustados',
      qualityGroup: 'Grupo de calidad',
      original: 'Original',
      sizeLimit: 'Menor que la fuente',
      qualityPlayed: 'Calidad reproducida',
      switchedVersion: 'Versión de relevo',
      bandwidth: {
        sent: (rate: string) => `${rate} a la aplicación`,
        received: (rate: string) => `${rate} desde la fuente`,
        redirected: 'La aplicación lee la fuente directamente',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'Dirección de la aplicación',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'red local' : 'internet'}`,
        path: 'Recorrido',
        throughPolyfin: 'A través de Polyfin',
        sourceHost: 'Host de la fuente',
        sourceSees: 'La fuente ve',
        polyfinNetwork: 'La red de Polyfin',
        appNetwork: 'La red de la aplicación',
        routes: {
          interface: (name: string) => `Interfaz de red ${name}`,
          proxy: (address: string) => `Proxy SOCKS5 ${address}`,
          wireguard: (server: string) => `Servidor WireGuard ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Extensión',
        torrent: 'Torrent',
        localFolder: 'Carpeta local',
        networkShare: 'Recurso compartido de red',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 par' : `${count} pares`),
      qualityAmong: (played: string, offered: string) => `${played}, entre ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `La aplicación bajó de ${height}`,
        gpu: (height: string) => `${height} como máximo: convertido por la tarjeta gráfica`,
        processor: (height: string) => `${height} como máximo: convertido por el procesador`,
        toneMapping: (height: string) => `${height} como máximo: HDR convertido por el procesador`,
        gpuToneMapping: (height: string) =>
          `${height} como máximo: la tarjeta gráfica solo convierte el HDR a tiempo hasta ahí`,
        qualityGroup: (height: string) => `Grupo de calidad: ${height}`,
        serverMax: (height: string) => `Calidad máxima del vídeo convertido: ${height}`,
        app: (height: string) => `Calidad permitida por la aplicación: ${height}`,
        appBitrate: (rate: string) => `Tasa de bits permitida por la aplicación: ${rate}`,
        userBitrate: (rate: string) => `Calidad máxima del usuario: ${rate}`,
      },
      unknown: 'Desconocido',
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits} bits`,
      stop: 'Detener',
      stopFor: (user: string) => `Detener la reproducción de ${user}`,
      stopTitle: '¿Detener esta reproducción?',
      stopConfirm: (user: string, title: string) =>
        `¿Detener «${title}» en el dispositivo de ${user}? La aplicación deja de reproducir de inmediato.`,
      stopped: 'Se ha pedido a la aplicación que se detenga.',
      message: 'Enviar un mensaje',
      messageTo: (user: string) => `Enviar un mensaje a ${user}`,
      messageLabel: (device: string) => `Mensaje que se mostrará en ${device}`,
      messageHint: 'Se muestra en el dispositivo durante 10 segundos. 500 caracteres como máximo.',
      send: 'Enviar',
      messageSent: 'Mensaje enviado.',
      notControllable: 'Esta aplicación no admite el control remoto.',
      sharedNotControllable:
        'Un invitado que ve el contenido mediante un enlace para compartir. Para detenerlo, revoque el enlace en la página del usuario.',
    },
    reasons: {
      ContainerNotSupported: 'Formato de archivo no compatible',
      VideoCodecNotSupported: 'Códec de vídeo no compatible',
      AudioCodecNotSupported: 'Códec de audio no compatible',
      SubtitleCodecNotSupported: 'Formato de subtítulos no compatible',
      AudioIsExternal: 'Audio en un archivo aparte',
      SecondaryAudioNotSupported: 'Segunda pista de audio no compatible',
      VideoProfileNotSupported: 'Perfil de vídeo no compatible',
      VideoLevelNotSupported: 'Nivel de vídeo no compatible',
      VideoResolutionNotSupported: 'Resolución demasiado alta',
      VideoBitDepthNotSupported: 'Profundidad de bits de vídeo no compatible',
      VideoFramerateNotSupported: 'Velocidad de fotogramas no compatible',
      RefFramesNotSupported: 'Demasiados fotogramas de referencia',
      AnamorphicVideoNotSupported: 'Vídeo anamórfico no compatible',
      InterlacedVideoNotSupported: 'Vídeo entrelazado no compatible',
      VideoCodecTagNotSupported: 'Etiqueta de códec de vídeo no compatible',
      VideoBitrateNotSupported: 'Tasa de bits de vídeo demasiado alta',
      AudioChannelsNotSupported: 'Demasiados canales de audio',
      AudioProfileNotSupported: 'Perfil de audio no compatible',
      AudioSampleRateNotSupported: 'Frecuencia de muestreo de audio no compatible',
      AudioBitDepthNotSupported: 'Profundidad de bits de audio no compatible',
      AudioBitrateNotSupported: 'Tasa de bits de audio demasiado alta',
      ContainerBitrateExceedsLimit: 'Por encima del límite de tasa de bits',
      UnknownVideoStreamInfo: 'Vídeo sin describir',
      UnknownAudioStreamInfo: 'Audio sin describir',
      DirectPlayError: 'Error en la reproducción directa',
      VideoRangeTypeNotSupported: 'HDR no compatible',
      StreamCountExceedsLimit: 'Demasiadas pistas',
    } as Record<string, string>,
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'Usted',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `Está viendo ${title} en ${device}.`,
      lede: 'Apruebe un dispositivo con Quick Connect, elija sus fuentes y configure su cuenta.',
      sourceCount: (count: number) =>
        count === 0 ? 'Ninguna todavía' : count === 1 ? '1 fuente' : `${count} fuentes`,
    },
    activity: {
      title: 'Actividad reciente',
      openLog: 'Abrir el registro',
      empty: 'Aún no hay actividad.',
      emptyHelp:
        'Los inicios de sesión, las reproducciones y los cambios en el servidor aparecen aquí a medida que se producen.',
      warning: 'Advertencia',
      error: 'Error',
      filter: 'Mostrar',
      filters: {
        all: 'Todo',
        problems: 'Problemas',
        signIns: 'Inicios de sesión',
        backOnline: 'De nuevo en línea',
        playback: 'Reproducción',
        users: 'Usuarios',
        server: 'Servidor y extensiones',
        recordings: 'Grabaciones',
      },
      search: 'Buscar en toda la actividad',
      user: 'Usuario',
      allUsers: 'Todos los usuarios',
      more: 'Más',
      moreFilters: 'Más filtros',
      listLabel: 'Últimos eventos',
      noMatch: 'Ningún evento coincide.',
      noMatchHelp: 'Elija otro filtro o borre la búsqueda.',
      count: (shown: number, total: number) =>
        `${shown} de ${total} ${total === 1 ? 'evento' : 'eventos'}.`,
      autoRefresh: 'Se actualiza cada 15 segundos.',
    },
  },
}

export default home
