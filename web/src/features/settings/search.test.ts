import assert from 'node:assert/strict'
import { test } from 'node:test'
import de from '../../i18n/de/settings.ts'
import en from '../../i18n/en/settings.ts'
import es from '../../i18n/es/settings.ts'
import fr from '../../i18n/fr/settings.ts'
import it from '../../i18n/it/settings.ts'
import ptBR from '../../i18n/pt-BR/settings.ts'
import { settingEntries, type SettingEntry } from './catalog.ts'
import { matchesIn, searchTerms, settingsSearch } from './search.ts'

const range = () => ({ min: '1', max: '128', default: '' })

test('words in any order find a setting, including a choice that is not selected', () => {
  for (const language of [de, en, es, fr, it, ptBR]) {
    const find = settingsSearch(settingEntries, language, range, (id) => id)
    const redirect = find(searchTerms('  moonfin   ANDROID  moonfin '))
    assert.equal(redirect[0].entry.anchor, 'redirect-android-ranges')
    const { reliability } = language.settings.versionOrder.criteria
    const order = find(searchTerms(reliability + ' versions'))
    assert.equal(order[0].entry.anchor, 'version-order')
    assert.equal(order[0].excerpt, reliability)
  }
})

test('the name ranks above keywords and help, with ties in form order', () => {
  const entries: SettingEntry[] = [
    {
      section: 'general',
      anchor: 'help',
      label: () => 'Other',
      help: () => 'Change the server name',
    },
    { section: 'general', anchor: 'key', label: () => 'Other', keywords: ['Server name'] },
    { section: 'general', anchor: 'other', label: () => 'Name of the server' },
    { section: 'general', anchor: 'more', label: () => 'Server names' },
    { section: 'general', anchor: 'exact', label: () => 'Server name' },
  ]
  const find = settingsSearch(entries, en, range, () => 'General')
  assert.deepEqual(
    find(searchTerms('server name')).map(({ entry }) => entry.anchor),
    ['exact', 'other', 'more', 'key', 'help'],
  )
})

test('all terms must occur in the same setting, across section, name, help and keywords', () => {
  const find = settingsSearch(settingEntries, fr, range, (id) =>
    id === 'general' ? 'Général' : id,
  )
  assert.equal(find(searchTerms('serveur nom'))[0].entry.anchor, 'server-name')
  const result = find(searchTerms('general serveur 128'))
  assert.equal(result[0].entry.anchor, 'server-name')
  assert.match(result[0].excerpt!, /128/)
  assert.equal(find(searchTerms('general X-Emby api_key'))[0].entry.anchor, 'legacy-authorization')
  for (const query of ['  ', '\u0301', 'serveur nom mot-introuvable', 'X-Emby Moonbase']) {
    assert.deepEqual(find(searchTerms(query)), [])
  }
})

test('repeated searches reuse translated labels, choices and help', () => {
  let reads = 0
  const get = () => {
    reads++
    return 'language'
  }
  const find = settingsSearch(
    [{ section: 'general', anchor: 'language', label: get, help: get, choices: () => [get()] }],
    en,
    range,
    get,
  )
  for (const query of ['l', 'la', 'lang', 'language']) {
    assert.equal(find(searchTerms(query)).length, 1)
  }
  assert.equal(reads, 4)
})

test('highlighting respects decomposed accents, literal punctuation and overlapping words', () => {
  const text = 'Télé  (Te\u0301le\u0301) et téléviseur'
  const positions = matchesIn(text, searchTerms('viseur télé (tele) tele'))
  assert.deepEqual(
    positions.map(([from, to]) => text.slice(from, to)),
    ['Télé', '(Te\u0301le\u0301)', 'télé', 'viseur'],
  )
  assert.deepEqual(matchesIn('Déjà', searchTerms('dé déjà éjà')), [[0, 4]])
  assert.deepEqual(matchesIn('👀 e\u0301', ['e']), [[3, 5]])
})

test('pasted paths and row links find translated controls without indexing their values', () => {
  for (const language of [de, en, es, fr, it, ptBR]) {
    const find = settingsSearch(settingEntries, language, range, () => 'General')
    const root = language.settings.title
    for (const separator of [' › ', '→', ' / ', ' > ']) {
      const trail = [root, 'General', language.settings.serverName].join(separator)
      assert.equal(find(searchTerms(trail, root))[0].entry.anchor, 'server-name')
    }
    for (const query of [
      '#server-name',
      '/settings/general#server-name',
      'https://home.example/admin/settings/general#server-name',
    ]) {
      assert.deepEqual(
        find(searchTerms(query, root)).map((r) => r.entry.anchor),
        ['server-name'],
      )
    }
    assert.deepEqual(find(searchTerms('#server')), [])
    assert.deepEqual(searchTerms(' / › ', root), [])
    assert.deepEqual(searchTerms('api_key X-Emby video/mp4'), ['api_key', 'x-emby', 'video/mp4'])
  }
})
