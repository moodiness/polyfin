import type en from '../en/statistics'

const statistics: typeof en = {
  statistics: {
    diagnostics: {
      title: 'Diagnóstico',
      help: (limit: number) =>
        `Até ${limit} solicitações PlaybackInfo nas últimas 24 horas, apagadas ao reiniciar. Os aplicativos podem consultar um título sem reproduzi-lo.`,
      refresh: 'Atualizar',
      allApps: 'Todos os aplicativos',
      empty: 'Nenhuma solicitação',
      emptyHint: 'Abra um título em um aplicativo Jellyfin e atualize esta página.',
      requests: 'Solicitações',
      errors: 'Falhas',
      confirmed: 'Reproduções informadas',
      switches: 'Mudanças de fonte',
      timings: 'Tempos de início',
      stage: 'Etapa',
      samples: 'Amostras',
      median: 'Mediana',
      preparation: 'Fonte selecionada',
      firstByte: 'Primeiro byte de mídia enviado',
      report: 'Primeiro aviso do aplicativo',
      explanation:
        'Cada etapa de preparação mostra a própria duração. A seleção inclui a análise. A espera pela mídia começa quando o aplicativo solicita o arquivo ou segmento. Os demais tempos começam com PlaybackInfo. Só contam as etapas observadas. O primeiro byte pode vir antes da primeira imagem. P95 abrange 95% das amostras.',
      changes: {
        title: 'Mudanças recentes na reprodução',
        compare: 'Comparar solicitações',
        hide: 'Ocultar comparação',
        latest: 'Últimas solicitações',
        previous: 'Solicitações anteriores',
        failures: (now: number, before: number, n: number) =>
          `Das últimas ${n} solicitações, ${now} falharam, em comparação com ${before} das ${n} anteriores.`,
        timing: (now: string, before: string, n: number) =>
          `A mediana das últimas ${n} solicitações subiu para ${now} ms, em comparação com ${before} ms nas ${n} anteriores.`,
        mixed: 'Abra as solicitações que falharam para ver cada erro e a verificação sugerida.',
        preparation: 'Compare as versões testadas e a duração de cada etapa da preparação.',
        lookupMs:
          'A verificação do título e das permissões está mais lenta. Confira a carga do servidor e os tempos de resposta do banco de dados.',
        sourcesMs:
          'A busca de fontes está mais lenta. Verifique quanto tempo a biblioteca ou as extensões levam para retornar as versões.',
        selectionMs:
          'A seleção está mais lenta. Compare o número de versões testadas e o tempo de análise.',
        mediaWaitMs:
          'Verifique o tempo de resposta da fonte e, em caso de conversão, a carga do transcodificador.',
      },
      recent: 'Solicitações recentes',
      all: 'Todas',
      noFailures: 'Nenhuma falha nesta seleção.',
      lookup: 'Título e permissões',
      sources: 'Busca de fontes',
      selection: 'Seleção com análise',
      analysis: 'Inclui análise da última versão',
      mediaWait: 'Da solicitação da mídia ao primeiro byte',
      stop: 'Fim da sessão',
      tries: 'Versões testadas',
      switched: 'Fonte alterada',
      unknown: 'Título desconhecido',
      states: {
        prepared: 'Preparada',
        served: 'Dados enviados',
        reported: 'Informada',
        stopped: 'Interrompida',
        failed: 'Falhou',
        cancelled: 'Cancelada',
      },
      helpFor: {
        app_error:
          'O aplicativo relatou um erro de reprodução. Tente outro aplicativo ou outra faixa para este título.',
        no_compatible_stream:
          'Nenhum fluxo compatível. Confira as versões do título e as permissões de conversão do usuário.',
        limit:
          'Limite de reprodução ou do provedor atingido. Confira os fluxos ativos antes de tentar novamente.',
        stream_error: 'Fluxo interrompido. Verifique a fonte e o transcodificador em Saúde.',
        unreleased: 'O título aguarda o lançamento digital. Confira a data.',
        timeout:
          'O tempo do aplicativo se esgotou. Tente outra versão ou confira o torrent em Saúde.',
        request_error:
          'Falha na preparação. Confira o registro do servidor no horário da solicitação.',
      },
    },
    title: 'Estatísticas',
    description:
      'Como o servidor é usado: horas assistidas e ouvidas, os títulos, músicas, aplicativos e dispositivos, e como os vídeos chegam aos aplicativos. Audiolivros não são contados.',
    shown: 'Mostrar',
    shownNames: { video: 'Vídeos', music: 'Música' },
    period: 'Período',
    periods: { '7d': '7 dias', '30d': '30 dias', year: 'Ano', all: 'Tudo' },
    user: 'Usuário',
    allUsers: 'Todos os usuários',
    exportCsv: 'Exportar CSV',
    historyOff: {
      server: 'O histórico de reprodução está desativado: novas reproduções não são contadas.',
      own: 'O histórico de reprodução está desativado neste servidor: novas reproduções não são contadas.',
    },
    openSettings: 'Abrir Configurações › Reprodução',
    empty: { video: 'Nenhuma reprodução neste período', music: 'Nenhuma audição neste período' },
    emptyHint: {
      video:
        'Vídeos reproduzidos por pelo menos 10 segundos em um aplicativo Jellyfin aparecem aqui assim que são interrompidos.',
      music:
        'Uma música conta depois de tocar metade da sua duração ou 4 minutos, como nos scrobbles. As músicas ouvidas aparecem aqui assim que são interrompidas.',
    },
    figures: {
      played: 'Horas assistidas',
      plays: 'Reproduções',
      users: 'Usuários',
      sent: 'Dados enviados',
      received: 'Dados recebidos',
    },
    receivedHelp:
      'Os dados recebidos são o que o servidor inteiro leu das suas fontes nos dias do período. Leituras atendidas pelo cache das fontes não são contadas.',
    perDay: 'Horas assistidas por dia',
    perMonth: 'Horas assistidas por mês',
    perUser: 'Horas assistidas por usuário',
    movies: 'Filmes mais assistidos',
    series: 'Séries mais assistidas',
    channels: 'Canais mais assistidos',
    apps: 'Aplicativos',
    devices: 'Dispositivos',
    methods: 'Como os vídeos são reproduzidos',
    methodNames: {
      direct_play: 'Reprodução direta',
      direct_stream: 'Remux',
      conversion: 'Conversão',
      video_conversion: 'Conversão de vídeo',
      audio_conversion: 'Conversão de áudio',
      '': 'Desconhecido',
    },
    hours: 'Horários de maior uso',
    hoursHelp: 'Horas assistidas em cada hora da semana, no seu fuso horário.',
    hoursCell: (day: string, hour: string, time: string) => `${day} ${hour}: ${time}`,
    plays: (count: number) => (count === 1 ? '1 reprodução' : `${count} reproduções`),
    users: (count: number) => (count === 1 ? '1 usuário' : `${count} usuários`),
    share: (percent: string) => `${percent} das reproduções`,
    none: 'Nenhum neste período.',
    unknownApp: 'Aplicativo desconhecido',
    unknownDevice: 'Dispositivo desconhecido',
    bar: (label: string, time: string) => `${label}: ${time}`,
    history: 'Reproduções recentes',
    historyEmpty: 'Nenhuma reprodução neste período.',
    columns: {
      played: 'Reproduzido',
      sent: 'Dados enviados',
    },
    appOn: (app: string, device: string) => (app && device ? `${app} em ${device}` : app || device),
    shared: 'Compartilhado',
    sharedHelp: 'Reproduzido por um convidado por meio de um link de compartilhamento',
    sharedLink: 'Link compartilhado',
    webBrowser: 'Navegador web',
    showMore: 'Mostrar mais',
    loadingMore: 'Carregando…',
    music: {
      figures: { played: 'Horas ouvidas', listens: 'Audições' },
      perDay: 'Horas ouvidas por dia',
      perMonth: 'Horas ouvidas por mês',
      perUser: 'Horas ouvidas por usuário',
      artists: 'Artistas mais ouvidos',
      albums: 'Álbuns mais ouvidos',
      songs: 'Músicas mais ouvidas',
      hours: 'Quando a música toca',
      hoursHelp:
        'Horas ouvidas em cada hora da semana, no seu fuso horário. Cada música conta na hora em que começou.',
      listens: (count: number) => (count <= 1 ? `${count} audição` : `${count} audições`),
      history: 'Audições recentes',
      historyEmpty: 'Nenhuma audição neste período.',
      columns: { played: 'Ouvido' },
    },
  },
}

export default statistics
