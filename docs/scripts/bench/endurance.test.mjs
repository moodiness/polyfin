import assert from 'node:assert/strict'
import { mkdtemp, readFile, rm } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import test from 'node:test'
import { compareLoad, withJournal } from './endurance.mjs'

test('playback and browsing run separately and together in alternating order', async () => {
  for (const round of [0, 1]) {
    const calls = []
    const task = (name) => async () => {
      calls.push(name)
      await new Promise((resolve) => setImmediate(resolve))
      calls.push(name + ' done')
    }
    const result = await compareLoad(round, { readMs: task('read'), gridMs: task('grid') })
    const isolated = ['read', 'read done', 'grid', 'grid done']
    const mixed = ['read', 'grid', 'read done', 'grid done']
    assert.deepEqual(calls, round ? [...mixed, ...isolated] : [...isolated, ...mixed])
    assert(result.mixed.overlapMs > 0)
    for (const sample of Object.values(result)) assert(sample.readMs > 0 && sample.gridMs > 0)
  }
})

test('a failed search fails the entire pair', async () => {
  const search = async () => {
    throw new Error('incomplete search')
  }
  await assert.rejects(
    compareLoad(1, { readMs: async () => {}, titlesMs: search }),
    /incomplete search/,
  )
})

const options = { viewers: 8, rounds: 2, interval: 60, diagnostics: true }

async function journal(t) {
  const dir = await mkdtemp(join(tmpdir(), 'polyfin-journal-'))
  t.after(() => rm(dir, { recursive: true, force: true }))
  const path = join(dir, 'run.ndjson')
  const read = async () =>
    (await readFile(path, 'utf8'))
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line))
  return { path, read }
}

test('verified rounds reach disk during the run, before the final checks', async (t) => {
  const { path, read } = await journal(t)
  await withJournal(path, options, async (record) => {
    await record({ round: 1, elapsedMs: 1250, rssMiB: 32 })
    const rows = await read()
    assert.equal(rows[0].viewers, 8)
    assert.equal(rows[0].diagnostics, true)
    assert.equal(rows[0].event, 'start')
    assert.deepEqual(rows.slice(1), [{ event: 'round', round: 1, elapsedMs: 1250, rssMiB: 32 }])
    await record({ round: 2, elapsedMs: 62500, rssMiB: 38 })
  })
  const rows = await read()
  assert.deepEqual(
    rows.map((row) => row.event),
    ['start', 'round', 'round', 'complete'],
  )
  await assert.rejects(
    withJournal(path, options, () => assert.fail()),
    { code: 'EEXIST' },
  )
  assert.deepEqual(await read(), rows)
})

test('a failed final diagnostic leaves the measurements without a success marker', async (t) => {
  const { path, read } = await journal(t)
  await assert.rejects(
    withJournal(path, options, async (record) => {
      await record({ round: 1 })
      await record({ round: 2 })
      throw new Error('member transfer count')
    }),
    /member transfer count/,
  )
  assert.deepEqual(
    (await read()).map((row) => row.event),
    ['start', 'round', 'round'],
  )
})

test('an ordinary run uses its original in-memory report', async () => {
  const result = await withJournal(undefined, options, async (record) => {
    assert.equal(record, undefined)
    return { samples: [{ startMs: 150 }] }
  })
  assert.equal(result.samples[0].startMs, 150)
})
