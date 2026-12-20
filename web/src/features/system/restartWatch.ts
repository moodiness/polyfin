/**
 * Probe the restarting server every two seconds, one request at a time. A late answer from
 * before the shutdown must never look like the new server. Stop once observe returns true
 * or the caller leaves the page. A failed or timed out request counts as no answer.
 */
export function watchRestart<T>(
  probe: (signal: AbortSignal) => Promise<T>,
  observe: (answer: T | undefined, seconds: number) => boolean,
  onWait?: (seconds: number) => void,
) {
  const started = Date.now()
  let current: AbortController | undefined
  const timer = setInterval(async () => {
    const seconds = Math.floor((Date.now() - started) / 1000)
    onWait?.(seconds)
    if (current) return
    const request = new AbortController()
    current = request
    const timeout = setTimeout(() => request.abort(), 10_000)
    const answer = await probe(request.signal).catch(() => undefined)
    clearTimeout(timeout)
    if (!current) return
    current = undefined
    if (observe(request.signal.aborted ? undefined : answer, seconds)) clearInterval(timer)
  }, 2000)
  return () => {
    clearInterval(timer)
    current?.abort()
    current = undefined
  }
}
