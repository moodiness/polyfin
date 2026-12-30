package server

import (
	"bytes"
	"os/exec"
	"testing"
)

// Run the served script with the two video sections of the web player.
// Each fetcher returns the same objects as long as its query stays cached.
func TestCombinedWatchingOnTheWebHome(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is not installed")
	}
	const test = scriptRunner + `
const assert = require('node:assert/strict')
const script = require('node:fs').readFileSync(0, 'utf8')
const settle = () => new Promise(resolve => setImmediate(resolve))
const noop = () => {}
const location = { href: 'http://polyfin.test/web/#/home', hash: '#/home' }
let user = 'one', combine = false, allApps = false, preferences = {}, tv = false
let rows = {}, requests = 0
const home = {
  closest: () => null, children: [],
  querySelectorAll: s => s === '.itemsContainer[data-monitor="videoplayback,markplayed"]'
    ? Object.values(rows).filter(r => r.getAttribute('data-monitor') === 'videoplayback,markplayed') : [],
  contains: row => Object.values(rows).includes(row),
  querySelector: s => rows[s] && rows[s].section
}
const document = {
  createElement: () => ({ style: {} }),
  body: {}, head: { appendChild: noop }, documentElement: { lang: 'en', classList: { contains: s => tv && s === 'layout-tv' } },
  querySelectorAll: s => s === '.homeSectionsContainer' ? [home] : [], querySelector: () => null, getElementById: () => null,
}
const api = {
  serverId: () => 'server', getUrl: path => path, getCurrentUserId: () => user,
  getDisplayPreferences: async () => ({ CustomPrefs: preferences }),
  getJSON: async path => {
    if (path !== 'Polyfin/HomeRows') return {}
    requests++
    return { Items: [], CombineContinueWatching: combine, CombineWatchingApps: allApps }
  },
}
class HTMLDivElement {}
runScript(script, { document, HTMLDivElement, window: { ApiClient: api }, location,
  history: { pushState: noop, replaceState: noop }, addEventListener: noop, clearTimeout: noop,
  setTimeout: noop, MutationObserver: class { observe() {} disconnect() {} },
})
function section(index, kind) {
  const row = new HTMLDivElement()
  rows['.section' + index] = row
  const monitor = kind === 'audio' ? 'audioplayback,markplayed' : 'videoplayback,markplayed'
  row.section = { querySelector: s => s === '.sectionTitle' || (s === '.sectionTitleContainer .sectionTitle' && kind === 'nextup') ? {} : null }
  row.closest = s => s === '.verticalSection' ? row.section : s === '.homeSectionsContainer' ? home : null
  row.getAttribute = k => k === 'data-monitor' ? monitor : null
  row.reads = 0
  row.fetchData = async () => { row.reads++; return row.result }
  row.notifyRefreshNeeded = () => {
    row.refresh = row.fetchData().then(data => { row.ids = Array.from(data.Items, x => x.Id).join(' ') })
  }
  return row
}
const draw = () => document.dispatchEvent({ type: 'polyfinpagechange' })
async function reopen() {
  location.hash = '#/search'; draw()
  location.hash = '#/home'; draw()
  await settle()
}
;(async () => {
  const resume = section(1, 'resume'), next = section(5, 'nextup'), audio = section(2, 'audio')
  const film = { Id: 'film' }, episode = { Id: 'ep-1', SeriesId: 'aa-bb' }
  const progress = Object.freeze({ Items: Object.freeze([film, episode]) })
  const suggestions = Object.freeze({ Items: Object.freeze([
    { Id: 'ep2', SeriesId: 'AABB' }, { Id: 'EP1' }, { Id: 'other', SeriesId: 'cc' },
    { Id: 'rewatch', SeriesId: 'cc' }, { Id: 'other', SeriesId: 'cc' },
  ]) })
  resume.result = progress
  next.result = suggestions
  await settle()
  assert.equal(await resume.fetchData(), progress)
  assert.equal(await next.fetchData(), suggestions)
  combine = true
  await reopen()
  assert.equal(resume.ids, 'film ep-1 other rewatch')
  assert.equal(next.ids, '')
  assert.equal(resume.reads, 2)
  assert.equal(next.reads, 2)
  assert.equal(audio.reads, 0)
  draw(); draw(); await settle()
  assert.equal(requests, 2)
  assert.equal(resume.reads, 2)
  // The merged row compares the previous episode's play to real resume
  // dates. Cached rows retain their own order and user data.
  const paused = Object.freeze({ Id: 'paused', UserData: { LastPlayedDate: '2026-03-19T21:15:12.1234Z' } })
  const old = Object.freeze({ Id: 'old', UserData: { LastPlayedDate: '2025-12-19T21:15:12.0000000Z' } })
  const recent = Object.freeze({ Id: 'recent', SeriesId: 'aa', PolyfinPreviousPlayDate: '2026-03-19T21:15:12.12345Z' })
  const tied = Object.freeze({ Id: 'tied', SeriesId: 'bb', PolyfinPreviousPlayDate: '2026-03-19T21:15:12.1234Z' })
  const undated = Object.freeze({ Id: 'undated', SeriesId: 'cc', UserData: { LastPlayedDate: '2026-12-10T12:00:00Z' } })
  resume.result = { Items: Object.freeze([paused, old, film]) }
  next.result = { Items: Object.freeze([undated, recent, tied]) }
  for (const apps of [false, true]) {
    allApps = apps
    await reopen()
    resume.notifyRefreshNeeded(true); next.notifyRefreshNeeded(true)
    await settle()
    assert.equal(resume.ids, 'recent paused tied old film undated')
    assert.equal(next.ids, '')
    assert.equal(resume.polyfinWatching.resuming.recent, undefined)
    assert.equal(resume.polyfinWatching.resuming.paused, true)
    assert.equal(recent.UserData, undefined)
    assert.equal(next.result.Items[0], undated)
  }
  resume.result = progress
  next.result = suggestions
  // All apps keep one card per series, including rewatches. An embedded
  // player can receive a suggestion directly in the first response.
  allApps = true
  await reopen()
  resume.notifyRefreshNeeded(true); next.notifyRefreshNeeded(true)
  await settle()
  assert.equal(resume.ids, 'film ep-1 other')
  resume.result = { Items: [episode, { Id: 'older', SeriesId: 'aa-bb' },
    { Id: 'other', SeriesId: 'cc', UserData: { PlaybackPositionTicks: 0 } }] }
  next.result = { Items: [] }
  resume.notifyRefreshNeeded(true); next.notifyRefreshNeeded(true)
  await settle()
  assert.equal(resume.ids, 'ep-1 other')
  assert.equal(resume.polyfinWatching.resuming.ep1, true)
  assert.equal(resume.polyfinWatching.resuming.other, undefined)
  allApps = false
  await reopen()
  // Playback ended. The next episode can now appear in the first row.
  resume.result = { Items: [] }
  next.result = { Items: [{ Id: 'ep2', SeriesId: 'aabb' }] }
  resume.notifyRefreshNeeded(true); next.notifyRefreshNeeded(true)
  await settle()
  assert.equal(resume.ids, 'ep2')
  assert.equal(next.ids, '')
  // One failure leaves the successful section usable. A retry combines again.
  resume.result = Promise.reject(new Error('offline'))
  const results = await Promise.allSettled([resume.fetchData(), next.fetchData()])
  assert.equal(results[0].status, 'rejected')
  assert.equal(results[1].value, next.result)
  resume.result = progress
  assert.equal((await resume.fetchData()).Items.length, 2)
  // Another profile must not get a pending combined response.
  let finish
  resume.result = new Promise(resolve => { finish = resolve })
  const late = resume.fetchData()
  user = 'two'; combine = false; resume.result = { Items: [] }; next.result = { Items: [] }
  draw(); finish(progress); await settle()
  assert.equal((await late).Items.length, 0)
  assert.equal(await resume.fetchData(), resume.result)
  // The TV layout adds library buttons before the two reordered sections.
  tv = true; combine = true; preferences = { homesection0: 'nextup', homesection1: 'resume', homesection5: 'none' }
  rows = {}
  const second = section(1, 'nextup'), first = section(2, 'resume')
  first.result = progress; second.result = suggestions
  await reopen()
  assert.equal(first.ids, 'film ep-1 other rewatch')
  assert.equal(second.ids, '')
  // A different device's saved order must not reverse the cached rows.
  preferences.homesection0 = 'resume'; preferences.homesection1 = 'nextup'
  rows = {}
  const early = section(1, 'nextup'), lateResume = section(2, 'resume')
  early.result = suggestions; lateResume.result = progress
  await reopen()
  assert.equal(lateResume.ids, 'film ep-1 other rewatch')
  assert.equal(early.ids, '')
  // Turning a section off leaves the other section exactly as configured.
  preferences.homesection0 = 'none'
  delete rows['.section2']
  await reopen()
  assert.equal(await early.fetchData(), suggestions)
  // Even a duplicated section must not be mistaken for its counterpart.
  const duplicate = section(2, 'nextup')
  duplicate.result = suggestions
  await reopen()
  assert.equal(await duplicate.fetchData(), suggestions)
})().catch(err => { console.error(err); process.exitCode = 1 })
`
	command := exec.CommandContext(t.Context(), node, "-e", test)
	command.Stdin = bytes.NewReader(webScriptBody)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Combined watching on the home screen: %v\n%s", err, output)
	}
}
