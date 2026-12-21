import type { PlaybackAttempt } from '@/api'

/** These are observations. PlaybackInfo alone does not mean someone pressed Play. */
export function attemptState(
  a: Pick<PlaybackAttempt, 'failure' | 'stoppedMs' | 'reportedMs' | 'firstByteMs'>,
) {
  if (a.failure === 'cancelled') return 'cancelled'
  if (a.failure) return 'failed'
  if (a.stoppedMs !== null) return 'stopped'
  if (a.reportedMs !== null) return 'reported'
  return a.firstByteMs !== null ? 'served' : 'prepared'
}

/** Median and nearest-rank tails. A missing first byte must not look like a fast one. */
export function timings(values: (number | null)[]) {
  const sorted = values.filter((x) => x !== null).sort((a, b) => a - b)
  const n = sorted.length
  if (!n) return { count: 0, median: null, p95: null, p99: null }
  return {
    count: n,
    median: (sorted[Math.floor((n - 1) / 2)] + sorted[Math.floor(n / 2)]) / 2,
    p95: sorted[Math.ceil(n * 0.95) - 1],
    p99: sorted[Math.ceil(n * 0.99) - 1],
  }
}
