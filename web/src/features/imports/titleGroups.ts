import type { ImportTitle } from '@/api'

export type TitleGroup = {
  first: ImportTitle
  episodes: ImportTitle[]
  reasons: Set<string>
}

/** Episodes share one link. Preserve the first title and the order in which reasons occur. */
export function groupImportTitles(titles: readonly ImportTitle[]) {
  const rows = new Map<string, TitleGroup>()
  for (const title of titles) {
    let row = rows.get(title.key)
    if (!row) {
      row = { first: title, episodes: [], reasons: new Set() }
      rows.set(title.key, row)
    }
    if (title.kind === 'episode') row.episodes.push(title)
    row.reasons.add(title.reason)
  }
  for (const row of rows.values()) {
    row.episodes.sort((a, b) => a.season - b.season || a.episode - b.episode)
  }
  return [...rows.values()]
}
