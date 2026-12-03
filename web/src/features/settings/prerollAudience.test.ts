import assert from 'node:assert/strict'
import { test } from 'node:test'
import { keptAudience } from './prerollAudience.ts'

test('keptAudience leaves out the users and groups deleted since the rule was saved', () => {
  const present = [{ id: 'anna' }, { id: 'kids' }]
  assert.deepEqual(keptAudience(['anna', 'gone', 'kids'], present), ['anna', 'kids'])
  // A rule left with no one asks for a user or a group again.
  assert.deepEqual(keptAudience(['gone'], present), [])
  assert.deepEqual(keptAudience([], present), [])
  // Until a list is read, nothing is left out.
  assert.deepEqual(keptAudience(['gone'], undefined), ['gone'])
})
