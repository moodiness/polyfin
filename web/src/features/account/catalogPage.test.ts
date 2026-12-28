import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { CatalogTitle } from '../../api.ts'
import {
  catalogGroups,
  catalogNotice,
  catalogParams,
  catalogRetryDelay,
  readCatalog,
} from './catalogPage.ts'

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

test('catalog updates survive split characters and multiple frames in a chunk', async () => {
  const page = {
    season: 0,
    more: false,
    sourcesIncomplete: true,
    items: [{ name: 'Étoile', state: 'checking' }],
  }
  const finalPage = { ...page, items: [{ name: 'Étoile', state: 'available' }] }
  const data = new TextEncoder().encode(
    [page, page, finalPage].map((p, i) => JSON.stringify({ ...p, done: i === 2 }) + '\n').join(''),
  )
  const split = data.indexOf(0xc3) + 1
  const stream = new ReadableStream({
    start(controller) {
      controller.enqueue(data.slice(0, split))
      controller.enqueue(data.slice(split))
      controller.close()
    },
  })
  const seen: unknown[] = []
  const result = await readCatalog(
    new Response(stream, { headers: { 'Content-Type': 'application/x-ndjson' } }),
    (p) => seen.push(p),
  )
  assert.deepEqual(seen, [page, page])
  assert.deepEqual(result, finalPage)
  assert.deepEqual(await readCatalog(Response.json(finalPage), () => assert.fail()), finalPage)
})

test('interrupted catalog responses cannot become a completed page', async () => {
  await assert.rejects(
    readCatalog(
      new Response('{"items":[],"done":false}\n', {
        headers: { 'Content-Type': 'application/x-ndjson' },
      }),
      () => {},
    ),
    /Incomplete catalog/,
  )
})

test('a provisional match passes the availability filter and only the final counts are cached', async () => {
  const title: CatalogTitle = {
    id: 'm',
    name: 'Moon',
    kind: 'movie',
    season: 0,
    state: 'available',
  }
  const version = { height: 720, hdr: false, local: false, evidence: 'listed' as const, count: 1 }
  const early = { ...title, incomplete: true, versions: [version] }
  const final = { ...title, versions: [{ ...version, count: 2 }] }
  const data = [early, final].map(
    (item, index) =>
      JSON.stringify({ items: [item], season: 0, more: false, done: index === 1 }) + '\n',
  )
  const seen: CatalogTitle[][] = []
  const page = await readCatalog(
    new Response(data.join(''), { headers: { 'Content-Type': 'application/x-ndjson' } }),
    (p) => seen.push(...catalogGroups(p.items, true)),
  )
  assert.deepEqual(seen, [[early]])
  assert.deepEqual(page.items, [final])
})

test('a request limit applies only to the finished page and clears on refresh', async () => {
  const film = { id: 'm', name: 'Moon', kind: 'movie', season: 0, state: 'available' }
  const other = { ...film, id: 'b', state: 'unknown' }
  const page = { items: [film, other], season: 0, more: false }
  const data = JSON.stringify({ ...page, done: true, limited: true }) + '\n'
  const result = await readCatalog(
    new Response(data, { headers: { 'Content-Type': 'application/x-ndjson' } }),
    () => assert.fail(),
  )
  assert.equal(result.limited, true)
  assert.deepEqual(catalogGroups(result.items, true), [[film]])
  assert.deepEqual(catalogGroups(result.items, false), [[film], [other]])
  const refreshed = await readCatalog(Response.json(page), () => assert.fail())
  assert.equal(refreshed.limited, undefined)
})

test('an incomplete catalog never claims that no titles matched', () => {
  const film: CatalogTitle = { id: 'a', name: 'Moon', kind: 'movie', season: 0, state: 'unknown' }
  const empty = { season: 0, more: false, items: [] }
  const page = { ...empty, items: [film] }
  assert.equal(catalogNotice({ ...empty, sourcesIncomplete: true }, 0), 'sourcesUnavailable')
  assert.equal(catalogNotice({ ...page, sourcesIncomplete: true }, 1), 'partialResults')
  assert.equal(catalogNotice({ ...page, sourcesIncomplete: true }, 0), 'partialResults')
  assert.equal(catalogNotice(empty, 0), 'empty')
  assert.equal(catalogNotice(page, 0), 'noneAvailable')
  assert.equal(catalogNotice(page, 1), undefined)
})

test('only the first empty, incomplete answer gets an automatic retry', () => {
  const empty = { season: 0, more: false, items: [] }
  const incomplete = { ...empty, sourcesIncomplete: true }
  const film: CatalogTitle = { id: 'a', name: 'Moon', kind: 'movie', season: 0, state: 'unknown' }
  assert.equal(catalogRetryDelay(undefined, 0), false)
  assert.equal(catalogRetryDelay(empty, 1), false)
  assert.equal(catalogRetryDelay(incomplete, 1), 5000)
  assert.equal(catalogRetryDelay(incomplete, 2), false)
  assert.equal(catalogRetryDelay({ ...incomplete, limited: true }, 1), false)
  assert.equal(catalogRetryDelay({ ...incomplete, items: [film] }, 1), false)
  const waiting = { ...incomplete, retryAfterSeconds: 60 }
  assert.equal(catalogRetryDelay(waiting, 1), 60_000)
  assert.equal(catalogRetryDelay(waiting, 2), false)
  assert.equal(catalogRetryDelay({ ...waiting, items: [film] }, 1), false)
  assert.equal(catalogRetryDelay({ ...waiting, limited: true }, 1), false)
  assert.equal(catalogRetryDelay({ ...waiting, retryAfterSeconds: 1 }, 1), 5000)
  assert.equal(catalogRetryDelay({ ...waiting, retryAfterSeconds: -2 }, 1), 5000)
})
