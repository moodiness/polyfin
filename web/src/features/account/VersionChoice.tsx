import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { fetchOwnVersionChoice, queryClient, queryKeys, saveOwnVersionChoice } from '@/api'
import { errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { ConfirmDialog, InlineError, SkeletonRows, Switch } from '@/ui'

type Choice = 'versions' | 'seriesGroups'

export default function VersionChoice() {
  const { t } = useI18n()
  const text = t.account.trackChoices
  const [forget, setForget] = useState<Choice>()
  const current = useQuery({
    queryKey: queryKeys.ownVersionChoice,
    queryFn: ({ signal }) => fetchOwnVersionChoice(signal),
  })
  const save = useMutation({
    mutationFn: saveOwnVersionChoice,
    onSuccess: (value) => {
      queryClient.setQueryData(queryKeys.ownVersionChoice, value)
      setForget(undefined)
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
  const groupsOnly = forget === 'seriesGroups'
  const row = (choice: Choice, checked: boolean, help: string) => {
    const id = 'remember-' + choice
    return (
      <div className="flex items-center justify-between gap-5 rounded-row bg-s1 px-4 py-3">
        <div className="min-w-0">
          <p id={id + '-label'} className="text-h3 text-ink">
            {text[choice]}
          </p>
          <p id={id + '-help'} className="mt-1 text-small text-ink-3">
            {help}
          </p>
        </div>
        <Switch
          id={id}
          checked={checked}
          labelledBy={id + '-label'}
          describedById={id + '-help'}
          disabled={save.isPending}
          onChange={(enabled) => {
            save.reset()
            // Another device may already have turned on series groups.
            // Only an explicit reset should remove those choices.
            if (!enabled) setForget(choice)
            else if (choice === 'seriesGroups') save.mutate({ enabled, seriesGroups: true })
            else save.mutate({ enabled })
          }}
        />
      </div>
    )
  }
  const retry = save.variables
  return (
    <>
      {row('versions', current.data.enabled, text.versionsHelp)}
      {current.data.enabled &&
        row('seriesGroups', current.data.seriesGroups, text.seriesGroupsHelp)}
      {!forget && error && retry && (
        <InlineError onRetry={() => save.mutate(retry)}>{error}</InlineError>
      )}
      <ConfirmDialog
        open={forget !== undefined}
        onClose={() => {
          save.reset()
          setForget(undefined)
        }}
        onConfirm={() => save.mutate({ enabled: groupsOnly, seriesGroups: false })}
        title={groupsOnly ? text.forgetGroups : text.forgetVersions}
        confirmLabel={save.isPending ? text.forgetting : text.confirm}
        busy={save.isPending}
        error={error}
      >
        <p>{groupsOnly ? text.forgetGroupsHelp : text.forgetVersionsHelp}</p>
      </ConfirmDialog>
    </>
  )
}
