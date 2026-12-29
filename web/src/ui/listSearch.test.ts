import assert from 'node:assert/strict'
import { test } from 'node:test'
import { matchingSuggestions, optionSearch } from './listSearch.ts'

test('filtering keeps the original row order and highlights the first usable prefix', () => {
  const search = optionSearch([
    { label: 'São Paulo', disabled: true },
    { label: 'North São Paulo' },
    { label: 'Rome' },
    { label: 'SÃO VICENTE' },
    { label: 'São Tomé' },
  ])
  assert.deepEqual(search('  sao '), { shown: [0, 1, 3, 4], usable: [1, 3, 4], best: 3 })
  assert.deepEqual(search('Paulo'), { shown: [0, 1], usable: [1], best: 1 })
  assert.deepEqual(search('tomé'), { shown: [4], usable: [4], best: 4 })
  assert.deepEqual(search(' '), { shown: [0, 1, 2, 3, 4], usable: [1, 2, 3, 4], best: 1 })
})

test('an empty list or a disabled match gives Enter nothing to select', () => {
  const search = optionSearch([{ label: 'Italia', disabled: true }])
  assert.deepEqual(search('ita'), { shown: [0], usable: [], best: -1 })
  assert.deepEqual(search('xyz'), { shown: [], usable: [], best: -1 })
  assert.deepEqual(optionSearch([])(''), { shown: [], usable: [], best: -1 })
})

test('opening a list skips indexing and editing a search reuses its labels', () => {
  let reads = 0
  const search = optionSearch([
    {
      get label() {
        reads++
        return 'Deutschland'
      },
    },
  ])
  assert.equal(search('').best, 0)
  assert.equal(reads, 0)
  for (const q of ['de', 'deu', 'deut', 'deu', '', 'land']) assert.equal(search(q).best, 0)
  assert.equal(reads, 1)
})

test('suggestions put prefixes first without reordering ties or dropping duplicates', () => {
  const rows = Object.freeze(['New York', 'Yorkshire', 'Tokyo', 'East York', 'Yórk', 'Yórk'])
  assert.deepEqual(matchingSuggestions(rows, ' YORk '), [
    'Yorkshire',
    'Yórk',
    'Yórk',
    'New York',
    'East York',
  ])
  assert.deepEqual(matchingSuggestions(rows, '東京'), [])
  assert.deepEqual(matchingSuggestions(rows, ''), rows)
})
