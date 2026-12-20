import assert from 'node:assert/strict'
import { test } from 'node:test'
import { sameSet, setDifference } from './selection.ts'

test('permission changes count additions and removals, ignoring ordering', () => {
  const saved = ['sports', 'news']
  assert.equal(setDifference(saved, saved), 0)
  assert.equal(setDifference(saved, []), 2)
  assert.equal(setDifference([], saved), 2)
  assert.equal(setDifference(['news', 'sport'], saved), 2)
  assert.equal(setDifference(['news', 'sports', 'kids'], saved), 1)
  assert.equal(sameSet(['news', 'sports'], saved), true)
  assert.equal(sameSet(['news', 'news'], saved), false)
  assert.equal(sameSet(['News', 'sports'], saved), false)
})

test('editing one channel at the server limit counts only the replaced keys', () => {
  const saved = Array.from({ length: 10_000 }, (_, i) => `channel-${i}`)
  const chosen = [...saved].reverse()
  chosen[0] = 'new'
  assert.equal(setDifference(chosen, saved), 2)
  assert.equal(chosen[0], 'new')
  assert.equal(saved[0], 'channel-0')
})
