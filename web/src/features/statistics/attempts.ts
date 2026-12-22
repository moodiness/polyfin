import { releaseNumber } from '../../app/report.ts'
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

const failures = new Set([
  'app_error',
  'cancelled',
  'no_compatible_stream',
  'limit',
  'stream_error',
  'unreleased',
  'timeout',
  'request_error',
])

const deliveries = new Set(['directPlay', 'directStream', 'converted'])

function measurement(value: number | null) {
  return value !== null && Number.isSafeInteger(value) && value >= 0 ? value : null
}

/** Never serialize an attempt wholesale. In particular client and source
 * labels are free text, and absolute times can identify a viewing session. */
export function playbackReport(version: string | undefined, a: PlaybackAttempt) {
  return JSON.stringify(
    {
      polyfin: releaseNumber(version),
      area: 'playback',
      state: attemptState(a),
      delivery: deliveries.has(a.delivery) ? a.delivery : null,
      failure: failures.has(a.failure) ? a.failure : null,
      tries: measurement(a.tries),
      switched: a.switched === true,
      lookupMs: measurement(a.lookupMs),
      sourcesMs: measurement(a.sourcesMs),
      selectionMs: measurement(a.selectionMs),
      analysisMs: measurement(a.analysisMs),
      preparationMs: measurement(a.preparationMs),
      mediaWaitMs: measurement(a.mediaWaitMs),
      firstByteMs: measurement(a.firstByteMs),
      reportedMs: measurement(a.reportedMs),
      stoppedMs: measurement(a.stoppedMs),
    },
    null,
    2,
  )
}
