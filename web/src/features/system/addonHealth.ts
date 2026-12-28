import type { AddonHealth } from '@/api'
import type { Messages } from '@/i18n'
import type { StatusTone } from '@/ui'

/** How long after its last failure an addon is shown failing, as Health's problems show it. */
const failureShown = 60 * 60 * 1000

/**
 * Whether the addon is failing, by the rule of Health's problems: two of its requests failed in a
 * row, the last within the hour, or a check by hand failed; or its server asked to wait, refusing
 * it, and the wait runs.
 */
function addonFailing(addon: AddonHealth, now: number): boolean {
  if (addon.failure === '') return false
  if (addon.failure === 'rate_limited' && addon.catalogsWaitUntil !== null) return true
  if (addon.failuresInRow < 2 && !addon.byHand) return false
  return addon.lastFailureAt !== null && now - Date.parse(addon.lastFailureAt) <= failureShown
}

export function addonState(addon: AddonHealth, now = Date.now()) {
  const failures = (
    addon.enabled && addon.requests > 0 ? (addon.requestFailures ?? []) : []
  ).filter((f) => now - Date.parse(f.at) <= failureShown)
  // Repeated failures of one operation can outlast the addon's general
  // warning. A successful manifest check says nothing about a stream.
  const [tone, status]: [StatusTone, keyof Messages['system']['health']['addonStatus']] =
    !addon.enabled
      ? ['muted', 'off']
      : addon.requests === 0
        ? ['muted', 'unknown']
        : addonFailing(addon, now)
          ? ['warn', 'failing']
          : failures.some((f) => f.count >= 2)
            ? ['warn', 'partial']
            : ['ok', 'ok']
  return { tone, status, failures }
}
