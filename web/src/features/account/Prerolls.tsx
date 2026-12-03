import { useMutation, useQuery } from '@tanstack/react-query'
import { fetchOwnPrerolls, queryClient, queryKeys, saveOwnPrerolls, type OwnPrerolls } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { InlineError, SettingRow, SkeletonRows, useToast } from '@/ui'

/** The user's choice for pre-rolls, which the page also reads to show its section. */
export function useOwnPrerolls() {
  return useQuery({
    queryKey: queryKeys.ownPrerolls,
    queryFn: ({ signal }) => fetchOwnPrerolls(signal),
  })
}

/**
 * My account › Pre-rolls: Play pre-rolls, saved as it changes, while the server lets users turn
 * them off.
 */
export function OwnPrerollsChoice() {
  const { t } = useI18n()
  const text = t.account.prerolls
  const toast = useToast()
  const current = useOwnPrerolls()
  const save = useMutation({
    mutationFn: saveOwnPrerolls,
    onSuccess: (saved) => {
      queryClient.setQueryData<OwnPrerolls>(queryKeys.ownPrerolls, saved)
      toast(saved.off ? text.off : text.on)
    },
  })

  if (current.isPending) return <SkeletonRows rows={1} boxed label={t.common.loading} />
  if (current.isError) {
    return (
      <InlineError onRetry={() => void current.refetch()} retrying={current.isFetching}>
        {errorMessage(t, current.error)}
      </InlineError>
    )
  }
  return (
    <SettingRow
      kind="switch"
      label={text.play}
      help={text.playHelp}
      checked={!current.data.off}
      onChange={(on) => save.mutate(!on)}
      disabled={save.isPending}
      error={save.isError ? errorMessage(t, save.error) : undefined}
    />
  )
}
