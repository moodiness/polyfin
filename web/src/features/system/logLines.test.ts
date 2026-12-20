import assert from 'node:assert/strict'
import { test } from 'node:test'
import { logFilter, readLogPage } from './logLines.ts'

test('a different log replaces the old one even when it has more lines', () => {
  const cursor = { next: 4, instance: 'before' }
  const page = { next: 6, instance: 'after', lines: ['first', 'second'] }
  const { restarted, added } = readLogPage(cursor, page)
  assert.equal(restarted, true)
  assert.deepEqual(
    added.map((line) => line.seq),
    [4, 5],
  )
  assert.equal(readLogPage({ ...cursor, instance: 'after' }, page).restarted, false)
  assert.equal(readLogPage(cursor, { next: 0, lines: [] }).restarted, true)
  assert.equal(readLogPage({ next: 4 }, { next: 5, lines: ['tail'] }).restarted, false)
})

test('log times, quoted fields and plain messages survive a batch', () => {
  const time = '2026-03-21T11:16:54.012Z'
  const { added } = readLogPage(
    { next: 0 },
    {
      next: 4,
      lines: [
        `time=${time} level=WARN user="Alice Smith" msg="Path not found" msg=second`,
        `time=${time} level=ERROR msg=""`,
        'time=invalid level=DEBUG msg="Not closed',
        'ordinary text',
      ],
    },
  )
  assert.equal(added[0].time, new Date(time).toLocaleTimeString([], { hour12: false }))
  assert.equal(added[1].time, added[0].time)
  assert.equal(added[2].time, '')
  assert.deepEqual(added[0].fields, [
    ['user', 'Alice Smith'],
    ['msg', 'second'],
  ])
  assert.deepEqual(
    added.map((line) => line.message),
    ['Path not found', '', 'msg="Not closed', 'ordinary text'],
  )
  assert.deepEqual(
    added.map((line) => line.level),
    ['WARN', 'ERROR', 'DEBUG', 'INFO'],
  )
})

test('a filter shows the newest matches in order and keeps searches local to the language', () => {
  const { added } = readLogPage(
    { next: 0 },
    {
      next: 5,
      lines: [
        'level=WARN msg=ÉTÉ',
        'level=ERROR msg=été',
        'level=DEBUG msg=Été',
        'level=WARN msg=done detail="été"',
        'level=INFO msg=ISTANBUL',
      ],
    },
  )
  const filter = logFilter('fr')
  assert.deepEqual(
    filter(added, 'WARN', ' ÉTÉ ', 2).map((line) => line.seq),
    [1, 3],
  )
  assert.deepEqual(filter(added, 'ERROR', 'été', 2), [added[1]])
  assert.deepEqual(filter(added, 'DEBUG', '', 2), added.slice(-2))
  assert.deepEqual(filter(added, 'DEBUG', '', 0), [])
  assert.deepEqual(filter(added, 'DEBUG', 'istanbul', 2), [added[4]])
  assert.deepEqual(logFilter('tr')(added, 'DEBUG', 'istanbul', 2), [])
})
