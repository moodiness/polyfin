import { useMutation, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import {
  fetchRecentTVTitles,
  fetchVersionBlocks,
  queryClient,
  queryKeys,
  unblockVersion,
} from '@/api'
import { PageLayout } from '@/app/PageLayout'
import { titleName } from '@/features/account/WatchingLists'
import { errorMessage, formatBytes } from '@/format'
import { useI18n } from '@/i18n'
import {
  Block,
  Button,
  InlineError,
  RelativeTime,
  Row,
  RowList,
  SkeletonRows,
  useToast,
} from '@/ui'
import { userQuery, UserPicker, useVersionsUser } from './parts'
import TitleFinder from './TitleFinder'

/**
 * `/versions`: finds a movie or an episode, as a user sees it, to explain its versions, and lists
 * the files blocked for every title.
 */
export default function VersionsRoute() {
  const { t } = useI18n()
  const [user, setUser] = useVersionsUser()
  const navigate = useNavigate()
  return (
    <PageLayout title={t.versions.title} lede={t.versions.description}>
      <Block title={t.versions.find}>
        <div className="flex flex-col gap-4">
          <UserPicker user={user} onUser={setUser} />
          <RecentTVTitles key={`tv-${user}`} user={user} />
          <TitleFinder
            key={user}
            user={user}
            onPick={(title) => void navigate(`/versions/${title.id}${userQuery(user)}`)}
          />
        </div>
      </Block>
      <BlockedEverywhere />
    </PageLayout>
  )
}

/** Only fetch the selected viewer's TV activity when the administrator asks for it. */
function RecentTVTitles({ user }: { user: string }) {
  const { t, language } = useI18n()
  const text = t.versions
  const [open, setOpen] = useState(false)
  const titles = useQuery({
    queryKey: queryKeys.recentTVTitles(user),
    queryFn: ({ signal }) => fetchRecentTVTitles(user, signal),
    enabled: open,
    staleTime: 0,
    gcTime: 0,
  })
  const clock = new Intl.DateTimeFormat(language, { timeStyle: 'medium' })
  return (
    <details
      className="max-w-[48rem] text-small"
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className="focus-lit w-fit max-w-full cursor-pointer rounded-control font-medium text-link max-sm:py-2">
        {text.recentTV}
      </summary>
      {open && (
        <div className="mt-2 flex flex-col gap-2">
          {titles.isPending ? (
            <SkeletonRows rows={2} />
          ) : titles.isError ? (
            <InlineError onRetry={() => void titles.refetch()} retrying={titles.isFetching}>
              {errorMessage(t, titles.error)}
            </InlineError>
          ) : (
            <>
              {titles.data.length === 0 ? (
                <p className="text-ink-2">{text.noRecentTV}</p>
              ) : (
                <RowList compact aria-label={text.recentTV}>
                  {titles.data.map(({ item, app, at, versions, withTracks }) => (
                    <Row
                      key={item.id}
                      to={`/versions/${item.id}${userQuery(user)}`}
                      title={titleName(item)}
                      meta={
                        <>
                          <span>{app}</span>
                          <time dateTime={at}>{clock.format(new Date(at))}</time>
                          <span>{text.menuCounts(versions, withTracks)}</span>
                        </>
                      }
                    />
                  ))}
                </RowList>
              )}
              <Button
                className="self-start"
                size="sm"
                onClick={() => void titles.refetch()}
                loading={titles.isFetching}
              >
                {text.checkAgain}
              </Button>
            </>
          )}
        </div>
      )}
    </details>
  )
}

/** The files blocked for every title, each with Unblock. */
function BlockedEverywhere() {
  const { t, language } = useI18n()
  const text = t.versions
  const toast = useToast()
  const blocks = useQuery({
    queryKey: queryKeys.versionBlocks,
    queryFn: ({ signal }) => fetchVersionBlocks(signal),
  })
  const unblock = useMutation({
    mutationFn: unblockVersion,
    onSuccess: () => {
      toast(text.unblockDone, { tone: 'ok' })
      void queryClient.invalidateQueries({ queryKey: queryKeys.versionBlocks })
    },
    onError: (error) => toast(errorMessage(t, error), { tone: 'danger' }),
  })
  return (
    <Block title={text.everywhere} count={blocks.data?.length}>
      <p className="mb-3 max-w-measure text-small text-ink-2">{text.everywhereHelp}</p>
      {blocks.isPending ? (
        <SkeletonRows rows={2} />
      ) : blocks.isError ? (
        <InlineError onRetry={() => void blocks.refetch()} retrying={blocks.isFetching}>
          {errorMessage(t, blocks.error)}
        </InlineError>
      ) : blocks.data.length === 0 ? (
        <p className="text-small text-ink-2">{text.noBlocks}</p>
      ) : (
        <RowList compact aria-label={text.everywhere}>
          {blocks.data.map((block) => (
            <Row
              key={block.id}
              title={<span className="break-all">{block.name}</span>}
              meta={
                <span className="flex min-w-0 flex-col break-words">
                  <span>
                    {[block.filename, block.size > 0 ? formatBytes(block.size, language) : '']
                      .filter(Boolean)
                      .join(' · ')}
                  </span>
                  <span>
                    {text.blockedBy(block.by, block.reason)} · <RelativeTime iso={block.at} />
                  </span>
                </span>
              }
              trailing={
                <Button
                  size="sm"
                  loading={unblock.isPending && unblock.variables === block.id}
                  onClick={() => unblock.mutate(block.id)}
                >
                  {text.unblock}
                </Button>
              }
            />
          ))}
        </RowList>
      )}
    </Block>
  )
}
