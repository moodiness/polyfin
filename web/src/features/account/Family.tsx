import { CopyIcon, SparkleIcon, UsersThreeIcon } from '@phosphor-icons/react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import {
  fetchFamily,
  fetchFamilyPicks,
  fetchStatus,
  joinFamily,
  leaveFamily,
  queryClient,
  queryKeys,
  type FamilyRoom,
} from '@/api'
import { dateTime, errorMessage } from '@/format'
import { useI18n } from '@/i18n'
import { webPlayerInPlace, webPlayerLink, webPlayerPath } from '@/jellyfinApps'
import { Button, Field, InlineError, Row, RowList, SkeletonRows, TextInput, useToast } from '@/ui'
import { TitlePoster } from './WatchingLists'

export default function Family() {
  const { t } = useI18n()
  const text = t.account.family
  const [code, setCode] = useState('')
  const family = useQuery({
    queryKey: queryKeys.family,
    queryFn: ({ signal }) => fetchFamily(signal),
    refetchInterval: (query) => (query.state.data?.room ? 15000 : false),
    gcTime: 0,
  })
  const join = useMutation({
    mutationFn: joinFamily,
    onSuccess: async (data) => {
      setCode('')
      await queryClient.cancelQueries({ queryKey: queryKeys.family })
      queryClient.setQueryData(queryKeys.family, data)
    },
    onError: () => void family.refetch(),
  })
  if (family.isPending) return <SkeletonRows rows={1} label={t.common.loading} />
  if (family.isError)
    return <InlineError error={family.error} onRetry={() => void family.refetch()} />
  if (family.data.room) return <Together room={family.data.room} key={family.data.room.revision} />
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <Button
          icon={UsersThreeIcon}
          disabled={join.isPending}
          onClick={() => join.mutate({ create: true })}
        >
          {text.create}
        </Button>
        <form
          className="flex min-w-0 flex-wrap items-end gap-2"
          onSubmit={(event) => {
            event.preventDefault()
            if (!join.isPending && code.trim()) join.mutate({ code: code.trim() })
          }}
        >
          <Field label={text.code} hideLabel>
            <TextInput
              mono
              autoComplete="off"
              autoCapitalize="characters"
              maxLength={16}
              placeholder={text.code}
              value={code}
              onValue={setCode}
              className="w-52 max-w-full"
            />
          </Field>
          <Button type="submit" disabled={!code.trim()} loading={join.isPending}>
            {text.join}
          </Button>
        </form>
      </div>
      {join.isError && <InlineError error={join.error} />}
    </div>
  )
}

function Together({ room }: { room: FamilyRoom }) {
  const { t, language } = useI18n()
  const text = t.account.family
  const toast = useToast()
  const leave = useMutation({
    mutationFn: leaveFamily,
    onSuccess: async () => {
      await queryClient.cancelQueries({ queryKey: queryKeys.family })
      queryClient.setQueryData(queryKeys.family, { room: null })
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  const server = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
  })
  const picks = useQuery({
    queryKey: [...queryKeys.familyPicks, room.revision],
    queryFn: ({ signal }) => fetchFamilyPicks(signal),
    enabled: false,
    gcTime: 0,
    retry: false,
  })
  async function copy() {
    try {
      await navigator.clipboard.writeText(room.code)
      toast(text.copied)
    } catch {
      toast(text.copyHelp, { tone: 'info' })
    }
  }
  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p className="text-body font-semibold">
            {text.members} · {room.members}/6
          </p>
          <p className="text-small text-ink-2">
            {text.expires} · {dateTime(room.expires, language)}
          </p>
        </div>
        <Button variant="ghost" size="sm" loading={leave.isPending} onClick={() => leave.mutate()}>
          {room.code ? text.end : text.leave}
        </Button>
      </div>
      {room.code && room.members < 6 && (
        <div className="flex flex-wrap items-center gap-3 rounded-row bg-s1 p-3">
          <span className="text-small text-ink-2">{text.code}</span>
          <code className="select-all font-mono font-semibold tracking-wider">{room.code}</code>
          <Button icon={CopyIcon} size="sm" onClick={() => void copy()}>
            {text.copy}
          </Button>
        </div>
      )}
      {room.members < 2 ? (
        <p className="text-small text-ink-2">{text.waiting}</p>
      ) : (
        <>
          <Button
            icon={SparkleIcon}
            variant="primary"
            loading={picks.isFetching}
            onClick={() => void picks.refetch()}
          >
            {picks.data ? t.account.requests.refresh : text.show}
          </Button>
          {picks.isError && (
            <InlineError
              error={picks.error}
              onRetry={() => {
                void queryClient.invalidateQueries({ queryKey: queryKeys.family })
                void picks.refetch()
              }}
            />
          )}
          {picks.data &&
            !picks.isError &&
            (picks.data.revision !== room.revision ? (
              <p role="status">{t.errors.family_changed}</p>
            ) : picks.data.items.length === 0 ? (
              <p role="status" className="text-body text-ink-2">
                {text.empty}
              </p>
            ) : (
              <RowList className="md:grid-cols-2">
                {picks.data.items.map((item) => (
                  <Row
                    key={item.id}
                    leading={<TitlePoster title={item} />}
                    title={
                      server.data?.webClient ? (
                        <a
                          className="text-link hover:underline"
                          {...webPlayerLink(webPlayerInPlace())}
                          href={`${webPlayerPath}#/details?${new URLSearchParams({ id: item.id, serverId: server.data.serverId })}`}
                        >
                          {item.name}
                        </a>
                      ) : (
                        item.name
                      )
                    }
                    meta={[
                      item.kind === 'series' ? t.account.requests.series : t.account.requests.movie,
                      item.year || null,
                    ]
                      .filter(Boolean)
                      .join(' · ')}
                  />
                ))}
              </RowList>
            ))}
        </>
      )}
    </div>
  )
}
