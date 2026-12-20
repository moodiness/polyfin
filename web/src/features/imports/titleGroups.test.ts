import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ImportTitle } from '@/api'
import { groupImportTitles } from './titleGroups.ts'

function episode(season: number, number: number): ImportTitle {
  return {
    key: 'series',
    kind: 'episode',
    name: 'Series',
    year: null,
    ids: '',
    season,
    episode: number,
    reason: 'missing',
    link: null,
  }
}

test('grouping keeps the first row for a link, orders episodes and deduplicates reasons', () => {
  const first = episode(3, 5)
  const movie: ImportTitle = { ...episode(0, 0), kind: 'movie', key: 'film' }
  const special = { ...episode(0, 4), reason: 'special' }
  const titles = [first, movie, episode(3, 1), special, episode(1, 2)]
  const [series, film] = groupImportTitles(titles)
  assert.equal(series.first, first)
  assert.deepEqual([...series.reasons], ['missing', 'special'])
  assert.deepEqual(series.episodes, [special, titles[4], titles[2], first])
  assert.equal(film.first, movie)
  assert.deepEqual(film.episodes, [])
  assert.equal(titles[0], first)
  assert.deepEqual(groupImportTitles([]), [])
})

test('one long series retains every episode, including equal positions in input order', () => {
  const titles = Array.from({ length: 10_000 }, (_, i) => episode(1, 5000 - Math.floor(i / 2)))
  const rows = groupImportTitles(titles)
  assert.equal(rows.length, 1)
  const { episodes } = rows[0]
  assert.equal(episodes.length, titles.length)
  assert.equal(episodes[0], titles[9998])
  assert.equal(episodes[1], titles[9999])
  assert.equal(episodes.at(-1), titles[1])
})
