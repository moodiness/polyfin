import assert from 'node:assert/strict'
import { test } from 'node:test'

// Each import represents a fresh arrival from the web player in this test's Node process.
async function arrive(name: string): Promise<typeof import('../../webClientSession.ts')> {
  const credentials = { Servers: [{ Id: 'local', UserId: 'aa-BB', AccessToken: 'test' }] }
  Object.defineProperties(globalThis, {
    window: {
      configurable: true,
      value: {
        location: { href: 'https://example.test/admin/?from=web' },
        history: { replaceState() {} },
      },
    },
    localStorage: { configurable: true, value: { getItem: () => JSON.stringify(credentials) } },
  })
  return import(new URL(`../../webClientSession.ts?${name}`, import.meta.url).href)
}

test('a failed account switch still needs to sign out the earlier user on retry', async () => {
  const session = await arrive('switch')
  assert.equal(session.arrivedAsAnotherUser('local', 'previous'), true)
  // DELETE failed. Reading the same account again must repeat the switch.
  assert.equal(session.arrivedAsAnotherUser('local', 'previous'), true)
  assert.equal(session.takeWebClientToken('local'), 'test')
  assert.equal(session.takeWebClientToken('local'), null)
  assert.equal(session.arrivedAsAnotherUser('local', 'previous'), false)
})

test('a handoff without an existing session cannot replace a later password sign-in', async () => {
  const session = await arrive('empty')
  assert.equal(session.takeWebClientToken('local'), 'test')
  assert.equal(session.arrivedAsAnotherUser('local', 'password-user'), false)
})

test('the same account keeps its session across both formats of the user ID', async () => {
  const session = await arrive('same')
  assert.equal(session.arrivedAsAnotherUser('local', 'AA-bb'), false)
  assert.equal(session.arrivedAsAnotherUser('local', 'another'), false)
})
