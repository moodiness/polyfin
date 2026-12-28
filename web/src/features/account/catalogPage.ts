import type { CatalogPage, CatalogTitle } from '../../api.ts'

// A response can also be ordinary JSON, including from an older server.
// Only a complete page may enter the query cache.
export async function readCatalog(
  response: Response,
  progress: (page: CatalogPage) => void,
): Promise<CatalogPage> {
  if (!response.body || !response.headers.get('Content-Type')?.startsWith('application/x-ndjson'))
    return response.json()
  const reader = response.body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''
  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) throw new Error('Incomplete catalog page')
      buffer += decoder.decode(value, { stream: true })
      let end: number
      while ((end = buffer.indexOf('\n')) >= 0) {
        const { done: complete, ...page } = JSON.parse(buffer.slice(0, end)) as CatalogPage & {
          done: boolean
        }
        buffer = buffer.slice(end + 1)
        if (complete) return page
        progress(page)
      }
    }
  } finally {
    await reader.cancel().catch(() => {})
  }
}

export type CatalogSelection = {
  source: 'library' | 'search' | 'series'
  value: string
  label: string
  page: number
  season?: number
}

export function catalogParams(selection: CatalogSelection | null) {
  if (!selection) return ''
  const { source, value, page, season } = selection
  const params = new URLSearchParams({ [source]: value, page: String(page) })
  if (source === 'series' && season !== undefined) params.set('season', String(season))
  return params.toString()
}

// Each copy has its own files and episode order. An unavailable first
// result must not hide an available copy with another playable ID.
export function catalogGroups(items: CatalogTitle[], onlyAvailable: boolean) {
  return items
    .map(({ alternatives, ...primary }) => {
      const copies = [primary, ...(alternatives ?? [])]
      return onlyAvailable ? copies.filter((item) => item.state === 'available') : copies
    })
    .filter((group) => group.length > 0)
}

// A failed source can leave this page empty, even when it has matches.
// Keep the warning alongside results from the sources that answered.
export function catalogNotice(page: CatalogPage, visibleGroups: number) {
  if (page.sourcesIncomplete) return page.items.length ? 'partialResults' : 'sourcesUnavailable'
  if (!visibleGroups) return page.items.length ? 'noneAvailable' : 'empty'
}

// Give a failed page one more chance once the sources can answer.
// Never move visible titles, repeat a manual refresh or poll a quota.
export function catalogRetryDelay(page: CatalogPage | undefined, answers: number) {
  return answers === 1 && page?.sourcesIncomplete && !page.limited && page.items.length === 0
    ? Math.max(5, page.retryAfterSeconds ?? 0) * 1000
    : false
}
