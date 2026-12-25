/** Only stable Polyfin versions have an entry in the history. */
export function stableVersion(version: string | null): version is string {
  return version !== null && /^(?:0|[1-9]\d*)(?:\.(?:0|[1-9]\d*)){2}$/.test(version)
}

const { compare } = new Intl.Collator('en', { numeric: true })

/** Include the running release even if this copy of the app has no summary for it. */
export function releaseHistory(
  highlights: Record<string, string>,
  running: string,
  seen: string | null,
) {
  if (!stableVersion(running)) return []
  return [...new Set([running, ...Object.keys(highlights)])]
    .filter((version) => stableVersion(version) && compare(version, running) <= 0)
    .sort((a, b) => compare(b, a))
    .map((version) => ({
      version,
      summary: highlights[version],
      unread: stableVersion(seen) ? compare(version, seen) > 0 : version === running,
    }))
}

export function historyKey(serverId: string, userId: string) {
  return 'polyfin.releaseNotes.' + encodeURIComponent(serverId) + ':' + encodeURIComponent(userId)
}

export function lastRead(key: string) {
  try {
    const value = window.localStorage.getItem(key)
    return stableVersion(value) ? value : null
  } catch {
    return null
  }
}

/** An older tab or a rolled-back server must never move the marker back. */
export function rememberRead(key: string, version: string) {
  const prior = lastRead(key)
  if (prior && compare(prior, version) >= 0) return prior
  try {
    window.localStorage.setItem(key, version)
  } catch {
    // When storage is unavailable, the button still clears until Home is left.
  }
  return version
}
