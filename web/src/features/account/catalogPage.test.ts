import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { CatalogTitle } from '../../api.ts'
import { catalogGroups, catalogParams } from './catalogPage.ts'

test('availability applies to each playable copy and does not change the page', () => {
  const film: CatalogTitle = { id: 'a', kind: 'movie', name: 'Moon', season: 0, state: 'missing' }
  const local: CatalogTitle = { ...film, id: 'b', state: 'available' }
  const page: CatalogTitle[] = [
    { ...film, alternatives: [local] },
    { ...film, id: 'c', state: 'unknown' },
  ]
  assert.deepEqual(catalogGroups(page, true), [[local]])
  assert.deepEqual(
    catalogGroups(page, false).map((group) => group.map((i) => i.id)),
    [['a', 'b'], ['c']],
  )
  assert.deepEqual(catalogGroups([film], true), [])
})

test('browsing is explicit and keeps a search or a season, including specials', () => {
  assert.equal(catalogParams(null), '')
  const browse = { value: 'Film & TV', label: 'Film & TV', page: 0 }
  assert.equal(catalogParams({ ...browse, source: 'search' }), 'search=Film+%26+TV&page=0')
  assert.equal(
    catalogParams({ ...browse, source: 'library', value: 'a', season: 2 }),
    'library=a&page=0',
  )
  assert.equal(
    catalogParams({ ...browse, source: 'series', value: 'b', page: 1, season: 0 }),
    'series=b&page=1&season=0',
  )
})
