import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { ApiError, finishSpotifySignIn, queryClient, queryKeys } from '@/api'
import { PageLayout } from '@/app/PageLayout'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Notice, Spinner, TextLink, useToast } from '@/ui'

/** Where My account › Playlists is. */
const playlistsPage = '/me/account#playlists'

/**
 * The page Spotify sends the browser back to once the user allowed Polyfin, or refused: it connects
 * the account with the code and state the address brings, then opens My account › Playlists. An
 * address without them, a refusal or one opened again from the history, is told without asking the
 * server for a code that works once.
 */
export default function SpotifyReturn() {
  const { t } = useI18n()
  const text = t.playlistImports
  const navigate = useNavigate()
  const toast = useToast()
  const [failure, setFailure] = useState<unknown>(null)
  const started = useRef(false)
  const query = new URLSearchParams(window.location.search)
  const code = query.get('code') ?? ''
  const state = query.get('state') ?? ''
  const refused = code === '' || state === ''

  useEffect(() => {
    // The code works once: a second render must not send it again.
    if (started.current || refused) return
    started.current = true
    finishSpotifySignIn(code, state)
      .then(() => {
        toast(text.connected)
        void navigate(playlistsPage, { replace: true })
      })
      .catch((error: unknown) => setFailure(error))
      .finally(() => void queryClient.invalidateQueries({ queryKey: queryKeys.ownPlaylistImports }))
  }, [code, state, refused, navigate, text, toast])

  const message = refused
    ? text.refused
    : failure instanceof ApiError && Object.hasOwn(text.errors, failure.code)
      ? text.errors[failure.code]
      : failure !== null && errorMessage(t, failure)
  return (
    <PageLayout title={t.account.title}>
      {failure === null && !refused ? (
        <p role="status" className="flex items-center gap-2 text-control text-ink-2">
          <Spinner />
          {text.returning}
        </p>
      ) : (
        <Notice
          tone="danger"
          live
          action={
            <TextLink to={playlistsPage} arrow>
              {t.nav.myAccount}
            </TextLink>
          }
        >
          {message}
        </Notice>
      )}
    </PageLayout>
  )
}
