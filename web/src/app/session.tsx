import { useMutation } from '@tanstack/react-query'
import { createContext, use } from 'react'
import { queryClient, queryKeys, setSession, signOut, type SessionUser, type Status } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { useToast } from '@/ui'
import { declineWebClientToken } from '@/webClientSession'

/** The signed-in user; the session gate provides it around every signed-in page. */
export const SessionContext = createContext<SessionUser | null>(null)

/** The signed-in user. Only pages behind the session gate may call it. */
export function useSessionUser(): SessionUser {
  const user = use(SessionContext)
  if (!user) throw new Error('useSessionUser must be used behind the session gate')
  return user
}

/**
 * Signs out, then shows the sign-in page in place of the current one. The web client's sign-in in
 * this browser does not sign the admin app in again, until the web client signs in anew.
 */
export function useSignOut() {
  const { t } = useI18n()
  const toast = useToast()
  return useMutation({
    mutationFn: signOut,
    onSuccess: () => {
      declineWebClientToken(queryClient.getQueryData<Status>(queryKeys.status)?.serverId)
      setSession(null)
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
}
