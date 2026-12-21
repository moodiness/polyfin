import assert from 'node:assert/strict'
import { test } from 'node:test'
import { catalogMatch, criteriaLabel, episodeRange, fromWaiting } from './waiting.ts'

const movie = {
  id: 'a',
  posterId: 'a',
  kind: 'movie',
  name: 'Two Bears',
  seriesName: '',
  season: 0,
  episode: 0,
  year: 2026,
  runtime: 0,
}
test('a linked title keeps its identity and scopes an episode to its series', () => {
  assert.deepEqual(catalogMatch(movie), { itemId: 'a' })
  const special = catalogMatch({
    ...movie,
    kind: 'episode',
    season: 0,
    episode: 3,
    posterId: 'show',
  })
  assert.deepEqual(special, { itemId: 'show', season: 0, first: 3, last: 3 })
  assert.equal(criteriaLabel(special), 'S00E03')
  const series = catalogMatch({ ...movie, kind: 'series' })
  assert.deepEqual(episodeRange(series, 4), { itemId: 'a', season: 1, first: 4, last: 4 })
  const range = episodeRange({ ...series, last: 8 }, 3)
  assert.equal(
    criteriaLabel({ ...range, minHeight: 2160, language: 'VFQ', hdr: true }),
    'S01E03–E08 · VFQ · 4K · HDR',
  )
  assert.equal(criteriaLabel(episodeRange(range, 9)), 'S01E09')
  assert.equal(
    criteriaLabel({ itemId: 'a', language: 'VOSTFR', minHeight: 1080 }),
    'VOSTFR · 1080p+',
  )
})

test('requesting an episode names its series without using the episode year', () => {
  assert.deepEqual(
    fromWaiting({ ...movie, kind: 'episode', seriesName: 'On the road', season: 2, episode: 7 }),
    { kind: 'series', title: 'On the road', year: '', details: 'S02E07 · Two Bears' },
  )
})
test('request drafts preserve movie and series titles and leave an unknown year empty', () => {
  assert.deepEqual(fromWaiting(movie), {
    kind: 'movie',
    title: 'Two Bears',
    year: '2026',
    details: '',
  })
  assert.deepEqual(fromWaiting({ ...movie, kind: 'series', year: 0 }), {
    kind: 'series',
    title: 'Two Bears',
    year: '',
    details: '',
  })
})
