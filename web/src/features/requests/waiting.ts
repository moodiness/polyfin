import type { AccountTitle, ContentKind, RequestMatch } from '../../api.ts'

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

export function criteriaLabel(match: RequestMatch): string {
  const n = (v: number) => String(v).padStart(2, '0')
  const episodes = match.first
    ? `S${n(match.season ?? 0)}E${n(match.first)}${match.last && match.last !== match.first ? `–E${n(match.last)}` : ''}`
    : ''
  return [
    episodes,
    match.language,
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
