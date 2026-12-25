import type { PlaybackAttempt } from '@/api'
import { timings } from './attempts.ts'

const metrics = ['failures', 'preparationMs', 'mediaWaitMs'] as const
type Metric = (typeof metrics)[number]
const sampleSize = 5

export type PlaybackChange = {
  metric: Metric
  recent: PlaybackAttempt[]
  previous: PlaybackAttempt[]
  now: number
  before: number
}

function measure(metric: Metric, rows: PlaybackAttempt[]) {
  if (metric === 'failures') return rows.filter((a) => a.failure).length
  // Only rows with a measurement for this metric enter the sample.
  return timings(rows.map((a) => a[metric])).median!
}

/** The API returns newest preparations first. Keep the two most recent
 * samples per account and app, separating delivery methods for timings. A request can
 * fail before a delivery method is chosen. */
export function playbackChanges(rows: PlaybackAttempt[]) {
  const observed = rows.filter((a) => {
    if (!a.app) return false
    if (a.failure) return a.failure !== 'cancelled' && a.failure !== 'unreleased'
    return a.firstByteMs !== null || a.reportedMs !== null
  })
  const changes: PlaybackChange[] = []
  for (const metric of metrics) {
    const groups = new Map<string, PlaybackAttempt[]>()
    for (const a of observed) {
      if (metric !== 'failures') {
        const ms = a[metric]
        if (a.failure || !a.delivery || ms === null || !Number.isSafeInteger(ms) || ms < 0) continue
      }
      // Members get only their own rows with a blank user ID. Administrators
      // may have several accounts using the same app or display name.
      const key = JSON.stringify([a.userId, a.app, metric === 'failures' ? null : a.delivery])
      const group = groups.get(key)
      if (!group) groups.set(key, [a])
      else if (group.length < 2 * sampleSize) group.push(a)
    }

    // Map preserves the order of the newest observation in each group.
    // Show at most the most recent warning for each metric.
    for (const group of groups.values()) {
      if (group.length < 2 * sampleSize) continue
      const recent = group.slice(0, sampleSize)
      const previous = group.slice(sampleSize)
      const now = measure(metric, recent)
      const before = measure(metric, previous)
      const changed =
        metric === 'failures'
          ? now >= 3 && now - before >= 2
          : now >= 2 * before && now - before >= 1000
      if (changed) {
        changes.push({ metric, recent, previous, now, before })
        break
      }
    }
  }
  return changes
}

/** Suggest a check only when the same error accounts for most failures. */
export function commonFailure(rows: PlaybackAttempt[]) {
  const counts = new Map<string, number>()
  let total = 0
  for (const { failure } of rows) {
    if (!failure) continue
    counts.set(failure, (counts.get(failure) ?? 0) + 1)
    total++
  }
  for (const [failure, count] of counts) if (count > total / 2) return failure
}

// Selection already includes analysis. Missing steps may differ by source.
export function preparationCheck({ recent, previous, now, before }: PlaybackChange) {
  let check: 'preparation' | 'lookupMs' | 'sourcesMs' | 'selectionMs' = 'preparation'
  let largest = 0
  for (const step of ['lookupMs', 'sourcesMs', 'selectionMs'] as const) {
    const a = timings(recent.map((r) => r[step]))
    const b = timings(previous.map((r) => r[step]))
    if (a.count < 3 || b.count < 3 || a.median === null || b.median === null) continue
    const increase = a.median - b.median
    if (increase > largest && increase >= (now - before) / 2) {
      check = step
      largest = increase
    }
  }
  return check
}
