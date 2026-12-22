import assert from 'node:assert/strict'
import { test } from 'node:test'
import { attemptState, playbackReport, timings } from './attempts.ts'

test('unobserved times are absent, zero is measured, and the tails use nearest rank', () => {
  assert.deepEqual(timings([null]), { count: 0, median: null, p95: null, p99: null })
  assert.deepEqual(timings([3, null, 0]), { count: 2, median: 1.5, p95: 3, p99: 3 })
  assert.deepEqual(timings(Array.from({ length: 100 }, (_, i) => 100 - i)), {
    count: 100,
    median: 50.5,
    p95: 95,
    p99: 99,
  })
})

test('a request, a transfer and a report are distinct, and failures take precedence', () => {
  const pending = { failure: '', reportedMs: null, stoppedMs: null, firstByteMs: null }
  assert.equal(attemptState(pending), 'prepared')
  assert.equal(attemptState({ ...pending, firstByteMs: 0 }), 'served')
  assert.equal(attemptState({ ...pending, reportedMs: 0 }), 'reported')
  assert.equal(attemptState({ ...pending, stoppedMs: 1 }), 'stopped')
  assert.equal(attemptState({ ...pending, stoppedMs: 1, failure: 'stream_error' }), 'failed')
  assert.equal(attemptState({ ...pending, failure: 'cancelled' }), 'cancelled')
})

test('the copied diagnostic contains only fixed codes and numeric observations', () => {
  const secret = 'private://host/name?token=abcd'
  const a = {
    id: 498,
    started: '2026-03-02',
    userId: secret,
    titleId: secret,
    name: secret,
    user: secret,
    app: secret,
    device: secret,
    source: secret,
    tries: 2,
    delivery: 'directStream',
    reasons: [secret],
    failure: 'timeout',
    switched: true,
    lookupMs: 0,
    sourcesMs: 12,
    selectionMs: 2,
    analysisMs: null,
    preparationMs: 14,
    mediaWaitMs: 1,
    firstByteMs: 15,
    reportedMs: null,
    stoppedMs: null,
  }
  const diagnostic = JSON.parse(playbackReport('0.129.0', a))
  assert.deepEqual(diagnostic, {
    polyfin: '0.129.0',
    area: 'playback',
    state: 'failed',
    delivery: 'directStream',
    failure: 'timeout',
    tries: 2,
    switched: true,
    lookupMs: 0,
    sourcesMs: 12,
    selectionMs: 2,
    analysisMs: null,
    preparationMs: 14,
    mediaWaitMs: 1,
    firstByteMs: 15,
    reportedMs: null,
    stoppedMs: null,
  })
  const bad = Object.assign({}, a, {
    delivery: secret,
    failure: secret,
    tries: secret,
    lookupMs: secret,
    switched: secret,
    more: secret,
  })
  const report = playbackReport(secret, bad)
  assert.doesNotMatch(report, /private|abcd|2026|498/)
  assert.equal(JSON.parse(report).failure, null)
})
