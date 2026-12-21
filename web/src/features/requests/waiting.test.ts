import assert from 'node:assert/strict'
import { test } from 'node:test'
import en from '../../i18n/en/account.ts'
import fr from '../../i18n/fr/account.ts'
import {
  catalogMatch,
  criteriaLabel,
  episodeRange,
  fromWaiting,
  requestLanguages,
} from './waiting.ts'

const choices = {
  languages: [
    { code: 'jpn', tag: 'ja', name: 'Japanese' },
    { code: 'ara', tag: 'ar', name: 'Arabic' },
    { code: 'kor', tag: 'ko', name: 'Korean' },
    { code: 'tgl', tag: 'tl', name: 'Tagalog' },
    { code: 'fil', tag: 'fil', name: 'Filipino; Pilipino' },
  ],
  audioRegions: ['es-419', 'fr-CA'],
}
const english = requestLanguages(choices, 'en', en.account.requests)
const french = requestLanguages(choices, 'fr', fr.account.requests)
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
  assert.equal(criteriaLabel(special, en.account.requests, english.names), 'S00E03')
  const series = catalogMatch({ ...movie, kind: 'series' })
  assert.deepEqual(episodeRange(series, 4), { itemId: 'a', season: 1, first: 4, last: 4 })
  const range = episodeRange({ ...series, last: 8 }, 3)
  assert.equal(
    criteriaLabel(
      { ...range, minHeight: 2160, audioLanguage: 'es-419', subtitleLanguage: 'ja', hdr: true },
      en.account.requests,
      english.names,
    ),
    'S01E03–E08 · Audio in Spanish (Latin America) · Subtitles in Japanese · 4K · HDR',
  )
  assert.equal(criteriaLabel(episodeRange(range, 9), en.account.requests, english.names), 'S01E09')
  assert.equal(
    criteriaLabel(
      { itemId: 'a', audioLanguage: 'original', subtitleLanguage: 'ko', minHeight: 1080 },
      fr.account.requests,
      french.names,
    ),
    'Version originale · Sous-titres en coréen · 1080p+',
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

test('audio and subtitles can be requested independently', () => {
  const request = { itemId: 'a' }
  assert.equal(criteriaLabel(request, en.account.requests, english.names), '')
  assert.equal(
    criteriaLabel({ ...request, audioLanguage: 'fr-CA' }, en.account.requests, english.names),
    'Audio in French (Canada)',
  )
  assert.equal(
    criteriaLabel({ ...request, subtitleLanguage: 'ar' }, en.account.requests, english.names),
    'Subtitles in Arabic',
  )
})

test('the menus distinguish languages with the same browser name and keep dubs out of subtitles', () => {
  const { audio, subtitles, names } = english
  assert.notEqual(names.get('tl'), names.get('fil'))
  assert.equal(audio[1].value, 'original')
  assert(audio.some((option) => option.value === 'es-419'))
  assert(!subtitles.some((option) => option.value === 'es-419' || option.value === 'original'))
  assert.equal(subtitles.length, choices.languages.length + 1)
})
