import { useQuery } from '@tanstack/react-query'
import { fetchStatus, queryKeys, type ServerSystem } from '@/api'

/** Setup and settings need the host's vocabulary before the folder editor is loaded. */
export function useServerSystem(): ServerSystem {
  const status = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
  })
  return status.data?.system ?? 'container'
}

/** Which texts name a local folder: the container's, or a computer's. */
export const computer = (system: ServerSystem) =>
  system === 'container' ? 'container' : 'computer'
