import type { CatalogTitle } from '../../api.ts'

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
