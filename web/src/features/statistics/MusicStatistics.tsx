import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import {
  fetchListens,
  fetchStatus,
  queryKeys,
  type MusicStatistics,
  type PlaybacksQuery,
  type RankedMusic,
  type StatisticsScope,
} from '@/api'
import { dateTime, errorMessage, formatSpan } from '@/format'
import { useI18n } from '@/i18n'
import { webPlayerInPlace, webPlayerLink, webPlayerPath } from '@/jellyfinApps'
import { Block, Button, cx, FigureTile, InlineError, Row, RowList, SkeletonRows } from '@/ui'
import { BarList, HourGrid, seriesColor, TimeChart, timeColumns } from './charts'

const listensPage = 20

/** Every figure of a period with listens. */
export function MusicFigures({
  scope,
  statistics,
}: {
  scope: StatisticsScope
  statistics: MusicStatistics
}) {
  const { language, t } = useI18n()
  const text = t.statistics.music
  const number = new Intl.NumberFormat(language)
  const colors = new Map(statistics.users.map((u, index) => [u.id, index]))
  const ranked = (list: RankedMusic[]) =>
    list.map((item) => ({
      key: item.id,
      label: item.name,
      detail: [item.detail, formatSpan(item.played, language), text.listens(item.listens)]
        .filter((said) => said !== '')
        .join(' · '),
      value: item.listens,
    }))
  const lists = [
    { title: text.artists, items: ranked(statistics.artists) },
    { title: text.albums, items: ranked(statistics.albums) },
    { title: text.songs, items: ranked(statistics.songs) },
  ]
  const perTime = statistics.unit === 'month' ? text.perMonth : text.perDay
  return (
    <>
      <div
        className={cx(
          'grid grid-cols-2 gap-2.5',
          scope === 'server' ? 'xl:grid-cols-3' : 'xl:grid-cols-2',
        )}
      >
        <FigureTile label={text.figures.played} value={formatSpan(statistics.played, language)} />
        <FigureTile label={text.figures.listens} value={number.format(statistics.listens)} />
        {scope === 'server' && (
          <FigureTile
            label={t.statistics.figures.users}
            value={number.format(statistics.users.length)}
          />
        )}
      </div>
      <Block title={perTime}>
        <TimeChart label={perTime} columns={timeColumns(statistics, colors, language)} />
        {scope === 'server' && statistics.users.length > 1 && (
          <ul className="mt-4 flex flex-wrap gap-x-6 gap-y-2 text-small text-ink-2">
            {statistics.users.map((u, index) => (
              <li key={u.id} className="flex items-center gap-2">
                <span
                  aria-hidden="true"
                  className="size-3 rounded-full"
                  style={{ backgroundColor: seriesColor(index) }}
                />
                {u.name}
              </li>
            ))}
          </ul>
        )}
      </Block>
      {scope === 'server' && (
        <Block title={text.perUser}>
          <BarList
            label={text.perUser}
            items={statistics.users.map((u) => ({
              key: u.id,
              label: u.name,
              detail: `${formatSpan(u.played, language)} · ${text.listens(u.plays)}`,
              value: u.played,
            }))}
          />
        </Block>
      )}
      {/* Three lists: side by side on a wide screen, two then one on a narrower one. */}
      <div className="grid gap-x-12 gap-y-block md:grid-cols-2 xl:grid-cols-3">
        {lists.map((list) => (
          <Block key={list.title} title={list.title}>
            {list.items.length === 0 ? (
              <p className="text-small text-ink-2">{t.statistics.none}</p>
            ) : (
              <BarList label={list.title} items={list.items} />
            )}
          </Block>
        ))}
      </div>
      <Block title={text.hours}>
        <p className="mb-4 max-w-measure text-small text-ink-2">{text.hoursHelp}</p>
        <HourGrid label={text.hours} hours={statistics.hours} />
      </Block>
    </>
  )
}

/**
 * The listens of the period, the latest first, a page at a time. `hideEmpty`, when the empty state
 * above already says the period has none, leaves an empty list out.
 */
export function ListenHistory({
  scope,
  query,
  hideEmpty,
}: {
  scope: StatisticsScope
  query: PlaybacksQuery
  hideEmpty: boolean
}) {
  const { language, t } = useI18n()
  const text = t.statistics
  const listens = useInfiniteQuery({
    queryKey: queryKeys.listens(scope, { ...query, start: 0 }),
    queryFn: ({ pageParam, signal }) =>
      fetchListens(scope, { ...query, limit: listensPage, start: pageParam }, signal),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const loaded = pages.reduce((count, page) => count + page.items.length, 0)
      return loaded < last.total ? loaded : undefined
    },
  })
  const status = useQuery({
    queryKey: queryKeys.status,
    queryFn: ({ signal }) => fetchStatus(signal),
  })
  // The web player's links name the server; the API tells which songs the reader reaches.
  const serverId = status.data?.serverId ?? null
  const entries = listens.data?.pages.flatMap((page) => page.items) ?? []
  if (hideEmpty && !listens.isError && entries.length === 0) return null
  return (
    <Block title={text.music.history} count={listens.data?.pages.at(-1)?.total}>
      {listens.isPending ? (
        <SkeletonRows rows={3} />
      ) : listens.isError ? (
        <InlineError onRetry={() => void listens.refetch()} retrying={listens.isFetching}>
          {errorMessage(t, listens.error)}
        </InlineError>
      ) : entries.length === 0 ? (
        <p className="text-small text-ink-2">{text.music.historyEmpty}</p>
      ) : (
        <>
          <RowList compact aria-label={text.music.history}>
            {entries.map((entry) => {
              const artists = entry.artists.map((artist) => artist.name).join(', ')
              return (
                <Row
                  key={entry.id}
                  title={
                    entry.linked && serverId !== null ? (
                      <a
                        {...webPlayerLink(webPlayerInPlace())}
                        href={`${webPlayerPath}#/details?${new URLSearchParams({ id: entry.song.id, serverId })}`}
                        className="focus-lit rounded-control text-link underline decoration-link/40 underline-offset-4 hover:decoration-link"
                      >
                        {entry.song.name}
                      </a>
                    ) : (
                      entry.song.name
                    )
                  }
                  meta={
                    <span className="figures">
                      {[
                        artists,
                        entry.album?.name ?? '',
                        dateTime(entry.startedAt, language),
                        scope === 'server' ? entry.user.name : '',
                        text.appOn(entry.app, entry.device) || text.unknownDevice,
                      ]
                        .filter((said) => said !== '')
                        .join(' · ')}
                    </span>
                  }
                  trailing={
                    <span className="figures text-ink">
                      <span className="sr-only">
                        {text.music.columns.played}
                        {t.common.colon}{' '}
                      </span>
                      {formatSpan(entry.played, language)}
                    </span>
                  }
                />
              )
            })}
          </RowList>
          {listens.hasNextPage && (
            <Button
              variant="ghost"
              className="mt-3"
              disabled={listens.isFetchingNextPage}
              onClick={() => void listens.fetchNextPage()}
            >
              {listens.isFetchingNextPage ? text.loadingMore : text.showMore}
            </Button>
          )}
        </>
      )}
    </Block>
  )
}
