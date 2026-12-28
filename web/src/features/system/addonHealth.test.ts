import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AddonHealth } from '@/api'
import { addonState } from './addonHealth.ts'

const now = Date.parse('2026-03-02T10:17:30Z')
const at = new Date(now).toISOString()
const stream = { request: 'stream', failure: 'timeout', count: 2, at } as const
const addon = { enabled: true, requests: 4, failure: '', requestFailures: [stream] } as AddonHealth

test('a manifest answer leaves repeated stream failures visible for an hour', () => {
  assert.deepEqual(addonState(addon, now), { tone: 'warn', status: 'partial', failures: [stream] })
  for (const state of [
    addonState(addon, now + 3600001),
    addonState({ ...addon, requestFailures: [] }, now),
    addonState({ ...addon, requestFailures: undefined }, now),
  ])
    assert.deepEqual(state, { tone: 'ok', status: 'ok', failures: [] })
  const once = { ...stream, count: 1 }
  assert.deepEqual(addonState({ ...addon, requestFailures: [once] }, now), {
    tone: 'ok',
    status: 'ok',
    failures: [once],
  })
})

test('normal warnings and disabled addons take precedence over a partial outage', () => {
  assert.equal(
    addonState({ ...addon, failure: 'timeout', lastFailureAt: at, byHand: true }, now).status,
    'failing',
  )
  assert.deepEqual(addonState({ ...addon, enabled: false }, now), {
    tone: 'muted',
    status: 'off',
    failures: [],
  })
  assert.equal(addonState({ ...addon, requests: 0 }, now).status, 'unknown')
})
