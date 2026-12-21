import { useMutation, useQuery } from '@tanstack/react-query'
import { fetchRequestGroups, queryClient, queryKeys, saveRequestGroup } from '@/api'
import { PageLayout } from '@/app/PageLayout'
import { useI18n } from '@/i18n'
import { Block, InlineError, Row, RowList, Switch } from '@/ui'
import { Queue } from './Requests'

export default function RequestsRoute() {
  const { t } = useI18n()
  const text = t.account.requests
  const groups = useQuery({
    queryKey: queryKeys.requestGroups,
    queryFn: ({ signal }) => fetchRequestGroups(signal),
  })
  const save = useMutation({
    mutationFn: saveRequestGroup,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: queryKeys.requestGroups }),
  })
  return (
    <PageLayout title={t.nav.requests} lede={text.adminHelp}>
      <Block title={text.queue}>
        <Queue />
      </Block>
      {groups.isError && <InlineError error={groups.error} onRetry={() => void groups.refetch()} />}
      {!!groups.data?.groups.length && (
        <Block title={text.auto}>
          <p className="mb-3 max-w-measure text-body text-ink-2">{text.autoHelp}</p>
          <RowList>
            {groups.data.groups.map((g) => (
              <Row
                key={g.id}
                title={g.name}
                trailing={
                  <Switch
                    label={g.name}
                    checked={g.automatic}
                    disabled={save.isPending}
                    onChange={(automatic) => save.mutate({ id: g.id, automatic })}
                  />
                }
              />
            ))}
          </RowList>
          {save.isError && <InlineError error={save.error} />}
        </Block>
      )}
    </PageLayout>
  )
}
