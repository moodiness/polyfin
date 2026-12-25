import assert from 'node:assert/strict'
import { readdirSync } from 'node:fs'
import { test } from 'node:test'
import home from '../../i18n/en/home.ts'
import {
  historyKey,
  lastRead,
  releaseHistory,
  rememberRead,
  stableVersion,
} from './releaseHistory.ts'

const summaries = {
  '0.99.0': 'Oldest',
  '0.100.0': 'Next minor',
  '0.100.1': 'First patch',
  '0.100.12': 'Latest patch',
  '0.101.0': 'Future version',
}

test('Home shows every missed release up to the running version, newest first', () => {
  const entries = releaseHistory(summaries, '0.100.12', '0.99.0')
  assert.deepEqual(
    entries.map(({ version }) => version),
    ['0.100.12', '0.100.1', '0.100.0', '0.99.0'],
  )
  assert.deepEqual(
    entries.filter(({ unread }) => unread).map(({ summary }) => summary),
    ['Latest patch', 'First patch', 'Next minor'],
  )
})

test('the first visit flags only the installed version, even before a summary is available', () => {
  const entries = releaseHistory(summaries, '0.100.2', null)
  assert.deepEqual(
    entries.filter(({ unread }) => unread),
    [{ version: '0.100.2', summary: undefined, unread: true }],
  )
  assert.equal(
    releaseHistory(summaries, '0.100.2', '0.100.2').some((item) => item.unread),
    false,
  )
})

test('custom builds and prereleases do not announce a stable release', () => {
  for (const version of ['dev', '0.100', '0.100.1-rc.2', '0.100.1-local', '0.100.1/other']) {
    assert.deepEqual(releaseHistory(summaries, version, null), [])
  }
})

test('read markers survive a rollback and are private to the server and account', (t) => {
  const data = new Map<string, string>()
  Object.defineProperty(globalThis, 'window', {
    configurable: true,
    value: { localStorage: { getItem: data.get.bind(data), setItem: data.set.bind(data) } },
  })
  t.after(() => Reflect.deleteProperty(globalThis, 'window'))
  const key = historyKey('one', 'admin')
  data.set(key, 'invalid')
  assert.equal(lastRead(key), null)
  assert.equal(rememberRead(key, '0.100.12'), '0.100.12')
  assert.equal(lastRead(historyKey('one', 'someone-else')), null)
  assert.equal(lastRead(historyKey('two', 'admin')), null)
  assert.equal(rememberRead(key, '0.99.0'), '0.100.12')
  assert.equal(lastRead(key), '0.100.12')
  assert.ok(releaseHistory(summaries, '0.99.0', lastRead(key)).every((entry) => !entry.unread))
})

test('blocked storage still allows the current page to clear the indicator', () => {
  assert.equal(lastRead('blocked'), null)
  assert.equal(rememberRead('blocked', '0.100.12'), '0.100.12')
})

test('recent stable release notes have summaries on Home', () => {
  const notes = new URL('../../../../.github/release-notes/', import.meta.url)
  for (const file of readdirSync(notes)) {
    if (!file.endsWith('.md')) continue
    const version = file.slice(0, -3)
    if (!stableVersion(version) || version.localeCompare('0.149.0', 'en', { numeric: true }) < 0)
      continue
    assert.ok(
      Object.hasOwn(home.dashboard.whatsNew.highlights, version),
      'Missing summary for ' + version,
    )
  }
})
