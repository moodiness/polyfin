import assert from 'node:assert/strict'
import { test } from 'node:test'
import { statementProfile } from './statements.mjs'

function row(id, calls, ms) {
  return { id, calls: String(calls), ms, rows: '18', hits: '11', reads: '3', written: '2' }
}

test('only work during the replay counts, ranked by total time without SQL or parameters', () => {
  const id = '9223372036854775807'
  const old = row('0', 8, 41)
  const sample = statementProfile(
    [old, row(id, 4, 12)],
    [old, { ...row(id, 6, 15), query: 'private' }, row('-3', 10, 9)],
  )
  assert.equal(sample.sqlCalls, 12)
  assert.deepEqual(
    sample.statements.map((s) => s.id),
    ['-3', id],
  )
  assert.deepEqual(sample.statements[1], {
    id,
    calls: 2,
    totalMs: 3,
    meanMs: 1.5,
    rows: 0,
    sharedHits: 0,
    sharedReads: 0,
    tempBlocksWritten: 0,
  })
  assert.equal(sample.statements[0].tempBlocksWritten, 2)
})

test('a reset or eviction cannot look like an improvement', () => {
  const before = [row('4', 42, 75)]
  assert.throws(() => statementProfile(before, []), /disappeared/)
  assert.throws(() => statementProfile(before, [row('4', 1, 1)]), /Invalid/)
})

test('a disabled or unreadable profile is not reported as zero work', () => {
  const same = [row('7', 3, 5)]
  assert.throws(() => statementProfile([], []), /No SQL/)
  assert.throws(() => statementProfile(same, same), /No SQL/)
  assert.throws(() => statementProfile([], [row(null, 3, 5)]), /hidden/)
})
