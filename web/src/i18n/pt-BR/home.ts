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
      'Entre em um aplicativo de TV ou celular sem digitar sua senha: escolha Quick Connect em um aplicativo Jellyfin, ou abra o aplicativo do Silo em uma TV, e digite o código exibido.',
    code: 'Código do Quick Connect',
    codeHint: 'Os códigos expiram após 10 minutos.',
    lookingUp: 'Procurando o dispositivo…',
    requestTitle: 'Dispositivo aguardando aprovação',
    device: 'Dispositivo',
    app: 'Aplicativo',
    requested: 'Solicitado',
    address: 'Endereço',
    network: {
      own: 'Seu endereço',
      local: 'Sua rede local',
      other: 'Outra rede',
    },
    claims:
      'O próprio dispositivo informa seu nome e seu aplicativo. O endereço é aquele de onde o Polyfin recebeu a solicitação.',
    otherNetwork:
      'Este dispositivo faz a solicitação a partir de uma rede diferente da sua. Aprove-o somente se você mesmo iniciou este login, em um dispositivo que está à sua frente.',
    site: 'Página da web',
    hiddenSite: 'Uma página que oculta o próprio endereço',
    fromWebPage:
      'Uma página da web pediu este login, não um app em um dispositivo. O script do navegador do Polyfin nunca pede de uma página da web: se você está entrando pelo menu dele, este não é o código dele. Não o aprove, a menos que tenha certeza de quem pediu.',
    linked:
      'Você chegou aqui por um link ou um código QR. Para aprovar este dispositivo, digite o código exibido na tela dele.',
    linkedHint: 'Digite o código que o dispositivo exibe. Os códigos expiram após 10 minutos.',
    identity:
      'Sua conta usa o login em duas etapas, e este dispositivo vai entrar sem ele. Confirme que é você.',
    approve: 'Aprovar e conectar este dispositivo',
    approving: 'Aprovando…',
    approved: (device: string, user: string) => `${device} agora está conectado como ${user}.`,
    another: 'Aprovar outro dispositivo',
    steps: [
      'No dispositivo, escolha Quick Connect em um aplicativo Jellyfin, ou abra o aplicativo do Silo em uma TV.',
      'Digite aqui o código exibido: 6 dígitos no Jellyfin, 8 no Silo.',
      'Confira o dispositivo e aprove-o.',
    ],
    stepsLabel: 'Como funciona',
  },
  notFound: {
    title: 'Página não encontrada',
    description: 'Esta página não existe.',
    home: 'Voltar à página inicial',
  },
  dashboard: {
    whatsNew: {
      title: 'Novidades',
      new: 'Não lida',
      installed: 'Versão instalada',
      all: 'Todas as versões',
      highlights: {
        '0.195.0':
          'Os aplicativos de TV têm mais tempo para recuperar as versões que faltam após a reprodução. Em Versões, você pode abrir a ficha exata solicitada pela TV. A atualização do elenco e da equipe ficou mais rápida quando não há mudanças. Uma lista inválida do Xtream não substitui mais seus canais.',
        '0.194.0':
          'Atualizar o mesmo catálogo em vários dispositivos ao mesmo tempo ficou mais rápido. A Android TV recebe a lista de versões na primeira abertura da ficha. Se o player trocar o ID do episódio pelo do arquivo, as legendas continuam ativas nos próximos episódios.',
        '0.193.0':
          'Os episódios vistos e pausados carregam mais rápido ao abrir uma série ou temporada. Ao pedir apenas filmes em “Continuar assistindo”, os episódios já identificados são ignorados. Servidores de 32 bits agora aceitam páginas muito grandes.',
        '0.192.0':
          'Os filtros de “Continuar assistindo” ficaram mais rápidos em históricos longos. As séries ocultas não fazem mais episódios se repetirem entre páginas. Os canais de TV ao vivo dividem melhor o espaço para voltar na transmissão.',
        '0.191.0':
          'Se o seu histórico for longo, a lista de episódios assistidos de uma série ou temporada carrega mais rápido. O mesmo vale para “Continuar assistindo” quando o aplicativo pede os títulos de uma única biblioteca.',
        '0.190.0':
          'Filtrar episódios por classificação indicativa exige menos consultas. O diagnóstico de TV compara as versões enviadas na ficha e na reprodução. Os canais podem voltar a ser associados mesmo se outro guia estiver indisponível.',
        '0.189.0':
          'Aplicativos que precisam de legendas gravadas na imagem agora podem exibir faixas ASS e SSA. Com as cópias do Xtream ativadas, um filme salvo com o ID do IMDb pode encontrar sua versão pelo TMDB e aparecer uma só vez na busca.',
        '0.188.0':
          'Se um complemento ficar temporariamente indisponível, o Polyfin tenta carregar os episódios de “A seguir” e “Em breve” de novo após dez minutos. A verificação de canais com vários guias de TV ficou mais rápida.',
        '0.187.0':
          'Inicie a versão escolhida enquanto os outros complementos continuam a busca. As fichas exigem menos consultas ao banco de dados. Ao reagendar uma gravação cancelada, as novas configurações são aplicadas.',
        '0.186.0':
          'A busca, os catálogos combinados e as listas inteligentes agrupam os resultados do mesmo filme ou da mesma série. Quando um catálogo vincula o IMDb ao TMDB, você encontra as versões dos dois identificadores na mesma página.',
        '0.185.0':
          'A ordem por data de inclusão se mantém durante o carregamento do catálogo. Os players DLNA carregam as fichas em lotes. Ao combinar as fileiras, a pasta “A seguir” salva no aparelho deixa de repetir os episódios.',
        '0.184.0':
          'O guia de TV é atualizado mais rápido nos canais com Replay. As páginas já carregadas continuam disponíveis durante a rolagem e o total de títulos fica correto mesmo quando a última página está cheia.',
        '0.183.0':
          'O Polyfin mantém o guia de TV e volta a buscar as listas de canais indisponíveis. A contagem de episódios por temporada e o registro do progresso estão mais rápidos. Agora você pode usar um servidor externo com PostgreSQL 19.',
        '0.182.0':
          'Se você terminou um episódio ontem, o próximo aparece em “Continuar assistindo” antes de um filme que você pausou no mês passado.',
        '0.181.0':
          'Em Minha conta › A seguir, agora você pode combinar “Continuar assistindo” e “A seguir” em todos os aplicativos. O administrador pode definir o padrão em Configurações › Geral.',
        '0.180.0':
          'Se o aplicativo não conseguir exibir uma faixa de legendas, o Polyfin mantém sua escolha para o próximo episódio. Se isso já aconteceu com uma série, selecione a faixa novamente em um aplicativo compatível.',
        '0.179.0':
          'Em Versões, compare a lista que o Polyfin enviou com o que a TV mostra e reproduz. Uma lista Xtream com fechamento inválido não remove mais canais. Ativar outro catálogo mantém as novas tentativas agendadas.',
        '0.178.0':
          'Em Minha conta › A seguir, você pode reunir na mesma fileira os filmes e episódios que começou e os próximos episódios das outras séries. Por padrão, o reprodutor web exibe duas fileiras separadas.',
        '0.177.0':
          'Um aviso atrasado de outro aparelho não substitui mais sua última escolha de versão. As grades de TV curtas são atualizadas mais cedo após uma troca de guia. Catálogos grandes usam menos memória e você pode reabrir a configuração na página inicial.',
        '0.176.0':
          'Quando uma temporada também aparece como uma série separada, “A seguir” pula os episódios que você já assistiu na outra ficha. Seu histórico e os pontos de retomada são preservados.',
        '0.175.0':
          'O guia de TV acompanha as mudanças nos nomes dos canais e mostra a programação das demais seções. Após uma falha no complemento, os apps de TV podem recuperar as versões que demoram a chegar. Abrir uma prévia sem assistir mantém sua escolha nos outros dispositivos.',
        '0.174.0':
          'O Polyfin lê os créditos dos catálogos mais rápido e reaproveita a ordem das versões quando ela ainda é válida. Se todos os canais já tiverem correspondência pelo identificador, a busca nos demais guias de TV termina. As listas longas também ficaram mais rápidas de filtrar.',
        '0.173.0':
          'No celular, os botões para salvar e descartar alterações ficam acima do teclado. Você pode filtrar listas longas e continuar vendo o resultado selecionado ao girar o celular. Se o servidor rejeitar um valor, o formulário volta ao campo que precisa de correção.',
        '0.172.0':
          'A seção Integridade mostra quais solicitações aos complementos falharam mesmo após um teste de conexão bem-sucedido. Se a página do catálogo estiver vazia, o Polyfin respeita a espera pedida pela fonte. Quando o Silo salva o progresso no dispositivo, o ponto de retomada na biblioteca é preservado.',
        '0.171.0':
          'As listas de episódios e os catálogos ordenados carregam mais rápido. Se você escolher um arquivo, a reprodução pode começar assim que a fonte confirmar a disponibilidade, mesmo que outras ainda não tenham respondido.',
        '0.170.0':
          'Se o GitHub não encontrar um Mac disponível para compilar o Polyfin Desktop, a compilação será repetida automaticamente. Todas as verificações dos instaladores continuam em vigor.',
        '0.169.0':
          'Quando uma seção do complemento de TV volta a ficar disponível, o Polyfin confere os canais no guia salvo. O relatório mostra quantos canais seu perfil pode ver e quantos têm um programa no ar.',
        '0.168.0':
          'Abrir um título no Moonfin não reduz mais o tempo de espera ao atualizar a lista no Android TV. Em Versões, confira se a escolha salva foi enviada ao aplicativo de TV e em qual posição.',
        '0.167.0':
          'No celular, os menus abrem na página atual. Limpe a busca nas configurações para voltar às suas alterações. A TV ao vivo pode reutilizar o guia salvo assim que a lista de canais voltar a ficar disponível.',
        '0.166.0':
          'No celular, abra Seções ao lado do campo de busca para acessar qualquer seção das configurações. A busca nas configurações aceita palavras em qualquer ordem.',
        '0.165.0':
          'Quando um complemento de TV muda os IDs dos canais, o Polyfin os associa à programação já salva. Após uma falha, buscas simultâneas compartilham a primeira resposta.',
        '0.164.0':
          'O relatório do guia de IPTV mostra quantos canais seu perfil pode ver e quantos têm um programa no ar. A tela inicial pode usar um segundo guia mesmo quando os canais demoram para carregar.',
        '0.163.0':
          'Os apps de TV podem exibir logo ao abrir as versões que demoram a chegar, inclusive a que você salvou. O guia é atualizado mais cedo e um filtro mostra os canais sem programa no ar.',
        '0.162.0':
          'A disponibilidade do catálogo avisa quando uma fonte falha e mantém os títulos das outras fontes visíveis. Se a falha deixar a página vazia, o Polyfin tenta de novo uma vez após cinco segundos.',
        '0.161.0':
          'O catálogo pode verificar um filme ou uma série que já conhece enquanto carrega as outras listas de episódios. Se uma fonte atingir o limite de solicitações, você pode atualizar os resultados após alguns segundos.',
        '0.160.0':
          'Agora você pode conferir e copiar relatórios anônimos sobre lacunas no guia de TV, canais IPTV, versões ausentes e complementos lentos.',
        '0.159.0':
          'Se faltar um programa no guia de TV, a tela inicial e a grade podem mostrar o que está no ar em outro guia do mesmo canal. O próximo programa mantém seu horário.',
        '0.158.0':
          'Android TV e Moonfin podem ler trechos de vídeos HTTPS diretamente de fontes compatíveis para economizar a banda do servidor. Ative essa opção nas configurações de reprodução.',
        '0.157.0':
          'As listas inteligentes agora mostram os gêneros, anos e etiquetas dos títulos que você pode ver. Combine os filtros para encontrar um filme em várias bibliotecas.',
        '0.156.0':
          'O catálogo indica quando repetir uma verificação. Após a reinicialização do servidor, se o player parar sem informar a posição, o ponto de retomada será mantido.',
        '0.155.0':
          'O catálogo mostra a primeira versão compatível enquanto as outras fontes respondem. Se uma fonte falhar temporariamente, atualizar a página evita repetir a mesma consulta de imediato.',
        '0.154.0':
          'O Polyfin lembra a versão reproduzida mesmo se o aplicativo consultar os detalhes novamente. Os guias de TV curtos são atualizados mais cedo e o Moonfin pode aguardar as versões que faltam ao reabrir um título.',
        '0.153.0':
          'Confira as últimas atualizações na página inicial. Este navegador lembra quais versões cada administrador já leu.',
        '0.152.0':
          'Se uma fonte estiver ocupada, o Polyfin poderá tentar converter as legendas em imagem na próxima reprodução após a espera. Os outros arquivos continuam disponíveis.',
        '0.151.0':
          'A versão escolhida começa a tocar sem esperar pelos complementos mais lentos. O Polyfin também detecta arquivos copiados para novas pastas em um compartilhamento SMB.',
        '0.150.0':
          'Ao pesquisar ou abrir uma temporada, o Polyfin verifica primeiro os títulos com links recentes. Você também pode navegar pelos canais de TV ao vivo por categoria.',
        '0.149.0':
          'Os menus com muitas versões abrem mais rápido. Se um complemento estiver ocupado, o Polyfin continua atualizando as fontes em outros servidores.',
      },
    },
    overview: {
      greeting: (hour: number, name: string) =>
        `${hour >= 18 || hour < 5 ? 'Boa noite' : hour >= 12 ? 'Boa tarde' : 'Bom dia'}, ${name}`,
      summary: (playing: number, problems: number) =>
        `${playing === 0 ? 'Nada em reprodução' : playing === 1 ? 'Uma reprodução em andamento' : `${playing} reproduções em andamento`}${
          problems === 0
            ? ' e nada para verificar. Tudo funciona normalmente.'
            : problems === 1
              ? ', e um item para verificar.'
              : `, e ${problems} itens para verificar.`
        }`,
      description: 'O que está sendo reproduzido no servidor e o que aconteceu recentemente.',
      conversions: 'Conversões de vídeo',
      conversionsOf: (count: number, limit: number) =>
        limit > 0 ? `${count} de ${limit}` : `${count} em andamento · sem limite`,
      bandwidth: 'Largura de banda',
      sentToApps: 'enviados aos apps',
      receivedFromSources: 'recebidos das fontes',
      notCounted: (plays: number) =>
        plays === 1
          ? 'Um app lê a fonte diretamente: os dados dele não são contados.'
          : `${plays} apps leem a fonte diretamente: os dados deles não são contados.`,
      /** The Bandwidth chart: what every play moved over the period chosen. */
      history: {
        period: 'Período',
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
        chart: 'Largura de banda no período',
        /** Read by screen readers with the chart. */
        chartHelp: 'As setas esquerda e direita leem cada momento.',
        sentTotal: 'Enviados aos apps no período:',
        receivedTotal: 'Recebidos das fontes no período:',
        /** Shown before the period's totals. */
        periodTotal: 'Total do período',
        /** A moment the server was not running, or was asleep. */
        notRecorded: 'Não registrado',
      },
      uptime: 'Em execução há',
      problems: 'Para verificar',
      problemsEmpty: 'Nada para verificar',
      problemsEmptyHelp:
        'O Polyfin verifica seus discos, fontes, guias, backups e tarefas. Tudo o que precisar da sua atenção aparece aqui.',
      /** The kind word of the tile of a new version, in To look at. */
      updateKind: 'Nova versão',
      update: (version: string, running: string) =>
        `O Polyfin ${version} está disponível. Este servidor executa a versão ${running}.`,
      releaseNotes: 'Notas da versão',
      open: 'Abrir',
      openHealth: 'Abrir Integridade',
      serverTitle: 'Estado do servidor',
      version: 'Versão',
      database: 'Banco de dados',
      databaseSize: (size: string) => `${size} em disco`,
      cache: 'Cache',
      cacheOf: (limit: string) => `de ${limit}`,
      cacheNoLimit: 'sem limite',
      cacheOff: 'Desativado',
      cacheUnit: 'Cache em uso',
      graphics: 'Placa de vídeo',
      graphicsNone: 'Nenhuma',
      graphicsCpu: 'As conversões usam o processador',
      hdrSupported: 'HDR compatível',
    },
    getStarted: {
      title: 'Primeiros passos',
      progress: (done: number, total: number) => `${done} de ${total} etapas concluídas`,
      next: 'Próxima',
      showSteps: (count: number) => `Todas as ${count} etapas`,
      hideSteps: 'Ocultar as etapas',
      reopen: 'Mostrar etapas de configuração',
      skip: 'Pular esta etapa',
      restore: 'Restaurar etapas puladas',
      dismiss: 'Ocultar',
      done: 'Concluído',
      todo: 'A fazer',
      steps: {
        metadata: {
          title: 'Adicionar um addon de metadados',
          help: 'Ele dá aos títulos seus pôsteres, sinopses e episódios.',
        },
        library: {
          title: 'Escolher suas bibliotecas',
          help: 'Os catálogos das suas fontes que os aplicativos mostram como bibliotecas.',
        },
        users: {
          title: 'Criar usuários ou um link de convite',
          help: 'Uma conta para cada pessoa com quem você compartilha o Polyfin.',
        },
        backups: {
          title: 'Fazer backup do banco de dados todos os dias',
          help: 'Uma cópia das contas, das configurações e do que cada um assistiu.',
        },
        secretKey: {
          title: 'Definir POLYFIN_SECRET_KEY',
          help: 'Ela criptografa as chaves e senhas que o Polyfin armazena. Defina-a e reinicie.',
        },
        address: {
          title: 'Servir HTTPS ou definir um endereço público',
          help: 'Os aplicativos fora de casa se conectam com segurança, e as notificações levam ao Polyfin.',
        },
        discovery: {
          title: 'Deixar os aplicativos da sua rede encontrarem o Polyfin',
          help: 'Responder à descoberta na rede local com o endereço que os aplicativos alcançam.',
        },
      },
    },
    server: {
      restart: 'Reiniciar',
      updateNow: 'Atualizar agora',
      install: (version: string) => `Instalar o Polyfin ${version}`,
      downloading: (percent: number) => `Baixando: ${percent}%`,
      confirmWith: 'Confirmar com',
      withPassword: 'Senha',
      withCode: 'Código de duas etapas',
      password: 'Sua senha',
      code: 'Código do seu aplicativo, ou um código de recuperação',
      identityHelp: 'Cada uma destas ações pede de novo.',
      restartTitle: 'Reiniciar o Polyfin',
      restartText:
        'O Polyfin interrompe o que está fazendo, reproduções e gravações incluídas, e encerra. Os aplicativos se reconectam assim que ele responde.',
      restartBy: {
        desktop: 'O Polyfin Desktop o inicia de novo sozinho.',
        confirmed:
          'A política de reinício do contêiner, ou o gerenciador de serviços, o inicia de novo, como confirmado nas configurações gerais.',
      },
      unknownTitle: 'O Polyfin pode não voltar',
      unknown: {
        container:
          'O Polyfin não vê a política de reinício do contêiner. Sem uma que o inicie de novo, como unless-stopped ou always, o Polyfin fica parado até ser iniciado no host.',
        other:
          'O Polyfin não sabe se um gerenciador de serviços o inicia de novo. Sem um, o Polyfin fica parado até ser iniciado no host.',
      },
      unknownHelp:
        'Depois de configurar, ative “O Polyfin é iniciado de novo quando para” nas configurações gerais, e este aviso some.',
      restartConfirm: 'Reiniciar',
      restartAnyway: 'Reiniciar mesmo assim',
      stopsPlaybacks: (count: number) =>
        count === 1 ? 'Esta reprodução para:' : `Estas ${count} reproduções param:`,
      restarting: 'Reiniciando…',
      waitingTitle: 'O Polyfin está reiniciando',
      waiting: 'Aguardando o Polyfin responder de novo…',
      waitingLong: (seconds: number) =>
        `O Polyfin não responde há ${seconds} segundos. Se nada o iniciar de novo, inicie-o no host.`,
      secretTitle: 'Criar um novo segredo de assinatura',
      secretText:
        'O Polyfin cria um novo segredo de assinatura e depois reinicia: interrompe o que está fazendo, reproduções e gravações incluídas, e encerra. Todos os endereços de reprodução, links de transmissões ao vivo, endereços de imagens e links de Configurar que ele deu antes param de funcionar. Os aplicativos continuam conectados e pedem de novo o que reproduzem assim que ele responde.',
      secretConfirm: 'Criar e reiniciar',
      secretAnyway: 'Criar e reiniciar mesmo assim',
      installTitle: (version: string) => `Instalar o Polyfin ${version}`,
      installText:
        'O Polyfin Desktop baixa a nova versão e a verifica, depois para o Polyfin, a instala e a inicia, como Instalar o Polyfin no menu dele. Reproduções e gravações param enquanto isso.',
      installConfirm: 'Instalar',
      installing: 'Pedindo…',
      installWaitingTitle: (version: string) => `Instalando o Polyfin ${version}`,
      installStopping:
        'O Polyfin para para instalar a nova versão. Aguardando ele responder de novo…',
      installFailed:
        'O Polyfin Desktop não conseguiu instalar a atualização: a pasta de logs diz por quê. O Polyfin continua como estava.',
      updateTitle: 'Atualizar agora',
      updateText:
        'O Polyfin pede à ferramenta de atualização definida nas configurações gerais que atualize agora. O que ela faz depois depende dela: se substituir o contêiner do Polyfin, o Polyfin para por um momento.',
      updateConfirm: 'Enviar o pedido',
      sending: 'Enviando…',
      answer: (status: number) => `A ferramenta de atualização respondeu HTTP ${status}.`,
      answerEmpty: 'A resposta não contém texto.',
      watching:
        'Se a ferramenta substituir o contêiner do Polyfin, esta página recarrega assim que o Polyfin responder de novo.',
      gone: 'O Polyfin parou antes da resposta da ferramenta: ela provavelmente o está substituindo. Aguardando o Polyfin responder de novo…',
      tooSoon: 'Isto foi pedido há menos de um minuto. Tente de novo em um instante.',
      close: 'Fechar',
    },
    live: {
      title: 'Em reprodução',
      empty: 'Nada está sendo reproduzido no momento.',
      emptyHelp: 'As reproduções dos aplicativos Jellyfin aparecem aqui em poucos segundos.',
      autoRefresh: 'Atualiza a cada 3 segundos.',
      paused: 'Pausado',
      unknownTitle: 'Título não encontrado',
      movie: (year: number) => (year > 0 ? `Filme, ${year}` : 'Filme'),
      liveChannel: 'Ao vivo',
      progress: (title: string) => `Posição de reprodução de ${title}`,
      remaining: (time: string) => `${time} restantes`,
      /** After the position: "of 1:44:00". */
      ofRuntime: (time: string) => `de ${time}`,
      startedAt: (time: string) => `Iniciado ${time}`,
      appOn: (app: string, device: string) => (app ? `${app} em ${device}` : device),
      sharedLink: 'Link compartilhado',
      downloadOn: (app: string, device: string) =>
        app ? `Download, ${app} em ${device}` : 'Download',
      downloading: 'Baixando',
      downloadProgress: (title: string) => `Progresso do download de ${title}`,
      downloadNotControllable:
        'Um download convertido para exibição offline. Ele para quando o aplicativo o cancela.',
      howItPlays: 'Como é reproduzido',
      details: 'Detalhes',
      delivery: {
        directPlay: 'Reprodução direta',
        remux: 'Remux',
        conversion: 'Conversão',
        videoConversion: 'Conversão de vídeo',
        audioConversion: 'Conversão de áudio',
        trackConversion: 'Conversão de áudio',
        stream: 'Transmissão',
      } as Record<string, string>,
      deliveryHelp: {
        directPlay: 'O aplicativo lê o arquivo como ele está.',
        remux: 'O Polyfin reempacota o arquivo para o aplicativo, sem recodificá-lo.',
        conversion: 'O Polyfin recodifica o que o aplicativo não consegue reproduzir.',
        videoConversion:
          'O Polyfin converte o vídeo, e também o áudio quando o aplicativo precisa.',
        audioConversion: 'O Polyfin converte só o áudio. O vídeo é enviado como está.',
        trackConversion:
          'O Polyfin converte a faixa para um formato ou uma taxa de bits que o app aceita.',
        stream:
          'O Polyfin transmite o arquivo para o aplicativo. Os detalhes voltam a aparecer quando o aplicativo pedir mais.',
      } as Record<string, string>,
      why: 'Por quê',
      source: 'Fonte',
      sent: 'Enviado',
      encoder: 'Codificador',
      gpu: (method: string) => `GPU (${gpuMethodNames[method] ?? method})`,
      gpuMethod: (method: string) => gpuMethodNames[method] ?? method,
      cpu: 'CPU',
      copied: 'Copiado',
      toneMapped: 'HDR para SDR',
      burned: 'Legendas incorporadas',
      qualityGroup: 'Grupo de qualidade',
      original: 'Original',
      sizeLimit: 'Menor que a fonte',
      qualityPlayed: 'Qualidade reproduzida',
      switchedVersion: 'Versão de troca',
      bandwidth: {
        sent: (rate: string) => `${rate} para o app`,
        received: (rate: string) => `${rate} da fonte`,
        redirected: 'O app lê a fonte diretamente',
        /** In Details: where the play goes, as the source sees it. */
        appAddress: 'Endereço do app',
        addressOn: (address: string, local: boolean) =>
          `${address}, ${local ? 'rede local' : 'internet'}`,
        path: 'Caminho',
        throughPolyfin: 'Pelo Polyfin',
        sourceHost: 'Host da fonte',
        sourceSees: 'A fonte vê',
        polyfinNetwork: 'A rede do Polyfin',
        appNetwork: 'A rede do app',
        routes: {
          interface: (name: string) => `Interface de rede ${name}`,
          proxy: (address: string) => `Proxy SOCKS5 ${address}`,
          wireguard: (server: string) => `Servidor WireGuard ${server}`,
        } as Record<string, (name: string) => string>,
      },
      origins: {
        addon: 'Complemento',
        torrent: 'Torrent',
        localFolder: 'Pasta local',
        networkShare: 'Compartilhamento de rede',
        iptv: 'IPTV',
      } as Record<string, string>,
      peers: (count: number) => (count === 1 ? '1 peer' : `${count} peers`),
      qualityAmong: (played: string, offered: string) => `${played}, entre ${offered}`,
      sizeLimits: {
        steppedDown: (height: string) => `O aplicativo reduziu a partir de ${height}`,
        gpu: (height: string) => `${height} no máximo: convertido pela placa de vídeo`,
        processor: (height: string) => `${height} no máximo: convertido pelo processador`,
        toneMapping: (height: string) => `${height} no máximo: HDR convertido pelo processador`,
        gpuToneMapping: (height: string) =>
          `${height} no máximo: a placa de vídeo só converte o HDR a tempo até aí`,
        qualityGroup: (height: string) => `Grupo de qualidade: ${height}`,
        serverMax: (height: string) => `Qualidade máxima do vídeo convertido: ${height}`,
        app: (height: string) => `Qualidade permitida pelo aplicativo: ${height}`,
        appBitrate: (rate: string) => `Taxa de bits permitida pelo aplicativo: ${rate}`,
        userBitrate: (rate: string) => `Qualidade máxima do usuário: ${rate}`,
      },
      unknown: 'Desconhecido',
      sampleRate: (kilohertz: string) => `${kilohertz} kHz`,
      bitDepth: (bits: number) => `${bits} bits`,
      stop: 'Parar',
      stopFor: (user: string) => `Parar a reprodução de ${user}`,
      stopTitle: 'Parar esta reprodução?',
      stopConfirm: (user: string, title: string) =>
        `Parar “${title}” no dispositivo de ${user}? O aplicativo para de reproduzir imediatamente.`,
      stopped: 'O aplicativo recebeu o pedido para parar.',
      message: 'Enviar uma mensagem',
      messageTo: (user: string) => `Enviar uma mensagem para ${user}`,
      messageLabel: (device: string) => `Mensagem a exibir em ${device}`,
      messageHint: 'Exibida no dispositivo por 10 segundos. No máximo 500 caracteres.',
      send: 'Enviar',
      messageSent: 'Mensagem enviada.',
      notControllable: 'Este aplicativo não aceita controle remoto.',
      sharedNotControllable:
        'Um convidado assistindo por um link de compartilhamento. Revogar o link, na página do usuário, interrompe a reprodução.',
    },
    reasons: {
      ContainerNotSupported: 'Formato de arquivo não suportado',
      VideoCodecNotSupported: 'Codec de vídeo não suportado',
      AudioCodecNotSupported: 'Codec de áudio não suportado',
      SubtitleCodecNotSupported: 'Formato de legenda não suportado',
      AudioIsExternal: 'Áudio em um arquivo separado',
      SecondaryAudioNotSupported: 'Segunda faixa de áudio não suportada',
      VideoProfileNotSupported: 'Perfil de vídeo não suportado',
      VideoLevelNotSupported: 'Nível de vídeo não suportado',
      VideoResolutionNotSupported: 'Resolução alta demais',
      VideoBitDepthNotSupported: 'Profundidade de bits do vídeo não suportada',
      VideoFramerateNotSupported: 'Taxa de quadros não suportada',
      RefFramesNotSupported: 'Quadros de referência demais',
      AnamorphicVideoNotSupported: 'Vídeo anamórfico não suportado',
      InterlacedVideoNotSupported: 'Vídeo entrelaçado não suportado',
      VideoCodecTagNotSupported: 'Tag do codec de vídeo não suportada',
      VideoBitrateNotSupported: 'Taxa de bits do vídeo alta demais',
      AudioChannelsNotSupported: 'Canais de áudio demais',
      AudioProfileNotSupported: 'Perfil de áudio não suportado',
      AudioSampleRateNotSupported: 'Taxa de amostragem do áudio não suportada',
      AudioBitDepthNotSupported: 'Profundidade de bits do áudio não suportada',
      AudioBitrateNotSupported: 'Taxa de bits do áudio alta demais',
      ContainerBitrateExceedsLimit: 'Acima do limite de taxa de bits',
      UnknownVideoStreamInfo: 'Vídeo sem descrição',
      UnknownAudioStreamInfo: 'Áudio sem descrição',
      DirectPlayError: 'Falha na reprodução direta',
      VideoRangeTypeNotSupported: 'HDR não suportado',
      StreamCountExceedsLimit: 'Faixas demais',
    } as Record<string, string>,
    /** A member's Home. */
    member: {
      /** The member in their own playback's tile. */
      you: 'Você',
      /** The lede while the member plays one title. */
      watching: (title: string, device: string) => `Você está assistindo a ${title} em ${device}.`,
      lede: 'Aprove um dispositivo com o Quick Connect, escolha suas fontes e configure sua conta.',
      sourceCount: (count: number) =>
        count === 0 ? 'Nenhuma ainda' : count === 1 ? '1 fonte' : `${count} fontes`,
    },
    activity: {
      title: 'Atividade recente',
      openLog: 'Abrir o registro',
      empty: 'Nenhuma atividade ainda.',
      emptyHelp:
        'Logins, reproduções e alterações no servidor aparecem aqui à medida que acontecem.',
      warning: 'Aviso',
      error: 'Erro',
      filter: 'Mostrar',
      filters: {
        all: 'Tudo',
        problems: 'Problemas',
        signIns: 'Logins',
        backOnline: 'De volta online',
        playback: 'Reprodução',
        users: 'Usuários',
        server: 'Servidor e complementos',
        recordings: 'Gravações',
      },
      search: 'Pesquisar em toda a atividade',
      user: 'Usuário',
      allUsers: 'Todos os usuários',
      more: 'Mais',
      moreFilters: 'Mais filtros',
      listLabel: 'Eventos mais recentes',
      noMatch: 'Nenhum evento corresponde.',
      noMatchHelp: 'Escolha outro filtro ou limpe a pesquisa.',
      count: (shown: number, total: number) =>
        `${shown} de ${total} ${total === 1 ? 'evento' : 'eventos'}.`,
      autoRefresh: 'Atualiza a cada 15 segundos.',
    },
  },
}

export default home
