package server

import (
	"bytes"
	"os/exec"
	"testing"
)

// Exercise the script as served. The player supplies the channel cards
// and keeps their actions. A late reply must not undo the latest search,
// and On Now must keep the player's own time range when it has one.
func TestLiveTVControlsAndCaptions(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is not installed")
	}
	const test = scriptRunner + `
const assert = require('node:assert/strict')
const script = require('node:fs').readFileSync(0, 'utf8')
function element(tag) {
  return {
    tag, children: [], style: {}, value: '', textContent: '', attrs: {}, events: {},
    classList: { add() {}, remove() {}, contains: () => false, toggle() {} },
    querySelector: () => null, querySelectorAll: () => [], contains: () => false,
    setAttribute(k,v) { this.attrs[k] = v }, getAttribute(k) { return this.attrs[k] || null },
    removeAttribute(k) { delete this.attrs[k] },
    addEventListener(k,f) { this.events[k] = f }, focus() {},
    insertBefore(c) { this.children.unshift(c); c.parentNode = this },
    appendChild(c) { this.children.push(c); c.parentNode = this; return c },
    removeChild(c) { this.children = this.children.filter(x => x !== c); c.parentNode = null },
  }
}
const id = 'a'.repeat(32), other = 'b'.repeat(32)
const page = element('div'), grid = page.appendChild(element('div'))
for (const k of [id,other]) grid.appendChild(element('div')).setAttribute('data-id', k)
grid.querySelectorAll = () => grid.children
function programme(time) {
  const card = element('div')
  page.appendChild(card)
  card.attrs = { 'data-channelid': id, 'data-startdate': '2022-01-01T22:00:00Z', 'data-enddate': '2022-01-01T23:15:00Z' }
  card.appendChild(element('div')).textContent = 'Today'
  if (time) card.appendChild(element('div')).textContent = time
  card.querySelectorAll = s => s === '.cardText' ? card.children : []
  return card
}
const programmes = [programme('10:00 PM - 11:15 PM'), programme('')]
const location = { href: 'http://polyfin.test/web/#/livetv?tab=2', hash: '#/livetv?tab=2', pathname: '/web/', search: '' }
const document = Object.assign(element('document'), {
  head: element('head'), body: element('body'), documentElement: { lang: 'fr' }, cookie: '',
  createElement: element, createTextNode: () => ({}), getElementById: () => null,
  querySelector: s => s.includes('#liveTvPage') && s.includes('TvChannel') ? grid.children[0] : null,
  querySelectorAll: s => s.includes('.homeSectionsContainer') && s.includes('Program') ? programmes : [],
})
delete document.addEventListener
const window = {}
let timer
const noop = () => {}
runScript(script, { document, window, location, history: { pushState: noop, replaceState: noop },
  addEventListener: noop, clearTimeout: noop, setInterval: noop, clearInterval: noop,
  setTimeout: f => { timer = f }, MutationObserver: class { observe() {} disconnect() {} },
})
let user = 'one', lookups = 0
const pending = []
window.ApiClient = {
  getCurrentUserId: () => user,
  getUrl: (path, params) => ({path, params}),
  getJSON: ({path, params}) => {
    if (path === 'Items/Filters2') return Promise.resolve({ Genres: [{Name:'Local | Arts, HD', Id:'arts'}] })
    if (path === 'Polyfin/LiveTv/ChannelIds') return new Promise(resolve => pending.push({params, resolve}))
    if (path === 'LiveTv/Channels') {
      assert.equal(params.ChannelIds, id)
      assert.equal(params.AddCurrentProgram, false)
      lookups++
      return Promise.resolve({Items:[{Id:id, ChannelNumber:'5.1', Name:'News & Music'}]})
    }
    return Promise.resolve({})
  },
}
const draw = () => document.dispatchEvent({type:'polyfinpagechange'})
const flush = () => new Promise(resolve => setImmediate(resolve))
;(async function () {
  draw(); draw(); await flush()
  const form = page.children[0]
  assert.equal(form.tag, 'form')
  assert.equal(page.children.filter(el => el.tag === 'form').length, 1)
  const [field, groups, clear, status] = form.children
  assert.equal(groups.children[1].textContent, 'Local | Arts, HD')
  const input = field.children.find(c => c.tag === 'input')
  input.value = '5'; input.events.input(); timer()
  groups.value = 'arts'; groups.events.change(); timer()
  assert.equal(pending[1].params.GenreIds, 'arts')
  assert.equal(pending[1].params.SearchTerm, '5')
  pending[1].resolve([other]); await flush()
  pending[0].resolve([id]); await flush()
  assert.equal(grid.children[0].style.display, 'none')
  assert.equal(grid.children[1].style.display, '')
  assert.equal(status.textContent, '1 / 2')
  input.value = '51'; input.events.input(); timer()
  clear.events.click()
  pending[2].resolve([id]); await flush()
  assert.ok(grid.children.every(c => !c.style.display && !c.style.order))
  input.value = '7'; input.events.input(); timer()
  user = 'two'
  pending[3].resolve([id]); await flush()
  assert.ok(grid.children.every(c => !c.style.display && !c.style.order))
  location.hash = '#/home'
  draw(); draw(); await flush()
  assert.equal(form.parentNode, null)
  assert.equal(lookups, 1)
  for (const card of programmes) {
    assert.equal(card.children.length, 3)
    assert.equal(card.children[2].textContent, '5.1 · News & Music')
  }
  assert.equal(programmes[0].children[1].textContent, '10:00 PM - 11:15 PM')
  assert.match(programmes[1].children[1].textContent, / – /)
})().catch(err => { console.error(err); process.exitCode = 1 })
`
	command := exec.CommandContext(t.Context(), node, "-e", test)
	command.Stdin = bytes.NewReader(webScriptBody)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Live TV in the web player: %v\n%s", err, output)
	}
}
