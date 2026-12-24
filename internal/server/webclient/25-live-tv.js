// Part 25: find a channel and identify what is on now.
//
// The Channels tab of the web player loads all the channel cards in
// one list. Filter those cards by the identifiers Polyfin finds, keeping
// their actions and the player's favorites filter. A genre identifier
// works even for provider names with commas and pipes.
//
// On Now cards carry the times and the channel id, but the web player
// leaves the channel out of their captions. Read the channels of visible
// cards in batches without asking for the programme guide again. Neither
// filter choices nor channel names are saved in the browser.
//
// Anchors in jellyfin-web:
//   route: livetv
//   route: home
//   route: list
//   selector: #liveTvPage:not(.hide) .itemsContainer .card[data-type="TvChannel"][data-id]
//   selector: .homeSectionsContainer
//   selector: #liveTvPage .verticalSection
//   selector: .card[data-type="Program"][data-channelid][data-startdate][data-enddate]
//   selector: .cardText
//   class: cardText-secondary
//   class: cardTextCentered
//   class: emby-input
//   class: emby-select
//   class: emby-select-withcolor
//   class: material-icons
//   class: emby-button
//   global: ApiClient.getCurrentUserId
//   global: ApiClient.getJSON
//   global: ApiClient.getUrl

  var words = {
    en: { find: 'Channel name or number', all: 'All categories', failed: 'Search unavailable', reset: 'Clear', empty: 'No matching channels' },
    fr: { find: 'Nom ou numéro de chaîne', all: 'Toutes les catégories', failed: 'Recherche indisponible', reset: 'Effacer', empty: 'Aucune chaîne trouvée' },
    de: { find: 'Sendername oder Nummer', all: 'Alle Kategorien', failed: 'Suche nicht verfügbar', reset: 'Zurücksetzen', empty: 'Keine Sender gefunden' },
    es: { find: 'Nombre o número de canal', all: 'Todas las categorías', failed: 'Búsqueda no disponible', reset: 'Limpiar', empty: 'No se encontraron canales' },
    it: { find: 'Nome o numero del canale', all: 'Tutte le categorie', failed: 'Ricerca non disponibile', reset: 'Cancella', empty: 'Nessun canale trovato' },
    pt: { find: 'Nome ou número do canal', all: 'Todas as categorias', failed: 'Pesquisa indisponível', reset: 'Limpar', empty: 'Nenhum canal encontrado' },
  }
  var mounted
  function element(tag, parent, classes, label) {
    var child = document.createElement(tag)
    child.className = classes
    if (label) child.textContent = label
    parent.appendChild(child)
    return child
  }
  function ignore() {}
  function mount(grid, api, user) {
    var labels = words[document.documentElement.lang.slice(0, 2).toLowerCase()] || words.en
    var form = document.createElement('form')
    form.className = 'polyfinChannelSearch padded-left padded-right'
    form.setAttribute('role', 'search')
    form.style.cssText = 'display:flex;flex-wrap:wrap;align-items:center;gap:.7em;margin:0 0 1.2em'
    var field = element('label', form, '')
    field.style.cssText = 'position:relative;flex:1 1 17em;min-width:0;max-width:28em'
    var icon = element('span', field, 'material-icons search')
    icon.setAttribute('aria-hidden', 'true')
    icon.style.cssText = 'position:absolute;top:50%;transform:translateY(-50%);margin:0 .55em;font-size:1.35em;pointer-events:none;z-index:1'
    var input = element('input', field, 'emby-input')
    input.type = 'search'
    input.placeholder = labels.find
    input.setAttribute('aria-label', labels.find)
    input.style.cssText = 'height:2.55em;margin:0;padding:0 2.45em;border-radius:.35em'
    var groups = element('select', form, 'emby-select emby-select-withcolor')
    groups.style.cssText = 'width:auto;max-width:100%;height:2.55em;margin:0;padding:0 .65em;display:none;appearance:auto;border-radius:.35em'
    groups.setAttribute('aria-label', labels.all)
    element('option', groups, '', labels.all).value = ''
    var reset = element('button', form, 'emby-button', labels.reset)
    reset.type = 'button'
    reset.style.display = 'none'
    var status = element('span', form, '')
    status.setAttribute('role', 'status')
    grid.parentNode.insertBefore(form, grid)
    var order = null
    var first, last, size
    var timer
    var turn = 0
    function filter() {
      first = grid.firstElementChild
      last = grid.lastElementChild
      size = grid.childElementCount
      var cards = grid.querySelectorAll('.card[data-type="TvChannel"]')
      var count = 0
      for (var i = 0; i < cards.length; i++) {
        var card = cards[i]
        var position = order && order[card.getAttribute('data-id')]
        var hide = order && !position
        if (!hide) count++
        card.style.display = hide ? 'none' : ''
        card.style.order = position || ''
      }
      var message = order ? (count ? count + ' / ' + cards.length : labels.empty) : ''
      if (status.textContent !== message) status.textContent = message
    }
    function apply(delay) {
      clearTimeout(timer)
      var current = ++turn
      var term = input.value.trim()
      var group = groups.value
      reset.style.display = term || group ? '' : 'none'
      if (!term && !group) {
        order = null
        filter()
        return
      }
      timer = setTimeout(function () {
        if (window.ApiClient !== api || api.getCurrentUserId() !== user) return
        var params = { SearchTerm: term, GenreIds: group }
        api.getJSON(api.getUrl('Polyfin/LiveTv/ChannelIds', params)).then(function (ids) {
          if (current !== turn || window.ApiClient !== api || api.getCurrentUserId() !== user) return
          order = Object.create(null)
          for (var i = 0; i < ids.length; i++) order[ids[i]] = i + 1
          filter()
        }, function () {
          if (current !== turn) return
          order = null
          filter()
          status.textContent = labels.failed
        })
      }, delay)
    }
    form.addEventListener('submit', function (e) {
      e.preventDefault()
      apply(0)
    })
    groups.addEventListener('change', function () { apply(0) })
    input.addEventListener('input', function () { apply(220) })
    reset.addEventListener('click', function () {
      input.value = groups.value = ''
      apply(0)
      input.focus()
    })
    mounted = {
      api: api,
      user: user,
      grid: grid,
      update: function () {
        if (order && (first !== grid.firstElementChild || last !== grid.lastElementChild || size !== grid.childElementCount)) filter()
      },
      remove: function () {
        ++turn
        clearTimeout(timer)
        if (order) {
          order = null
          filter()
        }
        if (form.parentNode) form.parentNode.removeChild(form)
      },
    }
    api.getJSON(api.getUrl('Items/Filters2', { IncludeItemTypes: 'TvChannel' })).then(function (menu) {
      if (!form.parentNode || window.ApiClient !== api || api.getCurrentUserId() !== user) return
      var genres = menu.Genres || []
      for (var i = 0; i < genres.length; i++) element('option', groups, '', genres[i].Name).value = genres[i].Id
      if (genres.length) groups.style.display = ''
    }, ignore)
  }
  function caption(card, channel) {
    var texts = card.querySelectorAll('.cardText')
    if (!texts.length || card.querySelector('.polyfinChannel')) return
    var last = texts[texts.length - 1]
    var box = last.parentNode
    // Keep the player's localized time range when already drawn.
    if (texts.length === 1 || !/\d.* [-–] .*\d/.test(last.textContent)) {
      var start = new Date(card.getAttribute('data-startdate'))
      var end = new Date(card.getAttribute('data-enddate'))
      if (isFinite(start.getTime()) && end > start) {
        var options = { hour: 'numeric', minute: '2-digit' }
        var locale = document.documentElement.lang || undefined
        var range = start.toLocaleTimeString(locale, options) + ' – ' + end.toLocaleTimeString(locale, options)
        element('div', box, 'cardText cardText-secondary cardTextCentered polyfinRange', range)
      }
    }
    var number = channel.ChannelNumber || channel.Number
    var text = (number ? number + ' · ' : '') + channel.Name
    var line = element('div', box, 'cardText cardText-secondary cardTextCentered polyfinChannel', text)
    line.title = text
    line.dir = 'auto'
  }
  function describe(api, user, cards, ids) {
    api.getJSON(api.getUrl('LiveTv/Channels', { ChannelIds: ids.join(','), AddCurrentProgram: false })).then(function (page) {
      if (window.ApiClient !== api || api.getCurrentUserId() !== user) return
      var channels = {}
      page.Items.forEach(function (item) { channels[item.Id] = item })
      cards.forEach(function (card) {
        var channel = channels[card.getAttribute('data-channelid')]
        if (channel && card.parentNode && card.polyfinChannel === user + channel.Id) caption(card, channel)
      })
    }, ignore)
  }
  function onNow(api, user) {
    var selector = '.card[data-type="Program"][data-channelid][data-startdate][data-enddate]'
    var list = /[?&](?:section=onnow|isairing=true)(?:&|$)/i.test(location.hash)
    var found = document.querySelectorAll(list ? '.page:not(.hide) ' + selector :
      '.page:not(.hide) .homeSectionsContainer ' + selector + ', #liveTvPage:not(.hide) .verticalSection:first-child ' + selector)
    var cards = []
    var ids = []
    for (var i = 0; i < found.length; i++) {
      var card = found[i]
      var id = card.getAttribute('data-channelid')
      if (card.polyfinChannel === user + id) continue
      if (card.polyfinChannel) {
        var old = card.querySelectorAll('.polyfinChannel, .polyfinRange')
        for (var n = 0; n < old.length; n++) old[n].parentNode.removeChild(old[n])
        card.polyfinChannel = null
      }
      if (!/^[a-f0-9]{32}$/i.test(id) || Date.parse(card.getAttribute('data-startdate')) > Date.now()) continue
      card.polyfinChannel = user + id
      cards.push(card)
      if (ids.indexOf(id) < 0) ids.push(id)
      if (ids.length === 48) {
        describe(api, user, cards, ids)
        cards = []
        ids = []
      }
    }
    if (ids.length) describe(api, user, cards, ids)
  }
  function draw() {
    try {
      var route = /^#!?\/(home|livetv|list)(?:\.html)?(?:[?#]|$)/i.exec(location.hash)
      if (!route && !mounted) return
      var api = window.ApiClient
      var user = api && api.getCurrentUserId()
      var first = user && route && route[1].toLowerCase() === 'livetv' &&
        document.querySelector('#liveTvPage:not(.hide) .itemsContainer .card[data-type="TvChannel"]')
      var grid = first && first.parentNode
      if (mounted && (mounted.api !== api || mounted.user !== user || mounted.grid !== grid)) {
        mounted.remove()
        mounted = null
      }
      if (mounted) mounted.update()
      else if (grid) mount(grid, api, user)
      else if (user && route) onNow(api, user)
    } catch (error) {}
  }
  document.addEventListener('polyfinpagechange', draw)
  addEventListener('hashchange', draw)
