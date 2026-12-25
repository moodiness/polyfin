import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { PlaybackAttempt } from '@/api'
import { commonFailure, playbackChanges, preparationCheck } from './playbackChanges.ts'

function sample(n: number, patch: Partial<PlaybackAttempt> = {}): PlaybackAttempt[] {
  return Array.from({ length: n }, (_, id) => ({
    id,
    started: '',
    userId: '',
    name: '',
    user: '',
    app: 'TV',
    device: '',
    source: '',
    tries: 1,
    delivery: 'directPlay',
    reasons: [],
    failure: '',
    switched: false,
    lookupMs: 0,
    sourcesMs: 100,
    selectionMs: 100,
    analysisMs: null,
    preparationMs: 200,
    mediaWaitMs: 0,
    firstByteMs: 200,
    reportedMs: null,
    stoppedMs: null,
    ...patch,
  }))
}

const failed = (n: number, failure = 'timeout') =>
  sample(n, { failure, delivery: '', firstByteMs: null, mediaWaitMs: null })

test('only observed outcomes count and failures need both a majority and a rise of two', () => {
  const recent = [...failed(2), ...failed(1, 'limit'), ...sample(2)]
  const previous = [...failed(1), ...sample(4, { firstByteMs: null, reportedMs: 0 })]
  const [change] = playbackChanges([
    ...failed(5, 'cancelled'),
    ...sample(8, { firstByteMs: null, mediaWaitMs: null }),
    ...failed(5, 'unreleased'),
    ...recent,
    ...previous,
    ...failed(5),
  ])
  assert.deepEqual(change, { metric: 'failures', recent, previous, now: 3, before: 1 })
  assert.equal(commonFailure(change.recent), 'timeout')
  assert.equal(commonFailure([...failed(2), ...failed(2, 'limit'), ...sample(1)]), undefined)
  assert.deepEqual(playbackChanges([...failed(2), ...sample(8)]), [])
  assert.deepEqual(playbackChanges([...recent, ...failed(2), ...sample(3)]), [])
  assert.deepEqual(playbackChanges([...failed(5), ...sample(4)]), [])
})

test('only a sustained rise of at least a second and a doubling of the median qualify', () => {
  const wait = (ms: number, n = 5) => sample(n, { mediaWaitMs: ms })
  assert.deepEqual(playbackChanges([...wait(999), ...wait(0)]), [])
  assert.deepEqual(playbackChanges([...wait(3000), ...wait(1501)]), [])
  assert.deepEqual(playbackChanges([...wait(30000, 2), ...wait(0, 8)]), [])
  const recent = [...wait(3000, 3), ...wait(0, 2)]
  const previous = wait(1500)
  assert.deepEqual(playbackChanges([...recent, ...previous]), [
    { metric: 'mediaWaitMs', recent, previous, now: 3000, before: 1500 },
  ])
})

test('a late app, direct-to-source playback and missing measurements do not inflate media wait', () => {
  const slow = sample(5, { mediaWaitMs: 1000 })
  for (const mediaWaitMs of [null, -1, NaN, Infinity]) {
    assert.deepEqual(playbackChanges([...slow, ...sample(5, { mediaWaitMs })]), [])
  }
  const other = [
    ...sample(5, { mediaWaitMs: null, firstByteMs: null, reportedMs: 90000 }),
    ...sample(2, { failure: 'stream_error', mediaWaitMs: 8000 }),
  ]
  const previous = sample(5)
  assert.deepEqual(playbackChanges([...other, ...slow, ...previous]), [
    { metric: 'mediaWaitMs', recent: slow, previous, now: 1000, before: 0 },
  ])
  assert.deepEqual(playbackChanges([...sample(5, { firstByteMs: 50000 }), ...previous]), [])
})

test('a different app or delivery method cannot manufacture a slowdown', () => {
  const slow = sample(5, { preparationMs: 4000, mediaWaitMs: 8000 })
  assert.deepEqual(playbackChanges([...slow, ...sample(5, { delivery: 'converted' })]), [])
  assert.deepEqual(playbackChanges([...slow, ...sample(5, { app: 'Mobile' })]), [])
  assert.deepEqual(playbackChanges([...failed(5), ...sample(5, { app: 'Mobile' })]), [])
  assert.deepEqual(playbackChanges([...slow, ...sample(5)].map((a) => ({ ...a, app: '' }))), [])
})

test('interleaved groups keep their own evidence and the most recent warning per measure', () => {
  const slow = sample(5, { preparationMs: 4000, sourcesMs: 3800, mediaWaitMs: 2000 })
  const previous = sample(5)
  const rows = [...slow, ...previous].flatMap((a) => [a, { ...a, app: 'Mobile' }])
  const copy = structuredClone(rows)
  const changes = playbackChanges(rows)
  assert.deepEqual(
    changes.map((c) => c.metric),
    ['preparationMs', 'mediaWaitMs'],
  )
  for (const c of changes) {
    assert.deepEqual(c.recent, slow)
    assert.deepEqual(c.previous, previous)
  }
  assert.deepEqual(rows, copy)
  assert.deepEqual(playbackChanges([...sample(5), ...slow, ...previous]), [])
})

test('the suggested preparation step needs evidence on both sides and never adds analysis twice', () => {
  for (const step of ['lookupMs', 'sourcesMs', 'selectionMs'] as const) {
    const recent = sample(5, { preparationMs: 3000, [step]: 2700 })
    const [change] = playbackChanges([...recent, ...sample(5)])
    assert.equal(preparationCheck(change), step)
  }
  const recent = sample(5, { preparationMs: 3000, selectionMs: 1200, analysisMs: 1150 })
  assert.equal(preparationCheck(playbackChanges([...recent, ...sample(5)])[0]), 'preparation')
  const previous = [...sample(3, { sourcesMs: null }), ...sample(2)]
  const [sparse] = playbackChanges([
    ...sample(5, { preparationMs: 3000, sourcesMs: 2800 }),
    ...previous,
  ])
  assert.equal(preparationCheck(sparse), 'preparation')
})

test('different accounts on the same app never create a timing or failure warning', () => {
  const prior = sample(5, { userId: 'earlier', user: 'TV' })
  const current = sample(5, { userId: 'newer', user: 'TV', preparationMs: 4000, mediaWaitMs: 5000 })
  const failures = failed(5).map((a) => ({ ...a, userId: 'newer', user: 'TV' }))
  assert.deepEqual(playbackChanges([...current, ...prior]), [])
  assert.deepEqual(playbackChanges([...failures, ...prior]), [])

  const previous = sample(5, { userId: 'newer', user: 'Renamed' })
  for (const recent of [current, failures]) {
    const changes = playbackChanges([...recent, ...prior, ...previous])
    assert.equal(changes.length, recent === current ? 2 : 1)
    for (const change of changes) {
      assert.deepEqual(change.recent, recent)
      assert.deepEqual(change.previous, previous)
    }
  }
})
