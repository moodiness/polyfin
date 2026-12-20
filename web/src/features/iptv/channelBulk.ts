import type { BulkSelector } from '@/api'

/** Both the selected rows and the keyword preview offer the same four changes. */
export const channelChanges = {
  turnOn: { enabled: true },
  turnOff: { enabled: false },
  showInApps: { showInApps: true },
  hideFromApps: { showInApps: false },
} as const
export type ChannelChange = keyof typeof channelChanges

export type KeywordSelector = Extract<BulkSelector, { q: string }>
type Preview = { selector: KeywordSelector; matched: number }

/** The category can change outside the keyword form, even while the count is in flight. */
export function currentPreview(preview: Preview | undefined, target: KeywordSelector) {
  return preview?.selector.q === target.q && preview.selector.inCategory === target.inCategory
    ? preview
    : undefined
}
