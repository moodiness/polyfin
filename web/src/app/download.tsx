import { DownloadSimpleIcon } from '@phosphor-icons/react'
import { useMutation } from '@tanstack/react-query'
import { ApiError, saveDownload } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { Button, useToast, type ButtonProps } from '@/ui'
import { useSessionUser } from './session'

/**
 * Saves files of the admin API, `mutate(url)` one (see saveDownload). A failure shows as a toast,
 * but for the session's end, which shows the sign-in page.
 */
export function useDownload() {
  const user = useSessionUser()
  const { t } = useI18n()
  const toast = useToast()
  return useMutation({
    mutationFn: (url: string) => saveDownload(url, user.fromDevice),
    onError: (error) => {
      if (!(error instanceof ApiError && error.status === 401)) {
        toast(errorMessage(t, error), { tone: 'danger' })
      }
    },
  })
}

/** A button that saves `url`, a file of the admin API, and spins until it is saved. */
export function DownloadButton({
  url,
  ...rest
}: Omit<ButtonProps, 'icon' | 'loading' | 'onClick'> & { url: string }) {
  const download = useDownload()
  return (
    <Button
      icon={DownloadSimpleIcon}
      loading={download.isPending}
      onClick={() => download.mutate(url)}
      {...rest}
    />
  )
}
