import assert from 'node:assert/strict'
import { test } from 'node:test'
import { candidateOffer } from './playlistCandidates.ts'

test('candidateOffer offers to pick a lone candidate no song was chosen for', () => {
  const one = [{ id: 'a' }]
  // An entry not found whose only song is a possible one: it is offered, not hidden.
  assert.equal(candidateOffer({ itemId: null, candidates: one }), 'pick')
  assert.equal(candidateOffer({ itemId: 'a', candidates: one }), 'chosen')
  assert.equal(candidateOffer({ itemId: 'a', candidates: [{ id: 'a' }, { id: 'b' }] }), 'pick')
  assert.equal(candidateOffer({ itemId: null, candidates: [] }), 'none')
})
