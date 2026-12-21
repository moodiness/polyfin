import type { AccountTitle, ContentKind } from '../../api.ts'

type Draft = { title: string; kind: ContentKind; year: string; details: string }

export const emptyTitle: Draft = { title: '', kind: 'movie', year: '', details: '' }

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
