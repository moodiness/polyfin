import assert from 'node:assert/strict'
import { test } from 'node:test'
import { fromWaiting } from './waiting.ts'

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
