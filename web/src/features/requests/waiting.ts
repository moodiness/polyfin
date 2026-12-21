import type { AccountTitle, ContentKind, RequestLanguages, RequestMatch } from '../../api.ts'
import type { Messages } from '@/i18n'

type Draft = { title: string; kind: ContentKind; year: string; details: string }

export const emptyTitle: Draft = { title: '', kind: 'movie', year: '', details: '' }

export function catalogMatch(item: AccountTitle): RequestMatch {
  if (item.kind === 'movie') return { itemId: item.id }
  if (item.kind === 'episode')
    return { itemId: item.posterId, season: item.season, first: item.episode, last: item.episode }
  return { itemId: item.id, season: 1, first: 1, last: 1 }
}

export function episodeRange(match: RequestMatch, first: number): RequestMatch {
  const last = match.last ?? first
  return { ...match, first, last: last === match.first || last < first ? first : last }
}

type RequestText = Messages['account']['requests']

/** Browsers can give different ISO languages the same name (e.g. Tagalog
 * and Filipino). Keep those choices distinct in the menus and the queue. */
export function requestLanguages(
  { languages, audioRegions }: RequestLanguages,
  locale: string,
  text: RequestText,
) {
  const intl = new Intl.DisplayNames(locale, {
    type: 'language',
    languageDisplay: 'standard',
    fallback: 'none',
  })
  const names = new Map<string, string>()
  const counts = new Map<string, number>()
  for (const { tag, name } of languages) {
    const label = intl.of(tag) ?? name
    names.set(tag, label)
    counts.set(label, (counts.get(label) ?? 0) + 1)
  }
  for (const { tag, name } of languages) {
    if ((counts.get(names.get(tag) ?? '') ?? 0) > 1) names.set(tag, name)
  }
  for (const tag of audioRegions) names.set(tag, intl.of(tag) ?? tag)
  const collator = new Intl.Collator(locale)
  const sorted = Array.from(names, ([value, name]) => ({
    value,
    label: name.charAt(0).toLocaleUpperCase(locale) + name.slice(1),
  })).sort((a, b) => collator.compare(a.label, b.label))
  const any = { value: '', label: text.any }
  return {
    names,
    audio: [any, { value: 'original', label: text.originalAudio }, ...sorted],
    subtitles: [any, ...sorted.filter(({ value }) => !audioRegions.includes(value))],
  }
}

export function criteriaLabel(
  match: RequestMatch,
  text: RequestText,
  names: ReadonlyMap<string, string> | undefined,
): string {
  const n = (v: number) => String(v).padStart(2, '0')
  const episodes = match.first
    ? `S${n(match.season ?? 0)}E${n(match.first)}${match.last && match.last !== match.first ? `–E${n(match.last)}` : ''}`
    : ''
  return [
    episodes,
    match.audioLanguage === 'original'
      ? text.originalAudio
      : match.audioLanguage && text.audioIn(names?.get(match.audioLanguage) ?? match.audioLanguage),
    match.subtitleLanguage &&
      text.subtitlesIn(names?.get(match.subtitleLanguage) ?? match.subtitleLanguage),
    match.minHeight === 2160 ? '4K' : match.minHeight === 1080 ? '1080p+' : '',
    match.hdr ? 'HDR' : '',
  ]
    .filter(Boolean)
    .join(' · ')
}

/** An episode's production year is not necessarily the year of the series. */
export function fromWaiting(item: AccountTitle): Draft {
  const episode = item.kind === 'episode'
  return {
    kind: episode || item.kind === 'series' ? 'series' : 'movie',
    title: (episode && item.seriesName) || item.name,
    year: !episode && item.year >= 1870 && item.year <= 2200 ? String(item.year) : '',
    details: episode
      ? `S${String(item.season).padStart(2, '0')}E${String(item.episode).padStart(2, '0')} · ${item.name}`
      : '',
  }
}
