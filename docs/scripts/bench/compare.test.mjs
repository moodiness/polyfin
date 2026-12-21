import assert from 'node:assert/strict'
import test from 'node:test'
import { compare } from './compare.mjs'

const seed = { source: 'synthetic', seededAt: '2026-12-01' }
function library(ms) {
  const warm = ms.map((ms) => ({ ms, requests: [{ index: 0, status: 200 }] }))
  return {
    seed,
    screens: [{ name: 'Guide', waves: [[{ index: 0 }]] }],
    results: {
      settled: {
        screens: { Guide: { warm } },
        process: {
          warm: {
            cpuSeconds: 1,
            rssPeakMb: 2,
            heapInusePeakMb: 1,
            allocatedMb: 3,
            allocations: 10,
            sqlCalls: 15,
          },
        },
      },
    },
  }
}
const play = {
  clients: 2,
  rounds: 1,
  samples: [
    { ms: 40, info: 12, stream: 28 },
    { ms: 50, info: 10, stream: 40 },
  ],
}

test('shows tails and gates p50 only when both limits are crossed', () => {
  const result = compare(library([100, 90, 110]), library([125, 125, 500]), play, play)
  assert.deepEqual(result.failed, [])
  assert.match(result.markdown, /100.0 → 125.0 .*110.0 → 500.0/)
  assert.match(result.markdown, /PostgreSQL statements/)
  const near = library([20])
  near.results.settled.process.warm.allocatedMb = 2.999
  assert.match(compare(library([20]), near, play, play).markdown, /≈0%/)
  assert.deepEqual(compare(library([10]), library([29]), play, play).failed, [])
  assert.deepEqual(compare(library([10]), library([30]), play, play).failed, ['Guide'])
  const slow = {
    ...play,
    samples: play.samples.map((s) => ({ ...s, ms: s.ms + 30, info: s.info + 30 })),
  }
  assert.deepEqual(compare(library([10]), library([10]), play, slow).failed, [
    'Play to first MiB (2 devices)',
    '↳ PlaybackInfo',
  ])
})

test('incomplete or different workloads never count as a speedup', () => {
  const base = library([20])
  const check = (changed) => compare(base, changed, play, play)
  assert.throws(() => check({ ...base, seed: { ...seed, source: 'another' } }), /different seeds/)
  assert.throws(() => check(library([])), /missing or invalid samples/)
  assert.throws(() => check(library([NaN])), /missing or invalid samples/)
  const bad = library([1])
  const requests = bad.results.settled.screens.Guide.warm[0].requests
  for (const status of [0, 404, 500]) {
    requests[0].status = status
    assert.throws(() => check(bad), /request 0/)
  }
  requests.pop()
  assert.throws(() => check(bad), /missing requests/)
  const partial = library([1])
  partial.results.settled.process.warm.allocations = null
  assert.throws(() => check(partial), /invalid Allocations/)
  assert.throws(() => compare(base, base, play, { ...play, rounds: 2 }), /incomplete playback/)
})
