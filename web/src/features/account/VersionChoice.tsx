import { useMutation, useQuery } from '@tanstack/react-query'
import { useId, useState } from 'react'
import { fetchOwnVersionChoice, queryClient, queryKeys, saveOwnVersionChoice } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { ConfirmDialog, InlineError, SkeletonRows, Switch } from '@/ui'

export default function VersionChoice() {
  const { t } = useI18n()
  const text = t.account.trackChoices
  const label = useId()
  const help = useId()
  const [asking, setAsking] = useState(false)
  const current = useQuery({
    queryKey: queryKeys.ownVersionChoice,
    queryFn: ({ signal }) => fetchOwnVersionChoice(signal),
  })
  const save = useMutation({
    mutationFn: saveOwnVersionChoice,
    onSuccess: (value) => {
      queryClient.setQueryData(queryKeys.ownVersionChoice, value)
      setAsking(false)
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
  const error = save.isError ? errorMessage(t, save.error) : undefined
  return (
    <>
      <div className="flex items-center justify-between gap-5 rounded-row bg-s1 px-4 py-3">
        <div className="min-w-0">
          <p id={label} className="text-h3 text-ink">
            {text.versions}
          </p>
          <p id={help} className="mt-1 text-small text-ink-3">
            {text.versionsHelp}
          </p>
        </div>
        <Switch
          checked={current.data.enabled}
          labelledBy={label}
          describedById={help}
          disabled={save.isPending}
          onChange={(enabled) => {
            save.reset()
            if (enabled) save.mutate(true)
            else setAsking(true)
          }}
        />
      </div>
      {!asking && error && <InlineError onRetry={() => save.mutate(true)}>{error}</InlineError>}
      <ConfirmDialog
        open={asking}
        onClose={() => {
          save.reset()
          setAsking(false)
        }}
        onConfirm={() => save.mutate(false)}
        title={text.forgetVersions}
        confirmLabel={save.isPending ? text.forgetting : text.confirm}
        busy={save.isPending}
        error={error}
      >
        <p>{text.forgetVersionsHelp}</p>
      </ConfirmDialog>
    </>
  )
}
