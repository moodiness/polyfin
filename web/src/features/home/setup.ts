/** Only suggestions that a single user or a local library might not need. */
const optional = ['metadata', 'users', 'discovery'] as const
type OptionalStep = (typeof optional)[number]
export type Setup = { dismissed: boolean; skipped: OptionalStep[] }

export function canSkip(id: string): id is OptionalStep {
  return optional.some((step) => step === id)
}

export function setupKey(server: string, user: string) {
  return 'polyfin.getStarted.' + encodeURIComponent(server) + ':' + encodeURIComponent(user)
}

const legacy = 'polyfin.getStarted.dismissed'

export function readSetup(key: string): Setup {
  const visible = { dismissed: false, skipped: [] }
  try {
    const value = window.localStorage.getItem(key)
    if (value === null)
      return { ...visible, dismissed: window.localStorage.getItem(legacy) === '1' }
    const saved = JSON.parse(value)
    return {
      dismissed: saved?.dismissed === true,
      skipped: optional.filter((id) => Array.isArray(saved?.skipped) && saved.skipped.includes(id)),
    }
  } catch {
    return visible
  }
}

export function saveSetup(key: string, setup: Setup) {
  try {
    window.localStorage.setItem(key, JSON.stringify(setup))
    window.localStorage.removeItem(legacy)
  } catch {
    // The controls still work until the administrator leaves Home.
  }
}

/** Give the old browser-wide preference to the first administrator who returns. */
export function migrateDismissal(key: string) {
  try {
    const storage = window.localStorage
    if (storage.getItem(legacy) === '1' && storage.getItem(key) === null)
      saveSetup(key, { dismissed: true, skipped: [] })
  } catch {
    // Storage is optional.
  }
}
