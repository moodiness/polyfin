import assert from 'node:assert/strict'
import { test, type TestContext } from 'node:test'
import { canSkip, migrateDismissal, readSetup, saveSetup, setupKey } from './setup.ts'

function browser(t: TestContext) {
  const values = new Map<string, string>()
  const localStorage = {
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => values.set(key, value),
    removeItem: (key: string) => values.delete(key),
  }
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { localStorage } })
  t.after(() => Reflect.deleteProperty(globalThis, 'window'))
  return values
}

test('the first returning administrator can reopen setup without hiding it for others', (t) => {
  const data = browser(t)
  const key = setupKey('server:one', 'admin')
  data.set('polyfin.getStarted.dismissed', '1')
  assert.equal(readSetup(key).dismissed, true)
  migrateDismissal(key)
  migrateDismissal(key)
  assert.equal(readSetup(key).dismissed, true)
  assert.equal(readSetup(setupKey('server', 'one:admin')).dismissed, false)
  assert.equal(readSetup(setupKey('server:one', 'other')).dismissed, false)
  assert.equal(readSetup(setupKey('server:two', 'admin')).dismissed, false)
  saveSetup(key, { dismissed: false, skipped: ['users'] })
  assert.deepEqual(readSetup(key), { dismissed: false, skipped: ['users'] })
  saveSetup(key, { dismissed: false, skipped: [] })
  assert.deepEqual(readSetup(key).skipped, [])
})

test('a saved choice cannot skip backups, keys, libraries or secure access', (t) => {
  const data = browser(t)
  const ids = ['secretKey', 'backups', 'metadata', 'users', 'address', 'discovery', 'library']
  const choices = ['metadata', 'users', 'discovery']
  assert.deepEqual(ids.filter(canSkip), choices)
  data.set('key', JSON.stringify({ skipped: [...ids, 'users'], dismissed: 'false' }))
  assert.deepEqual(readSetup('key'), { dismissed: false, skipped: choices })
  for (const invalid of ['{', 'null', '[]', '{"skipped":"metadata"}']) {
    data.set('key', invalid)
    assert.deepEqual(readSetup('key'), { dismissed: false, skipped: [] })
  }
})

test('setup remains available without browser storage', () => {
  migrateDismissal('key')
  saveSetup('key', { dismissed: true, skipped: [] })
  assert.deepEqual(readSetup('key'), { dismissed: false, skipped: [] })
})
