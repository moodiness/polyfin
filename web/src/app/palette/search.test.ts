import assert from 'node:assert/strict'
import { test } from 'node:test'
import { forwardRef } from 'react'
import type { PaletteEntry } from './registry.ts'
import { paletteSearch } from './search.ts'

const icon: PaletteEntry['icon'] = forwardRef(() => null)

function entry(id: string, label: string, group: PaletteEntry['group'] = 'users'): PaletteEntry {
  return { id, label, group, icon, to: '/' + id }
}

test('palette search keeps prefix, label and keyword order across accents and multiple words', () => {
  const find = paletteSearch([
    { ...entry('keyword', 'Home'), keywords: ['Été', 'soleil'] },
    entry('label', 'Un été au soleil'),
    { ...entry('first', 'Été'), hint: 'Soleil' },
    entry('other', 'Été en ville'),
    entry('second', 'Été au soleil'),
    entry('page', 'Été au soleil', 'pages'),
  ])
  assert.deepEqual(
    find('  EtE   SOLEIL  ').map(({ group, entries }) => [group, entries.map((e) => e.id)]),
    [
      ['pages', ['page']],
      ['users', ['first', 'second', 'label', 'keyword']],
    ],
  )
  assert.deepEqual(find('inconnu'), [])
  assert.equal(find('Été')[1].entries[1].id, 'other')
})

test('palette deduplicates anchors on one page and keeps distinct pages and groups', () => {
  const first = entry('audio', 'Audio', 'settings')
  const duplicate = { ...first, id: 'volume', to: '/audio#volume' }
  const other = entry('music', 'Audio', 'settings')
  const page = entry('audio', 'Audio', 'pages')
  const find = paletteSearch([first, duplicate, other, page])
  assert.deepEqual(find(''), [
    { group: 'pages', entries: [page] },
    { group: 'settings', entries: [first, other] },
  ])
})

test('browsing limits only non-pages and search takes the eight best results per group', () => {
  const pages = Array.from({ length: 10 }, (_, n) => entry(String(n), 'Page ' + n, 'pages'))
  const users = Array.from({ length: 10 }, (_, n) => entry(String(n), 'Page ' + n))
  const hints = users.map((user) => ({ ...user, label: 'Reader', hint: 'Page' }))
  const find = paletteSearch([...hints, ...pages, ...users])
  assert.deepEqual(find('  '), [
    { group: 'pages', entries: pages },
    { group: 'users', entries: hints.slice(0, 6) },
  ])
  assert.deepEqual(find('page'), [
    { group: 'pages', entries: pages.slice(0, 8) },
    { group: 'users', entries: users.slice(0, 8) },
  ])
})
