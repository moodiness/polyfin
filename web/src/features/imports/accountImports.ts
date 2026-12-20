import type { QueryClient, QueryKey } from '@tanstack/react-query'

/**
 * An import request can finish after another user signs in. Keep its status under
 * the original user's key, and leave an evicted account out of the cache.
 */
export function accountImports<T extends { import: unknown }>(
  client: QueryClient,
  prefix: QueryKey,
  userId: string,
) {
  const queryKey = [...prefix, userId]
  function onStarted(started: NonNullable<T['import']>) {
    if (client.getQueryData(queryKey) === undefined) return
    // A status request sent before the import started could otherwise turn polling back off.
    void client.cancelQueries({ queryKey, exact: true })
    client.setQueryData<T>(queryKey, (data) => data && { ...data, import: started })
  }
  return { queryKey, onStarted }
}
