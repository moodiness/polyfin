import assert from 'node:assert/strict'
import { test } from 'node:test'
import { attemptState, timings } from './attempts.ts'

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
